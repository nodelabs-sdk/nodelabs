package ante_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	protov2 "google.golang.org/protobuf/proto"

	sdkmath "cosmossdk.io/math"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/authz"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	"github.com/nodelabs-sdk/nodelabs/x/distro/ante"
	"github.com/nodelabs-sdk/nodelabs/x/distro/testutil/sample"
	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

type memoTx struct {
	msgs []sdk.Msg
	memo string
}

func (t memoTx) GetMsgs() []sdk.Msg                    { return t.msgs }
func (t memoTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }
func (t memoTx) GetMemo() string                       { return t.memo }

func run(t *testing.T, memo string, msgs ...sdk.Msg) error {
	t.Helper()
	called := false
	_, err := ante.NewMemoDecorator().AnteHandle(sdk.Context{}, memoTx{msgs: msgs, memo: memo}, false,
		func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) { called = true; return ctx, nil })
	require.Equal(t, err == nil, called, "next runs exactly when the decorator accepts")
	return err
}

// A memo is refused on a transaction with a distro message, top-level or
// nested in an authz execution or a proposal, and allowed otherwise.
func TestMemoDecorator(t *testing.T) {
	vote := &types.MsgVote{Agent: sample.AccAddress()}
	authorize := &types.MsgAuthorizeVotingAgent{Operator: sample.AccAddress(), Agent: sample.AccAddress()}
	send := &banktypes.MsgSend{FromAddress: sample.AccAddress(), ToAddress: sample.AccAddress(), Amount: sdk.NewCoins(sdk.NewCoin("stake", sdkmath.OneInt()))}
	grantee := sdk.MustAccAddressFromBech32(sample.AccAddress())
	exec := authz.NewMsgExec(grantee, []sdk.Msg{send, vote})
	execSend := authz.NewMsgExec(grantee, []sdk.Msg{send})
	nestedExec := authz.NewMsgExec(grantee, []sdk.Msg{&exec})
	proposal, err := govv1.NewMsgSubmitProposal([]sdk.Msg{authorize}, nil, sample.AccAddress(), "", "t", "s", false)
	require.NoError(t, err)

	for name, c := range map[string]struct {
		memo    string
		msgs    []sdk.Msg
		refused bool
	}{
		"vote with memo":                  {"hi", []sdk.Msg{vote}, true},
		"authorize with memo":             {"hi", []sdk.Msg{send, authorize}, true},
		"vote in authz exec with memo":    {"hi", []sdk.Msg{&exec}, true},
		"vote two execs deep with memo":   {"hi", []sdk.Msg{&nestedExec}, true},
		"authorize in proposal with memo": {"hi", []sdk.Msg{proposal}, true},
		"vote without memo":               {"", []sdk.Msg{vote}, false},
		"vote in exec without memo":       {"", []sdk.Msg{&exec}, false},
		"send with memo":                  {"hi", []sdk.Msg{send}, false},
		"send in exec with memo":          {"hi", []sdk.Msg{&execSend}, false},
	} {
		t.Run(name, func(t *testing.T) {
			err := run(t, c.memo, c.msgs...)
			if c.refused {
				require.ErrorIs(t, err, types.ErrMemoNotAllowed)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// otherPackage is a message of another package whose name starts like this
// module's.
type otherPackage struct{ types.MsgVote }

func (*otherPackage) XXX_MessageName() string { return "distro.v20.MsgVote" }

// A claim may carry a memo, alone or nested, but a vote beside it still has
// the memo refused.
func TestMemoAllowedWithClaim(t *testing.T) {
	claim := &types.MsgClaim{Claimer: sample.AccAddress()}
	require.Equal(t, "/distro.v2.MsgClaim", sdk.MsgTypeURL(claim))
	vote := &types.MsgVote{Agent: sample.AccAddress()}
	grantee := sdk.MustAccAddressFromBech32(sample.AccAddress())
	execClaim := authz.NewMsgExec(grantee, []sdk.Msg{claim})
	execBoth := authz.NewMsgExec(grantee, []sdk.Msg{claim, vote})

	require.NoError(t, run(t, "hi", claim))
	require.NoError(t, run(t, "hi", &execClaim))
	require.ErrorIs(t, run(t, "hi", claim, vote), types.ErrMemoNotAllowed)
	require.ErrorIs(t, run(t, "hi", &execBoth), types.ErrMemoNotAllowed)
}

// Every message of this module's package but the claim is restricted; a message of
// another package is not, even one whose name starts the same way.
func TestMemoRestrictsEveryDistroMessage(t *testing.T) {
	registry := codectypes.NewInterfaceRegistry()
	registry.RegisterInterface(sdk.MsgInterfaceProtoName, (*sdk.Msg)(nil))
	types.RegisterInterfaces(registry)
	n := 0
	for _, url := range registry.ListImplementations(sdk.MsgInterfaceProtoName) {
		if !strings.HasPrefix(url, "/distro.v2.") {
			continue
		}
		n++
		msg, err := registry.Resolve(url)
		require.NoError(t, err)
		if url == "/distro.v2.MsgClaim" {
			require.NoError(t, run(t, "hi", msg.(sdk.Msg)), url)
			continue
		}
		require.ErrorIs(t, run(t, "hi", msg.(sdk.Msg)), types.ErrMemoNotAllowed, url)
	}
	require.Greater(t, n, 10)
	require.NoError(t, run(t, "hi", &otherPackage{}))
	require.NoError(t, run(t, "hi", &distrtypes.MsgWithdrawDelegatorReward{}))
}

// The walk looks 8 wrappers deep. A memo on a transaction nested deeper is
// refused, whatever is inside.
func TestMemoNestingLimit(t *testing.T) {
	grantee := sdk.MustAccAddressFromBech32(sample.AccAddress())
	send := &banktypes.MsgSend{FromAddress: sample.AccAddress(), ToAddress: sample.AccAddress()}
	nest := func(depth int) sdk.Msg {
		var m sdk.Msg = send
		for range depth {
			e := authz.NewMsgExec(grantee, []sdk.Msg{m})
			m = &e
		}
		return m
	}
	require.NoError(t, run(t, "hi", nest(8)))
	require.ErrorIs(t, run(t, "hi", nest(9)), types.ErrMemoNotAllowed)
	require.NoError(t, run(t, "", nest(9)), "no memo, no walk")
}

// The wallet-hold messages may not carry a memo; without one they pass.
func TestMemoRefusedOnWalletHolds(t *testing.T) {
	for _, m := range []sdk.Msg{&types.MsgHoldWallets{Signer: sample.AccAddress()}, &types.MsgReleaseWallets{Signer: sample.AccAddress()}} {
		require.ErrorIs(t, run(t, "hi", m), types.ErrMemoNotAllowed, sdk.MsgTypeURL(m))
		require.NoError(t, run(t, "", m), sdk.MsgTypeURL(m))
	}
}
