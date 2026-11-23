package app

import (
	"errors"

	"github.com/ethereum/go-ethereum/core/vm"

	govprecompile "github.com/cosmos/evm/precompiles/gov"
	"github.com/cosmos/evm/x/vm/statedb"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// readOnlyQueryGovPrecompile is the stock cosmos/evm gov precompile with every
// write made by its query methods thrown away.
//
// The stock precompile runs every method, queries included, on the EVM
// state's cache context, which is committed with the transaction. Its
// getTallyResult query calls gov's TallyResult query server, which runs
// gov's Tally on a proposal in its voting period, and Tally deletes the
// proposal's votes (and here also writes the license tally record and event).
// From eth_call those writes are discarded, but from a real EVM transaction
// they were committed: any account could erase a proposal's votes (LG-8 in
// docs/gov-license-threshold-plan.md). The tally itself must stay identical
// to stock gov on the EndBlocker path, so the fix is here, at the only route
// by which a transaction reaches it.
//
// Transaction methods (IsTransaction true) run exactly as stock. Everything
// else, including calldata that names no method, runs between a snapshot of
// the state DB's multistore and a revert to it, with its own event manager.
// ctx.CacheContext() would not do: the state DB's snapshot multistore
// implements CacheMultiStore by taking a snapshot and returning itself, so a
// "cache" context over it writes straight into the transaction's state. Gas
// is charged as before, since the gas meter is unchanged.
type readOnlyQueryGovPrecompile struct {
	*govprecompile.Precompile
}

var _ vm.PrecompiledContract = readOnlyQueryGovPrecompile{}

// Run replaces the stock Run, which is RunNativeAction around Execute.
func (p readOnlyQueryGovPrecompile) Run(evm *vm.EVM, contract *vm.Contract, readonly bool) ([]byte, error) {
	return p.RunNativeAction(evm, contract, func(ctx sdk.Context) ([]byte, error) {
		if p.isTransactionCall(contract.Input) {
			return p.Execute(ctx, evm.StateDB, contract, readonly)
		}
		// RunNativeAction has already checked this is the cosmos/evm state DB.
		stateDB, ok := evm.StateDB.(*statedb.StateDB)
		if !ok {
			return nil, errors.New("gov precompile query: not running on the cosmos/evm state DB")
		}
		snapshot := stateDB.MultiStoreSnapshot()
		defer stateDB.RevertMultiStore(snapshot)
		return p.Execute(ctx.WithEventManager(sdk.NewEventManager()), evm.StateDB, contract, readonly)
	})
}

// isTransactionCall reports whether input selects one of the precompile's
// transaction methods.
func (p readOnlyQueryGovPrecompile) isTransactionCall(input []byte) bool {
	if len(input) < 4 {
		return false
	}
	method, err := p.MethodById(input[:4])
	if err != nil {
		return false
	}
	return p.IsTransaction(method)
}
