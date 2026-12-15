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

// readLimits reads a date's limits now (D-148): it finds the algorithm
// version in effect for day, asks the network's limit rules for the
// allocation and the reward-type limits for that version (D-149), and
// returns the allocation and each group's amount, floor(allocation x
// share) to a whole base unit, with no truncation to a precision. It is the only caller of the rules: the vote handler, the
// approving tally, finalization, the start-up checks and the queries all
// read limits through it, so they agree.
//
// Everything that touches what the rules supply runs in askLimitRules,
// under a recover and in a cached context that is never written back, so
// what the rules write is dropped and a panic in them, or in a method of a
// value they returned (an error's Error, Is or Unwrap, Decimals, a share),
// is recovered (D-150). Only plain data leaves it: copies of the amounts,
// ids and shares, whether the version is unsupported, and the failure
// message, cut to types.MaxLimitDetailBytes. A failure is a
// *types.LimitError:
//
//   - the rules returned an error that errors.Is
//     types.ErrUnsupportedAlgorithmVersion: reason unsupported_version,
//     detail the version number, wrapping ErrUnsupportedAlgorithmVersion;
//   - the rules returned any other error, or an answer the module cannot
//     use (rules written for other decimals than base_decimals, a nil or
//     negative allocation (a math.Int cannot exceed 2^256 - 1, so no range
//     check is needed; its precision is the rules' own and is not checked,
//     D-170),
//     reward-type limits outside the list bounds or naming a reward type
//     that the version, when the code defines it, does not list for the
//     type (FB-6), a share that cannot be applied), or no
//     algorithm version covers day: reason error, detail the message,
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
	es, err := k.GetEmissionSettings(ctx)
	if err != nil {
		return types.Limits{}, err
	}
	version, found, err := k.activeAlgorithmVersion(ctx, day)
	if err != nil {
		return types.Limits{}, err
	}
	if !found {
		return types.Limits{}, types.NewLimitError(types.LimitReasonError,
			"no algorithm version covers "+types.DateFromDay(day), limitsWhat(typeID, day))
	}
	return k.readLimitsAt(ctx, typeID, day, version, es)
}

