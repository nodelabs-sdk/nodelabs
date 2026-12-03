# `x/feeexempt`

Fee exemption: listed messages may be sent in a transaction that pays no fee.
Some chains call this mechanism "gasless"; gas is still metered and limited, so
this module calls the messages **fee-exempt** and such a transaction
**zero-fee**.

The module has two parts:

- **`ante`**, the gate. An app builds one `Gate` from every module's fee-exempt
  messages and takes from it everything its Cosmos ante chain needs: the
  zero-fee test, the limits, the fee-floor skip, the fee checker and the
  admission decorator.
- **The settings module** (`feeexempt`, store key `feeexempt`), which holds the
  limits on a zero-fee transaction and the off switch, changed by governance.

It also holds `counter`, the day-rollover rule of the daily counters that
admission checks keep.

`x/feeexempt` imports no other Node Labs SDK module.

## What makes a transaction zero-fee

A transaction is zero-fee when all of these hold:

- it carries at least one message;
- every top-level message is a fee-exempt message of some registered module;
- none of them is switched off (`disabled_messages`);
- its declared fee is exactly zero.

Anything else is an ordinary transaction and pays: a transaction that mixes a
fee-exempt message with any other, a fee-exempt message wrapped in an authz or
group execution (the wrapper is not listed), a transaction with no messages.
A fee-exempt message cannot arrive as an Ethereum transaction: the EVM ante
path accepts only `MsgEthereumTx`.

A zero-fee transaction:

1. must fit its limits (below), checked before `SetUpContextDecorator` hands out
   a gas meter;
2. skips the fee-floor decorator (`MinGasPriceDecorator`) and clears the fee
   checker with no fee and **priority zero**;
3. has every message sent to its module's admission check, after signature
   verification. The check verifies the signer's standing and counts the
   message against a daily quota. Its writes are kept even if the message
   handler then fails, and an over-quota message is rejected at `CheckTx`.

A transaction that pays a fee skips admission altogether, so it is not counted
against any quota (open question FE-3 in
`docs/fee-exemption-implementation-plan.md`).

## Wiring

Each module publishes its fee-exempt messages, with allowances, and implements
`ante.Admission` (`AdmitFeeExempt(ctx, msg) error`):

```go
regs := []feeexemptante.Registration{
    {Messages: networktypes.FeeExemptMessages(), Admission: app.NetworkKeeper},
    // a chain's own modules here
}

// The keeper needs the merged list (to validate disabled_messages and to
// answer the Messages query); the gate needs the keeper as its settings
// source. Both come from the same registrations.
msgs, err := feeexemptante.MergeMessages(regs...)
app.FeeExemptKeeper = feeexemptkeeper.NewKeeper(cdc, storeService, logger, authority, msgs)
app.FeeExemptGate, err = feeexemptante.NewGate(app.FeeExemptKeeper, regs...)
```

`NewGate` and `MergeMessages` fail if a message is listed twice, has an empty
type URL or a zero allowance, or if a registration lists no messages or has no
admission check. Every listed message therefore has an admission route.

In the Cosmos ante chain, in this order:

| Gate method | Place |
|---|---|
| `CapsDecorator()` | Before `SetUpContextDecorator`, and first of the four |
| `SkipIfZeroFee(cosmosante.NewMinGasPriceDecorator(...))` | Where `MinGasPriceDecorator` was |
| `FeeChecker(delegate)` | The `TxFeeChecker` given to `NewDeductFeeDecorator` |
| `AdmissionDecorator()` | After `SigVerificationDecorator` and `IncrementSequenceDecorator` |

The caps decorator decides whether the transaction is zero-fee, reads the
settings once, and records its answer in the context for the other three. The
answer is bound to that transaction value and its context key is unexported,
so it cannot be reused for another transaction or set from outside the ante
chain. Because the read happens before any gas meter is handed out, a zero-fee
transaction's gas does not depend on the size of the settings. Without the
recorded answer the three later uses would each read the settings: 1,054 gas a
read with the default settings and 9,886 with 64 disabled entries, so 3,162 to
29,658 gas per zero-fee transaction (measured in `ante/switch_test.go`,
`TestSettingsReadGas`). The app's test `SettingsReadBeforeGasMeter`
(`app/feeexempt_audit_test.go`) shows that the same zero-fee transaction uses
the same gas through the app's ante chain with no disabled entries and with
some. A deciding read costs about 535 ns (2,228 ns with 64 entries) against
150 ns for the recorded answer.

