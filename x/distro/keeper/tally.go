package keeper

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"cosmossdk.io/collections"
	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/merkle"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// The tally (D-6, D-22 to D-24, D-154, D-120 to D-123). A due VOTING date is
// tallied at the start of a block: every current-round vote counts for its
// root in every enabled voter group, with the voter's weight in that group
// read from current state. What happened to the agent that sent it since,
// a revoke or its node's deactivation, does not matter (D-221). A root that meets every
// enabled threshold, against eligible totals read at the same time, and
// whose summary states the recorded snapshot height and the date's SDK Tree
// Format version under the running code (D-173), is approved if it is
// within the date's limits read from the network's code at that tally
// (D-148).
//
// The voter groups, their thresholds and the license weights and cap are
// coded configuration (Config.voting.groups, D-176, D-178): every tally of a
// process reads the same ones.
//
// Reads are shared within a block (P-19): the settings, the eligible totals,
// the bonded validators, the trusted set and each voter's weights are read
// once per block, the first time a tally needs
// them, and reused by every tally in the block. Nothing a tally writes is
// read by these, so each type's figures are those of tallying it alone.
//
// The license group's eligible total is worked out from x/license's active
// counts (D-177): every holder's weight, Σ count × weight over the
// configured license types, capped at max_weight_per_holder, summed. It is
// worked out when the first tally of a block needs it, reused by that
// block's other tallies, and kept only in memory for the block: nothing is
// stored. A block with no tally, or with the license group disabled, never
// walks the holders.
//
// The trusted set has no upper limit (D-154), so it is read only while the
// trusted group is enabled. While it is disabled a tally does not walk the
// trusted operators, its eligible trusted total is 0, and an approval records no
// trusted set.

// blockWeights holds one block's reads for its tallies. It is built for each
// block and dropped at its end.
type blockWeights struct {
	k      Keeper
	groups types.VoterGroups
	// groupsValid is whether the settings meet the voter-group rule and each
	// group's range (D-121). While they do not, a tally approves nothing.
	groupsValid bool
	// trusted and trustedList are the trusted operators, read from the store
	// with the eligible totals while the trusted group is enabled, and empty
	// while it is disabled.
	trusted     map[string]bool
	trustedList []string

	eligible   *types.EligibleTotals
	validators map[string]*bondedValidator
	// lookupValidators is set for one voter's weights outside a tally (a
	// challenge's support): validators starts empty and weights reads each
	// validator a delegation names (bondedValidatorAt), instead of the tally
	// reading every bonded validator first.
	lookupValidators bool
	voters           map[string]*voterWeights
	validatorCodec   interface {
		BytesToString([]byte) (string, error)
		StringToBytes(string) ([]byte, error)
	}
}

// bondedValidator is a bonded validator as the stakeholder group reads it:
// its tokens and delegator shares (D-122).
type bondedValidator struct {
	v stakingtypes.ValidatorI
}

// tokens returns the tokens shares are worth, truncated to a whole number
// (P-4): floor(shares × tokens / delegator shares), exact, since the
// product is formed in full and the quotient truncated.
func (b *bondedValidator) tokens(shares sdkmath.LegacyDec) sdkmath.Int {
	if !b.v.GetDelegatorShares().IsPositive() || !shares.IsPositive() {
		return sdkmath.ZeroInt()
	}
	return b.v.TokensFromSharesTruncated(shares).TruncateInt()
}

// voterWeights is one voter's weights, read once per block for the enabled
// groups only.
type voterWeights struct {
	// license is the voter's capped license weight (D-26, D-27, D-176).
	license sdkmath.LegacyDec
	power   int64
	// valoper is the voter's validator operator address, the same bytes as
	// its account.
	valoper string
	// delegations are the voter's delegations to bonded validators, each
	// with its tokens truncated.
	delegations []voterDelegation
}

type voterDelegation struct {
	validator string
	shares    sdkmath.LegacyDec
	tokens    sdkmath.Int
}

func newBlockWeights(k Keeper) *blockWeights {
	g := k.config.Voting.Groups
	return &blockWeights{
		k: k, groups: g,
		groupsValid: types.ValidateVoterGroupSettings(g) == nil,
		voters:      map[string]*voterWeights{},
	}
}

