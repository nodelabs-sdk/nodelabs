# Fee exemption (`x/feeexempt`) — implementation plan

*Status: revision 7, 2026-12-03. Section 2 lists what is decided. Section 9 lists what is not. All six stages are built on `feature/fee-exemption` (section 7) and audited; the audit's findings are fixed, or moot where they concerned the app's upgrade handlers, which are deleted (section 9a). The per-message allowances are final: FE-5 and FE-10 were decided on 2026-12-03 and applied (section 5.3).*

Revision 7 deletes this repository's upgrade handlers (section 2, section 6, FE-2) and records what was done about each audit finding (section 9a). The migration stays as a library for chains with their own handler.

Revision 6 records the audit of the finished work (section 9a) and corrects FE-2. Revision 5 recorded three decisions and the final allowances. FE-8: a zero-fee transaction that declares more gas than its limit is rejected, so the node software changes before the chain upgrades (section 6, rollout order). FE-5 and FE-10: the allowances are sized for 32-byte addresses and a 2,048-byte status update, re-measured and applied (section 5.3).

Revision 4 adds what TSC's chain shows about real zero-fee traffic (section 5.3a), which answers FE-1 and raises FE-8 and FE-9.

Revision 3 records stages 4 to 6 as built, the values now in the code (section 5.3), how the settings are read once per transaction (section 5.5), and three findings from the build (FE-5, FE-6, FE-7). Revision 2 recorded stages 1 to 3 as built and what building them showed: the settings no longer require the base amounts to be below the caps, both of this app's upgrade handlers carry the caps over, the keeper takes its message list from the registrations, and the measurements for stage 4 are in section 5.3.

This is the build plan for moving the "gasless" mechanism out of `x/network` into a shared module, `x/feeexempt`, and for the changes that go with the move. It covers the layout, the interfaces, the build order, the migration and the tests.

The design it follows is the *Plan* document on feature F-43, *Fee-Exemption (Gasless Transactions)*, in the Node Labs SDK product in AppStudio. That document is a tentative draft. Where this plan differs from it, section 3 says so.

## 1. Summary

- Today a transaction made only of listed messages may pay no fee. Gas is still metered and capped. Each message must pass its module's admission check, which also counts it against a daily quota. The code is in `x/network/ante`, and the three caps on such a transaction are settings of `x/network`.
- This work moves the mechanism into a new Go module, `x/feeexempt`, renames it, and gives the caps their own small settings module.
- It also adds two things: a gas and size allowance per message type, and a governance switch that stops one message type being fee-exempt.
- All of it is built in one piece of work, on the branch `feature/fee-exemption`, cut from `main`.
- It breaks two things for chains that use the SDK: the import path `x/network/ante` is removed, and the `x/network` settings lose three fields, which changes genesis files and needs an upgrade.

## 2. Decisions

| Decision | Source |
|---|---|
| All seven changes in the AppStudio plan are built, in one piece of work. None is deferred. | Review, 2026-12-03 |
| The name is **fee-exempt** for the mechanism and its messages, and **zero-fee** for a transaction that uses it. "Gasless" is removed from Go names, comments and documents. | Review, 2026-12-03 |
| The caps live in a small module of their own, `x/feeexempt`. Governance can change them. | Review, 2026-12-03 |
| The old import path `x/network/ante` is removed outright. No compatibility aliases. | Review, 2026-12-03 |
| The migration must be usable from another chain's upgrade handler, and it carries over whatever cap values that chain has stored. TSC has already run its own upgrade to the `x/network` version 2 state (in its v4.2), with its own handler, so this repository's `app/upgrades.go` is a reference and not what TSC runs. (That file has since been deleted; see the next row.) | Review, 2026-12-03 |
| This repository's app ships no upgrade handlers; `nodelabsd` is a test chain. The migration stays as a library for chains with their own handler. | Review, 2026-12-03 |
| The Distro Module's branch is rebased onto this one before it registers its vote message. Nothing from either branch goes to `main` until told. | Review, 2026-12-03 |
| The list of fee-exempt messages stays in code. Each module publishes its list and each chain's app merges them. | AppStudio plan, proposed change 3 |
| A zero-fee transaction that declares more gas than its limit is rejected, as built. The gas meter is not capped instead. So the node software must declare gas under the new limits before a chain upgrades (section 6, rollout order). | Review, 2026-12-03 (FE-8) |
| The allowances for activation and deactivation are sized for 32-byte addresses. A message naming a longer address cannot be sent with no fee and pays one. | Review, 2026-12-03 (FE-5) |
| A status update's size allowance is 2,048 bytes. | Review, 2026-12-03 (FE-10) |
| Names that are stored on chain or appear in genesis files keep their current spelling: the `gasless_counters` genesis field, the `GaslessCounter` and `ActivityCounter` proto messages, store prefix 14, and the counter kinds. | Working decision, 2026-12-03. Renaming them would change the genesis format a second time for no gain in behaviour. |

