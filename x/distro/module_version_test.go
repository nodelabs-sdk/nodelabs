package distro

import (
	"testing"

	"github.com/stretchr/testify/require"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	"github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// An app that sets nothing gets ConsensusVersion, 1, as before the offset
// existed; an offset is added to it.
func TestConsensusVersionOffset(t *testing.T) {
	require.Equal(t, uint64(1), uint64(ConsensusVersion))
	am := NewAppModule(nil, keeper.Keeper{})
	require.Equal(t, uint64(1), am.ConsensusVersion())
	require.Equal(t, uint64(3), am.WithConsensusVersionOffset(2).ConsensusVersion())
	require.Equal(t, uint64(1), am.WithConsensusVersionOffset(0).ConsensusVersion())
	// depinject's ProvideModule sets it from the optional input: the zero
	// value when the app supplies none.
	var in ModuleInputs
	require.Equal(t, ConsensusVersionOffset(0), in.ConsensusVersionOffset)
}

// recordingConfigurator records the migrations registered with it.
type recordingConfigurator struct {
	module.Configurator
	registered map[string][]uint64
}

func (c *recordingConfigurator) RegisterMigration(moduleName string, fromVersion uint64, _ module.MigrationHandler) error {
	c.registered[moduleName] = append(c.registered[moduleName], fromVersion)
	return nil
}

// A migration of the module's own versions 1 to 2 is registered from 1 with
// no offset, and from 3 (so it runs as 3 to 4) with an offset of 2. No
// migration is registered today.
func TestMigrationsRegisterWithTheOffset(t *testing.T) {
	require.Empty(t, migrations, "version 1 has no migrations")

	prev := migrations
	t.Cleanup(func() { migrations = prev })
	ran := false
	migrations = []migration{{From: 1, Handler: func(AppModule) module.MigrationHandler {
		return func(sdk.Context) error { ran = true; return nil }
	}}}

	for _, c := range []struct {
		offset ConsensusVersionOffset
		want   uint64
	}{{0, 1}, {2, 3}} {
		cfg := &recordingConfigurator{registered: map[string][]uint64{}}
		am := NewAppModule(nil, keeper.Keeper{}).WithConsensusVersionOffset(c.offset)
		require.NoError(t, am.registerMigrations(cfg))
		require.Equal(t, map[string][]uint64{types.ModuleName: {c.want}}, cfg.registered, "offset %d", c.offset)
	}
	require.False(t, ran)
}
