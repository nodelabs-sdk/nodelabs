package types

import (
	"fmt"
	"sort"
)

// Default settings for a new chain. A chain that upgrades from x/network
// version 2 keeps its stored caps instead; see the upgrade guide in the
// README.
const (
	DefaultMaxGas     uint64 = 700_000
	DefaultMaxMsgs    uint64 = 10
	DefaultMaxTxBytes uint64 = 50_000
)

// MeasuredBaseGas and MeasuredBaseTxBytes are a zero-fee transaction's own
// cost before any msg runs, measured in a real block with an eth_secp256k1
// signer (the costlier of the two key types: its signature check costs
// 21,000 gas against 1,000), no memo, and x/auth's default settings. The
// app's measurement test (app/feeexempt_measure_test.go) records them and
// fails if a measurement differs from them or the defaults stop covering
// them.
const (
	MeasuredBaseGas     uint64 = 63_820
	MeasuredBaseTxBytes uint64 = 169
)

// DefaultBaseGas and DefaultBaseTxBytes are the measured base costs plus the
// headroom rule (WithHeadroom).
var (
	DefaultBaseGas     = WithHeadroom(MeasuredBaseGas, GasUnit)
	DefaultBaseTxBytes = WithHeadroom(MeasuredBaseTxBytes, BytesUnit)
)

// MaxDisabledMessages is the most entries disabled_messages may hold.
const MaxDisabledMessages = 64

// DefaultParams returns the default settings. No message is switched off.
func DefaultParams() Params {
	return Params{
		MaxGas:           DefaultMaxGas,
		MaxMsgs:          DefaultMaxMsgs,
		MaxTxBytes:       DefaultMaxTxBytes,
		BaseGas:          DefaultBaseGas,
		BaseTxBytes:      DefaultBaseTxBytes,
		DisabledMessages: []string{},
	}
}

// Validate checks the settings without knowing which messages are
// fee-exempt. ValidateFor adds that check.
func (p Params) Validate() error {
	if p.MaxGas == 0 {
		return fmt.Errorf("max_gas must be positive")
	}
	if p.MaxMsgs == 0 {
		return fmt.Errorf("max_msgs must be positive")
	}
	if p.MaxTxBytes == 0 {
		return fmt.Errorf("max_tx_bytes must be positive")
	}
	// A base amount may exceed its cap: a limit is the smaller of the cap
	// and the base plus the allowances, so the cap then applies alone.
	// Requiring base <= cap would make ImportCaps fail, and halt an upgrade,
	// on a chain whose stored cap is below the default base.
	if p.BaseGas == 0 {
		return fmt.Errorf("base_gas must be positive")
	}
	if p.BaseTxBytes == 0 {
		return fmt.Errorf("base_tx_bytes must be positive")
	}
	if n := len(p.DisabledMessages); n > MaxDisabledMessages {
		return fmt.Errorf("disabled_messages holds %d entries, at most %d are allowed", n, MaxDisabledMessages)
	}
	for i, url := range p.DisabledMessages {
		if url == "" {
			return fmt.Errorf("disabled_messages[%d] is empty", i)
		}
		if i > 0 {
			switch prev := p.DisabledMessages[i-1]; {
			case prev == url:
				return fmt.Errorf("disabled_messages lists %s twice", url)
			case prev > url:
				return fmt.Errorf("disabled_messages must be sorted: %s comes after %s", url, prev)
			}
		}
	}
	return nil
}

// ValidateFor checks the settings and, in addition, that every entry of
// disabled_messages names one of the known fee-exempt messages. A misspelt
// entry would otherwise switch nothing off without anyone noticing.
func (p Params) ValidateFor(known []Message) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if len(p.DisabledMessages) == 0 {
		return nil
	}
	urls := make([]string, len(known))
	for i, m := range known {
		urls[i] = m.TypeURL
	}
	sort.Strings(urls)
	for _, url := range p.DisabledMessages {
		if i := sort.SearchStrings(urls, url); i == len(urls) || urls[i] != url {
			return fmt.Errorf("disabled_messages lists %s, which is not a fee-exempt message", url)
		}
	}
	return nil
}
