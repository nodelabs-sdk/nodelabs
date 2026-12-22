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
// tallied at the start of a block: every current-round vote that is still
// valid counts for its root in every enabled voter group, with the voter's
// weight in that group read from current state. A root that meets every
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
// the bonded validators, the trusted set, each voter's weights and each
// vote's validity are read once per block, the first time a tally needs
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
// members, its eligible trusted total is 0, and an approval records no
// trusted set.

// blockWeights holds one block's reads for its tallies. It is built for each
// block and dropped at its end.
type blockWeights struct {
	k      Keeper
	groups types.VoterGroups
	// groupsValid is whether the settings meet the voter-group rule and each
	// group's range (D-121). While they do not, a tally approves nothing.
	groupsValid bool
	// trusted and trustedList are the trusted members, read from the store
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
	standing         map[validityKey]agentStanding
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

type validityKey struct{ agent, operator string }

func newBlockWeights(k Keeper) *blockWeights {
	g := k.config.Voting.Groups
	return &blockWeights{
		k: k, groups: g,
		groupsValid: types.ValidateVoterGroupSettings(g) == nil,
		voters:      map[string]*voterWeights{},
		standing:    map[validityKey]agentStanding{},
	}
}

// eligibleTotals reads the eligible totals once per block (Q-12, Q-20): the
// last total power (D-24, Q-19) and the bonded pool's tokens (D-122),
// enabled or not, since each is one read; the license group's total
// (licenseGroupTotal, D-177) only while the license group is enabled, since
// it walks every holder; and the number of trusted members (D-154) only
// while the trusted group is enabled, since counting them walks every
// member. For an enabled stakeholder group it also reads the bonded
// validators.
func (b *blockWeights) eligibleTotals(ctx context.Context) (types.EligibleTotals, error) {
	if b.eligible != nil {
		return *b.eligible, nil
	}
	b.trusted = map[string]bool{}
	if b.groups.Trusted.Enabled {
		members, err := b.k.trustedMembers(ctx)
		if err != nil {
			return types.EligibleTotals{}, err
		}
		b.trustedList = members
		for _, m := range members {
			b.trusted[m] = true
		}
	}
	e := types.EligibleTotals{
		LicenseWeight: sdkmath.LegacyZeroDec(), ValidatorPower: sdkmath.ZeroInt(), Stake: sdkmath.ZeroInt(),
		TrustedMemberCount: uint64(len(b.trustedList)),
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

// valid reports whether a vote still counts (voteStillValid), reading each
// agent and operator's standing once per block.
func (b *blockWeights) valid(ctx context.Context, v types.Vote) (bool, error) {
	key := validityKey{v.Agent, v.Operator}
	st, seen := b.standing[key]
	if !seen {
		var err error
		if st, err = b.k.agentStanding(ctx, v.Agent, v.Operator); err != nil {
			return false, err
		}
		b.standing[key] = st
	}
	return st.counts(v), nil
}

// agentStanding is what the validity rule reads of an agent for an
// operator: whether the agent is a voting agent of the operator and an
// active node of the operator in x/network, and when it was authorized.
type agentStanding struct {
	ok             bool
	authorizedTime time.Time
}

// counts is the validity rule (P-20) for a vote by the agent for the
// operator: the agent is a voting agent of the operator, authorized no
// later than the vote, and is an active node of the operator.
//
// The vote of an agent revoked and authorized again in a later block than
// the vote never counts: the new authorization's time is after the vote's.
// Within the vote's own block it does, a recorded limit of the rule: a
// revoke and a new authorization in that block share the vote's block time,
// so the new authorization is no later than the vote and the vote counts
// again. Block time is the
// only order the rule reads, and it has none within a block. Only the
// operator who owns the agent can do this, since only it can revoke and
// authorize its agents, and it gains nothing it could not get by not
// revoking: the vote is its own, and it counts just as it would have had
// the agent been left alone. TestVoteRevokedAndAuthorizedInItsOwnBlockCounts
// pins this, beside TestVoteUnderRevokedAgentStaysInvalid for a later block.
func (s agentStanding) counts(v types.Vote) bool {
	return s.ok && !s.authorizedTime.After(v.Time)
}

// agentStanding reads an agent's standing for an operator: its voting-agent
// record, and x/network's record of the node.
func (k Keeper) agentStanding(ctx context.Context, agent, operator string) (agentStanding, error) {
	if k.networkKeeper == nil {
		return agentStanding{}, nil
	}
	g, err := k.VotingAgents.Get(ctx, agent)
	if errors.Is(err, collections.ErrNotFound) {
		return agentStanding{}, nil
	}
	if err != nil {
		return agentStanding{}, err
	}
	if g.Operator != operator {
		return agentStanding{}, nil
	}
	node, err := sdk.AccAddressFromBech32(agent)
	if err != nil {
		return agentStanding{}, err
	}
	op, err := sdk.AccAddressFromBech32(operator)
	if err != nil {
		return agentStanding{}, err
	}
	active, err := k.networkKeeper.IsActiveNodeOf(ctx, node, op)
	if err != nil {
		return agentStanding{}, err
	}
	return agentStanding{ok: active, authorizedTime: g.AuthorizedTime}, nil
}

// voteStillValid is the validity rule for a recorded vote, checked at each
// tally, by the duplicate rule and by the Vote query (P-20): see
// agentStanding.counts.
func (k Keeper) voteStillValid(ctx context.Context, v types.Vote) (bool, error) {
	st, err := k.agentStanding(ctx, v.Agent, v.Operator)
	if err != nil {
		return false, err
	}
	return st.counts(v), nil
}

// tallyResult is one tally's outcome.
type tallyResult struct {
	record  types.TallyRecord
	tallies []types.RootTally
	// trustedVoted are, by root, the trusted members whose counted vote is
	// for it, in operator order.
	trustedVoted map[string][]string
	// approved is the approved root's tally and voted root, read once when
	// deciding and carried to approval; set only when record.Approved.
	approved      types.RootTally
	approvedVoted types.VotedRoot
	// limitCheck is empty when no root met every group with the recorded
	// snapshot height, the date's tree format version and the code's
	// algorithm, so no limits were read; otherwise the outcome for
	// limitRoot: within (approved, with allocation), over, summary_check
	// (the network's summary check gave reasons), or unavailable (the limit
	// rules or the summary check failed, with limitFault).
	limitCheck string
	limitRoot  []byte
	allocation sdkmath.Int
	limitFault *types.LimitError
	// summaryReasons are the reasons the network's summary check gave when
	// limitCheck is summary_check, kept for the module's metrics only.
	summaryReasons []string
}

// computeTally counts a distribution's current-round votes. It reads nothing
// but the block's shared reads, the votes, the voted roots and, only when a
// root would otherwise be approved, the distribution type's allocation
// (readAllocation) and the network's summary check (checkSummary), in that
// order, and writes nothing. snapshotHeight is the date's recorded snapshot height.
//
// A record that does not match the key it is stored under is a state fault
// the design never produces, and it cannot add weight to a root or be
// approved: a vote whose stored type, date or operator differ from its key
// is not counted, counted or skipped, and a root whose voted root does not
// match its key and this round, or whose halves do not join to it, is not
// approved. Each emits EventRecordMismatch, and the CheckRecordKeys
// invariant reports the record.
func (k Keeper) computeTally(ctx context.Context, b *blockWeights, d types.Distribution, snapshotHeight int64) (tallyResult, error) {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	eligible, err := b.eligibleTotals(ctx)
	if err != nil {
		return tallyResult{}, err
	}
	res := tallyResult{
		record: types.TallyRecord{
			DistributionType: d.DistributionType, Day: d.Day, Round: d.Round,
			Height: sdkCtx.BlockHeight(), Time: sdkCtx.BlockTime().UTC(),
			Groups: b.groups, GroupsValid: b.groupsValid,
		},
		trustedVoted: map[string][]string{},
	}
	roots := map[string]*types.RootTally{}
	// The stakeholder group, as governance tallies (D-122): a validator
	// whose own vote counts carries its delegator shares less those of
	// delegators whose own vote counts.
	validatorRoot := map[string]string{}
	deductions := map[string]sdkmath.LegacyDec{}
	stake := b.groups.Stakeholder.Enabled

	// Only the current round's range is read (D-168): earlier rounds' votes
	// no longer count and are not visited.
	err = k.Votes.Walk(ctx, collections.NewSuperPrefixedQuadRange3[string, uint32, uint32, string](d.DistributionType, d.Day, d.Round),
		func(key collections.Quad[string, uint32, uint32, string], v types.Vote) (bool, error) {
			if fields := voteKeyMismatch(key, v); fields != "" {
				emitRecordMismatch(sdkCtx, d, "vote", voteKeyString(key), fields)
				return false, nil
			}
			ok, err := b.valid(ctx, v)
			if err != nil {
				return true, err
			}
			if !ok {
				// Skipped in every group: it adds nothing to any root, and
				// in the stakeholder group the voter is treated as not
				// having voted (P-20).
				res.record.VotesSkipped++
				return false, nil
			}
			res.record.VotesCounted++
			w, err := b.weights(ctx, v.Operator)
			if err != nil {
				return true, err
			}
			rootKey := string(v.Root)
			rt := roots[rootKey]
			if rt == nil {
				rt = &types.RootTally{
					DistributionType: d.DistributionType, Day: d.Day, Round: d.Round, Root: v.Root,
					LicenseWeight: sdkmath.LegacyZeroDec(), ValidatorPower: sdkmath.ZeroInt(), Stake: sdkmath.ZeroInt(),
				}
				roots[rootKey] = rt
			}
			rt.Votes++
			rt.LicenseWeight = rt.LicenseWeight.Add(w.license)
			rt.ValidatorPower = rt.ValidatorPower.Add(sdkmath.NewInt(w.power))
			if b.groups.Trusted.Enabled && b.trusted[v.Operator] {
				rt.TrustedVotes++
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
					rt.Stake = rt.Stake.Add(del.tokens)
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
		roots[key].Stake = roots[key].Stake.Add(v.tokens(rest))
	}

	res.tallies = make([]types.RootTally, 0, len(roots))
	for _, rt := range roots {
		res.tallies = append(res.tallies, *rt)
	}
	sort.Slice(res.tallies, func(i, j int) bool { return bytes.Compare(res.tallies[i].Root, res.tallies[j].Root) < 0 })
	res.record.Roots = uint64(len(res.tallies))

	// Deciding. Nothing is approved while the groups are invalid (D-121). A
	// root qualifies if its summary states the recorded snapshot height
	// (D-5), the date's SDK Tree Format version under the running code
	// (D-173) and the algorithm the running code gives the date (D-194),
	// and it meets every enabled group (D-22); a group with no
	// eligible weight is never met (D-7). At most one root can, because at
	// least one enabled threshold is above half (D-121); roots are tried in
	// byte order all the same. A root that qualifies is approved only if its
	// total is within the distribution type's allocation read now (D-148,
	// D-197) and then the network's summary check gives no reason (D-198);
	// both are asked only then. Over the allocation, with a reason, or if the
	// limit rules or the summary check fail (D-150), nothing is approved: no
	// other root can qualify.
	res.record.SetEligible(eligible)
	if !b.groupsValid {
		return res, nil
	}
	// The date's version is asked once per tally. After an upgrade that
	// changes it, roots voted in the old version never qualify, and apps
	// vote again in the new one. A date with no usable version (0, or a
	// panic in the network's code, treeFormatVersion), or one the running
	// code does not support, has no root that qualifies: the second is this
	// module's choice, since claims could not be checked in it.
	formatVersion := k.treeFormatVersion(d.Day)
	formatUsable := merkle.IsSupportedFormat(formatVersion)
	// Votes under another algorithm stop counting toward approval (D-194):
	// apps vote again under the code's algorithm. A date the code gives no
	// algorithm has no root that qualifies; a type's dates always have one.
	algorithm, algorithmFound := k.defs.AlgorithmFor(d.Day)
	for _, rt := range res.tallies {
		if !types.RootMeetsGroups(rt, eligible, b.groups) {
			continue
		}
		key := collections.Join4(d.DistributionType, d.Day, d.Round, rt.Root)
		vr, err := k.VotedRoots.Get(ctx, key)
		switch {
		case errors.Is(err, collections.ErrNotFound):
			emitRecordMismatch(sdkCtx, d, "voted_root", votedRootKeyString(key), "missing")
			continue
		case err != nil:
			return tallyResult{}, err
		}
		if fields := types.VotedRootMismatch(key.K1(), key.K2(), key.K3(), key.K4(), vr); fields != "" {
			emitRecordMismatch(sdkCtx, d, "voted_root", votedRootKeyString(key), fields)
			continue
		}
		if vr.Summary.SnapshotHeight != snapshotHeight {
			continue
		}
		if !formatUsable || vr.Summary.TreeFormatVersion != formatVersion {
			continue
		}
		if !algorithmFound || vr.Summary.Algorithm != algorithm {
			continue
		}
		// Only the root that meets every group gets this far, so the limits
		// are read at most once per tally.
		res.limitRoot = rt.Root
		allocation, err := k.readAllocation(ctx, d.DistributionType, d.Day)
		if le, ok := types.AsLimitError(err); ok {
			res.limitCheck, res.limitFault = types.LimitCheckUnavailable, le
			break
		}
		if err != nil {
			return tallyResult{}, err
		}
		res.allocation = allocation
		if types.CheckAllocation(vr.Summary.RewardTotal, allocation) != nil {
			res.limitCheck = types.LimitCheckOver
			break
		}
		reasons, err := k.checkSummary(ctx, d.DistributionType, d.Day, vr.Summary)
		if le, ok := types.AsLimitError(err); ok {
			res.limitCheck, res.limitFault = types.LimitCheckUnavailable, le
			break
		}
		if err != nil {
			return tallyResult{}, err
		}
		if len(reasons) > 0 {
			res.limitCheck, res.summaryReasons = types.LimitCheckSummaryCheck, reasons
			break
		}
		res.limitCheck = types.LimitCheckWithin
		res.record.Approved = true
		res.approved, res.approvedVoted = rt, vr
		break
	}
	return res, nil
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

func votedRootKeyString(key collections.Quad[string, uint32, uint32, []byte]) string {
	return fmt.Sprintf("%s/%s/%d/%s", key.K1(), types.DateFromDay(key.K2()), key.K3(), hex.EncodeToString(key.K4()))
}

// emitRecordMismatch emits EventRecordMismatch for a record of d's current
// round: the record's kind, the key it is stored under and the fields that
// do not match.
func emitRecordMismatch(ctx sdk.Context, d types.Distribution, record, key, fields string) {
	ctx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeRecordMismatch, append(distributionAttrs(d),
		sdk.NewAttribute(types.AttributeKeyRecord, record),
		sdk.NewAttribute(types.AttributeKeyKey, key),
		sdk.NewAttribute(types.AttributeKeyFields, fields))...))
	recordRecordMismatch(ctx, d.DistributionType, record)
}

// tallyDistribution tallies a due VOTING date and records the result:
// rewrites the round's root tallies (earlier rounds are kept, Q-16), writes
// the tally record, emits EventTallyRun, and approves the date or sets its
// next tally. d is updated in place. It returns whether it approved.
//
// A root that met every group but was not approved because of its limits
// is visible on EventTallyRun: limit_check is over, summary_check or
// unavailable and limit_root names it. Limit rules or a summary check that
// failed are also reported with EventLimitUnavailable, saying which (D-150).
// Either way the date is tallied again after approval.tally_interval, like
// any tally that approves nothing.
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
	if err := k.TallyRecords.Set(ctx, collections.Join3(d.DistributionType, d.Day, d.Round), res.record); err != nil {
		return false, err
	}

	if !res.record.Approved {
		d.NextTallyTime = now.Add(p.Approval.TallyInterval)
		if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
			return false, err
		}
	}
	top, others := types.TopRoots(res.tallies)
	sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeTallyRun, append(append(distributionAttrs(*d),
		sdk.NewAttribute(types.AttributeKeyApproved, strconv.FormatBool(res.record.Approved)),
		sdk.NewAttribute(types.AttributeKeyRoot, hex.EncodeToString(res.approved.Root)),
		sdk.NewAttribute(types.AttributeKeyNextTallyTime, nextTally(*d, res.record.Approved)),
		sdk.NewAttribute(types.AttributeKeyRoots, strconv.FormatUint(res.record.Roots, 10)),
		sdk.NewAttribute(types.AttributeKeyVotesCounted, strconv.FormatUint(res.record.VotesCounted, 10)),
		sdk.NewAttribute(types.AttributeKeyVotesSkipped, strconv.FormatUint(res.record.VotesSkipped, 10)),
		sdk.NewAttribute(types.AttributeKeyTopRoots, top),
		sdk.NewAttribute(types.AttributeKeyOtherRoots, others),
		sdk.NewAttribute(types.AttributeKeyLimitCheck, res.limitCheck),
		sdk.NewAttribute(types.AttributeKeyLimitRoot, hex.EncodeToString(res.limitRoot))),
		groupAttrs(res.record)...)...))
	if res.limitFault != nil {
		sdkCtx.EventManager().EmitEvent(sdk.NewEvent(types.EventTypeLimitUnavailable, append(distributionAttrs(*d),
			sdk.NewAttribute(types.AttributeKeySource, res.limitFault.Source),
			sdk.NewAttribute(types.AttributeKeyReason, res.limitFault.Reason),
			sdk.NewAttribute(types.AttributeKeyDetail, res.limitFault.Detail))...))
	}
	recordTally(ctx, d.DistributionType, res)
	if !res.record.Approved {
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

// approve approves a date (D-6): APPROVED, with the subtree roots and the
// summary copied from the root's voted root; challenge_period_end_time to
// the latest of now + finalization.challenge_period, midnight(day+1) +
// finalization.min_challenge_window when that is not 0 (D-201), and any
// minimum set before approval (D-50, D-51); the round record completed with the approved root,
// the approval and the approving tally (D-80); and EventDistributionApproved
// (D-81), with the distribution type's allocation the root was checked
// against. The next date's
// spacing term is the walk's.
func (k Keeper) approve(ctx context.Context, p types.Params, b *blockWeights, d *types.Distribution, res tallyResult, top, others string) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	now := sdkCtx.BlockTime().UTC()
	round, usable, err := k.currentRound(ctx, *d)
	if err != nil {
		return err
	}
	if !usable {
		// tallyMinimumsPassed read the same record earlier in this block and
		// nothing since writes it, so this is not reached.
		return types.ErrRecordMismatch.Wrapf("%s %s has no usable record of its round %d", d.DistributionType, types.DateFromDay(d.Day), d.Round)
	}
	tally, vr := res.approved, res.approvedVoted
	d.Status = types.StatusApproved
	d.SummaryRoot, d.RewardsRoot = vr.SummaryRoot, vr.RewardsRoot
	d.Summary = vr.Summary
	d.ChallengePeriodEndTime = challengeWindowEnd(p, d.Day, now)
	if d.MinChallengePeriodEndTime.After(d.ChallengePeriodEndTime) {
		d.ChallengePeriodEndTime = d.MinChallengePeriodEndTime.UTC()
	}
	if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), *d); err != nil {
		return err
	}
	// Empty while the trusted group is disabled (eligibleTotals).
	members := append([]string{}, b.trustedList...)
	voters := append([]string{}, res.trustedVoted[string(tally.Root)]...)
	round.ApprovedRoot = tally.Root
	round.ApprovedHeight, round.ApprovedTime = sdkCtx.BlockHeight(), now
	round.ApprovedTally = &types.ApprovedTally{
		Tally: res.record, RootTally: tally, TrustedMembers: members, TrustedVoters: voters,
	}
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
		sdk.NewAttribute(types.AttributeKeyRoots, strconv.FormatUint(res.record.Roots, 10)),
		sdk.NewAttribute(types.AttributeKeyTopRoots, top),
		sdk.NewAttribute(types.AttributeKeyOtherRoots, others),
		sdk.NewAttribute(types.AttributeKeyTrustedMembers, strings.Join(members, ",")),
		sdk.NewAttribute(types.AttributeKeyTrustedVoters, strings.Join(voters, ",")),
		sdk.NewAttribute(types.AttributeKeyChallengePeriodEnd, formatTime(d.ChallengePeriodEndTime))),
		append(groupAttrs(res.record), allocationAttr(res.allocation))...)...))
	return nil
}