// eligibleTotals reads the eligible totals once per block (Q-12, Q-20): the
// last total power (D-24, Q-19) and the bonded pool's tokens (D-122),
// enabled or not, since each is one read; the license group's total
// (licenseGroupTotal, D-177) only while the license group is enabled, since
// it walks every holder; and the number of trusted operators (D-154) only
// while the trusted group is enabled, since counting them walks every
// one. For an enabled stakeholder group it also reads the bonded
// validators.
func (b *blockWeights) eligibleTotals(ctx context.Context) (types.EligibleTotals, error) {
	if b.eligible != nil {
		return *b.eligible, nil
	}
	b.trusted = map[string]bool{}
	if b.groups.TrustedOperator.Enabled {
		operators, err := b.k.trustedOperators(ctx)
		if err != nil {
			return types.EligibleTotals{}, err
		}
		b.trustedList = operators
		for _, m := range operators {
			b.trusted[m] = true
		}
	}
	e := types.EligibleTotals{
		LicenseWeight: sdkmath.LegacyZeroDec(), ValidatorPower: sdkmath.ZeroInt(), Stake: sdkmath.ZeroInt(),
		TrustedOperatorCount: uint64(len(b.trustedList)),
	}
	if b.groups.License.Enabled {
		t, err := b.k.licenseGroupTotal(ctx)
		if err != nil {
			return e, err
		}
		e.LicenseWeight = t
	}
	if sk := b.k.stakingKeeper; sk != nil {
		p, err := sk.GetLastTotalPower(ctx)
		if err != nil {
			return e, err
		}
		if !p.IsNil() {
			e.ValidatorPower = p
		}
		s, err := sk.TotalBondedTokens(ctx)
		if err != nil {
			return e, err
		}
		if !s.IsNil() {
			e.Stake = s
		}
		b.validatorCodec = sk.ValidatorAddressCodec()
		if b.groups.Stakeholder.Enabled {
			b.validators = map[string]*bondedValidator{}
			if err := sk.IterateBondedValidatorsByPower(ctx, func(_ int64, v stakingtypes.ValidatorI) bool {
				b.validators[v.GetOperator()] = &bondedValidator{v: v}
				return false
			}); err != nil {
				return e, err
			}
		}
	}
	b.eligible = &e
	return e, nil
}

// weights returns a voter's weights in the enabled groups, reading them the
// first time the block needs them. A disabled group's weight is not read
// and is zero.
func (b *blockWeights) weights(ctx context.Context, operator string) (*voterWeights, error) {
	if w, ok := b.voters[operator]; ok {
		return w, nil
	}
	w := &voterWeights{license: sdkmath.LegacyZeroDec()}
	if b.groups.License.Enabled {
		l, err := b.k.holderLicenseWeight(ctx, operator)
		if err != nil {
			return nil, err
		}
		w.license = l
	}
	sk := b.k.stakingKeeper
	if sk != nil && (b.groups.Validator.Enabled || b.groups.Stakeholder.Enabled) {
		acc, err := sdk.AccAddressFromBech32(operator)
		if err != nil {
			return nil, err
		}
		if b.groups.Validator.Enabled {
			if w.power, err = sk.GetLastValidatorPower(ctx, sdk.ValAddress(acc)); err != nil {
				return nil, err
			}
		}
		if b.groups.Stakeholder.Enabled {
			if w.valoper, err = b.validatorCodec.BytesToString(acc); err != nil {
				return nil, err
			}
			var lookupErr error
			if err := sk.IterateDelegations(ctx, acc, func(_ int64, d stakingtypes.DelegationI) bool {
				v, ok := b.validators[d.GetValidatorAddr()]
				if !ok && b.lookupValidators {
					if v, ok, lookupErr = b.bondedValidatorAt(ctx, d.GetValidatorAddr()); lookupErr != nil {
						return true
					}
				}
				if !ok {
					// Delegations to validators that are not bonded count for
					// no one, as in governance.
					return false
				}
				w.delegations = append(w.delegations, voterDelegation{
					validator: d.GetValidatorAddr(), shares: d.GetShares(), tokens: v.tokens(d.GetShares()),
				})
				return false
			}); err != nil {
				return nil, err
			}
			if lookupErr != nil {
				return nil, lookupErr
			}
		}
	}
	b.voters[operator] = w
	return w, nil
}

// holderLicenseWeight returns a holder's license weight (D-26, D-27, D-176):
// the sum over the configured license types of its current active count
// times the type's weight, capped at max_weight_per_holder when that is
// above 0. One read per configured license type. Exact: the products and
// the sum are whole numbers on the decimals' integer forms. Zero without a
// license keeper.
func (k Keeper) holderLicenseWeight(ctx context.Context, holder string) (sdkmath.LegacyDec, error) {
	lk := k.licenseKeeper
	if lk == nil {
		return sdkmath.LegacyZeroDec(), nil
	}
	acc := new(big.Int)
	for _, w := range k.config.Voting.Groups.License.Weights {
		n, err := lk.CurrentCount(ctx, holder, w.LicenseType)
		if err != nil {
			return sdkmath.LegacyDec{}, err
		}
		k.licenseWeights.AddCount(acc, w.LicenseType, n)
	}
	return types.DecFromRaw(k.licenseWeights.Capped(acc)), nil
}