## 3. Where this plan differs from the AppStudio document

| The document says | What is true on `main` | What this plan does |
|---|---|---|
| It describes v0.2.0 | `main` is v0.4.0-alpha.2, and the repository is now several Go modules | Plans against `main` |
| The Network Module has four fee-exempt messages | It has three. `MsgAuthorizeActivationKey` has paid a fee since PR #3 | Three: activate, deactivate, status update |
| A transaction's limit is the sum of its messages' allowances | A transaction costs gas before any message runs: `app/upgrades.go` records about 47,000 for a transaction of activations | Limit = a base amount for the transaction + the sum of the allowances (section 5.3) |
| The caps default to the Network Module's values | The code default for gas is 300,000, which fits only four activations in a transaction that allows ten messages. The existing upgrade handler raises it to at least 700,000 | New chains default to 700,000. Existing chains keep their stored value |
| Nothing about breaking changes | Chains import `x/network/ante` today, and genesis files carry the three cap fields | Both are release-note items (section 8) |

## 4. Layout

One new Go module with its own `go.mod`, like `x/network` and `x/license`.

```
proto/feeexempt/v1/          settings, genesis, query, tx
proto/feeexempt/module/v1/   module config, if x/network has one to mirror
api/feeexempt/               generated pulsar code (existing api module)
x/feeexempt/
  go.mod
  module.go  autocli.go      wired the way x/network is
  types/                     Message, Params, keys, errors, codec, genesis
  keeper/                    settings store, MsgUpdateParams, queries, genesis
  ante/                      the gate: zero-fee test, fee checker, caps, admission
  counter/                   the rolling daily counter helper
  README.md
```

Dependency rules:

- `x/feeexempt` imports no other Node Labs SDK module. It must not import `x/network`.
- `x/network` imports `x/feeexempt` for the message type and the counter helper. Its admission check stays in `x/network/keeper/admission.go`.
- The app (`app/`, `app/ante/`) wires them together.

Module name and store key: `feeexempt`. Proto package: `feeexempt.v1`.

## 5. Design

### 5.1 What each module publishes

```go
// x/feeexempt/types
type Message struct {
    TypeURL  string // "/network.v1.MsgActivateNode"
    MaxGas   uint64 // most gas one such message may add to a zero-fee transaction's limit
    MaxBytes uint64 // most bytes one such message may add to it
}
```

Each module exposes `FeeExemptMessages() []feeexempttypes.Message`, declared beside its admission check. `x/network`'s `GaslessMessages()` becomes this. The allowances are in the list from the first stage, so the interface is designed once.

### 5.2 The gate

Today the app builds an allowlist and a router separately and passes both, plus the network keeper, to four decorators. A mistake in that wiring is caught only by `HandlerOptions.Validate`. The new package builds one object:

```go
// x/feeexempt/ante
type Admission interface {
    AdmitFeeExempt(ctx context.Context, msg sdk.Msg) error
}
type Registration struct {
    Messages  []types.Message
    Admission Admission
}
type Settings interface {
    FeeExemptSettings(ctx context.Context) (types.Params, error)
}

func NewGate(settings Settings, regs ...Registration) (*Gate, error)
```

`NewGate` fails if a message is listed twice, if an allowance is zero, or if a registration has no admission check. Every listed message therefore has a route by construction.

The settings keeper needs the message list, and the gate needs the keeper as its settings source, so neither can be built from the other. Both are built from the same registrations: `MergeMessages(regs...)` gives the keeper its list, and `NewGate(keeper, regs...)` applies the same checks.

The gate provides everything the app's ante chain needs:

| Method | Replaces | Does |
|---|---|---|
| `IsZeroFee(ctx, tx)` | `IsGaslessTx` | True only if the transaction has at least one message, every message is listed and not switched off, and the fee is exactly zero |
| `CapsDecorator()` | `GaslessCapsDecorator` | Rejects a zero-fee transaction over its limits. Must run before `SetUpContextDecorator` |
| `SkipIfZeroFee(wrapped)` | `SkipForGaslessDecorator` | Skips a fee-floor decorator for zero-fee transactions |
| `FeeChecker(delegate)` | `NewGaslessTxFeeChecker` | Zero fee and zero priority for zero-fee transactions; everything else goes to the delegate |
| `AdmissionDecorator()` | `GaslessAdmissionDecorator` | Sends each message to its module's admission check. Runs after signature verification |
| `Messages()` | — | The merged list, for the settings keeper and the query |

