package types_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// TestReasonNames pins every tally, finalization and closing reason
// constant to the text the Error reference (section 4) gives it: the names
// an indexer reads in a tally's blocked_reasons and in the
// finalization_blocked and closing_blocked events. The tests elsewhere
// compare with the constants, so only this test fails if a constant's text
// changes.
//
// The lists are complete: the test reads this package's source and finds
// every constant whose name starts with Tally, Blocked or Closing (the
// reason constants' prefixes, which no other constant uses), and the names
// it finds must be exactly the ones below. A reason constant added,
// renamed or removed without this test changing fails it.
func TestReasonNames(t *testing.T) {
	type pin struct{ got, want string }
	tally := map[string]pin{
		"TallyInvalidVoterGroups":      {types.TallyInvalidVoterGroups, "invalid_voter_groups"},
		"TallyCandidateRootMismatch":   {types.TallyCandidateRootMismatch, "candidate_root_mismatch"},
		"TallyWrongSnapshotHeight":     {types.TallyWrongSnapshotHeight, "wrong_snapshot_height"},
		"TallyWrongTreeFormat":         {types.TallyWrongTreeFormat, "wrong_tree_format"},
		"TallyWrongAlgorithm":          {types.TallyWrongAlgorithm, "wrong_algorithm"},
		"TallyAllocationExceeded":      {types.TallyAllocationExceeded, "allocation_exceeded"},
		"TallySummaryCheckUnavailable": {types.TallySummaryCheckUnavailable, "summary_check_unavailable"},
		"TallyLimitUnavailable":        {types.TallyLimitUnavailable, "limit_unavailable"},
	}
	finalization := map[string]pin{
		"BlockedRecordMismatch":          {types.BlockedRecordMismatch, "record_mismatch"},
		"BlockedApprovedRootMismatch":    {types.BlockedApprovedRootMismatch, "approved_root_mismatch"},
		"BlockedWrongAlgorithm":          {types.BlockedWrongAlgorithm, "wrong_algorithm"},
		"BlockedAllocationExceeded":      {types.BlockedAllocationExceeded, "allocation_exceeded"},
		"BlockedDailyAllocationExceeded": {types.BlockedDailyAllocationExceeded, "daily_allocation_exceeded"},
		"BlockedFinalizedTotalOverflow":  {types.BlockedFinalizedTotalOverflow, "finalized_total_overflow"},
		"BlockedSummaryCheckUnavailable": {types.BlockedSummaryCheckUnavailable, "summary_check_unavailable"},
		"BlockedLimitUnavailable":        {types.BlockedLimitUnavailable, "limit_unavailable"},
		// Not in the Error reference's list: finalization_blocked still
		// gives summary_check with the network's reasons in their own
		// field, until the event's reasons field replaces both.
		"BlockedSummaryCheck": {types.BlockedSummaryCheck, "summary_check"},
	}
	closing := map[string]pin{
		"ClosingRecordMismatch":       {types.ClosingRecordMismatch, "record_mismatch"},
		"ClosingApprovedRootMismatch": {types.ClosingApprovedRootMismatch, "approved_root_mismatch"},
		"ClosingClaimedTotalMismatch": {types.ClosingClaimedTotalMismatch, "claimed_total_mismatch"},
	}

	pinned := map[string]pin{}
	for _, list := range []map[string]pin{tally, finalization, closing} {
		for name, p := range list {
			require.Equal(t, p.want, p.got, name)
			pinned[name] = p
		}
	}

	// Every reason constant in the package's source is pinned above.
	found := reasonConstants(t, "Tally", "Blocked", "Closing")
	names := make([]string, 0, len(pinned))
	for name := range pinned {
		names = append(names, name)
	}
	slices.Sort(names)
	require.Equal(t, names, found, "every reason constant, and only those, is pinned")

	// A tally's own reasons are those genesis accepts, and the old names
	// are not.
	for name, p := range tally {
		require.True(t, types.IsTallyBlockedReason(p.want), name)
	}
	for _, old := range []string{"voter_groups_invalid", "snapshot_mismatch", "tree_format_mismatch",
		"algorithm_mismatch", "over_allocation", "summary_check", "limits_unavailable"} {
		require.False(t, types.IsTallyBlockedReason(old), old)
	}
}

// reasonConstants returns, sorted, the names of the package-level constants
// in this package's hand-written source whose names start with one of
// prefixes.
func reasonConstants(t *testing.T, prefixes ...string) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	fset := token.NewFileSet()
	var out []string
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || strings.HasSuffix(n, ".pb.go") ||
			strings.HasSuffix(n, ".pb.gw.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, parser.SkipObjectResolution)
		require.NoError(t, err, n)
		for _, decl := range f.Decls {
			g, ok := decl.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, spec := range g.Specs {
				for _, id := range spec.(*ast.ValueSpec).Names {
					for _, p := range prefixes {
						if strings.HasPrefix(id.Name, p) {
							out = append(out, id.Name)
							break
						}
					}
				}
			}
		}
	}
	slices.Sort(out)
	return out
}