// licenseGroupTotal works out the license group's eligible total (D-177):
// every holder's license weight, worked out and capped as holderLicenseWeight
// does, summed, over x/license's active counts. x/license passes each
// holder's counts in one unbroken run, in ascending holder order, so each
// holder is capped once; a holder that comes back out of order is an error
// rather than a wrong total. License types with no weight count 0. Zero
// without a license keeper. Its cost grows with the number of holders and
// license types they hold: the tally calls it at most once per block, and
// only while the license group is enabled.
func (k Keeper) licenseGroupTotal(ctx context.Context) (sdkmath.LegacyDec, error) {
	lk := k.licenseKeeper
	if lk == nil {
		return sdkmath.LegacyZeroDec(), nil
	}
	total, acc := new(big.Int), new(big.Int)
	var cur string
	started := false
	var orderErr error
	err := lk.IterateActiveCounts(ctx, func(holder, licenseType string, count uint64) bool {
		if !started || holder != cur {
			if started {
				if holder < cur {
					orderErr = fmt.Errorf("x/license passed holder %s after %s: active counts must come in ascending holder order", holder, cur)
					return true
				}
				total.Add(total, k.licenseWeights.Capped(acc))
				acc.SetInt64(0)
			}
			cur, started = holder, true
		}
		k.licenseWeights.AddCount(acc, licenseType, count)
		return false
	})
	if err != nil {
		return sdkmath.LegacyDec{}, err
	}
	if orderErr != nil {
		return sdkmath.LegacyDec{}, orderErr
	}
	if started {
		total.Add(total, k.licenseWeights.Capped(acc))
	}
	return types.DecFromRaw(total), nil
}

