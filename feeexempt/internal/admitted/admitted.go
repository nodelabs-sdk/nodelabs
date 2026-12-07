// Package admitted holds the context key of the admitted mark: the value the
// fee-exemption gate puts on a transaction's context when it has admitted the
// transaction as zero-fee.
//
// The package is internal, so only packages of the feeexempt module can
// import it. Code outside the module can read the mark (feeexempt.Admitted)
// but cannot name its key, and a key of its own type is a different key, so
// no other module sets the mark by accident. It is not a security boundary
// against code compiled into the node: such code can build a gate of its own
// and get a marked context from it, or copy a marked context's base context
// onto another context.
package admitted

import "context"

// key is the type of the mark's context key. It is unexported, so no other
// package can make a value equal to it.
type key struct{}

// Key returns the mark's context key. The gate sets the mark with
// ctx.WithValue(Key(), true).
func Key() any { return key{} }

// baseContexter is a context that wraps a base context, as the Cosmos SDK's
// sdk.Context does. Naming it here keeps this package free of the SDK.
type baseContexter interface {
	Context() context.Context
}

// Is reports whether ctx carries the mark. A nil ctx carries none, and
// neither does one whose base context is nil, such as a zero-value
// sdk.Context, whose Value method would panic.
func Is(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	if b, ok := ctx.(baseContexter); ok && b.Context() == nil {
		return false
	}
	v, _ := ctx.Value(key{}).(bool)
	return v
}
