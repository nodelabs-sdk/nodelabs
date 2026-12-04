// Package ante holds the distro module's ante decorators.
package ante

import (
	"strings"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

// distroPrefix starts the type URL of every message of this module:
// "/distro.v2.", the proto package, taken from a message of it so that it
// follows the package.
var distroPrefix = strings.TrimSuffix(sdk.MsgTypeURL(&types.MsgVote{}), "MsgVote")

// claimTypeURL is the one distro message allowed in a transaction with a
// memo (D-126). The message itself arrives with claims; the rule is in place
// now.
var claimTypeURL = distroPrefix + "MsgClaim"

// maxNesting bounds how deep the decorator looks into nested messages. The
// authz limiter in the app's chain already refuses deeper nesting of the
// messages it limits; this only keeps a crafted transaction from making the
// walk expensive.
const maxNesting = 8

// MemoDecorator rejects a transaction with a memo when it carries a distro
// message other than a claim (ErrMemoNotAllowed). Messages nested in an authz
// execution (GetMessages) or in a governance or group proposal (GetMsgs) are
// looked at too, so wrapping a vote does not carry a memo past the rule.
//
// Known limit: on a chain with x/group, a stored group proposal is executed
// by a message that carries only the proposal id, so the memo of that
// transaction cannot be checked against the messages inside the proposal.
// This app has no x/group.
type MemoDecorator struct{}

// NewMemoDecorator returns the decorator.
func NewMemoDecorator() MemoDecorator { return MemoDecorator{} }

// AnteHandle implements sdk.AnteDecorator.
func (MemoDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if memoTx, ok := tx.(sdk.TxWithMemo); ok && memoTx.GetMemo() != "" {
		if url, found := findRestricted(tx.GetMsgs(), 0); found {
			return ctx, types.ErrMemoNotAllowed.Wrapf("a transaction with %s cannot carry a memo", url)
		}
	}
	return next(ctx, tx, simulate)
}

type withMessages interface {
	GetMessages() ([]sdk.Msg, error)
}

type withMsgs interface {
	GetMsgs() ([]sdk.Msg, error)
}

// findRestricted returns the type URL of the first distro message other than
// a claim in msgs, looking into nested messages. A wrapper whose nested
// messages cannot be unpacked, or that is nested too deep, counts as
// restricted: the memo is refused rather than let through unchecked.
func findRestricted(msgs []sdk.Msg, depth int) (string, bool) {
	for _, m := range msgs {
		url := sdk.MsgTypeURL(m)
		if strings.HasPrefix(url, distroPrefix) && url != claimTypeURL {
			return url, true
		}
		var nested []sdk.Msg
		var err error
		switch w := m.(type) {
		case withMessages:
			nested, err = w.GetMessages()
		case withMsgs:
			nested, err = w.GetMsgs()
		default:
			continue
		}
		if err != nil || depth >= maxNesting {
			return url, true
		}
		if inner, found := findRestricted(nested, depth+1); found {
			return inner, true
		}
	}
	return "", false
}
