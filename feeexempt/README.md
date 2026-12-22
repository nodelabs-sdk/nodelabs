# `feeexempt`

Fee exemption: listed messages may be sent in a transaction that pays no fee.
Some chains call this mechanism "gasless"; gas is still metered and limited, so
this package calls the messages **fee-exempt** and such a transaction
**zero-fee**.

This is a plain Go module (`github.com/nodelabs-sdk/nodelabs/feeexempt`), not a
chain module. It stores nothing: it has no keeper, no store, no genesis, no
governance message and no query. The limits on a zero-fee transaction are code:
each module publishes a list of its fee-exempt messages, and the chain passes a
few figures of its own when it builds the gate.

**The limits are consensus rules.** They decide a transaction's result code and
its `gas_wanted`, which go into the block's results hash, so nodes running
different figures disagree on a block. Changing any figure (a module's list,
the chain's `Options`, or the default base figures) therefore needs a
coordinated chain upgrade at a set height, never a rolling release.

| Package | Holds |
|---|---|
| `feeexempt` | `Message` (the four figures a module publishes for each message type) and its `Validate`; the headroom rule (`WithHeadroom`); the base figures measured on this repository's app (`DefaultBaseGas`, `DefaultBaseTxBytes`); `Admitted`, which tells a message handler whether the gate admitted its transaction as zero-fee |
| `feeexempt/ante` | The gate: `NewGate`, `Options`, `Registration`, `Admission`, `Limits`, `IsFeeExempt` and the ante-chain pieces |
| `feeexempt/counter` | The day-rollover rule of the daily counters that admission checks keep |
| `feeexempt/internal/admitted` | The context key of the admitted mark. It is internal, so no other module can name the key and set the mark by accident |

No package here imports another Node Labs SDK module.

## What makes a transaction zero-fee

A transaction is zero-fee when all of these hold:

- it carries at least one message;
- every top-level message is a fee-exempt message of some registered module;
- its declared fee is exactly zero.

Anything else is an ordinary transaction and pays: a transaction that mixes a
fee-exempt message with any other, a fee-exempt message wrapped in an authz or
group execution (the wrapper is not listed), a transaction with no messages.
A fee-exempt message cannot arrive as an Ethereum transaction: the EVM ante
path accepts only `MsgEthereumTx`. Deciding reads no stored state.

A zero-fee transaction:

1. must fit its four limits (below), checked before `SetUpContextDecorator`
   hands out a gas meter;
2. skips the fee-floor decorator (`MinGasPriceDecorator`) and clears the fee
   checker with no fee and **priority zero**;
3. has every message sent to its module's admission check, after signature
   verification. The check verifies the signer's standing and counts the
   message against a daily quota. Its writes are kept even if the message
   handler then fails, and a message already over quota is rejected at
   `CheckTx` (but see [Counting a paid message](#counting-a-paid-message)).
   When every message passes, the transaction is marked as admitted
   (`feeexempt.Admitted`).

A transaction that pays a fee skips admission altogether, so the gate does not
count it against any quota (open question FE-3 in
`docs/fee-exemption-implementation-plan.md`). A module that wants paid messages
counted too counts them in its handler, using the admitted mark to tell them
apart (see [Counting a paid message](#counting-a-paid-message)).

## Wiring

A chain's whole wiring is one call, made once in its app constructor:

```go
gate, err := feeexemptante.NewGate(
    feeexemptante.Options{
        BaseGas:     feeexempt.DefaultBaseGas,     // 80,000; required
        BaseTxBytes: feeexempt.DefaultBaseTxBytes, // 256; required
        MaxGas:      700_000,                      // optional ceiling; 0 means none
        MaxTxBytes:  50_000,                       // optional ceiling; 0 means none
    },
    feeexemptante.Registration{Messages: networktypes.FeeExemptMessages(), Admission: app.NetworkKeeper},
    // a chain's own modules here, for example:
    // feeexemptante.Registration{Messages: attestationtypes.FeeExemptMessages(), Admission: app.AttestationKeeper},
)
if err != nil {
    panic(err) // the app does not start with a bad list
}
```

`NewGate` fails if `BaseGas` or `BaseTxBytes` is zero, if a message is listed
twice (within one registration or across two), if a message's type URL is empty
or does not start with `/`, if a message has a zero `MaxGas`, `MaxBytes` or
`MaxPerTx`, if a registration lists no messages or has no admission check, or if
a ceiling leaves room for no transaction at all: a non-zero `MaxGas` below
`BaseGas` plus the smallest listed `MaxGas`, or a non-zero `MaxTxBytes` below
`BaseTxBytes` plus the smallest listed `MaxBytes`. Every listed message
therefore has an admission check by construction.

`NewGate` cannot see the app's message router, so a listed type URL with no
message handler (a typo, or a module the app does not run) is the app's to
catch: this repository's app checks every listed type URL against its router
once module services are registered and refuses to start if one has no
handler (`checkFeeExemptHandlers` in `app/app.go`).

The base figures are what a transaction costs before any message runs. They
depend on the chain's key type, its `x/auth` settings and the shape of its
transactions, so the chain passes them. `DefaultBaseGas` and
`DefaultBaseTxBytes` are the values measured on this repository's app (63,820
gas and 169 bytes with an eth_secp256k1 signer and no memo, plus headroom). A
chain whose transactions cost more measures its own.

In the Cosmos ante chain, the gate's four pieces go here:

| Gate method | Place |
|---|---|
| `CapsDecorator()` | Before `SetUpContextDecorator` |
| `SkipIfZeroFee(cosmosante.NewMinGasPriceDecorator(...))` | Where `MinGasPriceDecorator` was |
| `FeeChecker(delegate)` | The `TxFeeChecker` given to `NewDeductFeeDecorator` |
| `AdmissionDecorator()` | After `SigVerificationDecorator` and `IncrementSequenceDecorator` |

This app's order is fixed by a test (`app/feeexempt_audit_test.go`,
`AnteOrder`).

## Limits on a zero-fee transaction

For a zero-fee transaction with messages m₁…mₙ, the caps decorator enforces:

| Limit | Rule | Error |
|---|---|---|
| Quantity | For each message type, the number of messages of that type is at most its `MaxPerTx` | `ErrTooManySignatures` (code 14) |
| Message size | Each message is at most its type's `MaxBytes`, both as sent and as re-encoded | `ErrTxTooLarge` (code 21) |
| Transaction gas | Declared gas is at most `BaseGas + Σ MaxGas(mᵢ)`, and at most `Options.MaxGas` if set | `ErrInvalidGasLimit` (code 41) |
| Transaction size | Transaction bytes are at most `BaseTxBytes + Σ MaxBytes(mᵢ)`, and at most `Options.MaxTxBytes` if set | `ErrTxTooLarge` (code 21) |

- **Gas is pooled.** A transaction declares one gas figure and runs on one gas
  meter, so one message may use more than its own `MaxGas` if another uses
  less.
- **Size is not pooled.** The message size check stops one message taking the
  space of the others.
- **What "message size" measures.** Two sizes of the message's own protobuf
  encoding, and the larger must be within `MaxBytes`:
  - its bytes as sent: the value of the message's `Any` in the transaction
    bytes, read from those bytes. This counts what the decoder drops or
    shortens, such as an unknown non-critical field (number 1024 or above,
    which the SDK's decoder accepts) or a varint written longer than it needs.
    The SDK's decoder re-encodes each message when it unpacks it, so the
    decoded transaction does not hold these bytes;
  - its re-encoded size, `ante.MsgSize`: the decoded message as this binary
    encodes it (gogoproto's `Size`).

  Neither counts the `Any` that wraps the message (the type URL and the field
  tags and lengths). For a message a client encodes in the usual way the two
  are equal.
- **The messages must be readable as sent.** A zero-fee transaction whose
  transaction bytes are missing, cannot be read, or do not hold the same
  messages in the same order as the decoded transaction is rejected with
  `ErrTxDecode` (code 2).
- **The transaction size check is on the raw bytes as sent.** It covers the
  memo, the signatures, the wrapping and anything else the transaction
  carries (an unknown field in the body or in a message's `Any` wrapper),
  which no message check sees. It applies whenever the transaction bytes are
  present, which in this SDK is every mode, simulation included. A simulated
  transaction usually carries no real signature, so one just under the size
  limit in simulation can be over it once signed.
- **There is no limit on the total number of messages.** The quantities bound
  it, and the gas ceiling bounds it further.
- Quantity and message size are checked message by message in the
  transaction's order, so the first message over a limit is the one reported.
  Sums saturate at the largest uint64 rather than wrap.

A transaction the caps reject reports `gas_wanted` 0 and uses no gas. Every
rejection names the limit exceeded and its value, for example:

```
zero-fee tx carries more than 1 /network.v1.MsgUpdateNodeStatus msgs: max per tx of the type is 1: maximum number of signatures exceeded
zero-fee tx msg 0 (/network.v1.MsgUpdateNodeStatus) is 2049 bytes: max bytes of the type is 2048: tx too large
zero-fee tx declares 174001 gas, its limit is 174000: base gas 80000 + max gas 94000 of its 1 msgs: invalid gas limit
zero-fee tx is 4097 bytes, its limit is 4096: base tx bytes 256 + max bytes 3840 of its 10 msgs: tx too large
```

The quantity check reuses the SDK's `ErrTooManySignatures`, as the
`max_gasless_msgs` cap on `main` did, so a client keying on that code keeps
working; the message names the actual limit.

### The exception for old node software

Node software built when the limit was one cap for every transaction declares
that cap (`max_gasless_gas`, read from `x/network`'s `Params` query) as the gas
of every zero-fee transaction, and is rejected under the limits above. A chain
that still serves such nodes can let them keep working: it passes
`Options.LegacyGas`, the gas they declare, and `Options.LegacyTypeURLs`, the
messages they send, and gives `x/network`'s keeper the old values to return
(`WithLegacyGaslessParams`, see `x/network/README.md`). A zero-fee transaction
whose every message is of a listed type may then declare up to `LegacyGas`;
its other limits do not change, and a transaction with any other message (an
`x/distro` vote, for example) keeps its own gas limit. The exception is off by
default. Its cost: until it is removed, such a transaction can reserve as much
block space as one could before this package, although it uses only the gas
it needs. A chain removes it in a later release, once its nodes declare gas
within each transaction's limit. `NewGate` refuses the exception half set,
with a type URL that is not listed or is named twice, or with `LegacyGas`
above a non-zero `MaxGas`. A gas rejection under it says so:

```
zero-fee tx declares 700001 gas, its limit is 700000: the legacy gas for old node software (base gas 80000 + max gas 68000 of its 1 msgs is smaller): invalid gas limit
```

### What a client should declare

The limits cannot be queried on chain. Each release states them: every
module's README lists its messages' figures, and the chain states its base
figures and ceilings. A client sending a zero-fee transaction must:

- carry at most `MaxPerTx` messages of each type;
- keep each message within its type's `MaxBytes`;
- declare gas at or under `BaseGas` plus the sum of its messages' `MaxGas`
  (and under the chain's gas ceiling);
- keep the encoded transaction at or under `BaseTxBytes` plus the sum of its
  messages' `MaxBytes` (and under the chain's size ceiling).

Declaring a fixed gas figure, as clients did when the limit was one cap for
every transaction, is rejected for any transaction whose figures add up to
less, unless the chain has turned on
[the exception for old node software](#the-exception-for-old-node-software)
and the transaction is made only of the messages it lists.

**Simulating a paid transaction.** Whether a transaction is zero-fee is
decided by its fee, in simulation as in a block. Clients usually estimate gas
by simulating with a fee of zero, so a transaction made only of fee-exempt
messages that the sender means to pay for is simulated as a zero-fee one: it
gets the zero-fee limits and the admission check, and is rejected in
simulation if it is over a limit (a status update larger than 2,048 bytes, for
example) or over its quota, although it would succeed paid. A paid send of a
fee-exempt message must therefore simulate with a non-zero fee (one unit of
the fee denom is enough) or set its gas by hand. A zero-fee simulation also
leaves the signature out or empty, so leave room under the size limit for it. With this repository's app (`BaseGas` 80,000, `BaseTxBytes` 256,
ceilings 700,000 gas and 50,000 bytes), a transaction of `x/network`
messages has these limits:

| Transaction | Gas limit | Size limit |
|---|---|---|
| One `MsgActivateNode` | 174,000 (80,000 + 94,000) | 640 B (256 + 384) |
| One `MsgDeactivateNode` | 125,000 (80,000 + 45,000) | 512 B (256 + 256) |
| One `MsgUpdateNodeStatus` | 148,000 (80,000 + 68,000) | 2,304 B (256 + 2,048) |
| Five deactivations | 305,000 | 1,536 B |
| Ten activations | 700,000 (the ceiling; the sum is 1,020,000) | 4,096 B |

At most ten activations, ten deactivations and one status update fit in one
zero-fee transaction; a status update larger than 2,048 bytes needs a fee.

## Publishing a list and an admission check

A module with fee-exempt messages publishes its list beside its admission
check and implements `ante.Admission`:

```go
// types/msgs.go
func FeeExemptMessages() []feeexempt.Message {
    gas := func(measured uint64) uint64 { return feeexempt.WithHeadroom(measured, feeexempt.GasUnit) }
    size := func(measured uint64) uint64 { return feeexempt.WithHeadroom(measured, feeexempt.BytesUnit) }
    return []feeexempt.Message{
        {TypeURL: sdk.MsgTypeURL(&MsgDoThing{}), MaxGas: gas(41_200), MaxBytes: size(180), MaxPerTx: 1},
    }
}

// keeper/admission.go
func (k Keeper) AdmitFeeExempt(ctx context.Context, msg sdk.Msg) error {
    switch m := msg.(type) {
    case *types.MsgDoThing:
        // check the signer's standing; roll and count its daily quota
        // (feeexempt/counter); return an error to reject the transaction
    default:
        return types.ErrUnauthorized.Wrapf("%s is not fee-exempt", sdk.MsgTypeURL(msg))
    }
    return nil
}
```

`MaxGas` and `MaxBytes` come from a measurement of the costliest valid message
of the type (in the stored state that makes it cost most), with headroom. A
test should fail if a message comes to cost more than its figure; this
repository's is `app/feeexempt_measure_test.go`. `MaxPerTx` is a choice: how
many of the type one free transaction may carry. A rule such as "one vote per
transaction" is a quantity of 1.

The admission check runs in the ante chain, so its writes are committed even
when the handler fails. For a transaction the gate admitted, handlers re-read
the counters and do not increment them again. Any check that only admission
makes is skipped by a transaction that pays a fee, so a check that must always
hold belongs in the handler too.

### Counting a paid message

A paid transaction skips admission, so the gate counts nothing for it. A module
that wants the same quota to apply to paid messages counts them in the handler,
on the same counter. `feeexempt.Admitted(ctx)` tells the handler which case it
is in:

```go
func (s msgServer) DoThing(ctx context.Context, msg *types.MsgDoThing) (*types.MsgDoThingResponse, error) {
    if !feeexempt.Admitted(ctx) {
        // Paid: admission did not run. Make its checks and count the message
        // here, on the counter AdmitFeeExempt uses.
        if err := s.k.countDoThing(ctx, msg); err != nil {
            return nil, err
        }
    }
    // Zero-fee: AdmitFeeExempt has already counted it. Do not count it again.
    ...
}
```

- The mark is true only when the gate admitted the transaction as zero-fee:
  the fee was zero, every message is listed, and every message passed its
  admission check. It is false for a paid transaction, even one made only of
  listed messages, and for a transaction that mixes listed and other messages.
  A transaction the gate rejects never reaches a handler.
- The mark is on the transaction's context, not on one message. It is true
  for everything run in an admitted transaction's context: its top-level
  messages, any message a handler itself dispatches (for example through
  authz's `DispatchActions`), and any keeper called from them. Only the
  top-level messages went through admission and were counted there. A
  fee-exempt message's handler must therefore not execute other messages
  whose handlers count: they would see the mark and count nothing.
- It is not part of the transaction. It comes from the transaction and the
  ante chain's result, so every node sees the same value.
- It does not carry from one transaction to the next: each transaction starts
  from a fresh context, and the gate clears the mark for any transaction it
  does not admit, even if the context it is given carries one.
- Its context key is in `feeexempt/internal/admitted`, and Go does not let a
  package outside this module import an internal package. A key of another
  package's own type is a different key. So no other module sets the mark by
  accident. It is not a security boundary against code compiled into the
  node: such code can build a gate of its own to get a marked context, or
  copy a marked context's base context onto another.
- `CheckTx` runs no message handlers, so a paid message counted in its handler
  is counted when the block runs, not at `CheckTx`. An over-quota paid message
  therefore reaches a block and fails there, paying its fee.
- For the same reason the mempool check, and the state a proposer builds a
  block from, never include counts made in handlers. A zero-fee transaction
  can therefore pass `CheckTx` and then fail admission in the block, when
  paid messages earlier in that block used up the quota. It pays nothing,
  and such failures are bounded by the quota left at the start of the block.
- `x/network` does not use the mark: its handlers count nothing.

### Checking a message is fee-exempt

`Gate.IsFeeExempt(typeURL)` reports whether a message type is in the gate's
list. It reads no state. A module whose design depends on a message being
fee-exempt can check it when the app starts and refuse to run if it is not:

```go
if !app.FeeExemptGate.IsFeeExempt(sdk.MsgTypeURL(&types.MsgDoThing{})) {
    panic("MsgDoThing must be fee-exempt")
}
```

### An off switch of a module's own

The package has no off switch. A module that wants to turn one of its messages
off without a release adds a setting of its own and checks it in
`AdmitFeeExempt`:

```go
case *types.MsgDoThing:
    params, err := k.Params.Get(ctx)
    if err != nil {
        return err
    }
    if params.DoThingFeeExemptDisabled {
        return types.ErrFeeExemptDisabled
    }
```

A zero-fee transaction carrying the switched-off message is then rejected at
admission (and so at `CheckTx`), and the same message sent with a fee still
works, since a paid transaction skips admission. That holds for broadcast; in
simulation it holds only if the paid transaction is simulated with a non-zero
fee (see [Simulating a paid transaction](#what-a-client-should-declare)),
since simulated with fee zero it is a zero-fee transaction and is rejected at
admission. `x/network` has no such switch.

## The headroom rule

Every gas and size figure and both base figures are the measured cost plus
25%, rounded up to a multiple of 1,000 gas or 64 bytes (`WithHeadroom`, one
place). The measured costs are in the code beside each value, and the app's
measurement test records them, fails if a declared value falls below what it
measures, and fails if the base figures differ from the measurement.

## Measurements

Measured on 2026-12-03 in a real block, with the chain's `nodelabs` bech32
prefix and x/auth's default settings, for both key types a signer may use,
with block times whose timestamps take their widest encoding. Gas is gas used;
size is the encoded transaction. The figures are sized for 32-byte addresses
(FE-5) and a 64-byte node type id; a signer is always a key's 20-byte
address. Each message is measured in the stored state that makes it cost most
(the states are listed in the test, `app/feeexempt_measure_test.go`).

| | secp256k1 | eth_secp256k1 |
|---|---|---|
| A transaction's own cost (from 1 and 10 typical activations) | 42,888 gas, 158 B | 63,820 gas, 169 B |
| Typical activation (20-byte addresses), 1 msg / 10 msgs | 100,591 / 619,919 gas; 356 / 2,140 B | 121,493 / 640,557 gas; 367 / 2,151 B |
| Activation, operator's first (it is registered), 1 msg / then 10 msgs | 114,445 / 758,459 gas; 446 / 3,040 B | 135,347 / 779,097 gas; 457 / 3,051 B |
| Activation, operator with a very large fleet over its activation limit, 1 msg / 10 msgs | 102,966 / 777,489 gas; 448 / 3,040 B | 123,604 / 798,127 gas; 459 / 3,051 B |
| Activation, per msg, worst of the above | 74,947 gas, 290 B | 74,947 gas, 290 B |
| Deactivation signed by the activation key, first of the day / later / 5 msgs | 63,577 / 63,631 / 206,079 gas; 314 / 314 / 930 B | 84,215 / 84,269 / 226,717 gas; 325 / 325 / 941 B |
| Deactivation, per msg, worst of the above | 35,612 gas, 156 B | 35,612 gas, 156 B |
| Status update, empty: on the activation day / node's first tx, a later day / after an update the day before | 68,707 / 76,468 / 63,053 gas; 245–247 B | 89,609 / 97,370 / 83,691 gas; 256–258 B |
| Status update, empty, less the tx's own cost, worst | 33,580 gas, 89 B | 33,550 gas, 89 B |
| Largest status update whose message is within 2,048 bytes: node's first tx, a later day / after an update the day before | 96,459 / 83,053 gas; 2,245 / 2,247 B | 117,361 / 103,691 gas; 2,256 / 2,258 B |

Every measured message is within its type's `MaxBytes` on its own, by its
bytes as sent, which for these messages equal their re-encoding; the test
asserts both. The largest measured messages as sent: activation 253 of 384
bytes, deactivation 118 of 256, status update 2,048 of 2,048.

Ten typical activations from an eth_secp256k1 key under this app's options:
declared 700,000 (the ceiling), used 654,193. Ten activations naming
32-byte addresses use 779,097 to 798,127 gas, over the 700,000 ceiling: they
fit in two transactions, not one.

## Metrics

The gate records Prometheus metrics through the Cosmos SDK's telemetry
package: the fee-exempt messages it admitted and the zero-fee transactions it
refused, and why.

### Turning metrics on

Metrics are off unless the node's `app.toml` turns them on. Set, for
example:

```toml
[telemetry]
enabled = true
prometheus-retention-time = 600   # seconds; any value above 0 turns on the Prometheus output

[api]
enable = true                      # the metrics are served by the API server
```

and restart the node. Prometheus then scrapes
`http://<node>:1317/metrics?format=prometheus` (the API server's address,
`[api] address` in `app.toml`). CometBFT's own metrics are separate: they
are turned on in `config.toml` (`[instrumentation] prometheus = true`) and
served on their own port.

Some settings in `[telemetry]` change what Prometheus shows. `service-name`,
when set, is put in front of every name (`<service-name>_<module>_...`).
`global-labels` adds labels to every counter and gauge, but not to the
`_msg_duration` timings, which are recorded directly through go-metrics.
`enable-hostname-label` adds a `host` label.

A counter or timing that is not updated for longer than
`prometheus-retention-time` is dropped from the output, and starts again from
zero when it is next updated. Pick a retention time well above the scrape
interval. Every count also starts from zero when the node restarts. Use
Prometheus functions that handle resets, such as `rate` and `increase`.

### What the metrics are, and are not

A metric never changes what the chain does. It is recorded after the result
is known, from values the code already holds; it never reads or writes a
store, uses gas, returns an error or panics, so a node with metrics on
computes the same blocks as one with them off. Unlike the modules' metrics, the gate also counts at mempool admission (`CheckTx` and `ReCheckTx`), not only in block execution, because most refusals happen at `CheckTx` and never reach a block. It never counts gas simulation, nor the ante runs of `PrepareProposal` and `ProcessProposal`. So one transaction can be counted at `check`, again at `recheck` after each block it waits through, and at `finalize`; use the `mode` label to tell them apart. Labels only take
values from fixed sets defined in code (message names, results, error
codespaces and codes, type IDs, statuses, reasons); never an address, a date,
a height, a root, an ID, an amount or free text. Amounts are approximate:
they are base units held as 32-bit floats, good for trends and alerts; use
the chain's queries for exact figures.

### The metrics

| Name | Type | Labels | Meaning |
|---|---|---|---|
| `feeexempt_admitted` | counter | `mode`, `msg_type` | One per message of a zero-fee transaction every one of whose messages passed its admission check. `mode` is `check`, `recheck` or `finalize`; `msg_type` is the message's type URL, always one of the listed fee-exempt types. |
| `feeexempt_refused` | counter | `mode`, `reason`, `msg_type`, `codespace`, `code` | One per zero-fee transaction the gate refused. `reason` is `tx_decode` (its messages could not be read as sent), `too_many_msgs`, `msg_too_large`, `gas_limit`, `tx_too_large`, `admission` (a module's admission check refused a message) or `no_route` (never expected). `msg_type` is the type URL of the message that caused it, or `""` for a refusal of the whole transaction (`tx_decode`, `gas_limit`, `tx_too_large`) and for `no_route`. `codespace` and `code` are the error's. |

An admitted transaction can still fail later in the ante chain (its
signature, for example) or in its messages; `feeexempt_admitted` counts what
the gate let through, not what the block kept.

## Values

| | `MaxGas` | `MaxBytes` | `MaxPerTx` | From |
|---|---|---|---|---|
| `DefaultBaseGas` / `DefaultBaseTxBytes` | 80,000 | 256 | | 63,820 gas, 169 B (eth_secp256k1) |
| `MsgActivateNode` | 94,000 | 384 | 10 | 74,947 gas, 290 B |
| `MsgDeactivateNode` | 45,000 | 256 | 10 | 35,612 gas, 156 B |
| `MsgUpdateNodeStatus` | 68,000 | 2,048 | 1 | 33,580 gas + 10 gas × 2,048 B |

The status update's gas is almost all the charge per byte of the transaction
(x/auth's `tx_size_cost_per_byte`, 10), so its gas figure is derived from its
size figure. Its size figure is a choice about how much free block space one
status update may take (FE-10): 2,048 bytes, more than five times the largest
status update seen on a live chain (363 bytes). It admits about four of the
seven payload fields at their 512-byte maximum and no workloads. A larger
status update, up to the largest valid one (about 55,000 bytes), needs a fee.

Three limits of the derivation:

- The figures are sized for addresses of up to 32 bytes. Real account
  addresses are 20 bytes, and 32 covers derived and module-style accounts. A
  message naming a longer address (the SDK accepts up to 255 bytes) exceeds
  its figures: as a zero-fee transaction it is rejected, and it must be sent
  with a fee (`app/feeexempt_measure_test.go`, `OverlongAddressNeedsFee`).
- x/network sets no length limit on a node type id. A chain that registers an
  id longer than 64 bytes has activations that cost more than the figures;
  they fail the limits and need a fee (FE-7).
- The base figures are measured with no memo. A memo costs 10 gas a byte and
  its bytes, and only the headroom absorbs it. A long one can take a
  transaction over its size limit before x/auth's `max_memo_characters` (256):
  at the measured sizes a deactivation (32-byte node, eth_secp256k1) has 187
  bytes to spare and an activation naming 32-byte addresses 181 (273 with
  20-byte addresses); a status update has about 2,000 when its message is
  small.

## Memo, fee granter and timeout height (FE-4)

Recorded, not changed by this package (`app/feeexempt_audit_test.go`,
`ZeroFeeTxFields`):

- A **memo** is allowed, up to x/auth's `max_memo_characters`.
- A **timeout height** is allowed.
- A **fee granter** is allowed only if it has granted the signer a fee
  allowance: x/auth's fee deduction asks x/feegrant to use the grant even for a
  zero fee (nothing is drawn from it), and fails with "fee-grant not found"
  without one.

## Upgrade guide

From v0.4.0-alpha.2, where the caps on a zero-fee transaction were the
`x/network` settings `max_gasless_gas`, `max_gasless_msgs` and
`max_gasless_tx_bytes` (fields 8 to 10, `x/network` consensus version 2):

- **Ordinary module migrations only.** `x/network` goes from consensus version
  2 to 3; `Migrate2to3` rewrites its settings without fields 8 to 10 and keeps
  every other field. The chain's upgrade handler is the standard one:

  ```go
  app.UpgradeKeeper.SetUpgradeHandler(upgradeName, func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
      return app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
  })
  ```

- **No store.** Nothing about fee exemption is stored, so there is no store to
  add and no store loader.
- **Nothing copied.** The old caps are dropped, not carried anywhere. Read
  your chain's values before the upgrade if you want them.
- **Pass your own ceilings.** Decide what to pass as `Options.MaxGas` and
  `Options.MaxTxBytes`. A chain that ran with 700,000 gas and 50,000 bytes
  passes those. `max_gasless_msgs` has no single replacement; the per-type
  `MaxPerTx` quantities stand in for it.
- **Register every module's list.** A chain's own modules with fee-exempt
  messages (for example an attestation module) must publish a list and an
  admission check in the same upgrade (FE-9), or their messages stop being
  fee-exempt.
- **Clients first.** A zero-fee transaction that declares more gas than its
  limit is rejected, and so is one with two status updates. Ship node software
  that declares gas at or under each transaction's limit and sends each status
  update on its own before upgrading (plan section 7).

A genesis file that still sets `max_gasless_tx_bytes` (field 10) is rejected
by the new binary. `max_gasless_gas` and `max_gasless_msgs` (fields 8 and 9)
are known again as deprecated read-only fields, for old node software (see
[the exception](#the-exception-for-old-node-software)): a genesis file that
sets them is accepted and the values are ignored.

This repository's app (`nodelabsd`, a test chain) ships no upgrade handler, so
a live upgrade cannot be run with this binary. The app's test
`MigrationFromV040Alpha2` (`app/feeexempt_migration_test.go`) covers it:
starting from committed state shaped like v0.4.0-alpha.2 (`x/network` at
version 2 with non-default caps in fields 8 to 10) it runs the module
migrations, and finds the settings rewritten without those fields, export and
import round-tripping, and zero-fee transactions working afterwards.

## Release notes

This repository keeps no changelog, so the breaking changes of this release
are recorded here.

- **`x/network/ante` is gone.** Import `feeexempt/ante` and build a gate with
  `NewGate(opts, regs...)`; take its four pieces into your ante chain as above.
  `networktypes.GaslessMessages()` is now `FeeExemptMessages()` and returns
  the four figures for each message; `CheckAndConsumeGaslessQuota` is now
  `AdmitFeeExempt`.
- **`x/network` settings no longer have `max_gasless_gas`, `max_gasless_msgs`
  or `max_gasless_tx_bytes`.** Genesis files that set `max_gasless_tx_bytes`
  are rejected; `max_gasless_gas` and `max_gasless_msgs` are deprecated
  read-only fields that the `Params` query fills in from the chain's code
  (zero unless the chain turns on the exception for old node software), and
  are ignored in a genesis file or an update.
  Governance can no longer change these limits: they are code and consensus
  rules, and changing one needs a coordinated chain upgrade at a set height.
  Existing chains need an upgrade (`x/network` consensus
  version 3); see the upgrade guide.
- **A zero-fee transaction's limits depend on its messages.** Its gas and size
  limits are the base figures plus the sum of its messages' figures, under the
  chain's optional ceilings, and each message must be within its type's size.
  A client that declares a fixed gas limit above its transaction's limit (for
  example 700,000 for one status update, whose limit is 148,000) is rejected.
- **A zero-fee transaction may carry one status update.** One carrying more is
  rejected; before, up to ten were accepted. Activations and deactivations stay
  at ten each.
- **A module with fee-exempt messages of its own must publish the four figures
  for each** (`TypeURL`, `MaxGas`, `MaxBytes`, `MaxPerTx`) and implement
  `AdmitFeeExempt`.
- **There is no off switch, query or settings module for fee exemption.** A
  module that needs a switch checks its own setting in its admission check.
- **A message's size is checked as sent as well as re-encoded.** A zero-fee
  message padded with fields the decoder drops is rejected, and a zero-fee
  transaction whose messages cannot be read from its bytes is rejected with
  `ErrTxDecode`.
- **A paid send of a fee-exempt message must simulate with a non-zero fee**
  (or set its gas by hand); simulated with fee zero it gets the zero-fee
  limits.