`x/network`'s `CheckAndConsumeGaslessQuota` becomes `AdmitFeeExempt`. Its checks and counters do not change.

A transaction that mixes listed and unlisted messages is not zero-fee; it is an ordinary transaction and pays. That rule is unchanged.

### 5.3 Limits on a zero-fee transaction

For a zero-fee transaction with messages m₁…mₙ:

- gas limit = the smaller of `max_gas` and `base_gas + Σ MaxGas(mᵢ)`
- size limit = the smaller of `max_tx_bytes` and `base_tx_bytes + Σ MaxBytes(mᵢ)`
- message count ≤ `max_msgs`

The transaction's declared gas and its encoded size must not exceed these. The size check is skipped when the transaction bytes are empty, as today under simulation.

`base_gas` and `base_tx_bytes` cover what a transaction costs before any message runs: signature verification, the gas charged per byte, the signatures and the auth info. They are settings, not constants, because they depend on the chain's `x/auth` settings and key type.

Each allowance is set from a measurement of the largest valid message of that type, with headroom, and the measurement is recorded in a test and in the README. Limits on a message's content stay in its own module.

Measured on 2026-12-03 in a real block, with the caps lifted (`app/feeexempt_measure_test.go`). Gas is gas used; size is the encoded transaction.

| Key type | Activate, 1 message | Activate, 10 messages | Each extra activation | Status update, empty | Status update, largest valid | Deactivate |
|---|---|---|---|---|---|---|
| secp256k1 | 99,307 gas, 350 B | 608,423 gas, 2,080 B | 56,568 gas, 192 B | 64,691 gas, 243 B | 600,049 gas, 55,358 B | 66,219 gas, 287 B |
| eth_secp256k1 | 120,209 gas, 361 B | 629,061 gas, 2,091 B | 56,539 gas, 192 B | 85,593 gas, 254 B | 620,687 gas, 55,369 B | 87,121 gas, 298 B |

What follows from them:

- The transaction's own cost is about 43,000 gas with a secp256k1 key and about 64,000 with an eth_secp256k1 key, and about 160 bytes. `base_gas` has to cover the costlier key.
- An activation adds about 56,600 gas and 192 bytes. A deactivation adds about 23,500 gas.
- A status update's gas is almost all the charge per byte of the transaction, about 10 gas a byte. Its gas allowance therefore has to be set from its size allowance, not separately.
- The largest valid status update is 55,358 bytes. That is over the 50,000-byte cap, so it cannot be sent with no fee today either. The size allowance for a status update is a choice about how much free block space one status update may take, and it needs to know what the node software really sends (FE-1).

Values in the code. The rule for headroom is in one place, `x/feeexempt/types/headroom.go`: the measured cost plus 25%, rounded up to a multiple of 1,000 gas or 64 bytes.

| | Gas | Bytes | Measured |
|---|---|---|---|
| `base_gas`, `base_tx_bytes` | 80,000 | 256 | 63,820 gas with an eth_secp256k1 key; 169 bytes |
| Activate | 94,000 | 384 | 74,947 gas and 290 bytes: 32-byte operator and node, 64-byte node type id, by an operator registering itself or one whose fleet is over its activation limit |
| Deactivate | 45,000 | 256 | 35,612 gas and 156 bytes: 32-byte node, signed by its activation key |
| Status update | 68,000 | 2,048, decided (FE-10) | Gas is derived from the size: 33,580 + 10 a byte |

These are sized for 32-byte addresses (FE-5) and a 64-byte node type id, measured with the chain's real address prefix for both key types, in the stored state that makes each message cost most: an operator's first activation and an operator with a very large fleet over its activation limit; a deactivation signed by the activation key; a status update that is a node's first transaction, sent on a day after its activation; and timestamps at their widest encoding. A message naming a longer address exceeds its allowance and must pay a fee; a test shows this for 255-byte addresses. With the default settings, a transaction of one message may declare 174,000 gas for an activation, 125,000 for a deactivation and 148,000 for a status update, at least 45% above the most gas TSC's chain shows such a transaction using (section 5.3a). Ten activations with 20-byte addresses use 654,193 gas, under the 700,000 cap; ten naming 32-byte addresses use up to 798,127 and do not fit in one transaction. A test asserts that every allowance is at least its measured cost, so a change that makes a message dearer fails a test.

### 5.3a What a live chain sends

