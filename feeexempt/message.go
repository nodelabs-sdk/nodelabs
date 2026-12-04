package feeexempt

import (
	"fmt"
	"strings"
)

// Message is one fee-exempt message type, as a module publishes it.
//
// MaxGas and MaxBytes are set from a measurement of the costliest valid
// message of the type, with headroom (WithHeadroom). Limits on a message's
// content stay in its own module.
type Message struct {
	// TypeURL is the message's type URL, e.g. "/network.v1.MsgActivateNode".
	TypeURL string
	// MaxGas is the gas one such message adds to a zero-fee transaction's
	// gas limit.
	MaxGas uint64
	// MaxBytes is the largest encoded size of one such message, and what it
	// adds to a zero-fee transaction's size limit.
	MaxBytes uint64
	// MaxPerTx is the most messages of this type one zero-fee transaction
	// may carry.
	MaxPerTx uint64
}

// Validate checks that the message names a type, with a type URL that
// starts with "/" as sdk.MsgTypeURL gives it, and carries all three figures.
func (m Message) Validate() error {
	if m.TypeURL == "" {
		return fmt.Errorf("fee-exempt message has an empty type URL")
	}
	if !strings.HasPrefix(m.TypeURL, "/") {
		return fmt.Errorf("fee-exempt message type URL %q must start with \"/\"", m.TypeURL)
	}
	if m.MaxGas == 0 {
		return fmt.Errorf("fee-exempt message %s: max gas must be positive", m.TypeURL)
	}
	if m.MaxBytes == 0 {
		return fmt.Errorf("fee-exempt message %s: max bytes must be positive", m.TypeURL)
	}
	if m.MaxPerTx == 0 {
		return fmt.Errorf("fee-exempt message %s: max per tx must be positive", m.TypeURL)
	}
	return nil
}
