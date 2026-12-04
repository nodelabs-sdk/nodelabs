package feeexempt

// The headroom rule. Every allowance and base amount is set from a
// measurement the same way: the measured cost plus HeadroomPercent, rounded
// up to the next multiple of GasUnit (gas) or BytesUnit (bytes). The
// measurements are recorded in the app's measurement test, which also checks
// that every declared value is at least the measured cost.
const (
	HeadroomPercent = 25
	GasUnit         = 1_000
	BytesUnit       = 64
)

// WithHeadroom applies the headroom rule to a measured cost: it adds
// HeadroomPercent, rounding up, and rounds the result up to a multiple of
// unit. A unit of zero means no rounding to a multiple: the result is the
// measured cost plus HeadroomPercent, rounded up to a whole number.
func WithHeadroom(measured, unit uint64) uint64 {
	v := measured + (measured*HeadroomPercent+99)/100
	if unit == 0 {
		return v
	}
	if r := v % unit; r != 0 {
		v += unit - r
	}
	return v
}
