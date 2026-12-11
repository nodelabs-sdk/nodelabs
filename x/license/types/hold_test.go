package types_test

import (
	"strings"
	"testing"
	"time"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

func TestHoldDayOf(t *testing.T) {
	for _, c := range []struct {
		t    time.Time
		want uint32
	}{
		{time.Unix(86400, 0), 1},
		{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 20788},
		{time.Date(2026, 12, 1, 23, 59, 59, 999, time.UTC), 20788},
		// The UTC day, whatever the time's location.
		{time.Date(2026, 12, 1, 20, 0, 0, 0, time.FixedZone("UTC-5", -5*3600)), 20789},
	} {
		got, err := types.HoldDayOf(c.t)
		require.NoError(t, err, c.t)
		require.Equal(t, c.want, got, c.t)
	}
	last, err := types.HoldDayOf(time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC))
	require.NoError(t, err)
	require.Equal(t, types.MaxHoldDay, last)
	for _, bad := range []time.Time{{}, time.Unix(0, 0), time.Unix(86399, 0), time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), time.Unix((1<<32)*86400, 0)} {
		_, err := types.HoldDayOf(bad)
		require.ErrorIs(t, err, types.ErrInvalidHoldDate, bad)
	}
}

func TestMsgReleaseLicenseHoldValidateBasic(t *testing.T) {
	releaser, holder := sample.AccAddress(), sample.AccAddress()
	ok := types.MsgReleaseLicenseHold{Releaser: releaser, Holder: holder, LicenseTypeId: "node", HoldDate: "2026-12-01", ExpectedCount: 1}
	require.NoError(t, ok.ValidateBasic())
	first := ok
	first.HoldDate = "1970-01-02"
	require.NoError(t, first.ValidateBasic())

	for name, c := range map[string]struct {
		mut  func(m *types.MsgReleaseLicenseHold)
		want *errorsmod.Error
	}{
		"bad releaser":         {func(m *types.MsgReleaseLicenseHold) { m.Releaser = "bad" }, types.ErrInvalidSigner},
		"bad holder":           {func(m *types.MsgReleaseLicenseHold) { m.Holder = "bad" }, types.ErrEmptyHolder},
		"non-canonical holder": {func(m *types.MsgReleaseLicenseHold) { m.Holder = strings.ToUpper(holder) }, types.ErrEmptyHolder},
		"empty type":           {func(m *types.MsgReleaseLicenseHold) { m.LicenseTypeId = "" }, types.ErrEmptyLicenseTypeID},
		"empty date":           {func(m *types.MsgReleaseLicenseHold) { m.HoldDate = "" }, types.ErrInvalidHoldDate},
		"day number":           {func(m *types.MsgReleaseLicenseHold) { m.HoldDate = "20788" }, types.ErrInvalidHoldDate},
		"unpadded day":         {func(m *types.MsgReleaseLicenseHold) { m.HoldDate = "2026-12-1" }, types.ErrInvalidHoldDate},
		"no such day":          {func(m *types.MsgReleaseLicenseHold) { m.HoldDate = "2026-02-29" }, types.ErrInvalidHoldDate},
		"epoch day (no hold)":  {func(m *types.MsgReleaseLicenseHold) { m.HoldDate = "1970-01-01" }, types.ErrInvalidHoldDate},
		"before epoch":         {func(m *types.MsgReleaseLicenseHold) { m.HoldDate = "1969-12-31" }, types.ErrInvalidHoldDate},
		"zero expected count":  {func(m *types.MsgReleaseLicenseHold) { m.ExpectedCount = 0 }, types.ErrInvalidCount},
	} {
		m := ok
		c.mut(&m)
		err := m.ValidateBasic()
		require.ErrorIs(t, err, c.want, name)
		codespace, code, _ := errorsmod.ABCIInfo(err, false)
		require.Equal(t, types.ModuleName, codespace, name)
		require.Equal(t, c.want.ABCICode(), code, name)
	}
}

// holdGenesis is a valid genesis with a released hold (two licenses, one
// revoked) and an unreleased one (one license), plus one unheld license.
func holdGenesis(a, b, releaser string) types.GenesisState {
	gs := *types.DefaultGenesis()
	gs.LicenseTypes = []types.LicenseType{
		{Id: "node", MaxSupply: math.ZeroInt(), IssuedCount: math.NewInt(4), ActiveCount: math.NewInt(3), RevokedCount: math.NewInt(1)},
	}
	gs.Licenses = []types.License{
		{Id: 1, Type: "node", Holder: a, StartDate: "2026-01-01", EndDate: "2026-12-02", Status: types.StatusRevoked, HoldDay: 20788},
		{Id: 2, Type: "node", Holder: a, StartDate: "2026-01-01", Status: types.StatusActive, HoldDay: 20788},
		{Id: 3, Type: "node", Holder: b, StartDate: "2026-01-01", Status: types.StatusActive, HoldDay: 20789},
		{Id: 4, Type: "node", Holder: b, StartDate: "2026-01-01", Status: types.StatusActive},
	}
	gs.NextLicenseId = 5
	gs.LicenseHolds = []types.LicenseHold{
		{Holder: a, LicenseTypeId: "node", HoldDay: 20788, Count: 2, Released: true, ReleasedHeight: 7, ReleasedUnixTime: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC).Unix(), ReleasedBy: releaser},
		{Holder: b, LicenseTypeId: "node", HoldDay: 20789, Count: 1},
	}
	return gs
}

