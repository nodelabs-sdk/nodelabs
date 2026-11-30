package keeper

import (
	"time"

	collcodec "cosmossdk.io/collections/codec"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

var _ collcodec.ValueCodec[time.Time] = timeValue{}

// timeValue stores a UTC time with the SDK's sortable time encoding.
type timeValue struct{}

func (timeValue) Encode(t time.Time) ([]byte, error) { return sdk.FormatTimeBytes(t.UTC()), nil }
func (timeValue) Decode(b []byte) (time.Time, error) { return sdk.ParseTimeBytes(b) }
func (timeValue) EncodeJSON(t time.Time) ([]byte, error) {
	return []byte(`"` + t.UTC().Format(time.RFC3339Nano) + `"`), nil
}

func (timeValue) DecodeJSON(b []byte) (time.Time, error) {
	if len(b) < 2 {
		return time.Time{}, &time.ParseError{Value: string(b)}
	}
	return time.Parse(time.RFC3339Nano, string(b[1:len(b)-1]))
}
func (timeValue) Stringify(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func (timeValue) ValueType() string            { return "time.Time" }
