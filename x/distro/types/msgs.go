package types

import (
	"time"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	accesstypes "github.com/nodelabs-sdk/nodelabs/access/types"
	"github.com/nodelabs-sdk/nodelabs/feeexempt"
)

var (
	_ sdk.Msg = &MsgUpdateParams{}
	_ sdk.Msg = &MsgSetOwner{}
	_ sdk.Msg = &MsgTransferOwnership{}
	_ sdk.Msg = &MsgGrantAccess{}
	_ sdk.Msg = &MsgRevokeAccess{}
	_ sdk.Msg = &MsgClearAccess{}
	_ sdk.Msg = &MsgRenounceAccess{}
	_ sdk.Msg = &MsgAddTrustedOperators{}
	_ sdk.Msg = &MsgRemoveTrustedOperators{}
	_ sdk.Msg = &MsgAuthorizeVotingAgent{}
	_ sdk.Msg = &MsgRevokeVotingAgent{}
	_ sdk.Msg = &MsgVote{}

	_ sdk.Msg = &MsgFileChallenge{}
	_ sdk.Msg = &MsgAddChallengeEvidence{}
	_ sdk.Msg = &MsgSupportChallenge{}
	_ sdk.Msg = &MsgWithdrawChallengeSupport{}
	_ sdk.Msg = &MsgReviewChallenge{}
	_ sdk.Msg = &MsgUpholdChallenge{}
	_ sdk.Msg = &MsgRejectChallenge{}
	_ sdk.Msg = &MsgCloseChallenge{}
	_ sdk.Msg = &MsgExtendChallengePeriod{}

	_ sdk.Msg = &MsgPauseDistributions{}
	_ sdk.Msg = &MsgResumeDistributions{}
	_ sdk.Msg = &MsgResetDistribution{}

	_ sdk.Msg = &MsgClaim{}
)

