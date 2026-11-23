package keeper_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"cosmossdk.io/math"

	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

	"github.com/nodelabs-sdk/nodelabs/x/license/keeper"
	keepertest "github.com/nodelabs-sdk/nodelabs/x/license/testutil/keeper"
	"github.com/nodelabs-sdk/nodelabs/x/license/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/license/types"
)

func vp(q, t, et string) types.VotingParams {
	return types.VotingParams{Quorum: q, Threshold: t, ExpeditedThreshold: et}
}

func TestVotingParamsValidate(t *testing.T) {
	cases := []struct {
		name    string
		params  types.VotingParams
		wantErr string
	}{
		{"defaults", types.DefaultVotingParams(), ""},
		{"all at 1 except threshold", vp("1", "0.9", "1"), ""},
		{"smallest positive", vp("0.000000000000000001", "0.000000000000000001", "0.000000000000000002"), ""},
		{"zero quorum", vp("0", "0.5", "0.667"), "quorum"},
		{"zero threshold", vp("0.334", "0", "0.667"), "threshold"},
		{"zero expedited threshold", vp("0.334", "0.5", "0"), "expedited_threshold"},
		{"negative quorum", vp("-0.1", "0.5", "0.667"), "quorum"},
		{"quorum above 1", vp("1.000000000000000001", "0.5", "0.667"), "at most 1"},
		{"threshold above 1", vp("0.334", "1.1", "0.667"), "at most 1"},
		{"expedited above 1", vp("0.334", "0.5", "2"), "at most 1"},
		{"expedited equal to threshold", vp("0.334", "0.5", "0.5"), "greater than threshold"},
		{"expedited below threshold", vp("0.334", "0.6", "0.5"), "greater than threshold"},
		{"unparsable", vp("abc", "0.5", "0.667"), "invalid quorum"},
		{"empty", vp("", "", ""), "invalid quorum"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.params.Validate()
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestUpdateVotingParams(t *testing.T) {
	newParams := vp("0.4", "0.55", "0.75")
	cases := []struct {
		name    string
		signer  func(f *keepertest.LicenseFixture) string
		params  types.VotingParams
		wantErr error
		errText string
	}{
		{"authority", func(f *keepertest.LicenseFixture) string { return f.Authority }, newParams, nil, ""},
		{"module owner is not enough", func(f *keepertest.LicenseFixture) string { return f.Owner }, newParams, govtypes.ErrInvalidSigner, ""},
		{"stranger", func(*keepertest.LicenseFixture) string { return sample.AccAddress() }, newParams, govtypes.ErrInvalidSigner, ""},
		{"zero value", func(f *keepertest.LicenseFixture) string { return f.Authority }, vp("0", "0.5", "0.667"), nil, "quorum"},
		{"value above 1", func(f *keepertest.LicenseFixture) string { return f.Authority }, vp("0.334", "1.5", "0.667"), nil, "at most 1"},
		{"expedited not above threshold", func(f *keepertest.LicenseFixture) string { return f.Authority }, vp("0.334", "0.6", "0.6"), nil, "greater than threshold"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := keepertest.NewLicenseFixture(t)
			ms := keeper.NewMsgServerImpl(f.Keeper)
			before, err := f.Keeper.GetVotingParams(f.Ctx)
			require.NoError(t, err)

			_, err = ms.UpdateVotingParams(f.Ctx, &types.MsgUpdateVotingParams{Authority: tc.signer(f), Params: tc.params})
			got, gerr := f.Keeper.GetVotingParams(f.Ctx)
			require.NoError(t, gerr)
			switch {
			case tc.wantErr != nil:
				require.ErrorIs(t, err, tc.wantErr)
				require.Equal(t, before, got)
			case tc.errText != "":
				require.ErrorContains(t, err, tc.errText)
				require.Equal(t, before, got)
			default:
				require.NoError(t, err)
				require.Equal(t, tc.params, got)
			}

			// Whatever happened to the voting params, the owner is untouched.
			params, err := f.Keeper.GetParams(f.Ctx)
			require.NoError(t, err)
			require.Equal(t, f.Owner, params.Owner)
		})
	}
}

// TestVotingParamsAndParamsAreIndependent: a threshold change cannot touch
// the owner, and an owner change, by either path, cannot touch the
// thresholds. This is why the voting params are their own item and message.
func TestVotingParamsAndParamsAreIndependent(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	ms := keeper.NewMsgServerImpl(f.Keeper)
	custom := vp("0.4", "0.55", "0.75")
	_, err := ms.UpdateVotingParams(f.Ctx, &types.MsgUpdateVotingParams{Authority: f.Authority, Params: custom})
	require.NoError(t, err)

	// MsgUpdateParams with a blank owner clears the owner, and only the owner.
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: types.Params{}})
	require.NoError(t, err)
	got, err := f.Keeper.GetVotingParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, custom, got)

	// Setting a new owner, then transferring ownership, leaves them too.
	owner := sample.AccAddress()
	_, err = ms.UpdateParams(f.Ctx, &types.MsgUpdateParams{Authority: f.Authority, Params: types.Params{Owner: owner}})
	require.NoError(t, err)
	_, err = ms.TransferOwnership(f.Ctx, &types.MsgTransferOwnership{Owner: owner, NewOwner: sample.AccAddress()})
	require.NoError(t, err)
	got, err = f.Keeper.GetVotingParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, custom, got)

	// And a voting params change leaves the new owner.
	params, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	_, err = ms.UpdateVotingParams(f.Ctx, &types.MsgUpdateVotingParams{Authority: f.Authority, Params: types.DefaultVotingParams()})
	require.NoError(t, err)
	after, err := f.Keeper.GetParams(f.Ctx)
	require.NoError(t, err)
	require.Equal(t, params, after)
}