func TestGenesisValidateHolds(t *testing.T) {
	a, b, releaser := sample.AccAddress(), sample.AccAddress(), sample.AccAddress()
	good := holdGenesis(a, b, releaser)
	require.NoError(t, good.Validate())
	// Released at the first second of its own hold day: allowed.
	early := holdGenesis(a, b, releaser)
	early.LicenseHolds[0].ReleasedUnixTime = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix()
	require.NoError(t, early.Validate())
	// The last day with a date: allowed. A release on it is anchored at its
	// start, which the int64 widening computes without overflow.
	last := holdGenesis(a, b, releaser)
	last.LicenseHolds[0].HoldDay, last.Licenses[0].HoldDay, last.Licenses[1].HoldDay = types.MaxHoldDay, types.MaxHoldDay, types.MaxHoldDay
	last.LicenseHolds[0].ReleasedUnixTime = int64(types.MaxHoldDay) * 86400
	require.NoError(t, last.Validate())
	last.LicenseHolds[0].ReleasedUnixTime--
	require.ErrorContains(t, last.Validate(), "before the start of its hold date 9999-12-31")

	cases := []struct {
		name string
		mut  func(gs *types.GenesisState)
		want string
	}{
		{"count too low", func(gs *types.GenesisState) { gs.LicenseHolds[0].Count = 1 }, "count 1 does not match 2"},
		{"zero count", func(gs *types.GenesisState) {
			gs.LicenseHolds[1].Count = 0
		}, "at least one license"},
		{"hold missing", func(gs *types.GenesisState) { gs.LicenseHolds = gs.LicenseHolds[:1] }, "missing from genesis"},
		{"license names another day", func(gs *types.GenesisState) { gs.Licenses[3].HoldDay = 20800 }, "missing from genesis"},
		{"hold with no licenses", func(gs *types.GenesisState) {
			gs.LicenseHolds = append(gs.LicenseHolds, types.LicenseHold{Holder: b, LicenseTypeId: "node", HoldDay: 20900, Count: 1})
		}, "does not match 0"},
		{"duplicate", func(gs *types.GenesisState) { gs.LicenseHolds = append(gs.LicenseHolds, gs.LicenseHolds[1]) }, "duplicate hold"},
		{"unknown type", func(gs *types.GenesisState) { gs.LicenseHolds[1].LicenseTypeId = "other" }, "not declared"},
		{"zero day", func(gs *types.GenesisState) { gs.LicenseHolds[1].HoldDay = 0 }, "hold_day must be at least 1"},
		{"non-canonical holder", func(gs *types.GenesisState) { gs.LicenseHolds[1].Holder = strings.ToUpper(b) }, "holder"},
		{"released without height", func(gs *types.GenesisState) { gs.LicenseHolds[0].ReleasedHeight = 0 }, "released_height 0"},
		{"released without time", func(gs *types.GenesisState) { gs.LicenseHolds[0].ReleasedUnixTime = 0 }, "released_unix_time 0"},
		// Released one second before 2026-12-01 began, the hold's own day.
		{"released before its hold day", func(gs *types.GenesisState) {
			gs.LicenseHolds[0].ReleasedUnixTime = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix() - 1
		}, "before the start of its hold date 2026-12-01"},
		{"day past 9999-12-31", func(gs *types.GenesisState) {
			gs.LicenseHolds[1].HoldDay = types.MaxHoldDay + 1
			gs.Licenses[2].HoldDay = types.MaxHoldDay + 1
		}, "is after 2932896 (9999-12-31)"},
		{"released without releaser", func(gs *types.GenesisState) { gs.LicenseHolds[0].ReleasedBy = "" }, "released_by"},
		{"unreleased with a height", func(gs *types.GenesisState) { gs.LicenseHolds[1].ReleasedHeight = 3 }, "carries release fields"},
		{"unreleased with a releaser", func(gs *types.GenesisState) { gs.LicenseHolds[1].ReleasedBy = releaser }, "carries release fields"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gs := holdGenesis(a, b, releaser)
			c.mut(&gs)
			err := gs.Validate()
			require.Error(t, err)
			require.Contains(t, err.Error(), c.want)
		})
	}
}
