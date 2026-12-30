package keeper

import (
	"context"
	"fmt"

	"cosmossdk.io/collections"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// InitGenesis imports the state after validating it against the network's
// coded types (ValidateWithTypes), then runs the start-up checks
// (runStartupChecks) and creates the type record of every defined type the
// genesis has none for (addTypeRecords), which applies the rule on a first
// date that has ended (types.CheckStartDaysCovered) with the genesis block's
// yesterday. Each imported snapshot emits EventSnapshotSeeded.
//
// With no snapshots, a type whose first date has ended is accepted when it
// starts on or after the earliest first date of the genesis's type records,
// and the next block records its dates at the height before it. That is the
// export of a chain whose last block ran before any snapshot was due,
// restarted after a first date: no block ran after that date ended, so the
// exported state is the state at each of those midnights. A genesis written
// by hand with type records has the same shape and is accepted the same way;
// without type records such a type is refused.
//
// It also stores the module's two accounts, with the app's permissions,
// when none is stored. An account already stored at the distro module
// address must be this module's account (checkStoredModuleAccount), checked
// before anything is written; otherwise it returns ErrMinterUnavailable. Any
// other account already stored at the bond account's address is turned into
// the bond account (setUpBondAccount), before the slash destination and the
// bonds are checked against it.
func (k Keeper) InitGenesis(ctx context.Context, gs *types.GenesisState) error {
	if err := gs.ValidateWithTypes(k.defs); err != nil {
		return err
	}
	if err := k.checkStoredModuleAccount(ctx); err != nil {
		return err
	}
	k.setUpBondAccount(ctx)
	if err := k.Params.Set(ctx, gs.Params); err != nil {
		return err
	}
	for _, m := range gs.TrustedOperators {
		if err := k.TrustedOperators.Set(ctx, m); err != nil {
			return err
		}
	}
	if err := k.ModuleTotals.Set(ctx, gs.ModuleTotals); err != nil {
		return err
	}
	for _, s := range gs.DistributionTypes {
		if err := k.DistributionTypes.Set(ctx, s.Id, s); err != nil {
			return err
		}
	}
	if err := k.Grants.Init(ctx, gs.Grants); err != nil {
		return err
	}
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	for _, s := range gs.Snapshots {
		if err := k.Snapshots.Set(ctx, s.Day, s); err != nil {
			return err
		}
		emitSnapshotSeeded(sdkCtx, s)
	}
	for _, d := range gs.Distributions {
		if err := k.Distributions.Set(ctx, collections.Join(d.DistributionType, d.Day), d); err != nil {
			return err
		}
	}
	// Voting agents, with their index, which is not exported, and the
	// operators' daily counts of voting-agent changes.
	for _, g := range gs.VotingAgents {
		if err := k.setVotingAgent(ctx, g); err != nil {
			return err
		}
	}
	for _, c := range gs.AgentChangeCounters {
		if err := k.AgentChangeCounters.Set(ctx, c.Operator, c.Counter); err != nil {
			return err
		}
	}
	for _, v := range gs.Votes {
		if err := k.Votes.Set(ctx, collections.Join4(v.DistributionType, v.Day, v.Round, v.Operator), v); err != nil {
			return err
		}
	}
	for _, r := range gs.CandidateRoots {
		if err := k.CandidateRoots.Set(ctx, collections.Join4(r.DistributionType, r.Day, r.Round, r.Root), r); err != nil {
			return err
		}
	}
	for _, c := range gs.VoteCounters {
		if err := k.VoteCounters.Set(ctx, collections.Join4(c.DistributionType, c.Day, c.Round, c.Agent), c); err != nil {
			return err
		}
	}
	for _, t := range gs.RootTallies {
		if err := k.RootTallies.Set(ctx, collections.Join4(t.DistributionType, t.Day, t.Round, t.Root), t); err != nil {
			return err
		}
	}
	for _, r := range gs.Tallies {
		if err := k.Tallies.Set(ctx, collections.Join3(r.DistributionType, r.Day, r.Round), r); err != nil {
			return err
		}
	}
	for _, r := range gs.DistributionRounds {
		if err := k.DistributionRounds.Set(ctx, collections.Join3(r.DistributionType, r.Day, r.Round), r); err != nil {
			return err
		}
	}
	for _, c := range gs.DistributionClaims {
		if err := k.DistributionClaims.Set(ctx, collections.Join(c.DistributionType, c.Day), c); err != nil {
			return err
		}
	}
	for _, p := range gs.DistributionPruning {
		if err := k.DistributionPruning.Set(ctx, collections.Join(p.DistributionType, p.Day), p); err != nil {
			return err
		}
	}
	if err := k.initClaimChunks(ctx, gs); err != nil {
		return err
	}
	if err := k.ChallengeSeq.Set(ctx, gs.ChallengeSeq); err != nil {
		return err
	}
	if err := k.initChallenges(ctx, gs); err != nil {
		return err
	}
	if err := k.runStartupChecks(ctx, true); err != nil {
		return err
	}
	if _, _, err := k.addTypeRecords(ctx); err != nil {
		return err
	}
	// Stored now, so that no other module can store an ordinary account at
	// the address first (security audit, finding 1).
	k.bonds.Account.GetModuleAccount(ctx, types.ModuleName)
	return nil
}

// checkStoredModuleAccount refuses, with ErrMinterUnavailable, an account
// stored at the module address that is not this module's account: claims
// would fail on it (checkMinter), and filing a challenge would fail in the
// bank keeper, which panics loading a module account that is not one. An
// ordinary account can be stored there by any module that creates an
// account at an address a message names, before the module account is
// stored. With none stored it returns nil; InitGenesis then stores it with
// the app's permissions, which NewKeeper checked give Minter. A stored
// module account is accepted whatever its permissions, as before: a claim
// checks Minter on it (checkMinter) and a burn checks Burner
// (checkSlashDestination). It reads the account and writes nothing.
func (k Keeper) checkStoredModuleAccount(ctx context.Context) error {
	addr := k.moduleAddress(types.ModuleName)
	stored := k.bonds.Account.GetAccount(ctx, addr)
	if stored == nil {
		return nil
	}
	macc, ok := stored.(sdk.ModuleAccountI)
	if !ok || macc.GetName() != types.ModuleName {
		return types.ErrMinterUnavailable.Wrapf("the account stored at the %s module address %s is not the %s module account but a %T: "+
			"rewrite it as the module account (as an upgrade handler can) before starting the module", types.ModuleName, addr, types.ModuleName, stored)
	}
	return nil
}

// setUpBondAccount stores the bond account, distro_bonds, with the app's
// permissions (D-226). Anyone can send coins to its address before it is
// stored, which stores an ordinary account there, and the bank keeper panics
// loading a module account that is not one. So an account stored there
// that is not the bond account, of any type, a vesting account included, is
// replaced by the bond account with the same address, account number and
// sequence. Its balance is the bank module's, by address, so the bond
// account holds it as it stands: a vesting account's locked coins become
// the bond account's ordinary balance. It never fails, so it cannot stop a
// genesis or an upgrade. It reads the stored account first, so the account
// keeper's GetModuleAccount, which panics on such an account, is called
// only when nothing is stored.
func (k Keeper) setUpBondAccount(ctx context.Context) {
	addr, perms := k.bonds.Account.GetModuleAddressAndPermissions(types.BondAccountName)
	stored := k.bonds.Account.GetAccount(ctx, addr)
	if stored == nil {
		k.bonds.Account.GetModuleAccount(ctx, types.BondAccountName)
		return
	}
	if macc, ok := stored.(sdk.ModuleAccountI); ok && macc.GetName() == types.BondAccountName {
		return
	}
	k.bonds.Account.SetAccount(ctx, authtypes.NewModuleAccount(
		authtypes.NewBaseAccount(addr, nil, stored.GetAccountNumber(), stored.GetSequence()), types.BondAccountName, perms...))
	k.logger.Info("turned the account stored at the bond account's address into the bond account",
		"module_account", types.BondAccountName, "address", addr.String(), "was", fmt.Sprintf("%T", stored),
		"account_number", stored.GetAccountNumber())
}

// ExportGenesis exports the state.
func (k Keeper) ExportGenesis(ctx context.Context) (*types.GenesisState, error) {
	gs := types.DefaultGenesis()
	var err error
	if gs.Params, err = k.GetParams(ctx); err != nil {
		return nil, err
	}
	if gs.ModuleTotals, err = k.GetModuleTotals(ctx); err != nil {
		return nil, err
	}
	if gs.Grants, err = k.Grants.Export(ctx); err != nil {
		return nil, err
	}
	if gs.TrustedOperators, err = k.trustedOperators(ctx); err != nil {
		return nil, err
	}
	if gs.TrustedOperators == nil {
		gs.TrustedOperators = []string{}
	}
	if gs.DistributionTypes, err = values(ctx, k.DistributionTypes); err != nil {
		return nil, err
	}
	if gs.Snapshots, err = values(ctx, k.Snapshots); err != nil {
		return nil, err
	}
	if gs.Distributions, err = values(ctx, k.Distributions); err != nil {
		return nil, err
	}
	if gs.VotingAgents, err = values(ctx, k.VotingAgents); err != nil {
		return nil, err
	}
	if err := k.AgentChangeCounters.Walk(ctx, nil, func(operator string, c types.DailyCounter) (bool, error) {
		gs.AgentChangeCounters = append(gs.AgentChangeCounters, types.AgentChangeCounter{Operator: operator, Counter: c})
		return false, nil
	}); err != nil {
		return nil, err
	}
	if gs.Votes, err = values(ctx, k.Votes); err != nil {
		return nil, err
	}
	if gs.CandidateRoots, err = values(ctx, k.CandidateRoots); err != nil {
		return nil, err
	}
	if gs.VoteCounters, err = values(ctx, k.VoteCounters); err != nil {
		return nil, err
	}
	if gs.RootTallies, err = values(ctx, k.RootTallies); err != nil {
		return nil, err
	}
	if gs.Tallies, err = values(ctx, k.Tallies); err != nil {
		return nil, err
	}
	if gs.DistributionRounds, err = values(ctx, k.DistributionRounds); err != nil {
		return nil, err
	}
	if gs.DistributionClaims, err = values(ctx, k.DistributionClaims); err != nil {
		return nil, err
	}
	if gs.DistributionPruning, err = values(ctx, k.DistributionPruning); err != nil {
		return nil, err
	}
	if gs.ChallengeSeq, err = k.ChallengeSeq.Peek(ctx); err != nil {
		return nil, err
	}
	if gs.Challenges, err = values(ctx, k.Challenges); err != nil {
		return nil, err
	}
	if gs.ChallengeSupporters, err = values(ctx, k.ChallengeSupporters); err != nil {
		return nil, err
	}
	if gs.ClaimChunks, err = values(ctx, k.ClaimChunks); err != nil {
		return nil, err
	}
	return gs, nil
}

// initClaimChunks imports the claim chunks and rebuilds ClaimChunksToPrune,
// which is not exported: every CLOSED date with a claim chunk whose chunks
// may be pruned (types.ClaimChunksPrunable, D-188), as closing adds it and
// pruning leaves it until none is left. Genesis validation has checked that
// every CLOSED date has every reward and its whole total paid, so a date
// whose chunks closing would have kept is never imported.
func (k Keeper) initClaimChunks(ctx context.Context, gs *types.GenesisState) error {
	type dateKey struct {
		typ string
		day uint32
	}
	claims := make(map[dateKey]*types.DistributionClaims, len(gs.DistributionClaims))
	for i := range gs.DistributionClaims {
		c := &gs.DistributionClaims[i]
		claims[dateKey{c.DistributionType, c.Day}] = c
	}
	closed := map[dateKey]bool{}
	for _, d := range gs.Distributions {
		key := dateKey{d.DistributionType, d.Day}
		if types.ClaimChunksPrunable(d, claims[key]) {
			closed[key] = true
		}
	}
	for _, c := range gs.ClaimChunks {
		if err := k.ClaimChunks.Set(ctx, collections.Join3(c.DistributionType, c.Day, c.Chunk), c); err != nil {
			return err
		}
		// Added once, with the date's first chunk.
		if key := (dateKey{c.DistributionType, c.Day}); closed[key] {
			if err := k.ClaimChunksToPrune.Set(ctx, collections.Join(c.DistributionType, c.Day)); err != nil {
				return err
			}
			delete(closed, key)
		}
	}
	return nil
}

// initChallenges imports the challenges, with their index, which is not
// exported, and their supports. The slash destination must be one this app
// can send to (checkSlashDestination), and the bond account, distro_bonds,
// must hold at least the bonds of the OPEN and UNDER_REVIEW challenges,
// denomination by denomination: bank's genesis runs first. The bond is held
// in the bond account and nowhere else, so nothing else records it.
func (k Keeper) initChallenges(ctx context.Context, gs *types.GenesisState) error {
	if err := k.checkSlashDestination(ctx, gs.Params.Challenges.Slashing); err != nil {
		return err
	}
	held := sdk.NewCoins()
	for _, c := range gs.Challenges {
		if err := k.setChallenge(ctx, c); err != nil {
			return err
		}
		if types.IsUnresolved(c.Status) {
			held = held.Add(c.Bond)
		}
	}
	for _, s := range gs.ChallengeSupporters {
		if err := k.ChallengeSupporters.Set(ctx, collections.Join(s.ChallengeId, s.Address), s); err != nil {
			return err
		}
	}
	return k.checkBondsHeld(ctx, held)
}

// checkBondsHeld fails unless the bond account, distro_bonds, holds at
// least held (D-226). It may hold more: coins can be sent to its address
// before the account is stored. What the distro account holds never counts.
func (k Keeper) checkBondsHeld(ctx context.Context, held sdk.Coins) error {
	balance := k.bonds.Bank.GetAllBalances(ctx, k.moduleAddress(types.BondAccountName))
	if !balance.IsAllGTE(held) {
		return types.ErrRecordMismatch.Wrapf("the %s module account holds %s, less than the bonds of the open challenges, %s",
			types.BondAccountName, balance, held)
	}
	return nil
}

// values returns every value of a map in key order.
func values[K, V any](ctx context.Context, m interface {
	Walk(context.Context, collections.Ranger[K], func(K, V) (bool, error)) error
},
) ([]V, error) {
	out := []V{}
	err := m.Walk(ctx, nil, func(_ K, v V) (bool, error) {
		out = append(out, v)
		return false, nil
	})
	return out, err
}