func sampleTally(id uint64, outcome types.LicenseTallyOutcome) types.LicenseTally {
	return types.LicenseTally{
		ProposalId: id,
		Yes:        math.LegacyMustNewDecFromStr("120.5"), Abstain: math.LegacyNewDec(10),
		No: math.LegacyNewDec(7), NoWithVeto: math.LegacyZeroDec(),
		VotedWeight: 138, EligibleWeight: 1000,
		Quorum: "0.334000000000000000", Threshold: "0.500000000000000000",
		Outcome: outcome, StakePassed: true, Height: 42,
	}
}

func TestVotingGenesisRoundTrip(t *testing.T) {
	src := keepertest.NewLicenseFixture(t)
	custom := vp("0.4", "0.55", "0.75")
	gen := types.DefaultGenesis()
	gen.VotingParams = &custom
	gen.TallyRecords = []types.LicenseTally{
		sampleTally(3, types.OutcomePassed),
		sampleTally(7, types.OutcomeQuorumNotMet),
	}
	require.NoError(t, gen.Validate())
	require.NoError(t, src.Keeper.InitGenesis(src.Ctx, gen))

	exported := src.Keeper.ExportGenesis(src.Ctx)
	require.Equal(t, &custom, exported.VotingParams)
	require.Equal(t, gen.TallyRecords, exported.TallyRecords)

	dst := keepertest.NewLicenseFixture(t)
	require.NoError(t, dst.Keeper.InitGenesis(dst.Ctx, exported))
	again := dst.Keeper.ExportGenesis(dst.Ctx)
	require.Equal(t, exported.VotingParams, again.VotingParams)
	require.Equal(t, exported.TallyRecords, again.TallyRecords)

	// The stored record is what the query serves after the tally.
	res, err := keeper.NewQuerier(dst.Keeper).LicenseTally(dst.Ctx, &types.QueryLicenseTallyRequest{ProposalId: 7})
	require.NoError(t, err)
	require.False(t, res.Live)
	require.Equal(t, gen.TallyRecords[1], res.Tally)
	vpRes, err := keeper.NewQuerier(dst.Keeper).VotingParams(dst.Ctx, &types.QueryVotingParamsRequest{})
	require.NoError(t, err)
	require.Equal(t, custom, vpRes.Params)
}

