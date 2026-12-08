package types

import (
	"crypto/sha256"
	"fmt"
	"math/big"
	"regexp"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
)

// Vote bounds. A zero-fee vote is held to fixed gas and size figures
// (FeeExemptMessages), so everything that makes a vote larger or costlier is
// bounded here, and the figures are measured at these bounds.
const (
	// MaxExtraLeafCount bounds a summary's extra_leaf_count, so a summary
	// subtree has at most 2^32 leaves and a summary proof at most
	// MaxSummaryProofAunts aunts.
	MaxExtraLeafCount = 1<<32 - 1
	// MaxSummaryProofAunts is the most aunts a summary proof can have.
	MaxSummaryProofAunts = 32
	// MaxVoteRewardTypeTotals is the most reward-type totals a vote may
	// carry: one for each reward type its distribution type may have.
	MaxVoteRewardTypeTotals = MaxRewardTypesPerDistributionType
	// HashBytes is the length of a root, a subtree root, an aunt and an
	// input hash.
	HashBytes = 32
)

// maxUint256 is 2^256 - 1, the largest amount a leaf field can hold.
var maxUint256 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))

var implementationIDPattern = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)

// ValidateImplementation checks an implementation's id: [a-z0-9._-]{1,64}.
// Its version numbers are recorded as given.
func ValidateImplementation(i Implementation) error {
	if !implementationIDPattern.MatchString(i.Id) {
		return ErrInvalidImplementation.Wrapf("implementation id %q does not match [a-z0-9._-]{1,64}", i.Id)
	}
	return nil
}

// validUint256 reports whether a is set and from 0 to 2^256 - 1.
func validUint256(a math.Int) bool {
	return !a.IsNil() && !a.IsNegative() && a.BigInt().Cmp(maxUint256) <= 0
}

// ValidateVoteSummary checks a vote's summary on its own: the total and every
// reward-type total from 0 to 2^256 - 1, at most MaxVoteRewardTypeTotals
// totals with valid and distinct reward type ids, the total and every
// reward-type total 0 when reward_count is 0 (the total is the sum of the
// leaves' amounts, so a tree with no leaves pays nothing), a snapshot height of 0 or
// more, a 32-byte input hash, at most MaxExtraLeafCount extra leaves, and a
// reward denomination of 1 to MaxRewardDenomBytes bytes, the most a leaf
// field holds (D-146). Errors wrap ErrInvalidVote. Whether the denomination
// is the chain's is the handler's check (ErrRewardDenomMismatch). Whether the totals add up, and whether each
// reward type is one of the distribution type's in code, are the handler's
// checks.
func ValidateVoteSummary(s VoteSummary) error {
	if !validUint256(s.TotalAmount) {
		return ErrInvalidVote.Wrap("total_amount must be from 0 to 2^256 - 1")
	}
	if len(s.RewardTypeTotals) > MaxVoteRewardTypeTotals {
		return ErrInvalidVote.Wrapf("%d reward-type totals, more than %d", len(s.RewardTypeTotals), MaxVoteRewardTypeTotals)
	}
	seen := make(map[string]struct{}, len(s.RewardTypeTotals))
	for _, t := range s.RewardTypeTotals {
		if err := ValidateRewardTypeID(t.RewardType); err != nil {
			return ErrInvalidVote.Wrapf("reward-type total: %v", err)
		}
		if _, dup := seen[t.RewardType]; dup {
			return ErrInvalidVote.Wrapf("reward type %q has two totals", t.RewardType)
		}
		seen[t.RewardType] = struct{}{}
		if !validUint256(t.Amount) {
			return ErrInvalidVote.Wrapf("reward type %q total must be from 0 to 2^256 - 1", t.RewardType)
		}
	}
	if s.RewardCount == 0 {
		if !s.TotalAmount.IsZero() {
			return ErrInvalidVote.Wrapf("reward_count is 0, but total_amount is %s: a tree with no reward leaves pays nothing", s.TotalAmount)
		}
		for _, t := range s.RewardTypeTotals {
			if !t.Amount.IsZero() {
				return ErrInvalidVote.Wrapf("reward_count is 0, but reward type %q has total %s: a tree with no reward leaves pays nothing", t.RewardType, t.Amount)
			}
		}
	}
	if s.SnapshotHeight < 0 {
		return ErrInvalidVote.Wrapf("snapshot_height %d is negative", s.SnapshotHeight)
	}
	if len(s.InputHash) != HashBytes {
		return ErrInvalidVote.Wrapf("input_hash is %d bytes, not %d", len(s.InputHash), HashBytes)
	}
	if s.ExtraLeafCount > MaxExtraLeafCount {
		return ErrInvalidVote.Wrapf("extra_leaf_count %d is more than %d", s.ExtraLeafCount, uint64(MaxExtraLeafCount))
	}
	if s.RewardDenom == "" || len(s.RewardDenom) > MaxRewardDenomBytes {
		return ErrInvalidVote.Wrapf("reward_denom is %d bytes, not 1 to %d", len(s.RewardDenom), MaxRewardDenomBytes)
	}
	return nil
}