// bondedValidatorAt reads the validator at valoper and keeps it in
// b.validators when it is one a tally's IterateBondedValidatorsByPower
// would give: bonded and not jailed (a jailed validator leaves the power
// index at once and its bonded status at the next validator-set update). ok
// is false for any other, and for an address with no validator.
func (b *blockWeights) bondedValidatorAt(ctx context.Context, valoper string) (*bondedValidator, bool, error) {
	bz, err := b.validatorCodec.StringToBytes(valoper)
	if err != nil {
		return nil, false, err
	}
	v, err := b.k.stakingKeeper.GetValidator(ctx, sdk.ValAddress(bz))
	if errors.Is(err, stakingtypes.ErrNoValidatorFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !v.IsBonded() || v.IsJailed() {
		return nil, false, nil
	}
	bv := &bondedValidator{v: v}
	b.validators[valoper] = bv
	return bv, true, nil
}

// tallyResult is one tally's outcome.
type tallyResult struct {
	tally types.Tally
	// groups, groupsValid and eligible are the configured voter groups,
	// disabled ones included, whether they were valid, and every group's
	// eligible total, for the events.
	groups      types.VoterGroups
	groupsValid bool
	eligible    types.EligibleTotals
	tallies     []types.RootTally
	// votesCounted is the number of current-round votes counted, and roots
	// the number of roots kept in tallies; both are on EventTallyRun.
	votesCounted, roots uint64
	// trustedVoted are, by root, the trusted operators whose counted vote is
	// for it, in operator order.
	trustedVoted map[string][]string
	// approved is the approved root's tally and candidate root, read once when
	// deciding and carried to approval; set only when tally.Approved.
	approved      types.RootTally
	approvedVoted types.CandidateRoot
	// limitCheck is empty when no root met every group or the root that did
	// has no usable candidate root, so no limits were read; otherwise the
	// outcome of the limit check for that root: within, over,
	// summary_check (the network's summary check gave reasons), or
	// unavailable (the limit rules or the summary check failed).
	limitCheck string
	allocation sdkmath.Int
	// rulesFault and summaryFault are the failures of the network's limit
	// rules and of its summary check at this tally, if either failed: each
	// is written to the node's log, and the first counted by the metric.
	rulesFault, summaryFault *types.LimitError
	// summaryReasons are the reasons the network's summary check gave, also
	// in the tally's blocked_reasons, kept for the module's metrics.
	summaryReasons []string
	// details explain the tally's blocked reasons, in the order they were
	// found, for the line the tally writes to the node's log.
	details []string
	// skippedVotes are the votes not counted because they do not match the
	// key they are stored under, and candidateRootFault the candidate root
	// that does not match its key, or is missing, for the root that met
	// every group. tallyDistribution writes each skipped vote to the node's
	// log and counts each under distro_record_mismatch; the candidate root's
	// fault is in the tally's blocked line, as candidate_root_mismatch.
	skippedVotes       []recordFault
	candidateRootFault *recordFault
}

// computeTally counts a distribution's current-round votes. It reads nothing
// but the block's shared reads, the votes, the candidate roots and, only for the
// root that meets every enabled group, the distribution type's allocation
// (readAllocation) and the network's summary check (checkSummary), and
// writes nothing: every check is finished before the tally is written.
// snapshotHeight is the date's recorded snapshot height.
//
// Each vote counts in every enabled group with its voter's weight there; a
// disabled group's weight is 0 in every root tally. A root whose votes have
// no weight in any enabled group is left out of the root tallies: it could
// never be approved. Its votes stay stored.
//
// A record that does not match the key it is stored under is a state fault
// the design never produces, and it cannot add weight to a root or be
// approved: a vote whose stored type, date or operator differ from its key
// is not counted, and a root whose candidate root does not match its key and
// this round, or whose halves do not join to it, is not approved
// (candidate_root_mismatch). Each is kept on the result for the tally's line
// in the node's log, and the audit reports the record. Nothing is logged
// here, so TallyPreview, which calls it too, logs nothing.
func (k Keeper) computeTally(ctx context.Context, b *blockWeights, d types.Distribution, snapshotHeight int64) (tallyResult, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	eligible, err := b.eligibleTotals(ctx)
	if err != nil {
		return tallyResult{}, err
	}
	res := tallyResult{
		tally: types.Tally{
			DistributionType: d.DistributionType, Day: d.Day, Round: d.Round,
			Height: sdkCtx.BlockHeight(), Time: sdkCtx.BlockTime().UTC(),
			VoterGroups: types.NewTallyVoterGroups(b.groups, eligible),
		},
		groups: b.groups, groupsValid: b.groupsValid, eligible: eligible,
		trustedVoted: map[string][]string{},
	}
	roots := map[string]*types.RootTally{}
	// The stakeholder group, as governance tallies (D-122): a validator
	// whose own vote counts carries its delegator shares less those of
	// delegators whose own vote counts.
	validatorRoot := map[string]string{}
	deductions := map[string]sdkmath.LegacyDec{}
	stake := b.groups.Stakeholder.Enabled
	validator := b.groups.Validator.Enabled
	trusted := b.groups.TrustedOperator.Enabled

	// Only the current round's range is read (D-168): earlier rounds' votes
	// no longer count and are not visited.
	err = k.Votes.Walk(ctx, collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, string](d.DistributionType, d.Day, d.Round),
		func(key collections.Quad[string, uint32, uint32, string], v types.Vote) (bool, error) {
			if fields := voteKeyMismatch(key, v); fields != "" {
				res.skippedVotes = append(res.skippedVotes, recordFault{"vote", voteKeyString(key), fields})
				return false, nil
			}
			res.votesCounted++
			w, err := b.weights(ctx, v.Operator)
			if err != nil {
				return true, err
			}
			rootKey := string(v.Root)
			rt := roots[rootKey]
			if rt == nil {
				rt = &types.RootTally{
					DistributionType: d.DistributionType, Day: d.Day, Round: d.Round, Root: v.Root,
					LicenseWeight: sdkmath.LegacyZeroDec(), ValidatorWeight: sdkmath.ZeroInt(), StakeholderWeight: sdkmath.ZeroInt(),
					TrustedOperatorWeight: sdkmath.ZeroInt(),
				}
				roots[rootKey] = rt
			}
			rt.VoteCount++
			// weights reads no disabled group, so its weight here is 0.
			rt.LicenseWeight = rt.LicenseWeight.Add(w.license)
			if validator {
				rt.ValidatorWeight = rt.ValidatorWeight.Add(sdkmath.NewInt(w.power))
			}
			if trusted && b.trusted[v.Operator] {
				rt.TrustedOperatorWeight = rt.TrustedOperatorWeight.AddRaw(1)
				res.trustedVoted[rootKey] = append(res.trustedVoted[rootKey], v.Operator)
			}
			if stake {
				if _, ok := b.validators[w.valoper]; ok {
					validatorRoot[w.valoper] = rootKey
				}
				for _, del := range w.delegations {
					cur, ok := deductions[del.validator]
					if !ok {
						cur = sdkmath.LegacyZeroDec()
					}
					deductions[del.validator] = cur.Add(del.shares)
					rt.StakeholderWeight = rt.StakeholderWeight.Add(del.tokens)
				}
			}
			return false, nil
		})
	if err != nil {
		return tallyResult{}, err
	}
	for valoper, key := range validatorRoot {
		v := b.validators[valoper]
		rest := v.v.GetDelegatorShares()
		if ded, ok := deductions[valoper]; ok {
			rest = rest.Sub(ded)
		}
		roots[key].StakeholderWeight = roots[key].StakeholderWeight.Add(v.tokens(rest))
	}

	groups := res.tally.VoterGroups
	res.tallies = make([]types.RootTally, 0, len(roots))
	for _, rt := range roots {
		if groups.HasWeight(*rt) {
			res.tallies = append(res.tallies, *rt)
		}
	}
	sort.Slice(res.tallies, func(i, j int) bool { return bytes.Compare(res.tallies[i].Root, res.tallies[j].Root) < 0 })
	res.roots = uint64(len(res.tallies))

	// Deciding. Nothing is approved while the groups are invalid (D-121). A
	// root meets the groups if it meets every enabled group's threshold
	// (D-22); a group with no eligible weight is never met (D-7). At most one
	// root can, because at least one enabled threshold is above half
	// (D-121); roots are tried in byte order all the same. That root is
	// approved only if every check passes, and otherwise it is the tally's
	// blocked root, with every reason that applies (decideRoot).
	if !b.groupsValid {
		res.tally.BlockedReasons = []string{types.TallyInvalidVoterGroups}
		res.details = []string{fmt.Sprintf("the coded voter groups break the voter-group rule: %v", types.ValidateVoterGroupSettings(b.groups))}
		return res, nil
	}
	for _, rt := range res.tallies {
		if !groups.RootMeets(rt) {
			continue
		}
		if err := k.decideRoot(ctx, d, snapshotHeight, rt, &res); err != nil {
			return tallyResult{}, err
		}
		break
	}
	return res, nil
}