Read from TSC's public RPC on 2026-12-03 (chain `tsc_87878-1`, `tscd` 4.2.0, height about 1,031,000). Each row is a sample of 200 to 300 recent transactions. Every one paid no fee and succeeded.

| Message | How often | One message | Transaction | Gas declared | Gas used |
|---|---|---|---|---|---|
| Status update | about 5,300 in 2,000 blocks | 46 bytes almost always (an address and an empty payload); largest seen 363 | 266 bytes; largest 572 | 700,000 on every one | about 62,000; largest 80,087 |
| Activate | 546 in 20,000 blocks | 143 bytes | 362 bytes | 700,000 on 177 of 200; 300,000 on 23 | 95,000 to 119,000 |
| Deactivate | 416 in the chain's history | 88 bytes | 290 bytes; 808 for five in one transaction | 700,000 on 299 of 300 | 63,000 to 86,000 |
| `attestation.v1.MsgAttestRwa`, TSC's own module | about 20 a block | 119 bytes | 338 bytes | 700,000 on every one | about 70,200 |

TSC's settings: `max_gasless_gas` 700,000, `max_gasless_msgs` 10, `max_gasless_tx_bytes` 50,000, `status_daily_limit` 10. Its block gas limit is unlimited and its block size limit is 22 MB. `x/auth` charges 10 gas a byte.

What this shows:

- **Clients declare the whole cap.** Nearly every zero-fee transaction declares 700,000 gas and uses about a tenth of it. Under per-message limits every one of them would be rejected (FE-8).
- **Real messages are small.** A status update is 46 bytes, and the largest seen is 363. The allowance was set from this: 2,048 bytes, more than five times the largest seen (FE-10).
- **Addresses are 20 bytes.** That supports sizing the allowances for real addresses, not for the SDK's 255-byte maximum (FE-5).
- **Most zero-fee traffic on TSC is not an `x/network` message.** It is TSC's own attestation message, so TSC's module has to publish an allowance and an admission check under the new interface too (FE-9).

### 5.4 Settings

| Setting | Default | Rule |
|---|---|---|
| `max_gas` | 700,000 | > 0 |
| `max_msgs` | 10 | > 0 |
| `max_tx_bytes` | 50,000 | > 0 |
| `base_gas` | from measurement | > 0 |
| `base_tx_bytes` | from measurement | > 0 |
| `disabled_messages` | empty | at most 64; sorted, no duplicates; each must be a fee-exempt message this binary knows |

- A base amount may be larger than its cap. The limit is the smaller of the cap and the sum, so the cap then applies alone. Requiring the base to be below the cap would make `ImportCaps` fail, and halt the upgrade, on a chain whose stored cap is below the default base.
- Changed by `MsgUpdateParams`, signed by the module's authority. The authority is configurable, with the governance account as the default; it is not hard-coded.
- No owner and no access grants. This module has one protected message.
- The keeper is built with the gate's message list so that it can reject a `disabled_messages` entry that is not a fee-exempt message. A misspelt entry would otherwise switch nothing off without anyone noticing.
- Queries: `Params`, and `Messages`, which lists every fee-exempt message with its allowances and whether it is switched off. The list is in code, so a query is the only way for a client to see it.
- Genesis: the settings. The default genesis passes its own validation.

### 5.5 The off switch

A message type in `disabled_messages` is not fee-exempt. A zero-fee transaction that contains one takes the ordinary path, where the fee checks reject a zero fee. The same message sent with a fee still works.

Two things to state in the README:

- On a chain whose minimum fee is zero, the ordinary path accepts a zero fee, so the switch does not stop the message. That is already true of every unlisted message on such a chain.
- A node's own address holds no coins, so switching off a node-signed message stops that message for practical purposes. That is the intent.

`IsZeroFee` reads the settings, and four decorators call it. Measured, the three reads after the first cost a zero-fee transaction 3,162 gas with default settings and up to 29,658 with 64 switched-off entries, so its gas would depend on a governance setting. The caps decorator therefore decides once, before any gas meter exists, and passes the answer along in the context under a key no other package can set. A later lookup uses it only for the same transaction value. The caps decorator must be the first of the gate's four pieces in the ante chain; the order test checks this. Only a transaction that would otherwise be zero-fee reads the settings at all, and if they cannot be read it is not treated as zero-fee: the caps decorator rejects it with `x/feeexempt`'s `ErrSettingsUnavailable`.

### 5.6 The counter helper

`x/feeexempt/counter` holds the day-rollover rule that `x/network` has in `rollCounter` and `types.SameDay`: a count resets when the block time is on a later UTC day than the last counted action.

`x/network` calls the helper and keeps its stored `ActivityCounter` records, its store prefixes and its genesis fields exactly as they are. No state changes in this stage.