// Validate checks everything about a vote that needs no state: the agent's
// address, the type id and the date, the two roots, the summary, the
// proof's shape and the implementation. ValidateBasic runs it, and the
// handler runs it again for a vote that reaches it without ValidateBasic,
// inside an authz or group execution.
func (m *MsgVote) Validate() error {
	if err := ValidateAddress("agent", m.Agent); err != nil {
		return err
	}
	if err := ValidateDistributionTypeID(m.DistributionType); err != nil {
		return err
	}
	if _, err := DayFromDate(m.Day); err != nil {
		return err
	}
	if len(m.Root) != HashBytes {
		return ErrInvalidVote.Wrapf("root is %d bytes, not %d", len(m.Root), HashBytes)
	}
	if len(m.RewardsRoot) != HashBytes {
		return ErrInvalidVote.Wrapf("rewards_root is %d bytes, not %d", len(m.RewardsRoot), HashBytes)
	}
	if err := ValidateVoteSummary(m.Summary); err != nil {
		return err
	}
	// Checked again, with the leaf, when the proof is evaluated. Checking the
	// count here bounds the message before any state is read.
	if want := merkle.AuntCount(0, m.Summary.ExtraLeafCount+1); len(m.SummaryProof) != want {
		return ErrInvalidSummaryProof.Wrapf("%d aunts given, a summary subtree of %d leaves needs %d", len(m.SummaryProof), m.Summary.ExtraLeafCount+1, want)
	}
	for i, a := range m.SummaryProof {
		if len(a) != HashBytes {
			return ErrInvalidSummaryProof.Wrapf("aunt %d is %d bytes, not %d", i, len(a), HashBytes)
		}
	}
	return ValidateImplementation(m.Implementation)
}

// CheckLimits checks a vote against the coded limits, which read no state
// and so cost no gas: an implementation id of at most
// limits.max_text_bytes bytes (ErrInvalidImplementation), and a reward
// count whose leaves claims can prove (ErrInvalidVote): every leaf of a
// rewards subtree of reward_count leaves needs at most
// limits.max_proof_depth aunts, the most a claim may carry, and the subtree
// is one the proof code evaluates (merkle.MaxProofLeaves). A tree whose
// leaves need deeper proofs could be approved and never fully paid, so its
// date would never close. The bound is the merkle package's own aunt count
// (merkle.MaxAuntCount): a count of up to 2^max_proof_depth leaves passes.
func (m *MsgVote) CheckLimits(l LimitsConfig) error {
	if n := len(m.Implementation.Id); n > int(l.MaxTextBytes) {
		return ErrInvalidImplementation.Wrapf("implementation id is %d bytes, more than limits.max_text_bytes %d", n, l.MaxTextBytes)
	}
	c := m.Summary.RewardCount
	if c > merkle.MaxProofLeaves {
		return ErrInvalidVote.Wrapf("reward_count %d is more than %d, the largest tree whose proofs are checked", c, uint64(merkle.MaxProofLeaves))
	}
	if need := merkle.MaxAuntCount(c); need > int(l.MaxProofDepth) {
		return ErrInvalidVote.Wrapf("reward_count %d: a leaf of a tree that size needs up to %d aunts, more than limits.max_proof_depth %d",
			c, need, l.MaxProofDepth)
	}
	return nil
}

// ValidateBasic runs Validate.
func (m *MsgVote) ValidateBasic() error { return m.Validate() }

// HashID returns SHA-256 of a UTF-8 id: a chain ID, a distribution type ID or
// a reward type ID as a leaf field (D-74).
func HashID(id string) merkle.Word { return sha256.Sum256([]byte(id)) }

// SummaryLeaf rebuilds the main summary leaf the vote commits to: the chain
// ID, the vote's type, day and algorithm version, and its summary, whose
// reward denomination is the twelfth field (D-146). The
// reward-type totals are hashed sorted by the hash of their reward type ID
// (implementation plan section 5.5). The vote must have passed Validate.
func (m *MsgVote) SummaryLeaf(chainID string, day uint32) (merkle.SummaryLeaf, error) {
	totals := make([]merkle.RewardTypeTotal, len(m.Summary.RewardTypeTotals))
	for i, t := range m.Summary.RewardTypeTotals {
		totals[i] = merkle.RewardTypeTotal{RewardTypeID: HashID(t.RewardType), Amount: t.Amount.BigInt()}
	}
	totalsHash, err := merkle.RewardTypeTotalsHash(totals)
	if err != nil {
		return merkle.SummaryLeaf{}, ErrInvalidVote.Wrap(err.Error())
	}
	var input merkle.Word
	copy(input[:], m.Summary.InputHash)
	denom, err := merkle.DenomWord(m.Summary.RewardDenom)
	if err != nil {
		return merkle.SummaryLeaf{}, ErrInvalidVote.Wrap(err.Error())
	}
	return merkle.SummaryLeaf{
		ChainIDHash:          HashID(chainID),
		DistributionTypeID:   HashID(m.DistributionType),
		Day:                  uint64(day),
		RewardCount:          m.Summary.RewardCount,
		ExtraLeafCount:       m.Summary.ExtraLeafCount,
		TotalAmount:          m.Summary.TotalAmount.BigInt(),
		RewardTypeTotalsHash: totalsHash,
		AlgorithmVersion:     uint64(m.AlgorithmVersion),
		SnapshotHeight:       uint64(m.Summary.SnapshotHeight),
		InputHash:            input,
		RewardDenom:          denom,
	}, nil
}