// previewTally is the tally of d's current round as TallyPreview gives it:
// computeTally itself, with a new block's reads, on a cached copy of ctx's
// state that is thrown away, with its own event manager, which is thrown
// away too, in simulation mode, so no metric is recorded (metricsOn). The
// distribution must be VOTING; whether its tally is due is not checked.
// Nothing is written, approved or emitted, and the block's own reads are
// not shared with it.
func (k Keeper) previewTally(ctx context.Context, d types.Distribution) (tallyResult, error) {
	cache, _ := sdk.UnwrapSDKContext(ctx).CacheContext()
	cache = cache.WithEventManager(sdk.NewEventManager()).WithExecMode(sdk.ExecModeSimulate)
	snap, err := k.Snapshots.Get(cache, d.Day)
	if errors.Is(err, collections.ErrNotFound) {
		return tallyResult{}, types.ErrRecordMismatch.Wrapf("%s %s is VOTING but has no snapshot", d.DistributionType, types.DateFromDay(d.Day))
	}
	if err != nil {
		return tallyResult{}, err
	}
	return k.computeTally(cache, newBlockWeights(k), d, snap.Height)
}

// decideRoot makes every check on the root that met every enabled group,
// and records the result on res: approved, with the root's tally and voted
// root, or the blocked root with every reason that applies (Technical
// reference 8.4; Error reference 4). Checking its candidate root comes
// first, before anything about it is used: the record's type, date, round
// and root must match its key and this round, and its two halves must give
// its root. If they do not, candidate_root_mismatch is the only reason,
// since its summary cannot be trusted. Otherwise each check below is made,
// and each that fails adds its reason, in this order:
//
//   - its summary states the recorded snapshot height (D-5;
//     wrong_snapshot_height);
//   - it states the date's SDK Tree Format version under the running code,
//     which must be one the running code supports (D-173;
//     wrong_tree_format). After an upgrade that changes it, roots voted
//     in the old version never qualify, and apps vote again in the new one.
//     A date with no version (before the first entry of the network's tree
//     formats, treeFormatVersion), or one the running code does not support, has no
//     root that qualifies: the second is this module's choice, since claims
//     could not be checked in it;
//   - it names the algorithm the running code gives the date (D-194;
//     wrong_algorithm): votes under another algorithm stop counting, and
//     apps vote again under the code's algorithm;
//   - its total is within the distribution type's allocation read now
//     (D-148, D-197; allocation_exceeded), or limit_unavailable if the
//     network's limit rules fail (D-150);
//   - the network's summary check, asked only when the summary names the
//     code's algorithm for the date, since the check is written for it,
//     gives no reason (D-198). The reasons it gives are listed themselves,
//     in the order it gave them; summary_check_unavailable if it fails
//     (D-150).
//
// When the limit rules or the summary check fail, both are listed if both
// fail, and each failure's message is in the details that tallyDistribution
// writes to the node's log; TallyPreview writes none. Each reason found adds
// what explains it to res.details. The limits are read only here, so
// at most once per tally. The reasons are bounded: the network's are at most
// those its check lists, each listed once (types.RunSummaryCheck). err is a
// failed store read only.
func (k Keeper) decideRoot(ctx context.Context, d types.Distribution, snapshotHeight int64, rt types.RootTally, res *tallyResult) error {
	res.tally.BlockedRoot = rt.Root
	key := collections.Join4(d.DistributionType, d.Day, d.Round, rt.Root)
	vr, err := k.CandidateRoots.Get(ctx, key)
	fields := ""
	switch {
	case errors.Is(err, collections.ErrNotFound):
		fields = faultMissing
	case err != nil:
		return err
	default:
		fields = types.CandidateRootMismatch(key.K1(), key.K2(), key.K3(), key.K4(), vr)
	}
	if fields != "" {
		f := recordFault{"candidate_root", candidateRootKeyString(key), fields}
		res.candidateRootFault = &f
		res.tally.BlockedReasons = []string{types.TallyCandidateRootMismatch}
		res.details = []string{f.detail()}
		return nil
	}
	var reasons, details []string
	if vr.Summary.SnapshotHeight != snapshotHeight {
		reasons = append(reasons, types.TallyWrongSnapshotHeight)
		details = append(details, fmt.Sprintf("the root's summary has snapshot_height %d, the date's recorded snapshot is %d", vr.Summary.SnapshotHeight, snapshotHeight))
	}
	if formatVersion := k.treeFormatVersion(d.Day); !merkle.IsSupportedFormat(formatVersion) || vr.Summary.TreeFormat != formatVersion {
		reasons = append(reasons, types.TallyWrongTreeFormat)
		details = append(details, fmt.Sprintf("the root's summary has tree_format %d, the date's is %d, which the running code supports: %t",
			vr.Summary.TreeFormat, formatVersion, merkle.IsSupportedFormat(formatVersion)))
	}
	algorithm, found := k.defs.AlgorithmFor(d.Day)
	algorithmOK := found && vr.Summary.Algorithm == algorithm
	if !algorithmOK {
		reasons = append(reasons, types.TallyWrongAlgorithm)
		details = append(details, algorithmDetail(vr.Summary.Algorithm, algorithm, found))
	}
	allocation, err := k.readAllocation(ctx, d.DistributionType, d.Day)
	switch le, ok := types.AsLimitError(err); {
	case ok:
		res.limitCheck, res.rulesFault = types.LimitCheckUnavailable, le
		reasons = append(reasons, types.TallyLimitUnavailable)
		details = append(details, limitFaultDetail(le, ""))
	case err != nil:
		return err
	default:
		res.allocation = allocation
		if types.CheckAllocation(vr.Summary.RewardTotal, allocation) != nil {
			res.limitCheck = types.LimitCheckOver
			reasons = append(reasons, types.TallyAllocationExceeded)
			details = append(details, k.allocationDetail(vr.Summary.RewardTotal, allocation))
		}
	}
	if algorithmOK {
		summaryReasons, err := k.checkSummary(ctx, d.DistributionType, d.Day, vr.Summary)
		switch le, ok := types.AsLimitError(err); {
		case ok:
			res.limitCheck, res.summaryFault = types.LimitCheckUnavailable, le
			reasons = append(reasons, types.TallySummaryCheckUnavailable)
			details = append(details, limitFaultDetail(le, ""))
		case err != nil:
			return err
		case len(summaryReasons) > 0:
			if res.limitCheck == "" {
				res.limitCheck = types.LimitCheckSummaryCheck
			}
			res.summaryReasons = summaryReasons
			reasons = append(reasons, summaryReasons...)
			details = append(details, summaryReasonsDetail(summaryReasons))
		}
	}
	if res.limitCheck == "" {
		res.limitCheck = types.LimitCheckWithin
	}
	if len(reasons) > 0 {
		res.tally.BlockedReasons = reasons
		res.details = details
		return nil
	}
	res.tally.BlockedRoot = nil
	res.tally.Approved, res.tally.ApprovedRoot = true, rt.Root
	res.approved, res.approvedVoted = rt, vr
	return nil
}

