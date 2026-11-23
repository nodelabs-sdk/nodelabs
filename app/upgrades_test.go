package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"cosmossdk.io/math"

	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	licensekeeper "github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	licensetestutil "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// upgradeState is license state as a binary without the voting
// configuration left it: both counted types, one active trust license, an
// owner, and no voting params or capped total. Upgrade binaries are
// represented by keepers over the same store.
func upgradeState(t *testing.T) *licensetestutil.LicenseFixture {
	t.Helper()
	f := licensetestutil.NewLicenseFixture(t)
	gen := licensetypes.DefaultGenesis()
	gen.VotingParams = nil
	gen.Params.Owner = f.Owner
	for _, id := range []string{LicenseTypeFullNode, LicenseTypeNanoNode} {
		gen.LicenseTypes = append(gen.LicenseTypes, licensetypes.LicenseType{
			Id: id, MaxSupply: math.NewInt(1000), IssuedCount: math.ZeroInt(), ActiveCount: math.ZeroInt(), RevokedCount: math.ZeroInt(),
		})
	}
	gen.LicenseTypes[0].IssuedCount, gen.LicenseTypes[0].ActiveCount = math.OneInt(), math.OneInt()
	gen.Licenses = []licensetypes.License{{Id: 1, Type: LicenseTypeFullNode, Holder: sample.AccAddress(), StartDate: "2026-01-01", Status: licensetypes.StatusActive}}
	gen.NextLicenseId = 2
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, gen))
	return f
}

func govParamsReturning(quorum, threshold, expedited string) func(context.Context) (govv1.Params, error) {
	return func(context.Context) (govv1.Params, error) {
		p := govv1.DefaultParams()
		p.Quorum, p.Threshold, p.ExpeditedThreshold = quorum, threshold, expedited
		return p, nil
	}
}

func TestFinishLicenseGovernance(t *testing.T) {
	live := govParamsReturning("0.300000000000000000", "0.450000000000000000", "0.700000000000000000")
	cases := []struct {
		name string
		// prepare returns the keeper the upgrade binary runs with, after the
		// handler's RunMigrations.
		prepare   func(t *testing.T, f *licensetestutil.LicenseFixture) licensekeeper.Keeper
		govParams func(context.Context) (govv1.Params, error)
		wantErr   string
		want      *licensetypes.VotingParams
	}{
		{
			name: "first upgrade on a configured binary copies gov's live values",
			prepare: func(t *testing.T, f *licensetestutil.LicenseFixture) licensekeeper.Keeper {
				k := f.KeeperWith(licensekeeper.WithVotingConfig(LicenseVotingConfig()))
				require.NoError(t, licensekeeper.NewMigrator(k).Migrate2to3(f.Ctx))
				return k
			},
			govParams: live,
			want:      &licensetypes.VotingParams{Quorum: "0.300000000000000000", Threshold: "0.450000000000000000", ExpeditedThreshold: "0.700000000000000000"},
		},
		{
			name: "stored voting params are never overwritten by a later upgrade",
			prepare: func(t *testing.T, f *licensetestutil.LicenseFixture) licensekeeper.Keeper {
				k := f.KeeperWith(licensekeeper.WithVotingConfig(LicenseVotingConfig()))
				require.NoError(t, licensekeeper.NewMigrator(k).Migrate2to3(f.Ctx))
				require.NoError(t, k.VotingParams.Set(f.Ctx, licensetypes.VotingParams{Quorum: "0.4", Threshold: "0.55", ExpeditedThreshold: "0.75"}))
				return k
			},
			govParams: live,
			want:      &licensetypes.VotingParams{Quorum: "0.4", Threshold: "0.55", ExpeditedThreshold: "0.75"},
		},
		{
			name: "gov quorum of zero cannot be copied: the upgrade fails",
			prepare: func(t *testing.T, f *licensetestutil.LicenseFixture) licensekeeper.Keeper {
				k := f.KeeperWith(licensekeeper.WithVotingConfig(LicenseVotingConfig()))
				require.NoError(t, licensekeeper.NewMigrator(k).Migrate2to3(f.Ctx))
				return k
			},
			govParams: govParamsReturning("0.000000000000000000", "0.5", "0.667"),
			wantErr:   "cannot be used as license voting params",
		},
		{
			name: "configuration changed without a rebuild: the guard's fingerprint check fails",
			prepare: func(t *testing.T, f *licensetestutil.LicenseFixture) licensekeeper.Keeper {
				k := f.KeeperWith(licensekeeper.WithVotingConfig(LicenseVotingConfig()))
				require.NoError(t, licensekeeper.NewMigrator(k).Migrate2to3(f.Ctx))
				changed := LicenseVotingConfig()
				changed.Cap = 3000
				return f.KeeperWith(licensekeeper.WithVotingConfig(changed))
			},
			govParams: live,
			wantErr:   "voting configuration",
		},
		{
			name: "configuration changed with RebuildCappedVotingTotal first: passes",
			prepare: func(t *testing.T, f *licensetestutil.LicenseFixture) licensekeeper.Keeper {
				k := f.KeeperWith(licensekeeper.WithVotingConfig(LicenseVotingConfig()))
				require.NoError(t, licensekeeper.NewMigrator(k).Migrate2to3(f.Ctx))
				changed := LicenseVotingConfig()
				changed.Cap = 3000
				k2 := f.KeeperWith(licensekeeper.WithVotingConfig(changed))
				require.NoError(t, k2.RebuildCappedVotingTotal(f.Ctx))
				return k2
			},
			govParams: live,
			want:      &licensetypes.VotingParams{Quorum: "0.300000000000000000", Threshold: "0.450000000000000000", ExpeditedThreshold: "0.700000000000000000"},
		},
		{
			name: "migration skipped (no capped total built): the guard fails",
			prepare: func(t *testing.T, f *licensetestutil.LicenseFixture) licensekeeper.Keeper {
				return f.KeeperWith(licensekeeper.WithVotingConfig(LicenseVotingConfig()))
			},
			govParams: live,
			wantErr:   "never built",
		},
		{
			name: "binary without a voting configuration: nothing stored, nothing checked",
			prepare: func(t *testing.T, f *licensetestutil.LicenseFixture) licensekeeper.Keeper {
				return f.Keeper
			},
			govParams: live,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := upgradeState(t)
			k := tc.prepare(t, f)
			err := finishLicenseGovernance(f.Ctx, k, tc.govParams)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			stored, err := k.HasVotingParams(f.Ctx)
			require.NoError(t, err)
			if tc.want == nil {
				require.False(t, stored)
				return
			}
			got, err := k.VotingParams.Get(f.Ctx)
			require.NoError(t, err)
			require.Equal(t, *tc.want, got)
			require.NoError(t, k.CheckInvariants(f.Ctx))
		})
	}
}