func TestVotingGenesisValidate(t *testing.T) {
	bad := vp("0", "0.5", "0.667")
	cases := []struct {
		name    string
		mutate  func(*types.GenesisState)
		wantErr string
	}{
		{"defaults", func(*types.GenesisState) {}, ""},
		{"no voting params", func(g *types.GenesisState) { g.VotingParams = nil }, ""},
		{"invalid voting params", func(g *types.GenesisState) { g.VotingParams = &bad }, "quorum"},
		{"duplicate record", func(g *types.GenesisState) {
			g.TallyRecords = []types.LicenseTally{sampleTally(1, types.OutcomePassed), sampleTally(1, types.OutcomePassed)}
		}, "duplicate"},
		{"record for proposal 0", func(g *types.GenesisState) {
			g.TallyRecords = []types.LicenseTally{sampleTally(0, types.OutcomePassed)}
		}, "proposal id 0"},
		{"record without outcome", func(g *types.GenesisState) {
			g.TallyRecords = []types.LicenseTally{sampleTally(1, types.LicenseTallyOutcome_LICENSE_TALLY_OUTCOME_UNSPECIFIED)}
		}, "no outcome"},
		{"negative weight", func(g *types.GenesisState) {
			r := sampleTally(1, types.OutcomePassed)
			r.No = math.LegacyNewDec(-1)
			g.TallyRecords = []types.LicenseTally{r}
		}, "invalid no weight"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := types.DefaultGenesis()
			tc.mutate(g)
			err := g.Validate()
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestLicenseTallyQueryErrors(t *testing.T) {
	f := keepertest.NewLicenseFixture(t)
	q := keeper.NewQuerier(f.Keeper)
	_, err := q.LicenseTally(f.Ctx, &types.QueryLicenseTallyRequest{})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = q.LicenseTally(f.Ctx, &types.QueryLicenseTallyRequest{ProposalId: 9})
	require.Equal(t, codes.NotFound, status.Code(err))

	// Unset voting params read as the defaults.
	res, err := q.VotingParams(f.Ctx, &types.QueryVotingParamsRequest{})
	require.NoError(t, err)
	require.Equal(t, types.DefaultVotingParams(), res.Params)
}

// TestGovernanceStartupGuard covers each requirement of the guard, which
// InitGenesis runs for a keeper with a voting configuration.
func TestGovernanceStartupGuard(t *testing.T) {
	finite := math.NewInt(1000)
	lt := func(id string, max math.Int) types.LicenseType {
		return types.LicenseType{Id: id, MaxSupply: max, IssuedCount: math.ZeroInt(), ActiveCount: math.ZeroInt(), RevokedCount: math.ZeroInt()}
	}
	holder := sample.AccAddress()
	license := types.License{Id: 1, Type: trustType, Holder: holder, StartDate: "2026-01-01", Status: types.StatusActive}
	withLicense := func(g *types.GenesisState) {
		g.Licenses = []types.License{license}
		g.NextLicenseId = 2
		g.LicenseTypes[0].IssuedCount = math.OneInt()
		g.LicenseTypes[0].ActiveCount = math.OneInt()
	}
	cases := []struct {
		name    string
		mutate  func(*types.GenesisState)
		wantErr string
	}{
		{"both types, finite, a license", withLicense, ""},
		{"both types, finite, no license but an owner", func(g *types.GenesisState) { g.Params.Owner = sample.AccAddress() }, ""},
		{"no license and no owner", func(*types.GenesisState) {}, "no active counted license"},
		{"missing nano type", func(g *types.GenesisState) { withLicense(g); g.LicenseTypes = g.LicenseTypes[:1] }, `"nodelabs.node.nano" does not exist`},
		{"missing trust type", func(g *types.GenesisState) { g.Params.Owner = sample.AccAddress(); g.LicenseTypes = g.LicenseTypes[1:] }, `"nodelabs.node.trust" does not exist`},
		{"unlimited trust supply", func(g *types.GenesisState) { withLicense(g); g.LicenseTypes[0].MaxSupply = math.ZeroInt() }, "unlimited max supply"},
		{"unlimited nano supply", func(g *types.GenesisState) { withLicense(g); g.LicenseTypes[1].MaxSupply = math.ZeroInt() }, "unlimited max supply"},
		{"no voting params", func(g *types.GenesisState) { withLicense(g); g.VotingParams = nil }, "voting params are not set"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := types.DefaultGenesis()
			g.LicenseTypes = []types.LicenseType{lt(trustType, finite), lt(nanoType, finite)}
			tc.mutate(g)
			require.NoError(t, g.Validate())

			f := keepertest.NewLicenseFixture(t, keeper.WithVotingConfig(testVotingConfig))
			err := f.Keeper.InitGenesis(f.Ctx, g)
			if tc.wantErr == "" {
				require.NoError(t, err)
				require.NoError(t, f.Keeper.CheckInvariants(f.Ctx))
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}

			// Without a voting configuration the guard never applies.
			plain := keepertest.NewLicenseFixture(t)
			require.NoError(t, plain.Keeper.InitGenesis(plain.Ctx, g))
		})
	}

	// A changed configuration is refused until the total is rebuilt (LG-3).
	g := types.DefaultGenesis()
	g.LicenseTypes = []types.LicenseType{lt(trustType, finite), lt(nanoType, finite)}
	withLicense(g)
	f := keepertest.NewLicenseFixture(t, keeper.WithVotingConfig(testVotingConfig))
	require.NoError(t, f.Keeper.InitGenesis(f.Ctx, g))
	changed := f.KeeperWith(keeper.WithVotingConfig(types.VotingConfig{CountedTypes: testVotingConfig.CountedTypes, Cap: 3000}))
	require.ErrorIs(t, changed.CheckGovernanceStartup(f.Ctx), types.ErrVotingConfigMismatch)
	require.NoError(t, changed.RebuildCappedVotingTotal(f.Ctx))
	require.NoError(t, changed.CheckGovernanceStartup(f.Ctx))
}
