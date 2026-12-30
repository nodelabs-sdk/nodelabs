package types

import (
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
)

// paramUints lists every uint32 parameter with its inclusive range, by full
// path (Technical reference 4.2).
var paramUints = []uintRange[Params]{
	{"voting.agents.max_per_operator", 1, 50, func(p Params) uint32 { return p.Voting.Agents.MaxPerOperator }},
	{"voting.agents.max_changes_per_day", 1, 1000, func(p Params) uint32 { return p.Voting.Agents.MaxChangesPerDay }},
	{"voting.agents.max_votes_per_round", 1, 1000, func(p Params) uint32 { return p.Voting.Agents.MaxVotesPerRound }},
}

// paramDurations lists every duration parameter with its range. Two
// minimums are lower than the Technical reference's, so that a local test
// chain can reach approval and finalization quickly: the tally interval's
// is 1 minute, where the reference has 10 minutes, so a date that was not
// approved is tallied again within the minute; and the challenge period's
// is 0, where the reference has 24 hours, so an approved date can finalize
// at once. A network sets the reference's values or longer in its own
// parameters.
var paramDurations = []durationRange[Params]{
	{"approval.voting_period", time.Hour, 30 * Day, func(p Params) time.Duration { return p.Approval.VotingPeriod }},
	{"approval.min_interval", 0, 7 * Day, func(p Params) time.Duration { return p.Approval.MinInterval }},
	{"approval.tally_interval", time.Minute, Day, func(p Params) time.Duration { return p.Approval.TallyInterval }},
	{"finalization.challenge_period", 0, 30 * Day, func(p Params) time.Duration { return p.Finalization.ChallengePeriod }},
	{"finalization.min_interval", 0, 7 * Day, func(p Params) time.Duration { return p.Finalization.MinInterval }},
	{"finalization.min_challenge_window", 0, MaxMinChallengeWindow, func(p Params) time.Duration { return p.Finalization.MinChallengeWindow }},
}

// MaxMinChallengeWindow is the longest finalization.min_challenge_window,
// 60 days (D-201).
const MaxMinChallengeWindow = 60 * Day

// MaxResolutionSummaryBytesCeiling is the largest
// limits.max_resolution_summary_bytes. A stored resolution_summary is
// bounded by it, not by the configured value, which a later software
// upgrade may lower.
const MaxResolutionSummaryBytesCeiling = 4096

// DefaultParams returns the Technical reference's defaults. The challenge
// bond has no default and is left unset: the parameters are valid, and a
// challenge cannot be filed until a network sets it.
func DefaultParams() Params {
	return Params{
		Owner: "",
		Approval: ApprovalParams{
			VotingPeriod:  72 * time.Hour,
			MinInterval:   12 * time.Hour,
			TallyInterval: 60 * time.Minute,
		},
		Finalization: FinalizationParams{
			ChallengePeriod: 72 * time.Hour,
			MinInterval:     12 * time.Hour,
			// Off (D-201).
			MinChallengeWindow: 0,
		},
		Challenges: ChallengeParams{
			Bond:     sdk.Coin{},
			Slashing: Slashing{Destination: SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL},
		},
		Voting: VotingParams{
			Agents: VotingAgentParams{MaxPerOperator: 5, MaxChangesPerDay: 5, MaxVotesPerRound: 5},
		},
	}
}

// Validate checks every parameter against its range, and
// finalization.min_challenge_window against the two periods it covers: 0,
// or at least approval.voting_period plus finalization.challenge_period
// (D-201). The whole set is checked together, so a change to either period
// that leaves a window that is not 0 too short is refused too. Every error
// wraps ErrInvalidParams and names the parameter by its full path. The
// voter groups are not parameters: Config.Validate checks them (D-178).
func (p Params) Validate() error {
	if p.Owner != "" {
		if err := accesstypes.ValidateCanonicalAddress("owner", p.Owner); err != nil {
			return ErrInvalidParams.Wrap(err.Error())
		}
	}
	if err := checkDurations(p, paramDurations); err != nil {
		return ErrInvalidParams.Wrap(err.Error())
	}
	// Each term is at most 30 days and checked above, so the sum cannot
	// overflow.
	if w := p.Finalization.MinChallengeWindow; w != 0 {
		if least := p.Approval.VotingPeriod + p.Finalization.ChallengePeriod; w < least {
			return ErrInvalidParams.Wrapf("finalization.min_challenge_window %s is less than approval.voting_period %s plus finalization.challenge_period %s: it is 0 or at least %s",
				w, p.Approval.VotingPeriod, p.Finalization.ChallengePeriod, least)
		}
	}
	if err := checkUints(p, paramUints); err != nil {
		return ErrInvalidParams.Wrap(err.Error())
	}
	if !p.ChallengeBondUnset() {
		if err := p.Challenges.Bond.Validate(); err != nil || !p.Challenges.Bond.IsPositive() {
			return ErrInvalidParams.Wrapf("challenges.bond %q must be a positive coin, or unset", p.Challenges.Bond.String())
		}
	}
	s := p.Challenges.Slashing
	switch s.Destination {
	case SlashDestination_SLASH_DESTINATION_BURN, SlashDestination_SLASH_DESTINATION_COMMUNITY_POOL:
		if s.Recipient != "" {
			return ErrInvalidParams.Wrapf("challenges.slashing.recipient must be empty unless the destination is %s",
				SlashDestination_SLASH_DESTINATION_RECIPIENT)
		}
	case SlashDestination_SLASH_DESTINATION_RECIPIENT:
		if err := accesstypes.ValidateCanonicalAddress("challenges.slashing.recipient", s.Recipient); err != nil {
			return ErrInvalidParams.Wrap(err.Error())
		}
	default:
		return ErrInvalidParams.Wrapf("challenges.slashing.destination %s is not a destination", s.Destination)
	}
	return nil
}

// ChallengeBondUnset reports whether challenges.bond is the empty coin: no
// denom and a nil or zero amount. A challenge cannot be filed while it is.
func (p Params) ChallengeBondUnset() bool {
	b := p.Challenges.Bond
	return b.Denom == "" && (b.Amount.IsNil() || b.Amount.IsZero())
}

// ValidateTrustedOperators checks a list of trusted operators, for both
// trusted-operators messages and for genesis: every entry a canonical account
// address (ErrInvalidAddress), then none repeated (ErrInvalidRequest, naming
// the address: the address itself is valid). Every address is checked before
// any repeat, so an invalid address is reported as one whatever its place in
// the list. There is no upper limit (D-154).
func ValidateTrustedOperators(operators []string) error {
	for _, m := range operators {
		if err := ValidateAddress("trusted operator", m); err != nil {
			return err
		}
	}
	seen := make(map[string]struct{}, len(operators))
	for _, m := range operators {
		if _, dup := seen[m]; dup {
			return sdkerrors.ErrInvalidRequest.Wrapf("trusted operator %s is listed twice", m)
		}
		seen[m] = struct{}{}
	}
	return nil
}
