package keeper

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Migrator handles in-place store migrations for the license module.
type Migrator struct {
	keeper Keeper
}

func NewMigrator(k Keeper) Migrator {
	return Migrator{keeper: k}
}

// Migrate1to2 backfills ActiveLicenseCounts from the ActiveLicensesByHolder
// index. The counts were introduced in v2 so CountActiveLicenses no longer
// walks a holder's licenses.
func (m Migrator) Migrate1to2(ctx sdk.Context) error {
	return m.keeper.RebuildActiveLicenseCounts(ctx)
}

// Migrate2to3 introduces the license vote settings, each holder's vote weight
// and the capped total. A version 2 store has no vote settings, so no license
// carries weight and there is nothing to compute: the rebuild reads no counts,
// stores no holder weights and sets the capped total to zero. Every version 2
// record (params, license types, licenses, indexes, counts, grants) is left
// as it is; none of their encodings changed.
func (m Migrator) Migrate2to3(ctx sdk.Context) error {
	return m.keeper.RebuildVoteWeights(ctx)
}

// Migrate3to4 introduces license holds. A version 3 store has none: no
// license was issued under a hold, so every license reads with hold day 0 (the
// new field's zero value, meaning no hold), and the holds and the unreleased
// index start empty. There is nothing to compute or rewrite.
func (m Migrator) Migrate3to4(_ sdk.Context) error {
	return nil
}