The helper must work for a module with its own counter type, since the Distro Module will use it next. Keep it small: functions over plain values, not a framework.

### 5.7 Changes to `x/network`

- `x/network/ante` is deleted.
- `GaslessMessages()` → `FeeExemptMessages()`, returning allowances.
- `CheckAndConsumeGaslessQuota` → `AdmitFeeExempt`.
- `Params` loses `max_gasless_gas`, `max_gasless_msgs` and `max_gasless_tx_bytes`, fields 8, 9 and 10. The field numbers and names are reserved in the proto.
- `ConsensusVersion` goes from 2 to 3, with `Migrate2to3` (section 6).
- Hand-written Go names and comments drop "gasless". Stored names stay (section 2).
- `README.md` and `docs/module-params.md` are updated.

### 5.8 Changes to the app

- `app/ante/handler_options.go`: one field, the gate, replaces `NetworkKeeper`, `GaslessAllowlist` and `AdmissionRouter`. `Validate` requires it.
- `app/ante/cosmos.go`: the same four decorators in the same positions, taken from the gate.
- `app/app.go`: the `feeexempt` store key, keeper and module; genesis order; the gate built once and given to both the keeper and the ante handler.
- No upgrade handler. The app first got one (section 6), and it was deleted in revision 7: `nodelabsd` is a test chain (section 2).
- `Makefile` and `.github/workflows/test.yml`: `x/feeexempt` added to the module list. Root `go.mod` and `x/network/go.mod`: the new requirement and local replace.
- `scripts/testnet.sh`: genesis no longer sets the three fields on `x/network`.

## 6. Migration

A chain on `x/network` version 2 holds the three caps inside the `x/network` settings. After the upgrade they are in `x/feeexempt`.

The difficulty: once fields 8 to 10 are removed from the proto, the new binary's `Params` type silently drops them when it decodes the stored settings. So the old values must be read with a copy of the old type, and they must be read before anything rewrites the settings.

The pieces, all exported so any chain's handler can call them:

| Piece | Where | Does |
|---|---|---|
| Legacy settings type | `x/network/migrations/v2` | A copy of the version 2 `Params` that still has fields 8 to 10. Used only to decode. |
| `LegacyFeeExemptCaps(ctx)` | `x/network` keeper | Reads the raw stored settings with the legacy type and returns the three values. Returns an error if they are absent or zero, so a handler that calls it too late fails instead of importing zeros. |
| `Migrate2to3` | `x/network` migrator | Rewrites the stored settings without the three fields. |
| `ImportCaps(ctx, gas, msgs, bytes)` | `x/feeexempt` keeper | Sets those three settings, keeps the others, validates. Rejects zeros. |

The order in an upgrade handler:

1. Read the caps with `LegacyFeeExemptCaps`.
2. Run the module migrations. This creates `x/feeexempt` with default settings and runs `Migrate2to3`.
3. Write the caps with `ImportCaps`.

The copy is done in the handler, not inside a module migration, for two reasons: neither module should import the other, and the order in which a new module's genesis and an old module's migration run is not something to depend on.

The upgrade also adds the `feeexempt` store through the upgrade's store loader.

**This repository's app.** It ships no upgrade handlers and installs no upgrade store loader (decided 2026-12-03, section 2): `nodelabsd` is a test chain, and a real chain has its own app and its own handlers. The pieces above stay exported and unchanged so that such a handler can use them. The upgrade guide in `x/feeexempt/README.md` shows a complete handler and store loader. That handler skips the copy on a chain already at `x/network` version 3, because there `LegacyFeeExemptCaps` returns an error and a handler that returns an error halts the chain. The app's tests register that handler on the test's app instance and run it on stored state shaped like v0.4.0-alpha.2 with non-default caps (`app/feeexempt_upgrade_test.go`).

**TSC.** Its handler calls the same three functions and chooses its own floor, or none.

**Rollout order.** Because a transaction that declares more gas than its limit is rejected (section 2), and today's clients declare the whole cap (section 5.3a), a chain that already carries zero-fee traffic upgrades in this order:

1. The node software ships a release that declares gas at or under the new limit for each transaction it sends: `base_gas` plus the sum of its messages' gas allowances (section 5.3). A lower declaration is already valid on the current chain, so this release does not wait for the upgrade.
2. The chain's own modules with fee-exempt messages move to the new interface in the upgrade's binary, and their clients do the same as step 1 (FE-9).
3. Adoption is checked on the chain: sample recent zero-fee transactions of each message type and read the gas each declares. Section 5.3a was read this way.
4. The chain upgrades once the sample shows no transaction above its limit. A node that has not updated has its zero-fee transactions rejected from the upgrade on; it can still send them with a fee.

