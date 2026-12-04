package keeper_test

import (
	"encoding/hex"
	"testing"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"

	"github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// v040alpha2Settings is a network.v1.Params record as the v0.4.0-alpha.2
// binary encoded it (captured from that release's generated code):
// non-default values in every field, including the three caps in fields 8 to
// 10 (max_gasless_gas 1,234,567, max_gasless_msgs 7, max_gasless_tx_bytes
// 31,337), which version 3 no longer has.
const v040alpha2Settings = "08071015180b200d2a0408c0f40730113a0d0a0561746573741204343230304087ad4b480750e9f4015a2d636f736d6f73313064303779323635676d6d757674347a30773961773838306a6e73723730306a367a6e396b6e"

// v040alpha2Kept is what version 3 keeps of v040alpha2Settings: fields 1 to 7
// and 11.
func v040alpha2Kept() types.Params {
	return types.Params{
		ActivationLimitMultiplier: 7,
		SpamLimitMultiplier:       21,
		MaxActivationKeys:         11,
		RecentKeyLimit:            13,
		RecentKeyWindow:           36 * time.Hour,
		StatusDailyLimit:          17,
		DeauthorizeFee:            sdk.NewCoins(sdk.NewInt64Coin("atest", 4200)),
		Owner:                     "cosmos10d07y265gmmuvt4z0w9aw880jnsr700j6zn9kn",
	}
}

// TestReleaseSettingsCarryTheCaps: the captured record really holds fields 8
// to 10 with the values above, so the migration test below starts from them.
func TestReleaseSettingsCarryTheCaps(t *testing.T) {
	bz, err := hex.DecodeString(v040alpha2Settings)
	require.NoError(t, err)
	caps := map[protowire.Number]uint64{}
	for len(bz) > 0 {
		num, typ, n := protowire.ConsumeTag(bz)
		require.GreaterOrEqual(t, n, 0)
		bz = bz[n:]
		if num >= 8 && num <= 10 {
			require.Equal(t, protowire.VarintType, typ)
			v, n := protowire.ConsumeVarint(bz)
			require.GreaterOrEqual(t, n, 0)
			caps[num] = v
			bz = bz[n:]
			continue
		}
		n = protowire.ConsumeFieldValue(num, typ, bz)
		require.GreaterOrEqual(t, n, 0)
		bz = bz[n:]
	}
	require.Equal(t, map[protowire.Number]uint64{8: 1_234_567, 9: 7, 10: 31_337}, caps)
}

// TestMigrate2to3 starts from settings stored as v0.4.0-alpha.2 stored them,
// with non-default caps. Migrate2to3 removes the caps and leaves every other
// field as it was.
func TestMigrate2to3(t *testing.T) {
	f, _ := setup(t)
	store := f.Keeper.StoreService().OpenKVStore(f.Ctx)
	raw, err := hex.DecodeString(v040alpha2Settings)
	require.NoError(t, err)
	require.NoError(t, store.Set(types.ParamsPrefix, raw))

	require.NoError(t, keeper.NewMigrator(f.Keeper).Migrate2to3(f.Ctx))

	got, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, v040alpha2Kept(), got)
	require.NoError(t, got.Validate())

	// The stored record is exactly the version 3 encoding: fields 8 to 10
	// are gone, nothing else changed.
	stored, err := store.Get(types.ParamsPrefix)
	require.NoError(t, err)
	kept := v040alpha2Kept()
	want, err := kept.Marshal()
	require.NoError(t, err)
	require.Equal(t, want, stored)
	require.Less(t, len(stored), len(raw))
}
