package keeper

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"

	sdkmath "cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/limits"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// readLimits reads a date's limits now (D-148): it finds the algorithm the
// code gives day (TypeDefinitions.AlgorithmFor), asks the network's limit
// rules for the allocation and the reward-type limits for that algorithm
// (D-149), and returns the allocation and each group's amount,
// floor(allocation x share) to a whole base unit, with no truncation to a
// precision. It and readLimitsAt, which it calls, are the only way limits
// are read: the vote handler, the approving tally, finalization, the
// start-up checks and the queries all read them through it, so they agree.
// The schedule is read the same way through readSchedule.
//
// Everything that touches what the rules supply runs in askLimitRules,
// under a recover and in a cached context that is never written back, so
// what the rules write is dropped and a panic in them, or in a method of a
// value they returned (an error's Error, Is or Unwrap, a share),
// is recovered (D-150). Only plain data leaves it: copies of the amounts,
// ids and shares, whether the algorithm is unsupported, and the failure
// message, cut to types.MaxLimitDetailBytes. A failure is a
// *types.LimitError:
//
//   - the rules returned an error that errors.Is
//     types.ErrUnsupportedAlgorithm: reason unsupported_algorithm,
//     detail the algorithm number, wrapping ErrUnsupportedAlgorithm;
//   - the rules returned any other error, or an answer the module cannot
//     use (a nil or negative allocation (a math.Int cannot exceed
//     2^256 - 1, so no range check is needed; its precision is the
//     rules' own and is not checked, D-170), reward-type limits outside
//     the list bounds or naming a reward type that the algorithm does not
//     list for the type (FB-6), a share that cannot be applied), or the
//     code gives day no algorithm: reason error, detail the message,
//     wrapping ErrLimitUnavailable;
//   - the rules panicked: reason panic, no detail, so every node records
//     the same bytes whatever the panic value, wrapping ErrLimitUnavailable.
//
// Any other error is a failed store read and is returned as it is.
//
// An out-of-gas panic (storetypes.ErrorOutOfGas, ErrorGasOverflow) is not
// recovered when the context's gas meter has a limit, as on a transaction's
// path or a gas-limited query: it is the transaction running out of the gas
// it paid for, possibly in the rules' own store reads, and the SDK turns it
// into an out-of-gas result. Recovering it would turn a spent gas budget
// into a vote error with the gas meter already past its limit, and the
// message would be charged as if the rules had failed. BeginBlock's meter
// has no limit, so there such a panic can only come from the rules
// themselves, and it is recovered like any other.
//
// What cannot be guarded is code that never returns or exhausts memory:
// the rules must be simple arithmetic that reads no state.
func (k Keeper) readLimits(ctx context.Context, typeID string, day uint32) (types.Limits, error) {
	algorithm, found := k.defs.AlgorithmFor(day)
	if !found {
		return types.Limits{}, types.NewLimitError(types.LimitReasonError,
			"the running code gives no algorithm for "+types.DateFromDay(day), limitsWhat(typeID, day))
	}
	return k.readLimitsAt(ctx, typeID, day, algorithm)
}

// readLimitsAt is readLimits for a caller that already holds the algorithm
// the code gives day: the vote handler, which has checked the summary's
// algorithm against the code, and the algorithm queries.
func (k Keeper) readLimitsAt(ctx context.Context, typeID string, day uint32, algorithm uint32) (types.Limits, error) {
	a := k.askLimitRules(ctx, typeID, day, algorithm)
	what := limitsWhat(typeID, day)
	switch {
	case a.panicked:
		return types.Limits{}, types.NewLimitError(types.LimitReasonPanic, "", what)
	case a.unsupported:
		return types.Limits{}, types.NewLimitError(types.LimitReasonUnsupportedAlgorithm, strconv.FormatUint(uint64(algorithm), 10), what)
	case a.failure != "":
		return types.Limits{}, types.NewLimitError(types.LimitReasonError, a.failure, what)
	}
	return a.limits, nil
}

func limitsWhat(typeID string, day uint32) string {
	return fmt.Sprintf("limits of %q on %s", typeID, types.DateFromDay(day))
}