After the upgrade a client can read the limits from the chain instead of hard-coding them: the `x/feeexempt` `Messages` query returns each message's allowances and `Params` returns the base amounts.

## 7. Build stages

Each stage ends with every module building, vetting and passing its tests.

Status, 2026-12-03: all six stages are built on `feature/fee-exemption`. Build, vet and tests pass in every module under Go 1.23.8, the version CI uses. Two local chains were run. On the new binary, zero-fee activation, status update and deactivation succeeded, and a transaction one gas over its limit and an oversized status update were rejected. In the second, a chain started on a binary built from `main` with non-default caps passed a governance upgrade proposal, stopped at the upgrade height and restarted on the new binary: the `feeexempt` store loaded, the caps arrived unchanged, and zero-fee transactions worked before and after. That run used the app's own handler, which revision 7 deleted (section 6), so it cannot be repeated with this binary; the migration is now tested with a handler defined in the test. Not done: `golangci-lint` is not installed, and `docs/static/openapi.yml` was not regenerated because the Makefile has no target for it. The allowances are final (FE-5, FE-10).

| Stage | Scope | Done when |
|---|---|---|
| 1. Move and rename | `x/feeexempt` scaffold with `types.Message` and the `ante` package. `x/network/ante` deleted. `x/network` publishes its three messages with allowances and implements `AdmitFeeExempt`. The app uses the gate. Until stage 2 the gate's settings come from an adapter over the `x/network` settings, and the allowances are not yet enforced. | The moved tests pass with no dependency on `x/network`. No Go file under `x/feeexempt` imports `x/network`. Behaviour on the local testnet is unchanged: zero-fee activation, status update and deactivation succeed; an oversized one is rejected. |
| 2. Settings module and migration | Protos, keeper, `MsgUpdateParams`, queries, genesis, including `base_gas`, `base_tx_bytes` and `disabled_messages` in the settings. The `x/network` fields removed, version 3, the legacy type, the four migration pieces, the new upgrade handler and store loader (both deleted in revision 7; section 6). The adapter from stage 1 is removed. | A migration test starts from stored state shaped like v0.4.0-alpha.2, with non-default caps, and finds the same values in `x/feeexempt` afterwards. Calling `LegacyFeeExemptCaps` after the migration fails. Export then import gives identical state. |
| 3. Counter helper | `x/feeexempt/counter`; `x/network` uses it. | `x/network`'s existing admission and activity tests pass unchanged. No stored bytes change. |
| 4. Allowances | The limits of section 5.3 enforced in the caps decorator. Gas and size measured for each of the three messages at its largest valid form; allowances and the two base settings set from them. | Boundary tests: at the limit passes, one over fails, for gas and for size, for one message and for ten. Ten activations in one transaction still fit. The measurements are recorded in a test. |
| 5. Off switch | `disabled_messages` takes effect in `IsZeroFee`. | A zero-fee transaction with a switched-off message is rejected by the fee checks and uses no quota. The same message with a fee succeeds. Switching it back on restores it. An entry that is not a fee-exempt message is rejected. |
| 6. Tests, documents, release notes | The audit tests of section 8. `x/feeexempt/README.md`, including an upgrade guide for chains with their own handler. `x/network/README.md`, `docs/module-params.md`. Release notes for the two breaking changes. | The local testnet runs an upgrade from a v0.4.0-alpha.2 binary's state through the new handler, and zero-fee transactions work before and after. (Done before revision 7 deleted the handler.) |

## 8. What the tests must show

The AppStudio plan lists what an audit will look at. Each point is a test.

| Point | Tests |
|---|---|
| Skipping the fee | A transaction mixing a listed and an unlisted message is not zero-fee. A listed message inside an authz or group execution is not zero-fee. A zero-fee transaction with no messages is not zero-fee. A fee-exempt message cannot arrive as an Ethereum transaction. |
| Denial of service | The caps reject before a gas meter is handed out. Zero-fee transactions get priority zero. Quota is used when the message later fails. An over-quota message is rejected at `CheckTx`. |
| Checks that run only at admission | For each `x/network` admission check, a test that the handler makes the same check, so a paid transaction cannot skip it. Any check found only at admission is reported, not fixed silently. |
| Ordering | An app-level test fixes the order: caps before `SetUpContextDecorator`, the fee-floor skip, admission after signature verification. |
| Settings | Every setting has a range test. `disabled_messages` rejects unknown, duplicate and unsorted entries. |

Breaking changes to put in the release notes:

