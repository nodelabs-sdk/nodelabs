package types

import (
	"fmt"

	"cosmossdk.io/math"

	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
)

// Short aliases for the generated enum constants.
const (
	OutcomePassed             = LicenseTallyOutcome_LICENSE_TALLY_OUTCOME_PASSED
	OutcomeNoEligibleLicenses = LicenseTallyOutcome_LICENSE_TALLY_OUTCOME_NO_ELIGIBLE_LICENSES
	OutcomeQuorumNotMet       = LicenseTallyOutcome_LICENSE_TALLY_OUTCOME_QUORUM_NOT_MET
	OutcomeAllAbstained       = LicenseTallyOutcome_LICENSE_TALLY_OUTCOME_ALL_ABSTAINED
	OutcomeThresholdNotMet    = LicenseTallyOutcome_LICENSE_TALLY_OUTCOME_THRESHOLD_NOT_MET
)

// DefaultVotingParams are gov's own default quorum and thresholds, so a new
// chain's license check starts at the same values as its stake check. An
// existing chain gets its live gov values copied in by its upgrade instead.
func DefaultVotingParams() VotingParams {
	return VotingParams{
		Quorum:             "0.334000000000000000",
		Threshold:          "0.500000000000000000",
		ExpeditedThreshold: "0.667000000000000000",
	}
}

// votingParamFloors are the exclusive lower bounds on the voting params: each
// value must be strictly greater than its floor. They are fixed in code so no
// proposal can lower them.
//
// All three are zero today, which only rules out switching the check off
// outright. Whether there should be higher minimums, so a proposal cannot set
// a quorum of 0.000001 that is the check switched off in all but name, is
// open question LG-1 in docs/gov-license-threshold-plan.md; when the owner
// sets values, this is the one place they go.
var votingParamFloors = struct {
	Quorum, Threshold, ExpeditedThreshold math.LegacyDec
}{
	Quorum:             math.LegacyZeroDec(),
	Threshold:          math.LegacyZeroDec(),
	ExpeditedThreshold: math.LegacyZeroDec(),
}

// ParsedVotingParams are VotingParams as decimals.
type ParsedVotingParams struct {
	Quorum, Threshold, ExpeditedThreshold math.LegacyDec
}

// Decode decodes the three decimals and nothing else: no floors, range or
// ordering. It is what the gov tally reads params with. Validation belongs on
// the write paths (MsgUpdateVotingParams, genesis, the startup guard); applied
// inside gov's EndBlocker it would halt the chain whenever a later binary
// tightened the rules for values already stored, so the tally decodes stored
// params as they are. Only an undecodable string fails here.
func (p VotingParams) Decode() (ParsedVotingParams, error) {
	var out ParsedVotingParams
	for _, f := range []struct {
		name string
		s    string
		dst  *math.LegacyDec
	}{
		{"quorum", p.Quorum, &out.Quorum},
		{"threshold", p.Threshold, &out.Threshold},
		{"expedited_threshold", p.ExpeditedThreshold, &out.ExpeditedThreshold},
	} {
		d, err := math.LegacyNewDecFromStr(f.s)
		if err != nil {
			return ParsedVotingParams{}, fmt.Errorf("voting params: invalid %s %q: %w", f.name, f.s, err)
		}
		*f.dst = d
	}
	return out, nil
}