// Words returns the vote's root, rewards root and aunts as words. The vote
// must have passed Validate.
func (m *MsgVote) Words() (root, rewardsRoot merkle.Word, aunts []merkle.Word) {
	copy(root[:], m.Root)
	copy(rewardsRoot[:], m.RewardsRoot)
	aunts = make([]merkle.Word, len(m.SummaryProof))
	for i, a := range m.SummaryProof {
		copy(aunts[i][:], a)
	}
	return root, rewardsRoot, aunts
}

// StoredSummary returns the summary a voted root stores for the vote: its
// values with the vote's algorithm version.
func (m *MsgVote) StoredSummary() Summary {
	return Summary{
		RewardCount:      m.Summary.RewardCount,
		ExtraLeafCount:   m.Summary.ExtraLeafCount,
		TotalAmount:      m.Summary.TotalAmount,
		RewardTypeTotals: m.Summary.RewardTypeTotals,
		AlgorithmVersion: m.AlgorithmVersion,
		SnapshotHeight:   m.Summary.SnapshotHeight,
		InputHash:        m.Summary.InputHash,
		RewardDenom:      m.Summary.RewardDenom,
	}
}

// SumTotals returns the sum of reward-type totals. It is a big.Int because
// the sum of totals each below 2^256 can pass math.Int's 256 bits.
func SumTotals(totals []RewardTypeAmount) *big.Int {
	sum := new(big.Int)
	for _, t := range totals {
		sum.Add(sum, t.Amount.BigInt())
	}
	return sum
}

// ImplementationVersion is an implementation's version as major.minor.patch.
func ImplementationVersion(i Implementation) string {
	return fmt.Sprintf("%d.%d.%d", i.Major, i.Minor, i.Patch)
}

// VersionActivated reports whether algorithm version v applies from day or
// earlier: its effective day is on or before day.
func VersionActivated(v AlgorithmVersion, day uint32) bool { return v.EffectiveDay <= day }

// VersionActiveFor reports whether algorithm version v is the one active for
// day, given the next version after it (nil when there is none): v has
// activated by day and the next has not. It is the one rule for the vote
// handler and for genesis validation.
func VersionActiveFor(v AlgorithmVersion, next *AlgorithmVersion, day uint32) bool {
	return VersionActivated(v, day) && (next == nil || next.EffectiveDay > day)
}

// CheckSummaryAmounts checks a summary's amounts against its distribution,
// the one rule for the vote handler and for genesis validation: the
// reward-type totals add up to the total (ErrSummaryTotalsMismatch); every
// reward type is one the distribution type can use, as usable says
// (ErrUnknownRewardType); the total is within the allocation and the totals
// each reward-type limit names are within its amount (ErrAllocationExceeded).
func CheckSummaryAmounts(distributionType string, total math.Int, totals []RewardTypeAmount,
	allocation math.Int, limits []RewardTypeLimitAmount, usable func(rewardType string) (bool, error),
) error {
	if sum := SumTotals(totals); sum.Cmp(total.BigInt()) != 0 {
		return ErrSummaryTotalsMismatch.Wrapf("reward-type totals add up to %s, the total is %s", sum, total)
	}
	byType := make(map[string]*RewardTypeAmount, len(totals))
	for i := range totals {
		t := &totals[i]
		ok, err := usable(t.RewardType)
		if err != nil {
			return err
		}
		if !ok {
			return ErrUnknownRewardType.Wrapf("reward type %q is not one of %q's reward types for this date", t.RewardType, distributionType)
		}
		byType[t.RewardType] = t
	}
	if total.GT(allocation) {
		return ErrAllocationExceeded.Wrapf("total %s is over the allocation %s", total, allocation)
	}
	for _, l := range limits {
		in := make([]RewardTypeAmount, 0, len(l.RewardTypes))
		for _, id := range l.RewardTypes {
			if t, ok := byType[id]; ok {
				in = append(in, *t)
			}
		}
		if s := SumTotals(in); s.Cmp(l.Amount.BigInt()) > 0 {
			return ErrAllocationExceeded.Wrapf("reward-type limit %q: totals %s are over its amount %s", l.Id, s, l.Amount)
		}
	}
	return nil
}