// algorithmDetail explains wrong_algorithm: the summary's algorithm and the
// one the code gives for the date, if any.
func algorithmDetail(summary, code uint32, found bool) string {
	if !found {
		return fmt.Sprintf("the summary names algorithm %d, and the code gives no algorithm for the date", summary)
	}
	return fmt.Sprintf("the summary names algorithm %d, the code gives algorithm %d for the date", summary, code)
}

// allocationDetail explains allocation_exceeded: the amounts compared.
func (k Keeper) allocationDetail(total, allocation sdkmath.Int) string {
	return fmt.Sprintf("reward_total %s is over the type's allocation, %s", k.coinText(total), k.coinText(allocation))
}

// summaryReasonsDetail explains the reasons the network's summary check
// gave.
func summaryReasonsDetail(reasons []string) string {
	return "the network's summary check refused the summary: " + strings.Join(reasons, ",")
}

// voteKeyMismatch names the fields of a vote that differ from the key it is
// stored under, or returns "".
func voteKeyMismatch(key collections.Quad[string, uint32, uint32, string], v types.Vote) string {
	var fields []string
	if v.DistributionType != key.K1() {
		fields = append(fields, "distribution_type")
	}
	if v.Day != key.K2() {
		fields = append(fields, "day")
	}
	if v.Round != key.K3() {
		fields = append(fields, "round")
	}
	if v.Operator != key.K4() {
		fields = append(fields, "operator")
	}
	return strings.Join(fields, ",")
}

func voteKeyString(key collections.Quad[string, uint32, uint32, string]) string {
	return fmt.Sprintf("%s/%s/%d/%s", key.K1(), types.DateFromDay(key.K2()), key.K3(), key.K4())
}

func candidateRootKeyString(key collections.Quad[string, uint32, uint32, []byte]) string {
	return fmt.Sprintf("%s/%s/%d/%s", key.K1(), types.DateFromDay(key.K2()), key.K3(), hex.EncodeToString(key.K4()))
}

