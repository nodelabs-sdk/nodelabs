package types

import "fmt"

// Message is one fee-exempt message type, as a module publishes it.
//
// MaxGas and MaxBytes are the message's allowances: the most gas and the most
// encoded bytes one such message may add to a zero-fee transaction's limits.
// Each is set from a measurement of the largest valid message of the type,
// with headroom. Limits on a message's content stay in its own module.
type Message struct {
	// TypeURL is the message's type URL, e.g. "/network.v1.MsgActivateNode".
	TypeURL string
	// MaxGas is the most gas one such message may add to a zero-fee
	// transaction's gas limit.
	MaxGas uint64
	// MaxBytes is the most bytes one such message may add to a zero-fee
	// transaction's size limit.
	MaxBytes uint64
}

// Validate checks that the message names a type and carries both allowances.
func (m Message) Validate() error {
	if m.TypeURL == "" {
		return fmt.Errorf("fee-exempt message has an empty type URL")
	}
	if m.MaxGas == 0 {
		return fmt.Errorf("fee-exempt message %s: max gas must be positive", m.TypeURL)
	}
	if m.MaxBytes == 0 {
		return fmt.Errorf("fee-exempt message %s: max bytes must be positive", m.TypeURL)
	}
	return nil
}
