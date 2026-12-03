package types

import "fmt"

// DefaultGenesis returns the default genesis state. It passes its own
// validation.
func DefaultGenesis() *GenesisState {
	return &GenesisState{Params: DefaultParams()}
}

// Validate checks the genesis state without knowing which messages are
// fee-exempt. InitGenesis also checks disabled_messages against the
// binary's list.
func (gs GenesisState) Validate() error {
	if err := gs.Params.Validate(); err != nil {
		return fmt.Errorf("params: %w", err)
	}
	return nil
}