// tallyDistribution tallies a due VOTING date and records the result:
// replaces the round's root tallies (earlier rounds are kept, Q-16), writes
// the round's tally, emits EventTallyRun, and approves the date or sets its
// next tally. d is updated in place. It returns whether it approved. Every
// check is made (computeTally) before anything is written.
//
// A root that met every group but was not approved is the tally's
// blocked_root, with every reason in blocked_reasons, on the stored tally
// and on EventTallyRun: limit_unavailable or summary_check_unavailable for
// limit rules or a summary check that failed (D-150). Either way the date is
// tallied again after approval.tally_interval, like any tally that approves
// nothing.
//
// The node's log gets, after the event, one line for each vote the tally
// did not count because it does not match its key (logRecordMismatch), and,
// at each tally that gives a blocked reason, one line with every reason and
// what explains it (logBlocked): the amounts compared, the record that is
// wrong, or the error of the limit rules or the summary check.
func (k Keeper) tallyDistribution(ctx context.Context, p types.Params, b *blockWeights, d *types.Distribution) (bool, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	snap, err := k.Snapshots.Get(ctx, d.Day)
	if err != nil {
		return false, err
	}
	res, err := k.computeTally(ctx, b, *d, snap.Height)
	if err != nil {
		return false, err
	}

	prefix := collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, []byte](d.DistributionType, d.Day, d.Round)
	it, err := k.RootTallies.Iterate(ctx, prefix)
	if err != nil {
		return false, err
	}
	oldKeys, err := it.Keys()
	if err != nil {
		return false, err
	}
	for _, key := range oldKeys {
		if err := k.RootTallies.Remove(ctx, key); err != nil {
			return false, err
		}
	}
	for _, rt := range res.tallies {
		if err := k.RootTallies.Set(ctx, collections.Join4(rt.DistributionType, rt.Day, rt.Round, rt.Root), rt); err != nil {
			return false, err
		}
	}
	if err := k.Tallies.Set(ctx, collections.Join3(d.DistributionType, d.Day, d.Round), res.tally); err != nil {
		return false, err
	}

	if !res.tally.Approved {
		d.NextTallyTime = types.TimeRef(now.Add(p.Approval.TallyInterval))
		if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
			return false, err
		}
	}
	top, others := types.TopRoots(res.tallies)
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeTallyRun, append(append(distributionAttrs(*d),
		sdk.NewAttribute(types.AttributeKeyApproved, strconv.FormatBool(res.tally.Approved)),
		sdk.NewAttribute(types.AttributeKeyRoot, hex.EncodeToString(res.tally.ApprovedRoot)),
		sdk.NewAttribute(types.AttributeKeyBlockedRoot, hex.EncodeToString(res.tally.BlockedRoot)),
		sdk.NewAttribute(types.AttributeKeyBlockedReasons, strings.Join(res.tally.BlockedReasons, ",")),
		sdk.NewAttribute(types.AttributeKeyNextTallyTime, nextTally(*d, res.tally.Approved)),
		sdk.NewAttribute(types.AttributeKeyRoots, strconv.FormatUint(res.roots, 10)),
		sdk.NewAttribute(types.AttributeKeyVotesCounted, strconv.FormatUint(res.votesCounted, 10)),
		sdk.NewAttribute(types.AttributeKeyTopRoots, top),
		sdk.NewAttribute(types.AttributeKeyOtherRoots, others),
		sdk.NewAttribute(types.AttributeKeyLimitCheck, res.limitCheck)),
		groupAttrs(res)...)...))
	for _, f := range res.skippedVotes {
		k.logRecordMismatch(ctx, LogStepTally, *d, f)
	}
	if f := res.candidateRootFault; f != nil {
		recordRecordMismatch(ctx, d.DistributionType, f.record)
	}
	if len(res.tally.BlockedReasons) > 0 {
		k.logBlocked(LogStepTally, *d, res.tally.BlockedReasons, tallyDetail(res))
	}
	recordTally(ctx, d.DistributionType, res)
	if !res.tally.Approved {
		return false, nil
	}
	return true, k.approve(ctx, p, b, d, res, top, others)
}

// challengeWindowEnd is the earliest challenge_period_end_time a date
// approved now may have, before any minimum set before approval: the later
// of now + finalization.challenge_period and, when
// finalization.min_challenge_window is not 0, midnight(day+1) + the window
// (D-201). Nothing new is stored: the window is read from the parameters at
// approval. midnight(day+1) is computed in 64 bits, so the last uint32 day
// does not wrap, and the window is at most 60 days, so the sum cannot
// overflow a time.
func challengeWindowEnd(p types.Params, day uint32, now time.Time) time.Time {
	end := now.Add(p.Finalization.ChallengePeriod)
	if w := p.Finalization.MinChallengeWindow; w != 0 {
		if byWindow := time.Unix((int64(day)+1)*types.SecondsPerDay, 0).UTC().Add(w); byWindow.After(end) {
			end = byWindow
		}
	}
	return end
}

