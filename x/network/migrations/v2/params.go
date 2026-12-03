// Package v2 holds what is needed to read x/network state written at
// consensus version 2 that version 3 can no longer decode.
package v2

import (
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"

	"github.com/nodelabs-sdk/nodelabs/x/network/types"
)

// Field numbers of the caps that version 2's Params carried and version 3
// reserves.
const (
	FieldMaxGaslessGas     protowire.Number = 8
	FieldMaxGaslessMsgs    protowire.Number = 9
	FieldMaxGaslessTxBytes protowire.Number = 10
)

// Params is a copy of the version 2 settings type, network.v1.Params as it
// was in v0.4.0-alpha.2. It is the version 3 settings plus fields 8 to 10,
// which hold the caps on a zero-fee transaction.
//
// It is used only to decode stored version 2 settings, and by tests to
// encode them. The version 3 type would decode the same bytes but silently
// drop fields 8 to 10.
type Params struct {
	// Kept are the fields version 3 kept, 1 to 7 and 11. It is a named field,
	// not embedded, so this type does not pass for a proto message.
	Kept types.Params
	// MaxGaslessGas, field 8, capped the declared gas of a zero-fee
	// transaction.
	MaxGaslessGas uint64
	// MaxGaslessMsgs, field 9, capped its message count.
	MaxGaslessMsgs uint64
	// MaxGaslessTxBytes, field 10, capped its encoded size.
	MaxGaslessTxBytes uint64
}

// Unmarshal decodes a stored version 2 settings record.
func (p *Params) Unmarshal(bz []byte) error {
	*p = Params{}
	if err := p.Kept.Unmarshal(bz); err != nil {
		return err
	}
	for len(bz) > 0 {
		num, typ, n := protowire.ConsumeTag(bz)
		if n < 0 {
			return fmt.Errorf("decode network v2 params: %w", protowire.ParseError(n))
		}
		bz = bz[n:]
		var dst *uint64
		switch num {
		case FieldMaxGaslessGas:
			dst = &p.MaxGaslessGas
		case FieldMaxGaslessMsgs:
			dst = &p.MaxGaslessMsgs
		case FieldMaxGaslessTxBytes:
			dst = &p.MaxGaslessTxBytes
		}
		if dst == nil {
			n = protowire.ConsumeFieldValue(num, typ, bz)
			if n < 0 {
				return fmt.Errorf("decode network v2 params: field %d: %w", num, protowire.ParseError(n))
			}
			bz = bz[n:]
			continue
		}
		if typ != protowire.VarintType {
			return fmt.Errorf("decode network v2 params: field %d has wire type %d, want varint", num, typ)
		}
		v, n := protowire.ConsumeVarint(bz)
		if n < 0 {
			return fmt.Errorf("decode network v2 params: field %d: %w", num, protowire.ParseError(n))
		}
		bz = bz[n:]
		// As in any proto3 decoder, the last occurrence of a scalar wins.
		*dst = v
	}
	return nil
}

// Marshal encodes the settings exactly as the version 2 binary did: fields
// in number order, zero values omitted.
func (p Params) Marshal() ([]byte, error) {
	// Fields 1 to 7 as version 3 encodes them, then 8 to 10, then 11.
	head := p.Kept
	head.Owner = ""
	bz, err := head.Marshal()
	if err != nil {
		return nil, err
	}
	for _, f := range []struct {
		num protowire.Number
		v   uint64
	}{
		{FieldMaxGaslessGas, p.MaxGaslessGas},
		{FieldMaxGaslessMsgs, p.MaxGaslessMsgs},
		{FieldMaxGaslessTxBytes, p.MaxGaslessTxBytes},
	} {
		if f.v != 0 {
			bz = protowire.AppendTag(bz, f.num, protowire.VarintType)
			bz = protowire.AppendVarint(bz, f.v)
		}
	}
	if p.Kept.Owner != "" {
		bz = protowire.AppendTag(bz, 11, protowire.BytesType)
		bz = protowire.AppendString(bz, p.Kept.Owner)
	}
	return bz, nil
}
