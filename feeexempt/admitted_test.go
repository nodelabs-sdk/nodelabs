package feeexempt_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/nodelabs-sdk/nodelabs/feeexempt"
	"github.com/nodelabs-sdk/nodelabs/feeexempt/internal/admitted"
)

// lookalike is a key a module outside this one could define. It is a
// different key from the mark's, whatever its name or value.
type lookalike struct{}

func TestAdmitted(t *testing.T) {
	// nilCtx is a nil context held in a variable, so no call below passes a
	// literal nil context.
	var nilCtx context.Context

	tests := []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{name: "nil", ctx: nilCtx, want: false},
		{name: "background", ctx: context.Background(), want: false},
		{name: "a lookalike key", ctx: context.WithValue(context.Background(), lookalike{}, true), want: false},
		{name: "the mark", ctx: context.WithValue(context.Background(), admitted.Key(), true), want: true},
		{name: "the mark, set false", ctx: context.WithValue(context.Background(), admitted.Key(), false), want: false},
		{name: "the mark, not a bool", ctx: context.WithValue(context.Background(), admitted.Key(), "yes"), want: false},
		{name: "the mark under another value", ctx: context.WithValue(context.WithValue(context.Background(), admitted.Key(), true), lookalike{}, 1), want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, feeexempt.Admitted(tc.ctx))
		})
	}
}