// readLimitsAt is readLimits for a caller that already holds the version in
// effect for day and the emission settings: the vote handler, which has
// read the version it checks (isActiveVersion) and so reads no version
// again, whatever the number of versions registered after it, and the
// SupportedAlgorithmVersions query.
func (k Keeper) readLimitsAt(ctx context.Context, typeID string, day uint32, version types.AlgorithmVersion, es types.EmissionSettings) (types.Limits, error) {
	a := k.askLimitRules(ctx, typeID, day, version, es.BaseDecimals)
	what := limitsWhat(typeID, day)
	switch {
	case a.panicked:
		return types.Limits{}, types.NewLimitError(types.LimitReasonPanic, "", what)
	case a.unsupported:
		return types.Limits{}, types.NewLimitError(types.LimitReasonUnsupportedVersion, strconv.FormatUint(uint64(version.Version), 10), what)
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

// askLimitRules asks the rules for the decimals, the allocation and the
// reward-type limits, checks the answer and computes the groups' amounts,
// floor(allocation x share) with no truncation to a precision (D-170),
// all under guardRules and with the rules given a cached context that is
// dropped (readLimits). No method of the rules, or of a value they
// returned, is called outside it: the result holds copies.
func (k Keeper) askLimitRules(ctx context.Context, typeID string, day uint32, version types.AlgorithmVersion, baseDecimals uint32) (a ruleAnswer) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	fail := func(err error) {
		a = ruleAnswer{unsupported: errors.Is(err, types.ErrUnsupportedAlgorithmVersion)}
		if !a.unsupported {
			a.failure = types.CutLimitDetail(err.Error())
		}
	}
	a.panicked = guardRules(sdkCtx, func() {
		if err := k.checkRuleDecimalsUnguarded(baseDecimals); err != nil {
			fail(err)
			return
		}
		cached, _ := sdkCtx.CacheContext() // never written back
		alloc, err := k.limitRules.Allocation(cached, typeID, day, version)
		if err != nil {
			fail(err)
			return
		}
		rtl, err := k.limitRules.RewardTypeLimits(cached, typeID, day, version)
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
		out := types.Limits{AlgorithmVersion: version.Version, Allocation: sdkmath.NewIntFromBigInt(alloc.BigInt()),
			RewardTypeLimits: make([]types.RewardTypeLimitAmount, 0, len(rtl))}
		// A version the code does not define has no list to check the
		// groups against: its votes and claims fail on that
		// (ErrUnsupportedAlgorithmVersion), and nothing else does, so its
		// tallies and finalizations read limits checked for their form only.
		checkNames := k.defs.HasVersion(version.Version)
		for _, l := range rtl {
			for _, id := range l.RewardTypes {
				if _, ok := k.defs.RewardTypeOf(version.Version, typeID, id); checkNames && !ok {
					fail(fmt.Errorf("reward-type limit %q names %q, which is not a reward type of %q in algorithm version %d", l.ID, id, typeID, version.Version))
					return
				}
			}
			// The module never truncates to a precision (D-170): with the
			// precision equal to base_decimals, ApplyShare only floors to a
			// whole base unit.
			amount, err := limits.ApplyShare(alloc, l.Share, baseDecimals, baseDecimals)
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
// reads limits: under guardRules, in a cached context that is never written
// back, after checking the rules are written for base_decimals (the
// schedule's amounts are in base units of those decimals). through selects
// ScheduledEmissionThrough(day), the total from the schedule's first date
// through day; otherwise ScheduledEmission(day), the one date's emission. A
// failure is a *types.LimitError wrapping ErrLimitUnavailable: reason error
// with the message, also for an answer that is nil or negative, or panic
// with no detail. There is no unsupported version: the schedule is not
// asked for by version. An out-of-gas panic is passed on when the gas meter
// has a limit, as in readLimits. Any other error is a failed store read.
func (k Keeper) readSchedule(ctx context.Context, day uint32, through bool) (sdkmath.Int, error) {
	es, err := k.GetEmissionSettings(ctx)
	if err != nil {
		return sdkmath.Int{}, err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	what := "the scheduled emission on " + types.DateFromDay(day)
	if through {
		what = "the scheduled emission through " + types.DateFromDay(day)
	}
	var out sdkmath.Int
	var failure string
	panicked := guardRules(sdkCtx, func() {
		if err := k.checkRuleDecimalsUnguarded(es.BaseDecimals); err != nil {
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

// scheduleSince is the schedule's emission from startDay through day,
// inclusive: ScheduledEmissionThrough(day) less ScheduledEmissionThrough(
// startDay - 1), and 0 when day is before startDay. Each claim checks the
// module's minted total against it, from the earliest type's start date
// (D-166), so a schedule whose first date is earlier, as when an earlier
// mechanism paid its first years, does not count what this module never
// minted. A schedule whose total falls from one day to a later one is an
// answer the module cannot use (ErrLimitUnavailable).
func (k Keeper) scheduleSince(ctx context.Context, startDay, day uint32) (sdkmath.Int, error) {
	if day < startDay {
		return sdkmath.ZeroInt(), nil
	}
	to, err := k.readSchedule(ctx, day, true)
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
// record them: the version they were read for, the allocation and each
// group as id:amount.
func limitAttrs(l types.Limits) []sdk.Attribute {
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyAlgorithmVersion, strconv.FormatUint(uint64(l.AlgorithmVersion), 10)),
		sdk.NewAttribute(types.AttributeKeyAllocation, l.Allocation.String()),
		sdk.NewAttribute(types.AttributeKeyRewardTypeLimits, l.RewardTypeLimitsString()),
	}
}