If the settings cannot be read, a transaction that would otherwise be
zero-fee is rejected by the caps decorator with `ErrSettingsUnavailable`
(codespace `feeexempt`, code 1102). A paid transaction never reads them.

This app's order is fixed by a test (`app/feeexempt_audit_test.go`,
`AnteOrder`).

## Settings

| Setting | Default | Rule |
|---|---|---|
| `max_gas` | 700,000 | > 0 |
| `max_msgs` | 10 | > 0 |
| `max_tx_bytes` | 50,000 | > 0 |
| `base_gas` | 80,000 | > 0 |
| `base_tx_bytes` | 256 | > 0 |
| `disabled_messages` | empty | at most 64; sorted; no duplicates; each a fee-exempt message of the binary |

A base amount may be larger than its cap; the cap then applies alone.

Changed by `MsgUpdateParams`, signed by the module's authority (governance by
default, configurable through the module config or `NewKeeper`). There is no
owner and there are no access grants. Queries: `params`, and `messages`, which
lists every fee-exempt message with its allowances and whether it is switched
off. The list is compiled into the binary, so the query is the only way for a
client to see it.

Genesis holds the settings. `ValidateGenesis` on the app module (what
`nodelabsd genesis validate-genesis` runs) also rejects a `disabled_messages`
entry that is not a fee-exempt message; `InitGenesis` checks it again.

## Limits on a zero-fee transaction

For a zero-fee transaction with messages m₁…mₙ:

- message count ≤ `max_msgs`
- declared gas ≤ min(`max_gas`, `base_gas` + Σ MaxGas(mᵢ))
- encoded size ≤ min(`max_tx_bytes`, `base_tx_bytes` + Σ MaxBytes(mᵢ))

The limits are on the transaction, not on each message: the allowances of all
its messages are added up. In a transaction of several messages, one message
may use more than its own allowance as long as the transaction stays within
the total. For example, a status update beside nine others may take up to the
size limit of the ten together, less what the other nine take.

Sums saturate rather than wrap. The size check is skipped when the transaction
bytes are empty (simulation). A rejection says what the limit was and how it
was reached, for example:

```
zero-fee tx declares 174001 gas, its limit is 174000: base_gas 80000 + allowances 94000 of its 1 msgs (the max_gas cap 700000 is larger): invalid gas limit
```

A client should declare at most the limit; a fixed gas limit above a
transaction's allowances is rejected. A transaction the caps reject reports
`gas_wanted` 0 and uses no gas.

### What a client should declare

The gas a client declares for a zero-fee transaction must be at or under
`base_gas` plus the sum of its messages' gas allowances (and under `max_gas`),
and the encoded transaction must be at or under `base_tx_bytes` plus the sum
of their size allowances (and under `max_tx_bytes`). Declaring the whole
`max_gas` cap, as clients did before this module, is rejected for any
transaction whose allowances add up to less.

With the default settings, a transaction of one `x/network` message has these
limits:

| Message | Gas limit | Size limit |
|---|---|---|
| `MsgActivateNode` | 174,000 (80,000 + 94,000) | 640 B (256 + 384) |
| `MsgDeactivateNode` | 125,000 (80,000 + 45,000) | 512 B (256 + 256) |
| `MsgUpdateNodeStatus` | 148,000 (80,000 + 68,000) | 2,304 B (256 + 2,048) |

For more messages, add each one's allowance: five deactivations may declare
305,000 gas and take 1,536 bytes; ten activations reach the `max_gas` cap,
700,000, and may take 4,096 bytes.

A client need not hard-code these. The `Messages` query
(`nodelabsd query feeexempt messages`, `GET /nodelabs/feeexempt/messages`)
returns each fee-exempt message's `max_gas` and `max_bytes` allowance and
whether it is switched off, and the `Params` query
(`nodelabsd query feeexempt params`, `GET /nodelabs/feeexempt/params`) returns
`base_gas`, `base_tx_bytes` and the caps.

### The headroom rule

Every allowance and base amount is the measured cost plus 25%, rounded up to a
multiple of 1,000 gas or 64 bytes (`types.WithHeadroom`, one place). The
measured costs are in the code beside each value, and the app's measurement
test (`app/feeexempt_measure_test.go`) records them and fails if a declared
value falls below what it measures.

### Measurements

