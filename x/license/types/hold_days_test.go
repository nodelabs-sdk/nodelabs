package types_test

import (
	"testing"

	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

// TestHoldDayFromStart: the start day plus hold_days, refused for no hold
// period, a period above MaxHoldDays, a start before 1970-01-01 or not a
// canonical date, and a result after MaxHoldDay.
func TestHoldDayFromStart(t *testing.T) {
	day, err := types.HoldDayFromStart("2026-12-01", 90)
	require.NoError(t, err)
	require.Equal(t, uint32(20788+90), day)
	day, err = types.HoldDayFromStart("1970-01-01", 1)
	require.NoError(t, err)
	require.Equal(t, uint32(1), day)
	last := types.HoldDate(types.MaxHoldDay - types.MaxHoldDays)
	day, err = types.HoldDayFromStart(last, types.MaxHoldDays)
	require.NoError(t, err)
	require.Equal(t, types.MaxHoldDay, day)

	for _, c := range []struct {
		start string
		days  uint32
		err   error
	}{
		{"2026-12-01", 0, types.ErrInvalidHoldDays},
		{"2026-12-01", types.MaxHoldDays + 1, types.ErrInvalidHoldDays},
		{"1969-12-31", 90, types.ErrInvalidHoldDate},
		{"2026-1-01", 90, types.ErrInvalidHoldDate},
		{"", 90, types.ErrInvalidHoldDate},
		{types.HoldDate(types.MaxHoldDay - types.MaxHoldDays + 1), types.MaxHoldDays, types.ErrInvalidHoldDate},
	} {
		_, err := types.HoldDayFromStart(c.start, c.days)
		require.ErrorIs(t, err, c.err, "%q + %d", c.start, c.days)
	}
}

// TestHoldDaysValidation: hold_days above MaxHoldDays is refused by
// MsgCreateLicenseType's checks and by genesis validation, which accepts an
// unreleased hold dated far in the future.
func TestHoldDaysValidation(t *testing.T) {
	owner := sample.AccAddress()
	msg := types.MsgCreateLicenseType{Creator: owner, Id: "node", MaxSupply: math.ZeroInt(), HoldDays: types.MaxHoldDays}
	require.NoError(t, msg.ValidateBasic())
	msg.HoldDays++
	require.ErrorIs(t, msg.ValidateBasic(), types.ErrInvalidHoldDays)

	holder := sample.AccAddress()
	gs := types.GenesisState{
		LicenseTypes:  []types.LicenseType{{Id: "node", MaxSupply: math.ZeroInt(), IssuedCount: math.NewInt(1), ActiveCount: math.NewInt(1), RevokedCount: math.ZeroInt(), HoldDays: types.MaxHoldDays}},
		Licenses:      []types.License{{Id: 1, Type: "node", Holder: holder, StartDate: "2026-12-01", Status: types.StatusActive, HoldDay: 20788 + types.MaxHoldDays}},
		LicenseHolds:  []types.LicenseHold{{Holder: holder, LicenseTypeId: "node", HoldDay: 20788 + types.MaxHoldDays, Count: 1}},
		NextLicenseId: 2,
		VoteSettings:  types.VoteSettings{Weights: []types.LicenseTypeVoteWeight{}},
	}
	require.NoError(t, gs.Validate())
	gs.LicenseTypes[0].HoldDays = types.MaxHoldDays + 1
	require.ErrorIs(t, gs.Validate(), types.ErrInvalidHoldDays)
}
