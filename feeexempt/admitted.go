package feeexempt

import (
	"context"

	"github.com/nodelabs-sdk/nodelabs/feeexempt/internal/admitted"
)

// Admitted reports whether the fee-exemption gate admitted the current
// transaction as zero-fee: the transaction paid no fee, every message is
// listed, and every message passed its module's admission check, which
// counted it. A message handler uses it to count a paid message itself
// without counting a zero-fee message twice:
//
//	if !feeexempt.Admitted(ctx) {
//	    // a paid transaction: the gate counted nothing, so count it here
//	}
//
// It is false for a transaction that paid a fee (even one made only of
// listed messages), for one that mixes listed and other messages, and for
// any context the gate did not pass on, such as context.Background(), a nil
// context or a zero-value sdk.Context. It works on the context.Context a
// message server handler receives.
//
// The mark is on the transaction's context, so it is true for everything run
// in an admitted transaction's context: its top-level messages, any message
// a handler itself dispatches (for example through authz's DispatchActions),
// and any keeper called from them. Only the top-level messages went through
// admission. A fee-exempt message's handler must therefore not execute other
// messages whose handlers count.
//
// The mark is not part of the transaction. It is derived from the
// transaction and the ante chain's result, so every node sees the same
// value. Its key is in an internal package of this module, so no other
// module can name it and set the mark by accident. That is not a security
// boundary against code compiled into the node, which can build a gate of
// its own to get a marked context, or copy a marked context's base context
// onto another.
func Admitted(ctx context.Context) bool {
	return admitted.Is(ctx)
}