// Parse decodes and validates the params: each value above its floor (see
// votingParamFloors) and at most 1, and the expedited threshold above the
// threshold. It runs on genesis import, on every update and in the startup
// guard; the tally uses Decode.
func (p VotingParams) Parse() (ParsedVotingParams, error) {
	d, err := p.Decode()
	if err != nil {
		return ParsedVotingParams{}, err
	}
	check := func(name string, v, floor math.LegacyDec) error {
		if !v.GT(floor) {
			return fmt.Errorf("voting params: %s %s must be greater than %s", name, v, floor)
		}
		if v.GT(math.LegacyOneDec()) {
			return fmt.Errorf("voting params: %s %s must be at most 1", name, v)
		}
		return nil
	}
	if err := check("quorum", d.Quorum, votingParamFloors.Quorum); err != nil {
		return ParsedVotingParams{}, err
	}
	if err := check("threshold", d.Threshold, votingParamFloors.Threshold); err != nil {
		return ParsedVotingParams{}, err
	}
	if err := check("expedited_threshold", d.ExpeditedThreshold, votingParamFloors.ExpeditedThreshold); err != nil {
		return ParsedVotingParams{}, err
	}
	if !d.ExpeditedThreshold.GT(d.Threshold) {
		return ParsedVotingParams{}, fmt.Errorf("voting params: expedited_threshold %s must be greater than threshold %s", d.ExpeditedThreshold, d.Threshold)
	}
	return d, nil
}

// Validate checks each value is greater than zero and at most 1, and that the
// expedited threshold is greater than the regular one, as gov requires of its
// own.
func (p VotingParams) Validate() error {
	_, err := p.Parse()
	return err
}

// NewLicenseResults returns a zeroed per-option result map.
func NewLicenseResults() map[v1.VoteOption]math.LegacyDec {
	return map[v1.VoteOption]math.LegacyDec{
		v1.OptionYes:        math.LegacyZeroDec(),
		v1.OptionAbstain:    math.LegacyZeroDec(),
		v1.OptionNo:         math.LegacyZeroDec(),
		v1.OptionNoWithVeto: math.LegacyZeroDec(),
	}
}

// EvaluateLicenseTally applies the license check to the license weight of a
// proposal's votes and returns the tally with its outcome. The checks run in
// order and the first failure is the outcome:
//
//  1. eligible weight is greater than zero;
//  2. voted / eligible is at least the quorum;
//  3. voted minus abstain is greater than zero;
//  4. yes / (voted - abstain) is greater than the threshold, or the expedited
//     threshold for an expedited proposal.
//
// The comparisons match gov's: quorum fails when strictly below, threshold
// passes when strictly above. No-with-veto counts as no; there is no license
// veto. It never fails: a failed check is an outcome, not an error, because
// an error from the gov tally function halts the chain.
func EvaluateLicenseTally(
	proposalID uint64,
	expedited bool,
	results map[v1.VoteOption]math.LegacyDec,
	voted, eligible uint64,
	params ParsedVotingParams,
) LicenseTally {
	threshold := params.Threshold
	if expedited {
		threshold = params.ExpeditedThreshold
	}
	tally := LicenseTally{
		ProposalId:     proposalID,
		Yes:            results[v1.OptionYes],
		Abstain:        results[v1.OptionAbstain],
		No:             results[v1.OptionNo],
		NoWithVeto:     results[v1.OptionNoWithVeto],
		VotedWeight:    voted,
		EligibleWeight: eligible,
		Quorum:         params.Quorum.String(),
		Threshold:      threshold.String(),
		Expedited:      expedited,
	}
	for _, d := range []*math.LegacyDec{&tally.Yes, &tally.Abstain, &tally.No, &tally.NoWithVeto} {
		if d.IsNil() {
			*d = math.LegacyZeroDec()
		}
	}

	votedDec := math.LegacyNewDecFromInt(math.NewIntFromUint64(voted))
	switch {
	case eligible == 0:
		tally.Outcome = OutcomeNoEligibleLicenses
	case votedDec.Quo(math.LegacyNewDecFromInt(math.NewIntFromUint64(eligible))).LT(params.Quorum):
		tally.Outcome = OutcomeQuorumNotMet
	case !votedDec.Sub(tally.Abstain).IsPositive():
		tally.Outcome = OutcomeAllAbstained
	case !tally.Yes.Quo(votedDec.Sub(tally.Abstain)).GT(threshold):
		tally.Outcome = OutcomeThresholdNotMet
	default:
		tally.Outcome = OutcomePassed
	}
	return tally
}

// Passed reports whether the license check passed.
func (t LicenseTally) Passed() bool { return t.Outcome == OutcomePassed }