- `x/network/ante` is gone; import `x/feeexempt/ante` and build a gate.
- `x/network` settings no longer have `max_gasless_gas`, `max_gasless_msgs` or `max_gasless_tx_bytes`. Genesis files that set them are rejected.
- A zero-fee transaction's limits now depend on its messages: `base` plus the sum of their allowances, on the whole transaction. A client that declares a fixed gas limit above its messages' allowances is rejected (section 9).

## 9. Open questions

| # | Question | Lean |
|---|---|---|
| FE-1 | What does the node software declare and send today? | **Answered from TSC's chain, 2026-12-03 (section 5.3a).** It declares 700,000 gas, the whole cap, on nearly every zero-fee transaction. A real status update is 46 bytes; the largest seen is 363. |
| FE-8 | Clients declare the whole cap, so the per-message limits reject nearly all of today's zero-fee transactions. What happens to a transaction that declares more gas than its limit? | **Decided 2026-12-03: reject it, as built** (section 2). The other way, capping the gas meter at the limit so that over-declaring is harmless, was not chosen. What follows for a rollout is in section 6. |
| FE-9 | A chain's own modules with fee-exempt messages must move to the new interface in the same upgrade: publish allowances and rename the admission method. On TSC that is the attestation module, which carries most of the zero-fee traffic. | The upgrade guide in `x/feeexempt/README.md` should say so. The work itself is in that chain's repository. |
| FE-10 | What size should the status update allowance be? | **Decided 2026-12-03: 2,048 bytes, applied** (section 5.3). More than five times the largest seen on TSC. Replaces the provisional 8,192. |
| FE-2 | Which upgrade handlers does this repository's app ship? | **Answered 2026-12-03: none.** `nodelabsd` is a test chain, so both handlers were deleted and the migration stays a library for chains with their own handler (section 6). |
| FE-5 | Which form of a message are the allowances sized for? They are sized for 255-byte addresses, the SDK's maximum, so an activation's allowance is four times what a real one uses. Real account addresses are 20 bytes, or 32 for some derived accounts. | **Decided 2026-12-03: 32-byte addresses, applied** (section 5.3). A message with longer addresses cannot be sent with no fee and pays one. |
| FE-6 | One `x/network` check runs only at admission: on a node's first status update of each UTC day, its operator must still be licensed for the node's type (`keeper/admission.go`). The handler does not repeat it, so a status update sent with a fee from a node whose operator is unlicensed succeeds and keeps the node counted as active. Found by the stage 6 audit and documented by a test; not changed, because this work does not change what `x/network` checks. | Repeat the check in the handler, as its own change. The design says every check that decides whether a message is valid is also made in the handler. |
| FE-7 | A node type id has no length limit. The activation allowance assumes 64 bytes, so a longer registered id makes that type's activations exceed it. | Give node type ids a maximum length in `x/network`, as its own change. |
| FE-3 | Do quotas also apply to transactions that pay a fee? Today a paid transaction skips admission, so it is not counted. | Not changed by this work. It is an open question in the design (its Q-9). |
| FE-4 | Should a zero-fee transaction be allowed a memo, a fee granter or a timeout height? | Not changed by this work; behaviour stays as it is. Record what the current code allows in the README. |

## 9a. Audit, 2026-12-03

A read-only audit of the whole branch against `main`, by the five lenses of bugs, security, efficiency, bloat and simplification. It found no way to skip the fee, a cap or an admission check: mixed and nested messages, an empty message list, the Ethereum path, empty transaction bytes and simulation were each tried. Ten findings. Revision 7 fixed them, except where deleting the app's upgrade handlers made a finding moot, and kept `SameDay` (the last column).