// The fee-exempt figures (D-19, D-131, D-143): each message's MaxGas and
// MaxBytes are its costliest valid transaction, measured in a real block by
// the app's measurement tests, less the measured base figures
// (feeexempt.MeasuredBaseGas, feeexempt.MeasuredBaseTxBytes), plus the
// headroom rule (feeexempt.WithHeadroom). The figures are consensus rules:
// changing one takes a coordinated chain upgrade (D-130).
//
// The costliest vote (app/distro_vote_measure_test.go, TestDistroVoteMeasure)
// carries the longest summary proof (MaxSummaryProofAunts aunts), the most
// reward-type totals (MaxVoteRewardTypeTotals), each with a 64-byte reward
// type id and an amount of (2^256 - 1) / 32, a 32-byte reward
// denomination, and the largest reward count any config accepts
// (merkle.MaxProofLeaves, at limits.max_proof_depth 64; MsgVote.CheckLimits),
// and the longest implementation id (MaxImplementationIDBytes, at
// limits.max_implementation_id_bytes 64), replacing the operator's earlier
// vote, to a distribution whose limits, read from the network's rules at
// the vote (D-148), are an allocation of 2^256 - 1 with the most reward-type
// limits.
// It is sent by a 20-byte agent, the signer, for a 32-byte operator, whose
// address the vote record stores.
//
// The costliest zero-fee claim (app/distro_claim_measure_test.go,
// TestDistroSelfClaimMeasure, D-203) is a claim of the sender's own
// rewards whose items are each as costly as the app allows: each in a
// network date of its own (so a distribution record, its claims record, a
// type record, the approved root's candidate root and a claim chunk are read per
// item, and the claims record and the chunk written; the distribution is
// never written, D-222), each with 32 proof hashes (limits.max_proof_depth
// 32, a tree of 2^32 leaves), each of 1,000 tokens. A claim's cost grows
// with its items, so the figures fix how many fit: 12 items, the most for
// which the headroom rule's figures, next to the base figures, stay within
// the app's ceilings of 700,000 gas and 50,000 bytes. With 13 items the gas
// would not (about 532,000 gas beyond the base, 665,000 with headroom,
// 745,000 with the base). A zero-fee
// claim that needs more gas than its limit runs out of gas; one larger than
// its size limit is refused before admission. A claim of fewer items, from
// fewer dates or with shorter proofs costs less. A network whose claim
// check reads state, whose proofs are deeper or whose ceilings differ
// measures its own figures.
//
// The costliest authorization and revocation
// (app/distro_agents_measure_test.go, TestDistroAgentsMeasure) come from a
// 20-byte operator, the signer, that already has
// voting.agents.max_per_operator - 1 agents (the count walks
// AgentsByOperator), with the most a parameter allows, naming a 32-byte
// agent, and a daily counter already written.
//
// Each is measured with a signer of every single-key type the app's ante
// chain accepts, secp256k1 and eth_secp256k1 (its signature gas consumer,
// cosmos/evm's SigVerificationGasConsumer, refuses ed25519 and every other
// single-key type), whose addresses are 20 bytes. A multisig signer cannot
// be covered: its transaction grows with its keys and signatures and costs
// gas for each signature verified, so it can be larger than any figure. A
// message from a multisig signer may exceed its transaction's fee-exempt
// limit; it is then refused as a zero-fee transaction and must pay a fee.
const (
	voteGas   uint64 = 255_587
	voteBytes uint64 = 6_222
	// voteMaxPerTx is one vote per zero-fee transaction (D-131). A
	// transaction that pays a fee may carry several (P-15).
	voteMaxPerTx = 1

	authorizeGas   uint64 = 65_030
	authorizeBytes uint64 = 161
	revokeGas      uint64 = 11_688
	revokeBytes    uint64 = 158
	// agentChangeMaxPerTx is one authorization or revocation per zero-fee
	// transaction, when a network makes them fee-exempt.
	agentChangeMaxPerTx = 1

	selfClaimGas   uint64 = 495_568
	selfClaimBytes uint64 = 14_574
	// selfClaimMaxPerTx is one MsgClaim per zero-fee transaction (D-203).
	selfClaimMaxPerTx = 1
)

// The measurements behind the figures, for the measurement tests to compare
// with.
const (
	MeasuredVoteGas        = voteGas
	MeasuredVoteBytes      = voteBytes
	MeasuredAuthorizeGas   = authorizeGas
	MeasuredAuthorizeBytes = authorizeBytes
	MeasuredRevokeGas      = revokeGas
	MeasuredRevokeBytes    = revokeBytes
	MeasuredSelfClaimGas   = selfClaimGas
	MeasuredSelfClaimBytes = selfClaimBytes
)

func feeExemptMessage(msg sdk.Msg, gas, bytes, perTx uint64) feeexempt.Message {
	return feeexempt.Message{
		TypeURL:  sdk.MsgTypeURL(msg),
		MaxGas:   feeexempt.WithHeadroom(gas, feeexempt.GasUnit),
		MaxBytes: feeexempt.WithHeadroom(bytes, feeexempt.BytesUnit),
		MaxPerTx: perTx,
	}
}

// RequiredFeeExemptMessages returns the messages every network must make
// fee-exempt: MsgVote (D-19). The keeper refuses to start if the app's gate
// does not exempt them (Keeper.SetFeeExemptChecker).
func RequiredFeeExemptMessages() []feeexempt.Message {
	return []feeexempt.Message{feeExemptMessage(&MsgVote{}, voteGas, voteBytes, voteMaxPerTx)}
}

// OptionalFeeExemptMessages returns the voting-agent messages, which a
// network may make fee-exempt with fee_exemptions.voting_agent_messages:
// MsgAuthorizeVotingAgent and MsgRevokeVotingAgent (D-143). The daily limit
// on voting-agent changes applies either way (D-142); when they are exempt,
// admission counts a zero-fee one and the handler a paid one. nodelabsd
// does not make them exempt (P-22).
func OptionalFeeExemptMessages() []feeexempt.Message {
	return []feeexempt.Message{
		feeExemptMessage(&MsgAuthorizeVotingAgent{}, authorizeGas, authorizeBytes, agentChangeMaxPerTx),
		feeExemptMessage(&MsgRevokeVotingAgent{}, revokeGas, revokeBytes, agentChangeMaxPerTx),
	}
}

