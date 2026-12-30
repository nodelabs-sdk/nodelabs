package keeper

import (
	"context"
	"fmt"
	"math"

	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The network's limit rules and summary check are code a software upgrade
// can change, and nothing about them is stored. The module asks them each
// time it checks a date (D-148), always through the functions here, which
// run them under types.GuardNetworkCode (D-150): an error, a panic, or an
// answer the module cannot use is a *types.LimitError wrapping
// ErrLimitUnavailable, or ErrSummaryCheckUnavailable for the summary check,
// with its source (limit_rules or summary_check), its
// reason (error, with the message cut to types.MaxLimitDetailBytes, or
// panic, with no detail, so every node records the same bytes) and the date.
// Neither is given a context: they cannot read or write state.
//
// An out-of-gas panic (storetypes.ErrorOutOfGas, ErrorGasOverflow) is not
// recovered when the context's gas meter has a limit, as on a transaction's
// path or a gas-limited query: it is the transaction running out of the gas
// it paid for, and the SDK turns it into an out-of-gas result. BeginBlock's
// meter has no limit, so there such a panic can only come from the network's
// code itself, and it is recovered like any other.
//
// What cannot be guarded is code that never returns or exhausts memory:
// the network's code must be simple arithmetic that reads no state.

// passOutOfGas reports whether ctx's gas meter has a limit, so an
// out-of-gas panic is the transaction's own and is passed on.
func passOutOfGas(ctx context.Context) bool {
	return sdk.UnwrapSDKContext(ctx).GasMeter().Limit() != math.MaxUint64
}

// readAllocation reads a distribution type's allocation for day now
// (DistributionTypeAllocationForDay, D-148, D-197). The vote handler, the
// approving tally, finalization, the start-up checks and the Allocations
// query all read it here, so they agree.
func (k Keeper) readAllocation(ctx context.Context, typeID string, day uint32) (sdkmath.Int, error) {
	return types.ReadDistributionTypeAllocation(k.limitRules, typeID, day, passOutOfGas(ctx))
}

// readAllocationForDay reads day's allocation, every type together
// (AllocationForDay, D-165), which finalization checks the date's types
// against.
func (k Keeper) readAllocationForDay(ctx context.Context, day uint32) (sdkmath.Int, error) {
	return types.ReadAllocationForDay(k.limitRules, day, passOutOfGas(ctx))
}

// checkSummary runs the network's summary check on a copy of summary for a
// type's date (types.RunSummaryCheck, D-198): the reasons it gives, none
// when the summary passes, or a *types.LimitError when the check fails. The
// vote handler, the approving tally and finalization call it, after the
// allocation check; a claim never does.
func (k Keeper) checkSummary(ctx context.Context, typeID string, day uint32, summary types.DistributionSummary) ([]string, error) {
	return types.RunSummaryCheck(k.summaryCheck, k.summaryReasons, typeID, day, summary, passOutOfGas(ctx))
}

// scheduleTotal is the schedule's total through one day, asked of the rules
// at most once (AllocationThroughDay): a paying claim and the Totals query
// use it for two checks, the schedule's emission since the earliest start
// date (scheduleSince) and the supply limit, which is always checked (D-164). Every
// use gets the first answer, or the first failure.
type scheduleTotal struct {
	day   uint32
	asked bool
	v     sdkmath.Int
	err   error
}

// scheduleWindow returns Y, the last day that has ended, clamped to the
// last day a uint32 holds, and the schedule's total through Y to ask at
// most once, nil when Y is before 1970. A paying claim and the Totals query
// both start from it.
func scheduleWindow(ctx context.Context) (int64, *scheduleTotal) {
	y := lastEndedDay(ctx)
	if y > int64(^uint32(0)) {
		y = int64(^uint32(0))
	}
	if y < 0 {
		return y, nil
	}
	return y, &scheduleTotal{day: uint32(y)}
}

// scheduledFromStart is the schedule's emission from the earliest first
// date of any type through y (scheduleSince, D-166): 0 when y is before
// that date.
func (k Keeper) scheduledFromStart(ctx context.Context, y int64, throughY *scheduleTotal) (sdkmath.Int, error) {
	start, ok := k.defs.EarliestFirstDay()
	if !ok || y < int64(start) {
		return sdkmath.ZeroInt(), nil
	}
	return k.scheduleSince(ctx, start, throughY)
}

// scheduleThrough is the schedule's total through s.day
// (AllocationThroughDay), asked of the rules at most once.
func (k Keeper) scheduleThrough(ctx context.Context, s *scheduleTotal) (sdkmath.Int, error) {
	if !s.asked {
		s.v, s.err = types.ReadAllocationThroughDay(k.limitRules, s.day, passOutOfGas(ctx))
		s.asked = true
	}
	return s.v, s.err
}

// scheduleSince is the schedule's emission from startDay through to.day,
// inclusive: AllocationThroughDay(to.day) less AllocationThroughDay(
// startDay - 1), and 0 when to.day is before startDay. Each claim checks the
// module's minted total against it, from the earliest type's start date
// (D-166), so a schedule whose first date is earlier, as when an earlier
// mechanism paid its first years, does not count what this module never
// minted. A schedule whose total falls from one day to a later one is an
// answer the module cannot use (ErrLimitUnavailable).
func (k Keeper) scheduleSince(ctx context.Context, startDay uint32, through *scheduleTotal) (sdkmath.Int, error) {
	day := through.day
	if day < startDay {
		return sdkmath.ZeroInt(), nil
	}
	to, err := k.scheduleThrough(ctx, through)
	if err != nil {
		return sdkmath.Int{}, err
	}
	if startDay == 0 {
		return to, nil
	}
	before, err := types.ReadAllocationThroughDay(k.limitRules, startDay-1, passOutOfGas(ctx))
	if err != nil {
		return sdkmath.Int{}, err
	}
	if before.GT(to) {
		return sdkmath.Int{}, types.NewLimitError(types.LimitSourceRules, types.LimitReasonError,
			fmt.Sprintf("the schedule's total through %s, %s, is more than through %s, %s", types.DateFromDay(startDay-1), before,
				types.DateFromDay(day), to),
			"the allocation from "+types.DateFromDay(startDay))
	}
	return to.Sub(before), nil
}

// allocationAttr is the distribution type's allocation an approval or a
// finalization was checked against, as its event records it (D-148).
func allocationAttr(allocation sdkmath.Int) sdk.Attribute {
	return sdk.NewAttribute(types.AttributeKeyDistributionTypeAllocation, allocation.String())
}