| # | Finding | Where | Kind | Done (revision 7) |
|---|---|---|---|---|
| 1 | The two upgrade names share a handler that cannot run twice. Applying the second name after the first, or either name on a chain that started on this binary, returns an error from the handler and halts the chain. Demonstrated. | `app/upgrades.go`, `x/network/keeper/legacy.go` | Needs a decision (FE-2). Latent: it takes a second upgrade proposal. | **Moot**: the app's handlers are deleted (FE-2). The README's upgrade guide now tells a chain's own handler to skip the copy when `x/network` is already at version 3, and the test handler that follows it is run twice (`MigrationCarriesCaps`). |
| 2 | A zero-fee transaction rejected by the caps reports `gas_wanted` of -1 in its result, because the rejection returns the context that still holds the unlimited gas meter. The same on every node, so not a consensus fault. The code on `main` did the same. Demonstrated. | `x/feeexempt/ante/gate.go` | Needs a decision: the fix changes transaction results | **Fixed**: every rejection by the caps decorator returns a context with a zero-limit gas meter, the SDK's `SetGasMeter(simulate, ctx, 0)`, as `SetUpContextDecorator` does on its own early errors. Tests: `TestCapsRejectionGasMeter`, and `CapsRejectionGasWanted` at the app level (gas_wanted 0 and gas_used 0 in a block and at CheckTx; an accepted transaction reports its declared gas). |
| 3 | The off switch looks a message up by binary search, which is only right while the list is sorted. Only the settings' validation keeps it sorted, so a list stored another way would leave a switched-off message fee-exempt, with no error. | `x/feeexempt/ante/gate.go` | Safe fix: scan the list, which holds at most 64 entries. Latent. | **Fixed**: a plain scan. Test: `TestOffSwitchUnsortedList`. |
| 4 | The check that a remembered decision belongs to the same transaction can panic for a transaction passed by value that holds an uncomparable field. The SDK's decoded transaction is a pointer, so this app is not affected. Demonstrated. | `x/feeexempt/ante/gate.go` | Safe fix: compare pointers only. Latent. | **Fixed**: only pointers of the same type are compared; anything else is decided afresh. Test: `TestSameTxByValueDoesNotPanic`. |
| 5 | Four tests assert less than their names say: the Ethereum-path test passes for the wrong reason (the protection itself was confirmed); nothing drives the function that installs the store loader; nothing asserts on the real chain that the settings are read once; the upgrade test starts `x/network` at version 2 only, not 1. | `app/feeexempt_audit_test.go`, `app/feeexempt_upgrade_test.go` | Safe fixes | **Fixed** for the Ethereum path (the transaction now has no signer infos and is refused for its message type, `ErrUnknownRequest`, in a block and at CheckTx) and for the settings read (`SettingsReadBeforeGasMeter`: the same transaction uses the same gas with no disabled entries and with two). **Moot** for the store loader and the version 1 start: the app's handler and store loader are deleted. |
| 6 | The README says a zero-fee status update is limited to 2,304 bytes. The limit is on the transaction: the allowances of all its messages are summed, so one status update in a ten-message transaction may take most of 20,736 bytes. The code follows section 5.3. | `x/feeexempt/README.md` | Correct the README, or decide to limit each message | **Fixed** in the README: the limit is on the transaction, as section 5.3 records; in a transaction of several messages one message may use more than its own allowance. |
| 7 | If the settings cannot be read, the transaction fails with an error that has no registered code. A comment also says such a transaction takes the ordinary fee path, when it is rejected. | `x/feeexempt/ante/gate.go` | Needs a decision on the error code. Latent. | **Fixed**: wrapped in `ErrSettingsUnavailable` (codespace `feeexempt`, code 1102); the `IsZeroFee` comment corrected. Test: `TestCapsDecoratorSettingsFailure`. |
| 8 | A constant records the measured base gas as 63,840; the measurement and every document say 63,820. Both round to the same 80,000 default. | `x/feeexempt/types/params.go` | Safe fix | **Fixed**: 63,820. The measurement test now requires the measured base cost to equal `MeasuredBaseGas` and `MeasuredBaseTxBytes`; `TestDefaultGenesisIsValid` checks the 80,000 default. |
| 9 | Under dependency injection the module's message list is optional, so an app that leaves it out starts with an empty list and no error. This app wires the module by hand. | `x/feeexempt/depinject.go` | Needs a decision | **Fixed**: the input is required, so such an app fails at start-up with depinject's error. Test: `TestProvideModuleRequiresMessages`. |
| 10 | Dead code and one wrong comment: an unused `SameDay` wrapper in `x/network`, two keeper fields never read, and a comment about times before 1970. | `x/network/types/day.go`, `x/feeexempt/keeper/keeper.go`, `x/feeexempt/counter/counter.go` | Safe fixes | **Fixed** for the keeper fields (removed) and the comment (the 24 hours before the epoch fall in day 0). **Kept**: `SameDay`, because a consuming chain's module calls it; its comment says so and points new code to `x/feeexempt/counter`. |

One recorded decision the audit asks to look at again: the settings message replaces every setting, including the list of switched-off messages. A proposal drafted before a message is switched off would switch it back on when it passes. A message of its own for the switch would avoid that.

Not covered by the audit: generated code, `golangci-lint`, and a live upgrade on a local chain (run earlier, section 7).

## 10. Not in this plan

- The Distro Module registering its messages. That happens on its own branch after the rebase.
- Fee-exempt voting-agent grants and self-claims, and accounts that do not exist yet. Open in the design.
- Any change to what `x/network` checks at admission, beyond the rename.