// SelfClaimFeeExemptMessages returns MsgClaim, which a network may make
// fee-exempt for the sender's own rewards with fee_exemptions.self_claims
// (D-203): one per zero-fee transaction. Admission (Keeper.AdmitFeeExempt)
// refuses a zero-fee claim with a reward that is not the claimer's own, one
// that fails any check of a claim, and one that would pay nothing, and
// keeps the rewards it will pay until the end of the block, so copies of it
// are refused. A claim for others pays the fee as before. nodelabsd does not
// make claims fee-exempt.
func SelfClaimFeeExemptMessages() []feeexempt.Message {
	return []feeexempt.Message{feeExemptMessage(&MsgClaim{}, selfClaimGas, selfClaimBytes, selfClaimMaxPerTx)}
}

// OptionalFeeExemption is one value of fee_exemptions with its messages.
type OptionalFeeExemption struct {
	// Name is the value's full path, such as fee_exemptions.self_claims.
	Name string
	// On is the value.
	On bool
	// Messages are its messages.
	Messages []feeexempt.Message
}

// OptionalFeeExemptions lists each value of fee_exemptions with its
// messages, in a fixed order: the voting-agent messages (D-143), then
// self-claims (D-203). The start-up checks compare each with the app's
// fee-exemption gate.
func OptionalFeeExemptions(f FeeExemptionsConfig) []OptionalFeeExemption {
	return []OptionalFeeExemption{
		{Name: "fee_exemptions.voting_agent_messages", On: f.VotingAgentMessages, Messages: OptionalFeeExemptMessages()},
		{Name: "fee_exemptions.self_claims", On: f.SelfClaims, Messages: SelfClaimFeeExemptMessages()},
	}
}

// FeeExemptMessages returns this module's fee-exempt messages, for building
// an app's fee-exemption gate together with Keeper.AdmitFeeExempt: the
// required list, always, then the voting-agent messages when
// f.VotingAgentMessages is on and MsgClaim when f.SelfClaims is on, each on
// its own (D-143, D-203). Pass the coded configuration's fee_exemptions:
// the node refuses to start when the gate and the configuration differ.
//
// Integrating them. The keeper's start-up check (Keeper.SetFeeExemptChecker)
// proves only that the checker the app gives it lists the vote as
// fee-exempt. An app must also do three things the module cannot check:
//
//  1. Install that same gate in its Cosmos ante chain: its caps decorator,
//     its fee checker, its zero-fee skip of the minimum gas price, and its
//     admission decorator after signature verification. A gate the keeper
//     is given but the ante chain does not use exempts nothing.
//  2. Register these messages with the distro keeper as their admission
//     check: feeexemptante.Registration{Messages: FeeExemptMessages(...),
//     Admission: distroKeeper}. AdmitFeeExempt makes the vote's checks and
//     counts its allowance, makes an authorization's or revocation's
//     checks and counts the operator's daily changes, and makes a
//     zero-fee claim's checks and keeps the rewards it will pay. Another
//     admission check would let zero-fee messages through uncounted,
//     because the handlers count nothing for a transaction the gate
//     admitted (feeexempt.Admitted), and the claim handler never reads the
//     rewards admission keeps.
//  3. Never make fee-exempt a message type that carries other messages,
//     such as authz's MsgExec or group's MsgExec. A vote or voting-agent
//     change nested in one admitted as zero-fee would be counted nowhere:
//     admission sees only the outer message, and the nested handler sees
//     the transaction marked admitted and counts nothing.
func FeeExemptMessages(f FeeExemptionsConfig) []feeexempt.Message {
	out := RequiredFeeExemptMessages()
	if f.VotingAgentMessages {
		out = append(out, OptionalFeeExemptMessages()...)
	}
	if f.SelfClaims {
		out = append(out, SelfClaimFeeExemptMessages()...)
	}
	return out
}