// ruleAnswer is what leaves askLimitRules: plain data only. failure is
// empty when the limits are usable, and otherwise already cut to
// types.MaxLimitDetailBytes.
type ruleAnswer struct {
	limits      types.Limits
	unsupported bool
	failure     string
	panicked    bool
}

// askLimitRules asks the rules for the allocation and the reward-type
// limits, checks the answer and computes the groups' amounts,
// floor(allocation x share) with no truncation to a precision (D-170),
// all under guardRules and with the rules given a cached context that is
// dropped (readLimits). No method of the rules, or of a value they
// returned, is called outside it: the result holds copies.
func (k Keeper) askLimitRules(ctx context.Context, typeID string, day uint32, algorithm uint32) (a ruleAnswer) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	fail := func(err error) {
		a = ruleAnswer{unsupported: errors.Is(err, types.ErrUnsupportedAlgorithm)}
		if !a.unsupported {
			a.failure = types.CutLimitDetail(err.Error())
		}
	}
	a.panicked = guardRules(sdkCtx, func() {
		if err := k.checkRulesGiven(); err != nil {
			fail(err)
			return
		}
		cached, _ := sdkCtx.CacheContext() // never written back
		alloc, err := k.limitRules.Allocation(cached, typeID, day, algorithm)
		if err != nil {
			fail(err)
			return
		}
		rtl, err := k.limitRules.RewardTypeLimits(cached, typeID, day, algorithm)
		if err != nil {
			fail(err)
			return
		}
		if err := types.ValidateAllocation(alloc); err != nil {
			fail(err)
			return
		}
		if err := types.ValidateRewardTypeLimits(rtl); err != nil {
			fail(err)
			return
		}
		out := types.Limits{Algorithm: algorithm, Allocation: sdkmath.NewIntFromBigInt(alloc.BigInt()),
			RewardTypeLimits: make([]types.RewardTypeLimitAmount, 0, len(rtl))}
		// algorithm is one the code defines (callers take it from
		// AlgorithmFor or check it first), so its list is there to check
		// the groups against.
		for _, l := range rtl {
			for _, id := range l.RewardTypes {
				if _, ok := k.defs.RewardTypeOf(algorithm, typeID, id); !ok {
					fail(fmt.Errorf("reward-type limit %q names %q, which is not a reward type of %q in algorithm %d", l.ID, id, typeID, algorithm))
					return
				}
			}
			// The module never truncates to a precision (D-170): with a
			// precision equal to the decimals (both 0 here), ApplyShare only
			// floors to a whole base unit.
			amount, err := limits.ApplyShare(alloc, l.Share, 0, 0)
			if err != nil {
				fail(fmt.Errorf("reward-type limit %q: %w", l.ID, err))
				return
			}
			out.RewardTypeLimits = append(out.RewardTypeLimits, types.RewardTypeLimitAmount{
				Id: l.ID, Share: l.Share.Clone(), RewardTypes: append([]string(nil), l.RewardTypes...),
				Amount: sdkmath.NewIntFromBigInt(amount.BigInt()),
			})
		}
		a.limits = out
	})
	if a.panicked {
		return ruleAnswer{panicked: true}
	}
	return a
}

