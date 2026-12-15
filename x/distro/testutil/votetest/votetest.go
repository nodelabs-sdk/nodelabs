// Package votetest builds votes whose roots and summary proofs are right,
// for tests of the vote handler and the app.
package votetest

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"

	"cosmossdk.io/math"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle/merkletest"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// Word returns a deterministic 32-byte value for a label.
func Word(label string) []byte {
	h := sha256.Sum256([]byte(label))
	return h[:]
}

// RewardDenom is the reward denomination New gives a vote: the keeper test
// fixture's. A test against another chain sets the vote's
// Summary.RewardDenom before sealing it.
const RewardDenom = "atoken"

// Total is a reward-type total.
func Total(rewardType string, amount int64) types.RewardTypeAmount {
	return types.RewardTypeAmount{RewardType: rewardType, Amount: math.NewInt(amount)}
}

// New returns an unsealed vote: the totals add up to the reward total, the
// algorithm version and snapshot height are the ones given, and the rewards
// root is derived from label, so two labels give two roots. The summary
// states SDK Tree Format version 1; a test that needs another sets
// Summary.TreeFormatVersion before Seal. It reports an implementation. Seal it before sending.
func New(agent, distributionType, date string, round, version uint32, snapshotHeight int64, label string, totals ...types.RewardTypeAmount) *types.MsgVote {
	sum := math.ZeroInt()
	for _, t := range totals {
		sum = sum.Add(t.Amount)
	}
	return &types.MsgVote{
		Agent: agent, DistributionType: distributionType, Day: date, Round: round,
		RewardsRoot: Word("rewards/" + label),
		Summary: types.DistributionSummary{
			RewardCount: uint64(len(totals)), RewardDenom: RewardDenom, RewardTotal: sum, RewardTypeTotals: totals,
			AlgorithmVersion: version, SnapshotHeight: snapshotHeight, TreeFormatVersion: merkle.TreeFormatVersion1,
		},
		Implementation: &types.Implementation{Id: "nodelabs.distributor", Major: 1, Minor: 2, Patch: 3},
	}
}

// Seal sets the vote's root and summary proof for chainID, with further
// summary leaves after the distribution summary, so a summary leaf count of
// further + 1. It returns the vote.
//
// A summary in an SDK Tree Format version this code does not support cannot
// be built: such a vote gets a made-up root and aunts of the right length,
// enough for a test that it fails the format check, which comes before the
// proof is evaluated.
func Seal(m *types.MsgVote, chainID string, further int) *types.MsgVote {
	m.Summary.SummaryLeafCount = uint32(further + 1)
	if !merkle.IsSupportedFormat(m.Summary.TreeFormatVersion) {
		aunts := make([]merkle.Word, merkle.AuntCount(0, uint64(further+1)))
		for i := range aunts {
			aunts[i] = sha256.Sum256([]byte(fmt.Sprintf("unbuildable aunt/%d", i)))
		}
		return finish(m, sha256.Sum256([]byte("unbuildable summary root")), aunts)
	}
	leaf := summaryLeaf(m, chainID)
	leaves := make([][]byte, further)
	for i := range leaves {
		leaves[i] = Word(fmt.Sprintf("extra/%d", i))
	}
	summaryRoot, aunts, err := merkletest.SummaryTree(leaf, leaves)
	if err != nil {
		panic(err)
	}
	return finish(m, summaryRoot, aunts)
}

// SealLarge sets the vote's root and a summary proof for a summary subtree
// of summaryLeafCount leaves, without building the tree: the aunts are made
// up and the root computed from them, which the handler cannot tell apart
// from a real tree. It allows summary_leaf_count up to its maximum.
func SealLarge(m *types.MsgVote, chainID string, summaryLeafCount uint32) *types.MsgVote {
	m.Summary.SummaryLeafCount = summaryLeafCount
	leaf := summaryLeaf(m, chainID)
	aunts := make([]merkle.Word, merkle.AuntCount(0, uint64(summaryLeafCount)))
	for i := range aunts {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(i))
		aunts[i] = sha256.Sum256(append([]byte("aunt/"), b[:]...))
	}
	summaryRoot, err := merkle.ComputeSummaryRoot(leaf, aunts)
	if err != nil {
		panic(err)
	}
	return finish(m, summaryRoot, aunts)
}

func summaryLeaf(m *types.MsgVote, chainID string) merkle.SummaryLeaf {
	day, err := types.DayFromDate(m.Day)
	if err != nil {
		panic(err)
	}
	leaf, err := m.SummaryLeaf(chainID, day)
	if err != nil {
		panic(err)
	}
	return leaf
}

func finish(m *types.MsgVote, summaryRoot merkle.Word, aunts []merkle.Word) *types.MsgVote {
	var rewardsRoot merkle.Word
	copy(rewardsRoot[:], m.RewardsRoot)
	root := merkle.Join(summaryRoot, rewardsRoot)
	m.Root = root.Bytes()
	m.SummaryProof = make([][]byte, len(aunts))
	for i, a := range aunts {
		m.SummaryProof[i] = a.Bytes()
	}
	return m
}