// ValidateBasic checks both addresses.
func (m *MsgAuthorizeVotingAgent) ValidateBasic() error {
	return validateAgentPair(m.Operator, m.Agent)
}

// ValidateBasic checks both addresses.
func (m *MsgRevokeVotingAgent) ValidateBasic() error {
	return validateAgentPair(m.Operator, m.Agent)
}

func validateAgentPair(operator, agent string) error {
	if err := ValidateAddress("operator", operator); err != nil {
		return err
	}
	return ValidateAddress("agent", agent)
}

// ValidateBasic checks the signer and the params.
func (m *MsgUpdateParams) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	return m.Params.Validate()
}

// ValidateBasic checks the signer and, when one is given, the new owner. An
// empty owner clears it.
func (m *MsgSetOwner) ValidateBasic() error {
	if err := ValidateAddress("authority", m.Authority); err != nil {
		return err
	}
	if m.Owner == "" {
		return nil
	}
	return ValidateAddress("owner", m.Owner)
}

// ValidateBasic checks both addresses are canonical.
func (m *MsgTransferOwnership) ValidateBasic() error {
	if err := ValidateAddress("owner", m.Owner); err != nil {
		return err
	}
	return ValidateAddress("new owner", m.NewOwner)
}

// ValidateBasic checks the addresses and the grant entries' shape.
func (m *MsgGrantAccess) ValidateBasic() error {
	if err := ValidateAddress("owner", m.Owner); err != nil {
		return err
	}
	if err := ValidateAddress("grantee", m.Grantee); err != nil {
		return err
	}
	if err := accesstypes.ValidateGrantEntries(m.Grants); err != nil {
		return sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	return nil
}

// ValidateBasic checks the addresses and the selection: the pairs' shape,
// or all with no pairs, never both and never neither (D-205).
func (m *MsgRevokeAccess) ValidateBasic() error {
	if err := ValidateAddress("owner", m.Owner); err != nil {
		return err
	}
	if err := ValidateAddress("grantee", m.Grantee); err != nil {
		return err
	}
	if err := accesstypes.ValidateRevokeSelection(m.Actions, m.All); err != nil {
		return sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	return nil
}

// ValidateBasic checks the owner's address (D-206).
func (m *MsgClearAccess) ValidateBasic() error {
	return ValidateAddress("owner", m.Owner)
}

// ValidateBasic checks the grantee's address and the selection, as for
// MsgRevokeAccess (D-207).
func (m *MsgRenounceAccess) ValidateBasic() error {
	if err := ValidateAddress("grantee", m.Grantee); err != nil {
		return err
	}
	if err := accesstypes.ValidateRevokeSelection(m.Actions, m.All); err != nil {
		return sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	return nil
}

// ValidateBasic checks the signer and the operators: at least one, each a
// canonical address, none repeated. Whether each already is a trusted operator is the
// handler's check.
func (m *MsgAddTrustedOperators) ValidateBasic() error {
	if err := ValidateAddress("signer", m.Signer); err != nil {
		return err
	}
	return validateOperatorList(m.Operators)
}

// ValidateBasic checks the signer and the operators: at least one, each a
// canonical address, none repeated. Whether each is a trusted operator is the
// handler's check.
func (m *MsgRemoveTrustedOperators) ValidateBasic() error {
	if err := ValidateAddress("signer", m.Signer); err != nil {
		return err
	}
	return validateOperatorList(m.Operators)
}

// validateOperatorList is the stateless rule for a trusted-operators message.
func validateOperatorList(operators []string) error {
	if len(operators) == 0 {
		return sdkerrors.ErrInvalidRequest.Wrap("operators must name at least one account")
	}
	return ValidateTrustedOperators(operators)
}

// The challenge messages' ValidateBasic checks what needs no state and no
// config: addresses, the date, the challenge id, that a message about a
// challenge names a distribution type (ErrChallengeDistributionMismatch) and
// a valid date (ErrInvalidDate), a slash fraction's range, that a least time
// left is not negative, and the text rule (CheckText) on every summary and
// reason, required on a filing and on evidence. Each handler repeats them and
// checks the rest: lengths against the configured limits, the bond against
// challenges.bond, the type and date against the challenge's own, and the
// least time left against extensions.challenge.

// ValidateBasic checks the challenger, the date, the challenge's summary,
// which is required, and the evidence, when given. The bond is compared
// with challenges.bond by the handler alone, so that its error always gives
// the current bond.
func (m *MsgFileChallenge) ValidateBasic() error {
	if err := ValidateAddress("challenger", m.Challenger); err != nil {
		return err
	}
	if _, err := DayFromDate(m.Date); err != nil {
		return err
	}
	if err := CheckText("summary", m.Summary, true, ErrInvalidChallenge); err != nil {
		return err
	}
	if m.Evidence == nil {
		return nil
	}
	return m.Evidence.validate(MaxEvidenceSummaryBytesCeiling, MaxURIBytesCeiling)
}

// ValidateEvidence checks evidence as a message gives it: its summary,
// required, against maxSummary bytes (limits.max_evidence_summary_bytes)
// and the text rule, and its optional uri as an ipfs:// link of at most
// maxURI bytes (limits.max_uri_bytes). It fails with ErrInvalidEvidence, or
// ErrInvalidText for a character the text rule refuses, and with
// ErrInvalidEvidence when there is no evidence. Filing and adding evidence
// both check it, so the two have the same rules.
func ValidateEvidence(e *EvidenceInput, maxSummary, maxURI uint32) error {
	if e == nil {
		return ErrInvalidEvidence.Wrap("evidence is required")
	}
	return e.validate(maxSummary, maxURI)
}

func (e *EvidenceInput) validate(maxSummary, maxURI uint32) error {
	if err := ValidateText("evidence.summary", e.Summary, maxSummary, true, ErrInvalidEvidence); err != nil {
		return err
	}
	if err := validateURI("evidence.uri", e.Uri, maxURI); err != nil {
		return ErrInvalidEvidence.Wrap(err.Error())
	}
	return nil
}

// ValidateBasic checks the challenger, the challenge and its distribution,
// and the evidence, which is required.
func (m *MsgAddChallengeEvidence) ValidateBasic() error {
	if err := ValidateAddress("challenger", m.Challenger); err != nil {
		return err
	}
	if err := validateChallengeTarget(m.ChallengeId, m.DistributionType, m.Date); err != nil {
		return err
	}
	return ValidateEvidence(m.Evidence, MaxEvidenceSummaryBytesCeiling, MaxURIBytesCeiling)
}

// ValidateBasic checks the supporter and the challenge and its
// distribution.
func (m *MsgSupportChallenge) ValidateBasic() error {
	if err := ValidateAddress("supporter", m.Supporter); err != nil {
		return err
	}
	return validateChallengeTarget(m.ChallengeId, m.DistributionType, m.Date)
}

// ValidateBasic checks the supporter and the challenge and its
// distribution.
func (m *MsgWithdrawChallengeSupport) ValidateBasic() error {
	if err := ValidateAddress("supporter", m.Supporter); err != nil {
		return err
	}
	return validateChallengeTarget(m.ChallengeId, m.DistributionType, m.Date)
}

// ValidateBasic checks the signer and the challenge and its distribution.
func (m *MsgReviewChallenge) ValidateBasic() error {
	if err := ValidateAddress("signer", m.Signer); err != nil {
		return err
	}
	return validateChallengeTarget(m.ChallengeId, m.DistributionType, m.Date)
}

// ValidateBasic checks the signer, the challenge and its distribution, and
// the optional resolution summary and URI (D-126).
func (m *MsgUpholdChallenge) ValidateBasic() error {
	return validateRuling(m.Signer, m.ChallengeId, m.DistributionType, m.Date, m.ResolutionSummary, m.ResolutionUri, nil)
}

// ValidateBasic checks the signer, the challenge and its distribution, the
// optional resolution summary and URI (D-126), the slash fraction, which
// is required (RequireSlashFraction), and that
// min_challenge_period_remaining, when given, is not negative.
func (m *MsgRejectChallenge) ValidateBasic() error {
	if err := validateRuling(m.Signer, m.ChallengeId, m.DistributionType, m.Date, m.ResolutionSummary, m.ResolutionUri, m.MinChallengePeriodRemaining); err != nil {
		return err
	}
	return RequireSlashFraction(m.SlashFraction)
}

// ValidateBasic checks the signer, the challenge and its distribution, the
// optional resolution summary and URI (D-126), and that
// min_challenge_period_remaining, when given, is not negative. A close
// has no slash fraction: it always returns the whole bond.
func (m *MsgCloseChallenge) ValidateBasic() error {
	return validateRuling(m.Signer, m.ChallengeId, m.DistributionType, m.Date, m.ResolutionSummary, m.ResolutionUri, m.MinChallengePeriodRemaining)
}

// ValidateBasic checks the signer, the date, and that
// min_challenge_period_remaining is above 0 (a negative one included).
func (m *MsgExtendChallengePeriod) ValidateBasic() error {
	if err := ValidateAddress("signer", m.Signer); err != nil {
		return err
	}
	if _, err := DayFromDate(m.Date); err != nil {
		return err
	}
	if m.MinChallengePeriodRemaining <= 0 {
		return ErrInvalidDuration.Wrapf("min_challenge_period_remaining %s must be above 0", m.MinChallengePeriodRemaining)
	}
	return nil
}

func validateChallengeID(id uint64) error {
	if id == 0 {
		return ErrChallengeNotFound.Wrap("challenge ids start at 1")
	}
	return nil
}

// validateChallengeTarget checks a message's challenge id and the
// challenged distribution it names: a type, required
// (ErrChallengeDistributionMismatch), and a valid date (ErrInvalidDate).
// The handler compares both with the challenge's own
// (keeper.requireChallengeDistribution).
func validateChallengeTarget(id uint64, distributionType, date string) error {
	if err := validateChallengeID(id); err != nil {
		return err
	}
	if distributionType == "" {
		return ErrChallengeDistributionMismatch.Wrapf("challenge %d: distribution_type is required, the challenged distribution's", id)
	}
	_, err := DayFromDate(date)
	return err
}

// validateRuling checks a ruling's signer, challenge and its distribution
// (validateChallengeTarget), resolution and least time left. A negative
// min_challenge_period_remaining is refused here, so the CLI refuses it
// before sending; the handler checks the rest of its range, which depends
// on the distribution's status, and the resolution's lengths against
// limits. The URI's form is checked here with the ceiling on its length.
func validateRuling(signer string, id uint64, distributionType, date, summary, uri string, remaining *time.Duration) error {
	if err := ValidateAddress("signer", signer); err != nil {
		return err
	}
	if err := validateChallengeTarget(id, distributionType, date); err != nil {
		return err
	}
	if err := ValidateResolution(summary, uri, MaxResolutionSummaryBytesCeiling, MaxURIBytesCeiling); err != nil {
		return err
	}
	if remaining != nil && *remaining < 0 {
		return ErrInvalidDuration.Wrapf("min_challenge_period_remaining %s must not be negative", *remaining)
	}
	return nil
}

// The pause, resume and reset messages' ValidateBasic checks what needs no
// state and no config: the signer, the type's id, the dates, a resume's
// choice of what to resume and that its times are not negative. Each
// handler repeats them and checks the rest: a resume's times against
// extensions.resume, the type, the signer's grant and the state.

// FromDay returns the pause's first date: 0, every date, when none is
// given.
func (m *MsgPauseDistributions) FromDay() (uint32, error) {
	return optionalDay("from_date", m.FromDate)
}

// ValidateBasic checks the signer, the type and the optional from_date.
func (m *MsgPauseDistributions) ValidateBasic() error {
	if err := validateSignerAndType(m.Signer, m.DistributionType); err != nil {
		return err
	}
	_, err := m.FromDay()
	return err
}

// ThroughDay returns the last date the resume releases, and whether one is
// given: none with resume_all, which ends the pause.
func (m *MsgResumeDistributions) ThroughDay() (uint32, bool, error) {
	d, err := optionalDay("through_date", m.ThroughDate)
	return d, m.ThroughDate != "", err
}

// ValidateBasic checks the signer and the type; that the resume says what
// it resumes, a through_date or resume_all and not both
// (ErrInvalidResumeDate); that through_date is a valid date; and that
// neither time is negative (ErrInvalidDuration). The handler checks the
// times against extensions.resume.
func (m *MsgResumeDistributions) ValidateBasic() error {
	if err := validateSignerAndType(m.Signer, m.DistributionType); err != nil {
		return err
	}
	switch {
	case m.ThroughDate == "" && !m.ResumeAll:
		return ErrInvalidResumeDate.Wrap("give through_date, the last date to release, or resume_all true to end the pause")
	case m.ThroughDate != "" && m.ResumeAll:
		return ErrInvalidResumeDate.Wrapf("through_date %s and resume_all true conflict: give one", m.ThroughDate)
	}
	if _, _, err := m.ThroughDay(); err != nil {
		return err
	}
	for _, t := range []struct {
		name string
		d    *time.Duration
	}{{"min_voting_period_remaining", m.MinVotingPeriodRemaining}, {"min_challenge_period_remaining", m.MinChallengePeriodRemaining}} {
		if t.d != nil && *t.d < 0 {
			return ErrInvalidDuration.Wrapf("%s %s must not be negative", t.name, *t.d)
		}
	}
	return nil
}

// ValidateResumeRemaining checks a resume's min_voting_period_remaining or
// min_challenge_period_remaining, when given (D-38, D-52): at least
// extensions.resume.min and at most extensions.resume.max, else
// ErrInvalidDuration, whose text gives the limit. An explicit 0 fails
// unless the minimum is 0. Not given passes: the minimum then applies.
func ValidateResumeRemaining(name string, remaining *time.Duration, r ExtensionRange) error {
	if remaining == nil {
		return nil
	}
	d := *remaining
	if d < r.Min {
		return ErrInvalidDuration.Wrapf("%s %s is less than extensions.resume.min %s", name, d, r.Min)
	}
	if d > r.Max {
		return ErrInvalidDuration.Wrapf("%s %s is more than extensions.resume.max %s", name, d, r.Max)
	}
	return nil
}

// ValidateBasic checks the signer, the type and the date.
func (m *MsgResetDistribution) ValidateBasic() error {
	if err := ValidateAddress("signer", m.Signer); err != nil {
		return err
	}
	if err := ValidateDistributionTypeID(m.DistributionType); err != nil {
		return err
	}
	_, err := DayFromDate(m.Date)
	return err
}

func validateSignerAndType(signer, distributionType string) error {
	if err := ValidateAddress("signer", signer); err != nil {
		return err
	}
	return ValidateDistributionTypeID(distributionType)
}

// optionalDay converts an optional YYYY-MM-DD date: empty is 0.
func optionalDay(name, date string) (uint32, error) {
	if date == "" {
		return 0, nil
	}
	d, err := DayFromDate(date)
	if err != nil {
		return 0, errorsmod.Wrap(err, name)
	}
	return d, nil
}
