package keeper

import (
	"context"

	"github.com/nodelabs-sdk/nodelabs/x/feeexempt/types"
)

var _ types.QueryServer = Querier{}

// Querier serves the module's queries.
type Querier struct {
	Keeper
}

// NewQuerier returns the module's Query service.
func NewQuerier(k Keeper) Querier {
	return Querier{Keeper: k}
}

// Params returns the settings.
func (q Querier) Params(ctx context.Context, _ *types.QueryParamsRequest) (*types.QueryParamsResponse, error) {
	p, err := q.Keeper.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	return &types.QueryParamsResponse{Params: p}, nil
}

// Messages lists the binary's fee-exempt messages, sorted by type URL, with
// their allowances and whether each is switched off.
func (q Querier) Messages(ctx context.Context, _ *types.QueryMessagesRequest) (*types.QueryMessagesResponse, error) {
	p, err := q.Keeper.GetParams(ctx)
	if err != nil {
		return nil, err
	}
	disabled := make(map[string]bool, len(p.DisabledMessages))
	for _, url := range p.DisabledMessages {
		disabled[url] = true
	}
	out := make([]types.FeeExemptMessage, 0, len(q.Keeper.messages))
	for _, m := range q.Keeper.messages {
		out = append(out, types.FeeExemptMessage{
			TypeUrl:  m.TypeURL,
			MaxGas:   m.MaxGas,
			MaxBytes: m.MaxBytes,
			Disabled: disabled[m.TypeURL],
		})
	}
	return &types.QueryMessagesResponse{Messages: out}, nil
}