// distributionAttrs are the attributes every event about a distribution
// carries: its type, date and round.
func distributionAttrs(d types.Distribution) []sdk.Attribute {
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyDistributionType, d.DistributionType),
		sdk.NewAttribute(types.AttributeKeyDay, types.DateFromDay(d.Day)),
		sdk.NewAttribute(types.AttributeKeyRound, strconv.FormatUint(uint64(d.Round), 10)),
	}
}

// groupAttrs are a tally's groups, their validity and the eligible totals.
func groupAttrs(r types.TallyRecord) []sdk.Attribute {
	return []sdk.Attribute{
		sdk.NewAttribute(types.AttributeKeyGroupsValid, strconv.FormatBool(r.GroupsValid)),
		sdk.NewAttribute(types.AttributeKeyLicenseGroup, licenseGroupSetting(r.Groups.License)),
		sdk.NewAttribute(types.AttributeKeyLicenseWeights, types.LicenseWeightsSetting(r.Groups.License)),
		sdk.NewAttribute(types.AttributeKeyValidatorGroup, types.GroupSetting(r.Groups.Validator)),
		sdk.NewAttribute(types.AttributeKeyTrustedGroup, types.GroupSetting(r.Groups.Trusted)),
		sdk.NewAttribute(types.AttributeKeyStakeholderGroup, types.GroupSetting(r.Groups.Stakeholder)),
		sdk.NewAttribute(types.AttributeKeyEligibleLicenseWeight, r.EligibleLicenseWeight.String()),
		sdk.NewAttribute(types.AttributeKeyEligibleValidatorPower, r.EligibleValidatorPower.String()),
		sdk.NewAttribute(types.AttributeKeyTrustedMemberCount, strconv.FormatUint(r.TrustedMemberCount, 10)),
		sdk.NewAttribute(types.AttributeKeyEligibleStake, r.EligibleStake.String()),
	}
}

// nextTally is the next tally's time after a tally that approved nothing,
// and empty after one that approved.
func nextTally(d types.Distribution, approved bool) string {
	if approved {
		return ""
	}
	return formatTime(d.NextTallyTime)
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