// readSchedule reads the network's schedule (D-164 to D-166) as readLimits
// reads limits: under guardRules, in a cached context that is never
// written back. through selects ScheduledEmissionThrough(day), the total
// from the schedule's first date through day; otherwise
// ScheduledEmission(day), the one date's emission. A failure is a
// *types.LimitError wrapping ErrLimitUnavailable: reason error with the
// message, also for an answer that is nil or negative, or panic with no
// detail. There is no unsupported algorithm: the schedule is not asked for
// by algorithm. An out-of-gas panic is passed on when the gas meter has a
// limit, as in readLimits. Any other error is a failed store read.
func (k Keeper) readSchedule(ctx context.Context, day uint32, through bool) (sdkmath.Int, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	what := "the scheduled emission on " + types.DateFromDay(day)
	if through {
		what = "the scheduled emission through " + types.DateFromDay(day)
	}
	var out sdkmath.Int
	var failure string
	panicked := guardRules(sdkCtx, func() {
		if err := k.checkRulesGiven(); err != nil {
			failure = types.CutLimitDetail(err.Error())
			return
		}
		cached, _ := sdkCtx.CacheContext() // never written back
		var v sdkmath.Int
		var err error
		if through {
			v, err = k.limitRules.ScheduledEmissionThrough(cached, day)
		} else {
			v, err = k.limitRules.ScheduledEmission(cached, day)
		}
		if err == nil {
			err = types.ValidateAllocation(v)
		}
		if err != nil {
			failure = types.CutLimitDetail(err.Error())
			return
		}
		out = sdkmath.NewIntFromBigInt(v.BigInt())
	})
	switch {
	case panicked:
		return sdkmath.Int{}, types.NewLimitError(types.LimitReasonPanic, "", what)
	case failure != "":
		return sdkmath.Int{}, types.NewLimitError(types.LimitReasonError, failure, what)
	}
	return out, nil
}

// scheduleTotal is the schedule's total through one day, asked of the rules
// at most once (readSchedule, through true): a paying claim and the Totals
// query use it for two checks, the schedule's emission since the earliest
// start date (scheduleSince) and, with supply.check on, the supply limit.
// Every use gets the first answer, or the first failure.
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
// date of any type through y (scheduleSince, D-166): 0 when no type is
// defined or y is before that date.
func (k Keeper) scheduledFromStart(ctx context.Context, y int64, throughY *scheduleTotal) (sdkmath.Int, error) {
	start, ok := k.defs.EarliestStartDay()
	if !ok || y < int64(start) {
		return sdkmath.ZeroInt(), nil
	}
	return k.scheduleSince(ctx, start, throughY)
}

func (k Keeper) scheduleThrough(ctx context.Context, s *scheduleTotal) (sdkmath.Int, error) {
	if !s.asked {
		s.v, s.err = k.readSchedule(ctx, s.day, true)
		s.asked = true
	}
	return s.v, s.err
}

// scheduleSince is the schedule's emission from startDay through to.day,
// inclusive: ScheduledEmissionThrough(to.day) less ScheduledEmissionThrough(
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
	before, err := k.readSchedule(ctx, startDay-1, true)
	if err != nil {
		return sdkmath.Int{}, err
	}
	if before.GT(to) {
		return sdkmath.Int{}, types.NewLimitError(types.LimitReasonError,
			fmt.Sprintf("the schedule's total through %s, %s, is more than through %s, %s", types.DateFromDay(startDay-1), before,
				types.DateFromDay(day), to),
			"the scheduled emission from "+types.DateFromDay(startDay))
	}
	return to.Sub(before), nil
}

// guardRules runs f, which calls the limit rules or a method of a value
// they returned, and reports whether it panicked. The panic value is
// dropped unread, since reading it could call rule code again. An
// out-of-gas panic is passed on when the gas meter has a limit (readLimits).
func guardRules(ctx sdk.Context, f func()) (panicked bool) {
	limited := ctx.GasMeter().Limit() != math.MaxUint64
	defer func() {
		if r := recover(); r != nil {
			if limited && isOutOfGas(r) {
				panic(r)
			}
			panicked = true
		}
	}()
	f()
	return false
}

// isOutOfGas reports whether a recovered panic value is the SDK's
// out-of-gas or gas-overflow panic.
func isOutOfGas(r any) bool {
	switch r.(type) {
	case storetypes.ErrorOutOfGas, storetypes.ErrorGasOverflow:
		return true
	}
	return false
}

// limitAttrs are the limits used, as approval and finalization events
// record them: the algorithm they were read for, the allocation and each
// group as id:amount.
func limitAttrs(l types.Limits) []sdk.Attribute {
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyAlgorithm, strconv.FormatUint(uint64(l.Algorithm), 10)),
		sdk.NewAttribute(types.AttributeKeyAllocation, l.Allocation.String()),
		sdk.NewAttribute(types.AttributeKeyRewardTypeLimits, l.RewardTypeLimitsString()),
	}
}
