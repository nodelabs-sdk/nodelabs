package feeexempt

// MeasuredBaseGas and MeasuredBaseTxBytes are a zero-fee transaction's own
// cost before any message runs, measured in a real block with an
// eth_secp256k1 signer (the costlier of the two key types: its signature
// check costs 21,000 gas against 1,000), no memo, and x/auth's default
// settings. The app's measurement test (app/feeexempt_measure_test.go)
// records them and fails if a measurement differs from them.
const (
	MeasuredBaseGas     uint64 = 63_820
	MeasuredBaseTxBytes uint64 = 169
)

// DefaultBaseGas and DefaultBaseTxBytes are the measured base costs plus the
// headroom rule (WithHeadroom): 80,000 gas and 256 bytes. A chain whose key
// type, x/auth settings or transaction shape differ measures its own and
// passes those instead.
var (
	DefaultBaseGas     = WithHeadroom(MeasuredBaseGas, GasUnit)
	DefaultBaseTxBytes = WithHeadroom(MeasuredBaseTxBytes, BytesUnit)
)