// approve approves a date (D-6): APPROVED, with root, summary_root,
// rewards_root and summary copied together from the root's candidate root, which
// the tally checked first (decideRoot); challenge_period_end_time to the
// latest of now + finalization.challenge_period, midnight(day+1) +
// finalization.min_challenge_window when that is not 0 (D-201), and any
// minimum set before approval (D-50, D-51), which is then cleared, with
// next_tally_time; the round record completed with the approved root, the
// same as the tally's, and the approval (D-80), the approving tally staying
// in the round's tally and root tallies; and EventDistributionApproved
// (D-81), with the distribution type's allocation the root was checked
// against. The next date's spacing term is the walk's.
func (k Keeper) approve(ctx context.Context, p types.Params, b *blockWeights, d *types.Distribution, res tallyResult, top, others string) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	round, fault, err := k.currentRound(ctx, *d)
	if err != nil {
		return err
	}
	if fault != nil {
		// tallyMinimumsPassed read the same record earlier in this block and
		// nothing since writes it, so this is not reached.
		return types.ErrRecordMismatch.Wrapf("%s %s has no usable record of its round %d", d.DistributionType, types.DateFromDay(d.Day), d.Round)
	}
	tally, vr := res.approved, res.approvedVoted
	summary := vr.Summary
	d.Status = types.StatusApproved
	d.Root = append([]byte{}, vr.Root...)
	d.SummaryRoot, d.RewardsRoot = vr.SummaryRoot, vr.RewardsRoot
	d.Summary = &summary
	d.ChallengePeriodEndTime = types.TimeRef(challengeWindowEnd(p, d.Day, now))
	d.NextTallyTime = nil
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
		return err
	}
	// Empty while the trusted group is disabled (eligibleTotals). The
	// trusted operators at this tally, and which of them voted for the
	// root, are recorded only in the event: the tally and the root tally
	// are kept as they are, since no tally runs after approval.
	operators := append([]string{}, b.trustedList...)
	voters := append([]string{}, res.trustedVoted[string(tally.Root)]...)
	round.ApprovedRoot = tally.Root
	round.ApprovedHeight, round.ApprovedTime = sdkCtx.BlockHeight(), types.TimeRef(now)
	if err := k.DistributionRounds.Set(ctx, collections.Join3(d.DistributionType, d.Day, d.Round), round); err != nil {
		return err
	}
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeDistributionApproved, append(append(distributionAttrs(*d),
		sdk.NewAttribute(types.AttributeKeyRoot, hex.EncodeToString(round.ApprovedRoot)),
		sdk.NewAttribute(types.AttributeKeySummaryRoot, hex.EncodeToString(d.SummaryRoot)),
		sdk.NewAttribute(types.AttributeKeyRewardsRoot, hex.EncodeToString(d.RewardsRoot)),
		sdk.NewAttribute(types.AttributeKeyRewardTotal, d.Summary.RewardTotal.String()),
		sdk.NewAttribute(types.AttributeKeyRewardCount, strconv.FormatUint(d.Summary.RewardCount, 10)),
		sdk.NewAttribute(types.AttributeKeyRootTotals, types.RootTotalsString(tally)),
		sdk.NewAttribute(types.AttributeKeyRoots, strconv.FormatUint(res.roots, 10)),
		sdk.NewAttribute(types.AttributeKeyTopRoots, top),
		sdk.NewAttribute(types.AttributeKeyOtherRoots, others),
		sdk.NewAttribute(types.AttributeKeyTrustedOperators, strings.Join(operators, ",")),
		sdk.NewAttribute(types.AttributeKeyTrustedVoters, strings.Join(voters, ",")),
		sdk.NewAttribute(types.AttributeKeyChallengePeriodEnd, formatTime(*d.ChallengePeriodEndTime))),
		append(groupAttrs(res), allocationAttr(res.allocation))...)...))
	return nil
}

// distributionAttrs are the attributes every event about a distribution
// carries: its type, date and round.
func distributionAttrs(d types.Distribution) []sdk.Attribute {
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyDistributionType, d.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDate, types.DateFromDay(d.Day)),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(d.Round), 10)),
	}
}

// groupAttrs are a tally's configured groups, disabled ones included, their
// validity and every group's eligible total.
func groupAttrs(res tallyResult) []sdk.Attribute {
	g, e := res.groups, res.eligible
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyGroupsValid, strconv.FormatBool(res.groupsValid)),
		sdk.NewAttribute(types.AttributeKeyLicenseGroup, licenseGroupSetting(g.License)),
		sdk.NewAttribute(types.AttributeKeyLicenseWeights, types.LicenseWeightsSetting(g.License)),
		sdk.NewAttribute(types.AttributeKeyValidatorGroup, types.GroupSetting(g.Validator)),
		sdk.NewAttribute(types.AttributeKeyTrustedOperatorGroup, types.GroupSetting(g.TrustedOperator)),
		sdk.NewAttribute(types.AttributeKeyStakeholderGroup, types.GroupSetting(g.Stakeholder)),
		sdk.NewAttribute(types.AttributeKeyEligibleLicenseWeight, e.LicenseWeight.String()),
		sdk.NewAttribute(types.AttributeKeyEligibleValidatorPower, e.ValidatorPower.String()),
		sdk.NewAttribute(types.AttributeKeyTrustedOperatorCount, strconv.FormatUint(e.TrustedOperatorCount, 10)),
		sdk.NewAttribute(types.AttributeKeyEligibleStake, e.Stake.String()),
	}
}

// nextTally is the next tally's time after a tally that approved nothing,
// and empty after one that approved.
func nextTally(d types.Distribution, approved bool) string {
	if approved {
		return ""
	}
	return formatOptionalTime(d.NextTallyTime)
}

// licenseGroupSetting is the license group's enabled flag and threshold as
// an event shows them (types.GroupSetting), and "undefined" for a group left
// out, which a checked configuration never has (D-202).
func licenseGroupSetting(g *types.LicenseVoterGroup) string {
	if g == nil {
		return types.GroupSetting(nil)
	}
	s := g.LicenseGroupSettings()
	return types.GroupSetting(&s)
}

// tallyDetail is what explains a blocked tally, for its line in the node's
// log: the blocked root, when there is one, then what explains each reason,
// in the order they were found.
func tallyDetail(res tallyResult) string {
	parts := make([]string, 0, len(res.details)+1)
	if len(res.tally.BlockedRoot) > 0 {
		parts = append(parts, "blocked_root "+hex.EncodeToString(res.tally.BlockedRoot))
	}
	return joinDetails(append(parts, res.details...))
}