Measured on 2026-12-03 in a real block, with the chain's `nodelabs` bech32
prefix and x/auth's default settings, for both key types a signer may use,
with block times whose timestamps take their widest encoding. Gas is gas used;
size is the encoded transaction. The allowances are sized for 32-byte
addresses (FE-5) and a 64-byte node type id; a signer is always a key's
20-byte address. Each message is measured in the stored state that makes it
cost most (the states are listed in the test, `app/feeexempt_measure_test.go`).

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
| Largest status update within 256 + 2,048 bytes: node's first tx, a later day / after an update the day before | 97,049 / 83,623 gas | 117,841 / 104,151 gas |

Ten typical activations from an eth_secp256k1 key under the default settings:
declared 700,000 (the cap), used 654,193. Ten activations naming 32-byte
addresses use 779,097 to 798,127 gas, over the `max_gas` cap: they fit in
two transactions, not one.

### Values

| | MaxGas | MaxBytes | From |
|---|---|---|---|
| `base_gas` / `base_tx_bytes` | 80,000 | 256 | 63,820 gas, 169 B (eth_secp256k1) |
| `MsgActivateNode` | 94,000 | 384 | 74,947 gas, 290 B |
| `MsgDeactivateNode` | 45,000 | 256 | 35,612 gas, 156 B |
| `MsgUpdateNodeStatus` | 68,000 | 2,048 | 33,580 gas + 10 gas × 2,048 B |

The status update's gas is almost all the charge per byte of the transaction
(x/auth's `tx_size_cost_per_byte`, 10), so its gas allowance is derived from
its size allowance. Its size allowance is a choice about how much free block
space one status update may take (FE-10): 2,048 bytes, more than five times
the largest status update seen on a live chain (363 bytes). It admits about
four of the seven payload fields at their 512-byte maximum and no workloads.
A larger status update, up to the largest valid one (about 55,000 bytes),
needs a fee when sent on its own. Sent with other fee-exempt messages in one
transaction it may use what their allowances leave over, since the limit is
on the transaction (see "Limits on a zero-fee transaction").

Three limits of the derivation:

- The allowances are sized for addresses of up to 32 bytes. Real account
  addresses are 20 bytes, and 32 covers derived and module-style accounts. A
  message naming a longer address (the SDK accepts up to 255 bytes) exceeds
  its allowance: as a zero-fee transaction it is rejected, and it must be sent
  with a fee (`app/feeexempt_measure_test.go`, `OverlongAddressNeedsFee`).
- x/network sets no length limit on a node type id. A chain that registers an
  id longer than 64 bytes has activations that cost more than the allowance;
  they fail the limit and need a fee.
- The base amounts are measured with no memo. A memo costs 10 gas a byte and
  its bytes, and only the headroom absorbs it. A long one can take a
  transaction over its size limit before x/auth's `max_memo_characters` (256):
  at the measured sizes a deactivation (32-byte node, eth_secp256k1) has 187
  bytes to spare and an activation naming 32-byte addresses 181 (273 with
  20-byte addresses); a status update has about 2,000.

## The off switch

A message type in `disabled_messages` is not fee-exempt. A zero-fee
transaction holding it takes the ordinary path, where the fee checks reject a
zero fee; it reaches no admission check, so it uses no quota. The same message
sent with a fee still works, and taking the entry out restores it.

Two things to know:

- On a chain whose minimum fee is zero, the ordinary path accepts a zero fee,
  so the switch does not stop the message. That is already true of every
  unlisted message on such a chain.
- A node's own address holds no coins, so switching off a node-signed message
  stops that message for practical purposes. That is the intent.

## Memo, fee granter and timeout height (FE-4)

Recorded, not changed by this module (`app/feeexempt_audit_test.go`,
`ZeroFeeTxFields`):

- A **memo** is allowed, up to x/auth's `max_memo_characters`.
- A **timeout height** is allowed.
- A **fee granter** is allowed only if it has granted the signer a fee
  allowance: x/auth's fee deduction asks x/feegrant to use the grant even for a
  zero fee (nothing is drawn from it), and fails with "fee-grant not found"
  without one.

## Upgrading from `x/network` version 2

A chain on `x/network` consensus version 2 (v0.4.0-alpha.2) holds the three
caps in the `x/network` settings as `max_gasless_gas`, `max_gasless_msgs` and
`max_gasless_tx_bytes` (fields 8 to 10). Version 3 removes them; they become
`max_gas`, `max_msgs` and `max_tx_bytes` here.

This repository's app (`nodelabsd`, a test chain) ships no upgrade handler. A
chain built on these modules writes its own, which makes three calls, in this
order:

```go
app.UpgradeKeeper.SetUpgradeHandler(upgradeName, func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
    // Already at x/network version 3: the caps were moved before and none
    // are left to read. Run the migrations only.
    if fromVM[networktypes.ModuleName] >= 3 {
        return app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
    }
    // 1. Read the caps with the version 2 settings type.
    gas, msgs, size, err := app.NetworkKeeper.LegacyFeeExemptCaps(ctx)
    if err != nil {
        return nil, err
    }
    // 2. Run the migrations: x/network 2->3 drops the fields; x/feeexempt is
    //    created with its default settings.
    vm, err := app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
    if err != nil {
        return nil, err
    }
    // 3. Write the caps. A chain may raise or lower them here.
    if err := app.FeeExemptKeeper.ImportCaps(ctx, gas, msgs, size); err != nil {
        return nil, err
    }
    return vm, nil
})
```

The store loader must add the `feeexempt` store when the node restarts at the
upgrade height, before the app loads its latest version:

```go
plan, err := app.UpgradeKeeper.ReadUpgradeInfoFromDisk()
if err != nil {
    panic(err)
}
if plan.Name == upgradeName && !app.UpgradeKeeper.IsSkipHeight(plan.Height) {
    app.SetStoreLoader(upgradetypes.UpgradeStoreLoader(plan.Height,
        &storetypes.StoreUpgrades{Added: []string{feeexempttypes.StoreKey}}))
}
```

Run these steps once per chain. After the migration there are no caps left to
read: `LegacyFeeExemptCaps` returns an error, and a handler that returns an
error halts the chain at the upgrade height. So a handler that might run on a
chain already at `x/network` version 3 (a second upgrade name with the same
handler, or a chain that started on a binary with version 3) must skip the
copy, as the first lines of the example do.

The app's tests (`app/feeexempt_upgrade_test.go`) register this handler on
the test's app, run it on state shaped like v0.4.0-alpha.2 with non-default
caps and find them in `x/feeexempt` afterwards, run it again on the migrated
chain, and load a database written without the `feeexempt` store through
`UpgradeStoreLoader` with these store upgrades.

What goes wrong if the order is wrong:

- **Reading after the migrations.** Version 3's settings type drops fields 8
  to 10 on decode, and `Migrate2to3` rewrites the record without them.
  `LegacyFeeExemptCaps` then finds no caps and returns an error, so the
  handler fails (the chain halts at the upgrade until a fixed binary runs it)
  rather than importing zeros.
- **Importing before the migrations.** `x/feeexempt` has no settings yet, so
  `ImportCaps` fails. Run in a different order by a module migration instead,
  the outcome would depend on the order in which the SDK runs a new module's
  genesis and an old module's migration (alphabetical by default, which puts
  `feeexempt` first), which is why the copy is in the handler.
