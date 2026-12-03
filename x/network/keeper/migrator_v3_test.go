package keeper_test

import (
	"encoding/hex"
	"testing"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/network/keeper"
	v2 "github.com/nodelabs-sdk/nodelabs/x/network/migrations/v2"
	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// v040alpha2Settings is the network.v1.Params record below as the
// v0.4.0-alpha.2 binary encoded it (captured from that release's generated
// code): non-default values in every field, including the three caps.
const v040alpha2Settings = "08071015180b200d2a0408c0f40730113a0d0a0561746573741204343230304087ad4b480750e9f4015a2d636f736d6f73313064303779323635676d6d757674347a30773961773838306a6e73723730306a367a6e396b6e"

// v040alpha2Defaults is that release's DefaultParams() as it encoded them.
const v040alpha2Defaults = "080310091805200a2a040880a305300a40e0a712480a50d08603"

func v2Settings() v2.Params {
	return v2.Params{
		Kept: types.Params{
			ActivationLimitMultiplier: 7,
			SpamLimitMultiplier:       21,
			MaxActivationKeys:         11,
			RecentKeyLimit:            13,
			RecentKeyWindow:           36 * time.Hour,
			StatusDailyLimit:          17,
			DeauthorizeFee:            sdk.NewCoins(sdk.NewInt64Coin("atest", 4200)),
			Owner:                     "cosmos10d07y265gmmuvt4z0w9aw880jnsr700j6zn9kn",
		},
		MaxGaslessGas:     1_234_567,
		MaxGaslessMsgs:    7,
		MaxGaslessTxBytes: 31_337,
	}
}

func TestV2ParamsMatchesReleaseEncoding(t *testing.T) {
	bz, err := v2Settings().Marshal()
	require.NoError(t, err)
	require.Equal(t, v040alpha2Settings, hex.EncodeToString(bz))

	var decoded v2.Params
	require.NoError(t, decoded.Unmarshal(bz))
	require.Equal(t, v2Settings(), decoded)

	defaults := v2.Params{Kept: types.DefaultParams(), MaxGaslessGas: 300_000, MaxGaslessMsgs: 10, MaxGaslessTxBytes: 50_000}
	bz, err = defaults.Marshal()
	require.NoError(t, err)
	require.Equal(t, v040alpha2Defaults, hex.EncodeToString(bz))
}

func TestV2ParamsRejectsWrongWireType(t *testing.T) {
	// Field 8 as a length-delimited value.
	var p v2.Params
	require.ErrorContains(t, p.Unmarshal([]byte{0x42, 0x01, 0x00}), "wire type")
	// A truncated varint.
	require.Error(t, p.Unmarshal([]byte{0x40, 0x80}))
}

// TestMigrate2to3 starts from settings stored as v0.4.0-alpha.2 stored them,
// with non-default caps. LegacyFeeExemptCaps reads the caps; Migrate2to3
// removes them and leaves every other field as it was; afterwards
// LegacyFeeExemptCaps fails rather than returning zeros.
func TestMigrate2to3(t *testing.T) {
	f, _ := setup(t)
	store := f.Keeper.StoreService().OpenKVStore(f.Ctx)
	raw, err := hex.DecodeString(v040alpha2Settings)
	require.NoError(t, err)
	require.NoError(t, store.Set(types.ParamsPrefix, raw))

	gas, msgs, size, err := f.Keeper.LegacyFeeExemptCaps(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, [3]uint64{1_234_567, 7, 31_337}, [3]uint64{gas, msgs, size})

	require.NoError(t, keeper.NewMigrator(f.Keeper).Migrate2to3(f.Ctx))

	got, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, v2Settings().Kept, got)
	require.NoError(t, got.Validate())

	// The stored record is exactly the version 3 encoding: fields 8 to 10
	// are gone, nothing else changed.
	stored, err := store.Get(types.ParamsPrefix)
	require.NoError(t, err)
	kept := v2Settings().Kept
	want, err := kept.Marshal()
	require.NoError(t, err)
	require.Equal(t, want, stored)

	_, _, _, err = f.Keeper.LegacyFeeExemptCaps(f.Ctx)
	require.ErrorContains(t, err, "hold no fee-exempt caps")
}

func TestLegacyFeeExemptCapsFailures(t *testing.T) {
	f, _ := setup(t)
	store := f.Keeper.StoreService().OpenKVStore(f.Ctx)

	// Version 3 settings carry no caps.
	_, _, _, err := f.Keeper.LegacyFeeExemptCaps(f.Ctx)
	require.ErrorContains(t, err, "hold no fee-exempt caps")

	// One cap zero is as bad as all three.
	partial := v2Settings()
	partial.MaxGaslessMsgs = 0
	bz, err := partial.Marshal()
	require.NoError(t, err)
	require.NoError(t, store.Set(types.ParamsPrefix, bz))
	_, _, _, err = f.Keeper.LegacyFeeExemptCaps(f.Ctx)
	require.ErrorContains(t, err, "max_gasless_msgs 0")

	// No settings at all.
	require.NoError(t, store.Delete(types.ParamsPrefix))
	_, _, _, err = f.Keeper.LegacyFeeExemptCaps(f.Ctx)
	require.ErrorContains(t, err, "no stored settings")
}
