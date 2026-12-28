package keeper

import (
	"context"
	"errors"
	"math"
	"sort"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// runStartupChecks checks the network's coded types against state and the
// limit rules. InitGenesis runs it with atGenesis true, and BeginBlock runs
// it at the first block after each process start, so a node whose code
// breaks a rule stops there (Technical reference 12). The checks on the
// limit rules are the exception: they refuse only at genesis, and at a
// restart they log (checkLimitRules):
//
//   - the rules that need state (types.CheckTypesAgainstState): every type
//     with state is in code, and a type with distributions keeps its first
//     date and has no last date before its newest distribution;
//   - the limit rules give a usable allocation for each type on its first
//     date not yet finalized (checkTypeAllocation); at a restart a failure
//     is logged, not returned;
//   - every APPROVED date and every FINALIZED date not yet CLOSED has an
//     approved summary under the algorithm the code defines and gives for
//     its date (checkApprovedAlgorithms, D-194); this refuses at genesis
//     and at a restart alike, like the rules on types;
//   - the fee-exemption checker the app gave the keeper lists every
//     required message, the vote, as fee-exempt, and lists the messages of
//     each optional fee exemption exactly when the coded configuration
//     turns it on (checkFeeExemptGate, D-19, D-143, D-203; it does not prove
//     the app's ante chain uses that gate).
//
// Nothing about SDK Tree Format versions is checked (D-151, D-173): a
// stored summary whose version this code does not support, or a date whose
// version under the network's code it does not support, never stops a
// node. Votes and claims that need such a version fail with
// ErrUnsupportedFormatVersion until an upgrade adds it. Nor is any reward
// type a stored summary names checked against the code (FB-6): one whose
// reward type the algorithm no longer lists fails the claims on its
// distribution with ErrUnknownRewardType, until an upgrade restores the
// definitions.
//
// It only reads, and what it reads is the code and the state at the start
// of the block, never the block's header, so every execution of the same
// block gets the same answer from it. That is what lets BeginBlock run it
// once per process (startupState). Creating the record of a type new in
// code, moving that of a type whose first date moved before it had a date,
// and the rule on their first dates, are addTypeRecords, which runs every
// block. The checks that need no state ran when the keeper was built.
func (k Keeper) runStartupChecks(ctx context.Context, atGenesis bool) error {
	if err := k.checkFeeExemptGate(); err != nil {
		return err
	}
	states, err := values(ctx, k.DistributionTypes)
	if err != nil {
		return err
	}
	stateTypes := make([]string, 0, len(states))
	for _, s := range states {
		stateTypes = append(stateTypes, s.Id)
	}
	withDistributions, err := k.typesWithDistributions(ctx)
	if err != nil {
		return err
	}
	ranges := make(map[string]types.DayRange, len(withDistributions))
	for _, id := range withDistributions {
		r, _, err := k.distributionRange(ctx, id)
		if err != nil {
			return err
		}
		ranges[id] = r
	}
	if err := types.CheckTypesAgainstState(k.defs, stateTypes, ranges); err != nil {
		return err
	}
	if err := k.checkLimitRules(ctx, atGenesis); err != nil {
		return err
	}
	if err := k.checkApprovedAlgorithms(ctx); err != nil {
		return err
	}
	k.logMissingLicenseTypes(ctx)
	return nil
}

// logMissingLicenseTypes logs, at error level, each license type in
// voting.groups.license.weights that the License Module does not have
// (Technical reference 5.3). Such a type counts 0 at every tally. It never
// stops a node, so a license type removed later cannot halt the chain, and
// it writes and emits nothing. A failed read is logged the same way. With
// no license keeper wired it is skipped. It runs with the other start-up
// checks: at genesis and at the first block after each process start.
func (k Keeper) logMissingLicenseTypes(ctx context.Context) {
	if k.licenseKeeper == nil {
		return
	}
	for _, w := range k.config.Voting.Groups.License.Weights {
		has, err := k.licenseKeeper.HasLicenseType(ctx, w.LicenseType)
		switch {
		case err != nil:
			k.logger.Error("could not read whether a license type in voting.groups.license.weights exists", "license_type", w.LicenseType, "error", err)
			recordStartupLicenseType(ctx, w.LicenseType, LicenseTypeReadFailed)
		case !has:
			k.logger.Error("voting.groups.license.weights names a license type the License Module does not have: it counts 0 at every tally",
				"license_type", w.LicenseType)
			recordStartupLicenseType(ctx, w.LicenseType, LicenseTypeMissing)
		}
	}
}

// checkApprovedAlgorithms is the start-up rule of D-194: every APPROVED
// date, which finalization will pay, and every FINALIZED date not yet
// CLOSED, which claims still pay, has an approved summary naming the
// algorithm the running code defines and gives for its date
// (types.CheckApprovedAlgorithm). Otherwise the node does not start, at
// genesis import and at the first block after a process start alike, and
// the error names every such date (types.ApprovedAlgorithmsError): a
// network that changes an algorithm resets those dates before the
// upgrade. CLOSED dates pay nothing more and are not checked; VOTING,
// WAITING and STALE dates have no approved summary to check.
//
// Nothing about an algorithm is in state and there is no index by status
// (D-125), so it walks every distribution once, in key order (type, then
// date), reading each record: its cost grows with the chain's age, about
// one record per distribution type per day, read once per node start,
// outside any transaction. It only reads. err is a failed store read, or
// the refusal.
func (k Keeper) checkApprovedAlgorithms(ctx context.Context) error {
	var found []types.ApprovedAlgorithmMismatch
	err := k.Distributions.Walk(ctx, nil, func(_ collections.Pair[string, uint32], d types.Distribution) (bool, error) {
		if m, bad := types.CheckApprovedAlgorithm(k.defs, d); bad {
			found = append(found, m)
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	return types.ApprovedAlgorithmsError(k.defs, found)
}

// firstOpenDay returns a type's first date not yet finalized: the day
// after its last_finalized_day, or its first date in code when it has no
// type record yet. open is false when its last date in code is before that
// date, so it has no date left to vote. err is a failed store read only.
func (k Keeper) firstOpenDay(ctx context.Context, t types.TypeDates) (day uint32, open bool, err error) {
	s, err := k.DistributionTypes.Get(ctx, t.Id)
	switch {
	case err == nil:
		day, open = types.FirstOpenDay(t, &s)
	case errors.Is(err, collections.ErrNotFound):
		day, open = types.FirstOpenDay(t, nil)
	default:
		return t.FirstDay, false, err
	}
	return day, open, nil
}

// checkLimitRules checks the network's limit rules (Technical reference
// 12.2): each type's allocation on its first date not yet finalized
// (checkTypeAllocation). When the module's state is first set up
// (atGenesis: InitGenesis, and so ReplaceEarlierModule) a failure refuses,
// with ErrInvalidTypeConfig: every node sets up the same state in the same
// block, so all stop together. At the first block after any later start a
// failure is only logged, once per type, at error level, naming the type,
// the date, the reason and the bounded detail: only the restarted node runs
// this path, so it must neither stop that node, which would leave it behind
// a chain the others keep running, nor write state or emit events, which
// would put it out of step with nodes that did not restart. What the failure
// means for the chain is what any limit failure means (D-150): votes for the
// type fail, and its tallies and finalizations wait until an upgrade fixes
// the rules. The summary check is not asked: there is no summary to give
// it. A failed store read is not a rule failure and is returned either way.
func (k Keeper) checkLimitRules(ctx context.Context, atGenesis bool) error {
	for _, t := range k.defs.List() {
		day, le, err := k.checkTypeAllocation(ctx, t)
		if err != nil {
			return err
		}
		if le == nil {
			continue
		}
		if atGenesis {
			return types.ErrInvalidTypeConfig.Wrapf("the limit rules fail for distribution type %q on its first date not yet finalized, %s: %v",
				t.Id, types.DateFromDay(day), le)
		}
		k.logger.Error("the limit rules fail for a distribution type: its votes fail, and its tallies and finalizations wait, until the rules are fixed",
			"distribution_type", t.Id, "day", types.DateFromDay(day), "reason", le.Reason, "detail", le.Detail)
		recordStartupLimitRules(ctx, t.Id, le)
	}
	return nil
}

// checkFeeExemptGate requires the object the app gave with
// SetFeeExemptChecker to list every message in
// types.RequiredFeeExemptMessages as fee-exempt (IsFeeExempt), and, for
// each value of fee_exemptions (types.OptionalFeeExemptions), to list every
// one of its messages when the value is on and none of them when it is off
// (D-143, D-203). A mismatch either way refuses with ErrInvalidConfig naming
// the value. The checker is code, so this reads no state.
//
// That is all it proves. It does not prove that the same gate is installed
// in the app's ante chain, that the listed messages are registered with
// this keeper's admission check (AdmitFeeExempt), or that no fee-exempt
// message type carries other messages. Those are the app's to get right;
// types.FeeExemptMessages says what an app must do. What it does catch is
// an app that builds its gate and leaves the vote out, which would make a
// vote need a fee.
func (k Keeper) checkFeeExemptGate() error {
	if k.wiring.feeExempt == nil {
		return types.ErrInvalidConfig.Wrap("the app has not given the distro keeper its fee-exemption gate (SetFeeExemptChecker)")
	}
	for _, m := range types.RequiredFeeExemptMessages() {
		if !k.wiring.feeExempt.IsFeeExempt(m.TypeURL) {
			return types.ErrInvalidConfig.Wrapf("the app's fee-exemption gate does not exempt %s, which must be fee-exempt", m.TypeURL)
		}
	}
	for _, o := range types.OptionalFeeExemptions(k.config.FeeExemptions) {
		for _, m := range o.Messages {
			switch exempt := k.wiring.feeExempt.IsFeeExempt(m.TypeURL); {
			case o.On && !exempt:
				return types.ErrInvalidConfig.Wrapf("%s is on, but the app's fee-exemption gate does not exempt %s: wire its messages into the gate or turn it off",
					o.Name, m.TypeURL)
			case !o.On && exempt:
				return types.ErrInvalidConfig.Wrapf("%s is off, but the app's fee-exemption gate exempts %s: turn it on or leave its messages out of the gate",
					o.Name, m.TypeURL)
			}
		}
	}
	return nil
}

// distributionRange returns a type's first and last date, and whether it
// has any. Distributions are keyed by (type, day), so it reads two keys.
func (k Keeper) distributionRange(ctx context.Context, typeID string) (types.DayRange, bool, error) {
	var r types.DayRange
	first, found, err := k.edgeDistributionDay(ctx, typeID, false)
	if err != nil || !found {
		return r, false, err
	}
	lastDay, _, err := k.edgeDistributionDay(ctx, typeID, true)
	if err != nil {
		return r, false, err
	}
	return types.DayRange{First: first, Last: lastDay}, true, nil
}

// typesWithDistributions returns every type that has a distribution, in ID
// order. Distributions are keyed by (type, day) with no index by type, so
// it reads one key per type: after each type's first key it skips past the
// type's last possible key.
func (k Keeper) typesWithDistributions(ctx context.Context) ([]string, error) {
	var out []string
	var rng collections.Ranger[collections.Pair[string, uint32]]
	for {
		it, err := k.Distributions.Iterate(ctx, rng)
		if err != nil {
			return nil, err
		}
		if !it.Valid() {
			it.Close()
			return out, nil
		}
		key, err := it.Key()
		it.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, key.K1())
		rng = new(collections.Range[collections.Pair[string, uint32]]).StartExclusive(collections.Join(key.K1(), ^uint32(0)))
	}
}

func (k Keeper) edgeDistributionDay(ctx context.Context, typeID string, descending bool) (uint32, bool, error) {
	rng := collections.NewPrefixedPairRange[string, uint32](typeID)
	if descending {
		rng = rng.Descending()
	}
	it, err := k.Distributions.Iterate(ctx, rng)
	if err != nil {
		return 0, false, err
	}
	defer it.Close()
	if !it.Valid() {
		return 0, false, nil
	}
	key, err := it.Key()
	if err != nil {
		return 0, false, err
	}
	return key.K2(), true, nil
}

// checkTypeAllocation asks the limit rules for a type's allocation, as a
// vote would (readAllocation), on its first date not yet finalized: the day
// after its last_finalized_day, or its first date in code when it has no
// type record yet (types.FirstOpenDay). Nothing reads a finalized date's
// limits again (D-148), so a network may drop past dates from its rules in
// an upgrade, and the date that matters is the next one to be voted,
// approved and finalized. A type whose last date in code is before that date
// has nothing left to read and is skipped. Any failure, a panic included, is
// returned as the date and its *types.LimitError for checkLimitRules to
// refuse or log. err is a failed store read only.
func (k Keeper) checkTypeAllocation(ctx context.Context, t types.TypeDates) (day uint32, fault *types.LimitError, err error) {
	day, open, err := k.firstOpenDay(ctx, t)
	if err != nil || !open {
		return day, nil, err
	}
	_, err = k.readAllocation(ctx, t.Id, day)
	if err == nil {
		return day, nil, nil
	}
	le, ok := types.AsLimitError(err)
	if !ok {
		return day, nil, err
	}
	return day, le, nil
}

// typeReads is what step 1 reads of one type in code, once per block, and
// uses both to tell whether the type's first date moved (addTypeRecords)
// and to create its missing distributions (createDueDistributions): whether
// it has a distribution for last, its last date to create, and, only when
// it has none for last, its newest distribution, from one reverse seek.
// Nothing is read while last is before the type's first date in code, or
// when the block's yesterday is outside the Unix days, and then the type has
// no distributions to create.
type typeReads struct {
	def types.TypeDates
	// due is whether the type has dates to create up to last: last is on or
	// after its first date in code.
	due  bool
	last uint32
	// hasLast is whether the distribution for last exists.
	hasLast bool
	// newest is the type's newest distribution, read only when hasLast is
	// false; hasNewest is whether it has any.
	newest    uint32
	hasNewest bool
}

// hasDistributions reports whether the type has a distribution. When step
// 1's reads were made it is their answer, with no read of its own. Without
// them, the type's first date in code is after the block's yesterday, so in
// a running chain it has none: the start-up checks pin a type with
// distributions to its first date (CheckTypesAgainstState). The caller asks
// only when the record's last_finalized_day is not the day before that
// date, which a running chain never sees for such a type; a genesis whose
// block time is before the dates it imports can, so then one reverse seek
// answers, rather than taking a type with finalized dates for a moved one.
func (r typeReads) hasDistributions(ctx context.Context, k Keeper) (bool, error) {
	if r.due {
		return r.hasLast || r.hasNewest, nil
	}
	_, has, err := k.edgeDistributionDay(ctx, r.def.Id, true)
	return has, err
}

// readTypes makes step 1's reads of each type in code, in id order
// (typeReads): on an ordinary block, one read per type, of its distribution
// for yesterday or its last date.
func (k Keeper) readTypes(ctx context.Context) ([]typeReads, error) {
	yesterday := lastEndedDay(ctx)
	list := k.defs.List()
	out := make([]typeReads, len(list))
	for i, t := range list {
		out[i].def = t
		if yesterday < 0 || yesterday > math.MaxUint32 {
			continue
		}
		last := types.LastDayThrough(t, uint32(yesterday))
		if last < t.FirstDay {
			continue
		}
		out[i].due, out[i].last = true, last
		has, err := k.Distributions.Has(ctx, collections.Join(t.Id, last))
		if err != nil {
			return nil, err
		}
		out[i].hasLast = has
		if has {
			continue
		}
		if out[i].newest, out[i].hasNewest, err = k.edgeDistributionDay(ctx, t.Id, true); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// addTypeRecords is the types' records of step 1 (Technical reference
// 8.2). It creates the record of every type in code that has none, with
// last_finalized_day the day before its first date (D-125), and emits
// EventDistributionTypeAdded for each. A type that has one has its
// last_finalized_day compared with the day before its first date in code:
//
//   - the same: nothing has been finalized and the first date has not moved;
//   - earlier: the first date moved later;
//   - later, and the type has distributions: dates have been finalized, and
//     the first date cannot have moved (CheckTypesAgainstState);
//   - later, and the type has no distributions: the first date moved earlier.
//
// A moved record gets last_finalized_day, and votes_pruned_day, the day
// before the new first date, with EventDistributionTypeStartMoved naming
// the previous first date, the day after the old last_finalized_day. Until a
// type has a date a software upgrade may move its first date, and the record
// follows it. Whether a type has distributions comes from reads, the reads
// creating distributions makes (typeReads), so it never takes a read of its
// own: an ordinary block reads each type's record and its distribution for
// yesterday once, and nothing more for these steps.
//
// A type new in code, or moved, whose first date has ended needs a snapshot
// for every date from it to yesterday (types.CheckStartDaysCovered), judged
// against the first dates the stored records gave before this block, each
// the day after its last_finalized_day; or the node stops here and nothing is
// written. Its backlog is then created and opened in this block. InitGenesis
// runs it after the start-up checks, and BeginBlock in every block, not only
// the first after a start: an execution of a block can be discarded, and the
// record must be written by the one that is kept.
//
// It returns every stored record, in key order, as it leaves them: what a
// walk of the records after it would read, since nothing else in the block
// step writes them before the date walk (walkTypes), which takes them from
// here. A record of a type not in code is returned too, and the walk refuses
// it. It also returns the reads, for createDueDistributions.
func (k Keeper) addTypeRecords(ctx context.Context) ([]types.DistributionType, []typeReads, error) {
	type record struct {
		key   string
		state types.DistributionType
	}
	var records []record
	if err := k.DistributionTypes.Walk(ctx, nil, func(key string, s types.DistributionType) (bool, error) {
		records = append(records, record{key: key, state: s})
		return false, nil
	}); err != nil {
		return nil, nil, err
	}
	reads, err := k.readTypes(ctx)
	if err != nil {
		return nil, nil, err
	}
	byKey := make(map[string]int, len(records))
	for i, r := range records {
		byKey[r.key] = i
	}
	result := func() []types.DistributionType {
		sort.Slice(records, func(i, j int) bool { return records[i].key < records[j].key })
		out := make([]types.DistributionType, len(records))
		for i, r := range records {
			out[i] = r.state
		}
		return out
	}
	type change struct {
		def   types.TypeDates
		state *types.DistributionType // nil for a type new in code
	}
	var changes []change
	// seen holds the first date each stored record gives, as the previous
	// block ran with it: the day after its last_finalized_day.
	seen := make([]uint32, 0, len(records))
	for _, r := range records {
		seen = append(seen, r.state.LastFinalizedDay+1)
	}
	for _, rd := range reads {
		t := rd.def
		i, ok := byKey[t.Id]
		if !ok {
			changes = append(changes, change{def: t})
			continue
		}
		s := records[i].state
		if s.LastFinalizedDay == t.FirstDay-1 {
			continue
		}
		has, err := rd.hasDistributions(ctx, k)
		if err != nil {
			return nil, nil, err
		}
		if has {
			// Dates have been finalized, or, if last_finalized_day is
			// earlier, the start-up checks have refused the code: a type
			// with distributions keeps its first date.
			continue
		}
		changes = append(changes, change{def: t, state: &s})
	}
	if len(changes) == 0 {
		return result(), reads, nil
	}
	check := make([]types.TypeDates, len(changes))
	for i, c := range changes {
		check[i] = c.def
	}
	snaps, err := k.snapshotRun(ctx)
	if err != nil {
		return nil, nil, err
	}
	if err := types.CheckStartDaysCovered(check, seen, snaps, lastEndedDay(ctx)); err != nil {
		return nil, nil, err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, c := range changes {
		t := c.def
		end := ""
		if t.EndDay != 0 {
			end = types.DateFromDay(t.EndDay)
		}
		if c.state != nil {
			previous := c.state.LastFinalizedDay + 1
			s := *c.state
			s.LastFinalizedDay = t.FirstDay - 1
			s.VotesPrunedDay = t.FirstDay - 1
			if err := k.DistributionTypes.Set(ctx, t.Id, s); err != nil {
				return nil, nil, err
			}
			records[byKey[t.Id]].state = s
			sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionTypeStartMoved,
				sdk.NewAttribute(types.AttributeKeyID, t.Id),
				sdk.NewAttribute(types.AttributeKeyPreviousStartDay, types.DateFromDay(previous)),
				sdk.NewAttribute(types.AttributeKeyStartDay, types.DateFromDay(t.FirstDay)),
				sdk.NewAttribute(types.AttributeKeyEndDay, end)))
			continue
		}
		s := types.DistributionType{Id: t.Id, LastFinalizedDay: t.FirstDay - 1, VotesPrunedDay: t.FirstDay - 1}
		if err := k.DistributionTypes.Set(ctx, t.Id, s); err != nil {
			return nil, nil, err
		}
		records = append(records, record{key: t.Id, state: s})
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionTypeAdded,
			sdk.NewAttribute(types.AttributeKeyID, t.Id),
			sdk.NewAttribute(types.AttributeKeyStartDay, types.DateFromDay(t.FirstDay)),
			sdk.NewAttribute(types.AttributeKeyEndDay, end)))
	}
	return result(), reads, nil
}