- **Not importing at all.** Nothing fails: the chain runs with the defaults
  (700,000 / 10 / 50,000) and its own values are lost.
- **No store loader.** The `feeexempt` store is not added at the upgrade
  height as a new store; the multistore has no committed version of it to
  load. Do not rely on what happens then (not tested here); add the loader.

`ImportCaps` sets the three caps, keeps the other settings, and rejects a
zero. A cap below `base_gas` or `base_tx_bytes` is accepted.

## Release notes

This repository has no changelog file, so the breaking changes of this module
are recorded here.

- **`x/network/ante` is removed.** Import `x/feeexempt/ante` and build a
  `Gate` from your modules' registrations; take its four uses into your ante
  chain as above. `networktypes.GaslessMessages()` is now
  `FeeExemptMessages()` and returns allowances; `CheckAndConsumeGaslessQuota`
  is now `AdmitFeeExempt`.
- **`x/network` settings no longer have `max_gasless_gas`, `max_gasless_msgs`
  or `max_gasless_tx_bytes`.** They are the `x/feeexempt` settings `max_gas`,
  `max_msgs` and `max_tx_bytes`. Genesis files that set the old fields are
  rejected. Existing chains need an upgrade (`x/network` consensus version 3);
  see the upgrade guide above.
- **A zero-fee transaction's limits now depend on its messages.** Its gas and
  size limits are `base` plus the sum of its messages' allowances, capped as
  before. The limits are on the whole transaction, not on each message. A
  client that declares a fixed gas limit above its messages' allowances (for
  example 300,000 for one status update, whose limit is 148,000) is rejected
  and must declare at most the limit (see "What a client should declare"). A
  zero-fee transaction holding one status update is limited to 2,304 bytes;
  in a transaction of several messages a status update may take more, as long
  as the transaction stays within its total. A message naming an address
  longer than 32 bytes exceeds its allowance and, sent on its own, needs a
  fee.
