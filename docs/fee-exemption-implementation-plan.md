# Fee exemption — implementation plan

*Status: revision 13, 2026-12-18. Revision 13 records the exception for nodes on older software, as built (section 15), and notes it in sections 2, 3.3, 5, 6 and 7. Revision 12, 2026-12-07, records two additions to the package, as built (section 14). Revision 11, 2026-12-04, records the second audit and its fixes (section 12) and corrects sections 2, 3.2, 3.3, 3.6 and 9 to match. Revision 10, the same day, records the four build stages as built (section 8) and the corrections building made (listed there). Revision 9, 2026-12-03: revision 8 replaced the design; revision 9 records three answers given the same day (FE-11, FE-12, FE-13). Revisions 1 to 7 planned and built a settings module, `x/feeexempt`, with its own store. That module is removed. The limits on a zero-fee transaction are now written in code and checked by a shared package that each chain wires into its ante chain. Section 2 lists what is decided, section 4 what changes in the code already on the branch, and section 10 what is still open.*

The design document is the *Plan* on feature F-43, *Fee-Exemption (Gasless Transactions)*, in the Node Labs SDK product in AppStudio. Its draft was updated on 2026-12-03 to describe this design.

## 1. Summary

- A transaction made only of listed messages may pay no fee. Gas is still metered and limited. Each message must pass its own module's admission check, which also counts it against a daily quota.
- Each module publishes its fee-exempt messages as a list in code. Every entry gives the message type, the gas it may add to a transaction, its largest size, and how many of that type one transaction may carry.
- A shared package, `feeexempt`, turns those lists into the ante-chain pieces that apply the limits. A chain builds it once, passing each module's list and admission check and four numbers of its own.
- Nothing about fee exemption is stored on chain. There is no settings module, no governance message and no genesis section. The limits are consensus rules, so changing one needs a coordinated chain upgrade at a set height.
- `x/network` gives up its three cap settings and the `x/network/ante` package. That changes its genesis format and needs a chain upgrade, but the upgrade adds no store and copies no values.
- The work was built on the branch `feature/fee-exemption` and merged into `main` through pull request #10 on 2026-12-04. It is released with the Distro Module's release.

## 2. Decisions

| Decision | Source |
|---|---|
| No module holds fee-exemption settings. Each module defines its list of fee-exempt messages in code: type, gas, size and quantity per transaction. | Review, 2026-12-03. Replaces "the caps live in a small module of their own". |
| The ante-chain logic is a reusable package. A chain wires it and passes in each module's list and admission check. | Review, 2026-12-03 |
| Gas is limited on the whole transaction: a base amount plus the sum of its messages' gas. A transaction declares one gas figure and runs on one gas meter, so gas cannot be limited per message. | Review, 2026-12-03 |
| Size and quantity are checked per message type. The whole transaction's size is limited as well. | Review, 2026-12-03 |
| The cost of the transaction itself is one base figure for gas and one for size, passed by the chain when it builds the gate. It is not folded into each message's figure. | Review, 2026-12-03 |
| A chain may pass a ceiling on the gas and on the size of any zero-fee transaction. It is optional. | Review, 2026-12-03 |
| The shared off switch is dropped. A module that wants to switch one of its messages off without a chain upgrade checks a setting of its own in its admission check. | Review, 2026-12-03 |
| Limits are code, and they cannot be queried on chain. They are consensus rules: they decide a transaction's result code and `gas_wanted`, which are hashed into the block's results, so changing any figure (a module's list, the chain's `Options`, the default base figures) needs a coordinated chain upgrade at a set height, not a rolling release. | Review, 2026-12-03; wording corrected by the second audit, 2026-12-04 |
| A zero-fee transaction that declares more gas than its limit is rejected. The node software must declare gas under the new limits before a chain upgrades (section 7). | Review, 2026-12-03 (FE-8), unchanged |
| The figures for activation and deactivation are sized for 32-byte addresses. A status update may be 2,048 bytes. | Review, 2026-12-03 (FE-5, FE-10), unchanged |
| The name is **fee-exempt** for the mechanism and its messages, and **zero-fee** for a transaction that uses it. | Review, 2026-12-03, unchanged |
| The old import path `x/network/ante` is removed outright. No compatibility aliases. | Review, 2026-12-03, unchanged |
| This repository's app ships no upgrade handlers; `nodelabsd` is a test chain. | Review, 2026-12-03, unchanged |
| This work is merged into `main` through pull request #10 and is released with the Distro Module's release. The Distro Module's branch is rebased onto it before it registers its messages. | Review, 2026-12-04 |
| Names stored on chain or in genesis files keep their spelling: the `gasless_counters` genesis field, the `GaslessCounter` and `ActivityCounter` proto messages, store prefix 14 and the counter kinds. | Working decision, 2026-12-03, unchanged |
| The package moves from `x/feeexempt` to `feeexempt` at the top of the repository, beside `access`. It is no longer a chain module, and `x/` holds chain modules. | Review, 2026-12-03 (FE-13) |
| A zero-fee transaction may carry one status update. Activations and deactivations stay at ten each. | Review, 2026-12-03 (FE-11) |
| `x/network` gets no off switch of its own in this work. | Review, 2026-12-03 (FE-12) |
| A message's size is checked by its bytes as sent as well as by its re-encoding. | Second audit, 2026-12-04 |
| Simulation keeps deciding zero-fee by the fee. A paid send of a fee-exempt message simulates with a non-zero fee or sets its gas by hand; this is documented, not changed. | Second audit, 2026-12-04 |
| A chain may keep nodes on older software working. `x/network`'s `Params` query returns `max_gasless_gas` and `max_gasless_msgs` again, from values the chain sets in code, and a zero-fee transaction made only of the messages the chain lists for those nodes may declare up to a gas figure the chain sets. Neither value is stored and governance cannot change them. Both parts are off by default, have no end date in code, and are removed by a later release. This narrows two rows above for such a chain: "Limits are code, and they cannot be queried on chain" and "A zero-fee transaction that declares more gas than its limit is rejected". | Owner, 2026-12-18 (design feedback FB-7); section 15 |

Earlier decisions this revision replaces:

| Was | Now |
|---|---|
| The caps are settings of `x/feeexempt` that governance can change. | The base figures and ceilings are values the chain passes in code. |
| `max_msgs` limits the number of messages in a zero-fee transaction. | Each message type has its own quantity. |
| The migration carries a chain's stored caps into the new module. | Nothing is carried. A chain that had changed its caps passes its own values in code. |
| Governance can switch a message off through `disabled_messages`. | No shared switch. |
| Clients read the limits from the chain's `Messages` and `Params` queries. | Clients take them from the release. |

## 3. Design

### 3.1 What each module publishes

```go
// feeexempt
type Message struct {
    TypeURL  string // "/network.v1.MsgActivateNode"
    MaxGas   uint64 // gas one such message adds to the transaction's gas limit
    MaxBytes uint64 // largest encoded size of one such message; also what it adds to the transaction's size limit
    MaxPerTx uint64 // most messages of this type in one zero-fee transaction
}
```

Each module exposes `FeeExemptMessages() []feeexempt.Message`, declared beside its admission check, and its keeper implements the admission check:

```go
// feeexempt/ante
type Admission interface {
    AdmitFeeExempt(ctx context.Context, msg sdk.Msg) error
}
```

Every figure is set from a measurement of the costliest valid message of that type, plus headroom. The rule is in one place: the measured cost plus 25%, rounded up to a multiple of 1,000 gas or 64 bytes. A test fails if a message comes to cost more than its figure.

### 3.2 What the chain wires

```go
// feeexempt/ante
type Registration struct {
    Messages  []feeexempt.Message
    Admission Admission
}
type Options struct {
    BaseGas     uint64 // gas a transaction costs before any message runs; required
    BaseTxBytes uint64 // size of a transaction with no messages; required
    MaxGas      uint64 // ceiling on any zero-fee transaction's gas; zero means none
    MaxTxBytes  uint64 // ceiling on any zero-fee transaction's size; zero means none
}

func NewGate(opts Options, regs ...Registration) (*Gate, error)
```

A chain's whole wiring is one call:

```go
gate, err := feeexemptante.NewGate(
    feeexemptante.Options{BaseGas: 80_000, BaseTxBytes: 256, MaxGas: 700_000, MaxTxBytes: 50_000},
    feeexemptante.Registration{Messages: networktypes.FeeExemptMessages(), Admission: app.NetworkKeeper},
    feeexemptante.Registration{Messages: attestationtypes.FeeExemptMessages(), Admission: app.AttestationKeeper},
)
```

`NewGate` fails, and the app does not start, if a base figure is zero, a message is listed twice, a message's type URL is empty or does not start with `/`, a message has a zero figure, a registration has no admission check, or a ceiling leaves room for no transaction (below the base figure plus the smallest listed figure). Every listed message therefore has an admission check by construction. The app also refuses to start if a listed type URL has no message handler.

The base figures depend on the chain's key type and `x/auth` settings, so the chain passes them. The package exports the values measured on this repository's app as `DefaultBaseGas` (80,000) and `DefaultBaseTxBytes` (256).

The gate cannot be a single ante decorator, because its work happens at four places in the ante chain. It is one object that provides the four pieces:

| Piece | Where it goes | Does |
|---|---|---|
| `CapsDecorator()` | Before `SetUpContextDecorator` | Rejects a zero-fee transaction over its limits, before a gas meter is handed out |
| `SkipIfZeroFee(wrapped)` | Around a fee-floor decorator | Skips the fee floor for zero-fee transactions |
| `FeeChecker(delegate)` | Passed to the fee deduction decorator | Zero fee and zero priority for zero-fee transactions; everything else goes to the delegate |
| `AdmissionDecorator()` | After signature verification | Sends each message to its module's admission check |

`IsZeroFee(tx)` is true only if the transaction has at least one message, every message is listed, and the fee is exactly zero. A transaction that mixes listed and unlisted messages is an ordinary transaction and pays. A listed message wrapped in an authz or group execution is not fee-exempt.

With no settings to read, `IsZeroFee` touches no stored state. The code that read the settings once per transaction and passed the answer along in the context is removed, and so is the rule that the caps decorator must come first among the four pieces.

### 3.3 Limits on a zero-fee transaction

For a zero-fee transaction with messages m₁…mₙ:

| Limit | Rule |
|---|---|
| Quantity | For each message type, the number of messages of that type is at most its `MaxPerTx` |
| Message size | Each message's encoded size, both as sent and as re-encoded, is at most its type's `MaxBytes` |
| Transaction gas | Declared gas is at most `BaseGas + Σ MaxGas(mᵢ)`, and at most `Options.MaxGas` if set |
| Transaction size | Encoded size is at most `BaseTxBytes + Σ MaxBytes(mᵢ)`, and at most `Options.MaxTxBytes` if set |

- **Gas is pooled.** One message may use more than its own figure if another uses less. Nothing at the ante stage can tell how the gas will divide.
- **Size is not pooled.** The message size check stops one message taking the space of the others. Under the previous design one status update in a ten-message transaction could take most of 20,000 bytes.
- **The transaction size check stays** because it measures the bytes as sent. It covers the memo and signatures, which no message check sees.
- **There is no limit on the total number of messages.** The quantities bound it, and the gas ceiling bounds it further.
- The transaction size check applies whenever the transaction bytes are present, which in this SDK includes simulation. A simulated transaction usually lacks its real signature, so one just under the limit in simulation can be over it once signed.

An error from any of these says which limit was exceeded and what the limit is, so a client can see the figure it must stay under.

Revision 13: on a chain that turns on the exception for older node software, the gas limit of a transaction made only of the listed messages is the larger of the figure above and `Options.LegacyGas`. No other limit changes (section 15).

As built (revision 11): a message is measured two ways, and the larger must be within its type's `MaxBytes`. One is its bytes as sent: the value of its `Any` in the transaction bytes, read from `ctx.TxBytes()`; this counts bytes the decoder drops or shortens (an unknown non-critical field, a varint written longer than it needs). The other is `ante.MsgSize`, the decoded message as the binary re-encodes it (gogoproto's `Size`). Neither counts the `Any` wrapper. The SDK's decoder re-encodes each message when it unpacks it, so the decoded transaction (including `GetProtoTx()`) does not hold the bytes as sent. A zero-fee transaction whose bytes are missing, cannot be read, or do not hold the same messages in the same order as the decoded transaction is rejected with `ErrTxDecode` (code 2). The transaction size check is on the raw bytes as sent. Quantity and message size are checked message by message in the transaction's order. A quantity rejection uses the SDK's `ErrTooManySignatures` (code 14), as `main`'s `max_gasless_msgs` cap did; message and transaction size use `ErrTxTooLarge` (21); gas uses `ErrInvalidGasLimit` (41).

### 3.4 `x/network`'s list

| Message | `MaxGas` | `MaxBytes` | `MaxPerTx` | Measured |
|---|---|---|---|---|
| `MsgActivateNode` | 94,000 | 384 | 10 | 74,947 gas, 290 bytes: 32-byte operator and node, 64-byte node type id |
| `MsgDeactivateNode` | 45,000 | 256 | 10 | 35,612 gas, 156 bytes: 32-byte node, signed by its activation key |
| `MsgUpdateNodeStatus` | 68,000 | 2,048 | 1 | 33,580 gas for an empty update, plus 10 gas a byte |

The gas and size figures are the ones already measured and applied on the branch. The quantities are new (FE-11). Activation and deactivation keep ten, the number of messages `main` allows in one zero-fee transaction. A status update is limited to one. That is a change: `main` accepts up to ten in one transaction. Every status update sampled on TSC's chain was sent on its own (section 3.5).

This app passes `BaseGas` 80,000 and `BaseTxBytes` 256 (measured: 63,820 gas with an eth_secp256k1 key, 169 bytes), and ceilings of 700,000 gas and 50,000 bytes, the values TSC's chain runs with.

What the limits come to:

| Transaction | Gas limit | Size limit |
|---|---|---|
| One activation | 174,000 | 640 |
| One deactivation | 125,000 | 512 |
| One status update | 148,000 | 2,304 |
| Ten activations | 700,000 (the ceiling; the sum is 1,020,000) | 4,096 |

Ten activations with 20-byte addresses use 654,193 gas, which fits. Ten naming 32-byte addresses use up to 798,127 and do not fit under the 700,000 ceiling. Without a ceiling, a transaction carrying ten activations, ten deactivations and a status update could declare 1,538,000 gas for free, which is why this app sets one.

### 3.5 What a live chain sends

Read from TSC's public RPC on 2026-12-03 (chain `tsc_87878-1`, `tscd` 4.2.0, height about 1,031,000). Each row is a sample of 200 to 300 recent transactions. Every one paid no fee and succeeded.

| Message | How often | One message | Transaction | Gas declared | Gas used |
|---|---|---|---|---|---|
| Status update | about 5,300 in 2,000 blocks | 46 bytes almost always; largest seen 363 | 266 bytes; largest 572 | 700,000 on every one | about 62,000; largest 80,087 |
| Activate | 546 in 20,000 blocks | 143 bytes | 362 bytes | 700,000 on 177 of 200; 300,000 on 23 | 95,000 to 119,000 |
| Deactivate | 416 in the chain's history | 88 bytes | 290 bytes; 808 for five in one transaction | 700,000 on 299 of 300 | 63,000 to 86,000 |
| `attestation.v1.MsgAttestRwa`, TSC's own module | about 20 a block | 119 bytes | 338 bytes | 700,000 on every one | about 70,200 |

TSC's settings: `max_gasless_gas` 700,000, `max_gasless_msgs` 10, `max_gasless_tx_bytes` 50,000. `x/auth` charges 10 gas a byte.

What this shows:

- **Clients declare the whole cap.** Nearly every zero-fee transaction declares 700,000 gas and uses about a tenth of it. Under the new limits every one of them would be rejected, so the node software changes first (section 7).
- **Real messages are small.** The limits in section 3.4 are at least 45% above the most gas any sampled transaction used.
- **Most zero-fee traffic on TSC is not an `x/network` message.** It is TSC's own attestation message, so that module has to publish a list and an admission check too (FE-9).

### 3.6 Switching a message off

The shared package has no switch. A module that wants one adds a setting of its own and checks it in `AdmitFeeExempt`. A zero-fee transaction carrying the switched-off message is then rejected at admission, and the same message sent with a fee still works when broadcast; in simulation only if it is simulated with a non-zero fee, since with fee zero it is simulated as a zero-fee transaction. `x/network` does not add one in this work (decided, FE-12).

### 3.7 The counter helper

`feeexempt/counter` holds the day-rollover rule for daily quotas: a count resets when the block time is on a later UTC day than the last counted action. `x/network` uses it and keeps its stored counters, store prefixes and genesis fields exactly as they are. The Distro Module will use it next. It is built and does not change.

## 4. What changes in the code on the branch

The branch holds the previous design, built, audited and passing CI. This revision reworks it.

**Stays**

| Code | Note |
|---|---|
| The gate's four pieces, `IsZeroFee`, the registrations and the admission interface | Now built from `Options`, not from a settings keeper |
| The gas and size figures in `x/network/types/msgs.go`, the headroom rule and the measurement test | Each entry gains a quantity |
| `x/network`'s `AdmitFeeExempt`, its checks and its counters | Unchanged |
| The counter helper | Moves with the package |
| `x/network` settings without fields 8, 9 and 10, the reserved field numbers, consensus version 3 and `Migrate2to3` | Unchanged |
| The fix that reports `gas_wanted` 0 on a rejection by the caps | Unchanged |

**Removed**

| Code | Why |
|---|---|
| `x/feeexempt`'s keeper, store key, genesis, `MsgUpdateParams`, queries, command-line wiring, dependency-injection wiring and module registration | No stored settings |
| `proto/feeexempt` and the generated code in `api/feeexempt` | Nothing is encoded |
| The settings: `max_gas`, `max_msgs`, `max_tx_bytes`, `base_gas`, `base_tx_bytes`, `disabled_messages` | The first, third, fourth and fifth become `Options`; `max_msgs` becomes the per-type quantity; the last is dropped |
| The off switch and its tests | Dropped (section 3.6) |
| The once-per-transaction settings read, the decision passed in the context and `ErrSettingsUnavailable` | Nothing is read |
| `ImportCaps`, `LegacyFeeExemptCaps`, the legacy settings type in `x/network/migrations/v2`, and the upgrade test that copies the caps | Nothing is copied |
| The `feeexempt` store key, keeper, module and genesis order in `app/app.go`; the `feeexempt` section in `docs/module-params.md` | No module |

**Added**

| Code | Note |
|---|---|
| `Message.MaxPerTx` and the quantity check | Replaces `max_msgs` |
| The message size check | New |
| `Options` and its validation | Replaces the settings source |

**Moved:** `x/feeexempt` becomes `feeexempt` at the top of the repository, with `feeexempt/ante` and `feeexempt/counter`. The module lists in the `Makefile` and the CI workflow, and the `go.mod` requirements and local replaces, change with it.

Of about 2,460 hand-written lines in `x/feeexempt` today, about 1,100 go with the settings module and about 280 more with the off switch's tests.

## 5. Changes in `x/network` and the app

`x/network`, compared with `main`:

- `x/network/ante` is deleted.
- `GaslessMessages()` becomes `FeeExemptMessages()`, returning the four figures for each message.
- `CheckAndConsumeGaslessQuota` becomes `AdmitFeeExempt`.
- `Params` loses `max_gasless_gas`, `max_gasless_msgs` and `max_gasless_tx_bytes`, fields 8, 9 and 10. The field numbers and names are reserved. (Revision 13: fields 8 and 9 are back as deprecated fields that only the `Params` query fills in; field 10 stays reserved. Section 15.)
- The consensus version goes from 2 to 3. `Migrate2to3` rewrites the stored settings without the three fields.
- Hand-written Go names and comments drop "gasless". Stored names stay (section 2).

The app:

- `app/app.go` builds the gate with one `NewGate` call. It has no `feeexempt` store, keeper or module.
- `app/ante/handler_options.go` holds the gate and requires it. `app/ante/cosmos.go` takes the four pieces from it, in the positions of section 3.2.
- `scripts/testnet.sh` sets no fee-exemption values in genesis.

## 6. Migration

A chain on `x/network` version 2 holds three caps in the `x/network` settings. After the upgrade those fields are gone and the limits come from the new binary's code.

The upgrade needs only the ordinary module migrations. `Migrate2to3` rewrites the `x/network` settings without the three fields. There is no store to add, no store loader, and nothing to copy or to run in a particular order.

A chain that had changed its caps decides what to pass as its ceilings in the new binary. TSC runs with 700,000 gas and 50,000 bytes, so it passes those. Its `max_gasless_msgs` of 10 has no single replacement; the per-type quantities stand in for it.

A genesis file that sets the three old fields is rejected by the new binary. (Revision 13: a genesis file that sets `max_gasless_tx_bytes` is still rejected. One that sets `max_gasless_gas` or `max_gasless_msgs` is accepted and the values are ignored. `Migrate2to3` now clears those two fields itself, because the settings type knows them again and decoding alone would keep them. Section 15.)

This repository's app ships no upgrade handler. The README shows the handler a chain needs, which is the standard one that runs the module migrations.

## 7. Rollout order

A transaction that declares more gas than its limit is rejected, and today's clients declare the whole cap (section 3.5). A chain that already carries zero-fee traffic therefore upgrades in this order:

1. The node software ships a release that declares gas at or under the new limit for each transaction it sends, and sends each status update in a transaction of its own. Both are already valid on the current chain, so this release does not wait for the upgrade.
2. The chain's own modules with fee-exempt messages publish their lists and admission checks in the upgrade's binary, and their clients do the same as step 1 (FE-9).
3. Adoption is checked on the chain: sample recent zero-fee transactions of each message type and read the gas each declares and the messages each carries. Section 3.5 was read this way.
4. The chain upgrades once the sample shows no transaction above its limit. A node that has not updated has its zero-fee transactions rejected from the upgrade on; it can still send them with a fee.

The limits cannot be queried on chain. Each release states them: every module's README lists its messages' figures, the chain states its base figures and ceilings, and a rejection names the limit that was exceeded.

Revision 13: a chain whose nodes cannot all be updated before the upgrade turns on the exception of section 15 instead of waiting at step 4. Its nodes keep sending what they send today, and the chain removes the exception in a later upgrade, once a sample shows no transaction above its own limit.

## 8. Build stages

Each stage ends with every Go module building, vetting and passing its tests under Go 1.23.8, the version CI uses. The work is added to the branch as new commits.

| Stage | Scope | Done when |
|---|---|---|
| 1. Remove the settings module | The gate takes `Options`. Everything in the "Removed" table of section 4 is deleted, with the off switch and the once-per-transaction read. The app builds the gate with one call. | No Go file refers to a fee-exemption keeper, store key or proto. A zero-fee transaction's gas and size limits are the same as before for the same messages. The app's ante-order test passes. |
| 2. Quantity and message size | `MaxPerTx` on every entry and the quantity check. The message size check. `x/network`'s list gains its quantities: ten, ten and one. | Boundary tests for each of the four limits: at the limit passes, one over fails. A transaction mixing types counts each type on its own. One oversized message is rejected in a transaction whose total size is under its limit. |
| 3. Move the package | `x/feeexempt` moves to `feeexempt`; imports, module lists and `go.mod` files follow. | CI's steps pass locally, including the tidy check. No Go file under `feeexempt` imports another Node Labs SDK module. |
| 4. Tests, documents, review | The tests of section 9. `feeexempt/README.md` with the wiring, the limits and the upgrade guide. `x/network/README.md` and `docs/module-params.md`. Release notes. A local chain run. The code audit run again on the reworked package. The pull request description rewritten. | A local chain accepts zero-fee activation, status update and deactivation, and rejects one gas over the limit, two status updates in one transaction and one oversized message. This app ships no upgrade handler (FE-2), so a live upgrade on a local chain cannot be run with this binary; the upgrade is covered by an app test that starts from committed state shaped like v0.4.0-alpha.2 (`x/network` at consensus version 2 with fields 8 to 10 set), runs the module migrations as the standard handler does, and shows the settings rewritten without those fields, export and import round-tripping, and zero-fee transactions working afterwards. |

### As built (revision 10, 2026-12-04)

Each stage ended with every Go module building, vetting and passing `go test -race` under Go 1.23.8.

| Stage | What was built |
|---|---|
| 1 | Deleted the keeper, store key, genesis, `MsgUpdateParams`, queries, command-line and dependency-injection wiring, module registration, `proto/feeexempt`, `api/feeexempt`, the stored settings type, the off switch and its tests, the once-per-transaction settings read (context-stored decision, `sameTx`, the reflect use), the module's registered errors, `ImportCaps`, `MergeMessages` (it only fed the keeper), `x/network/keeper/legacy.go`, `x/network/migrations/v2` and the caps-copying upgrade test. `NewGate(opts Options, regs ...Registration)` validates the options and the registrations. The base figures became `DefaultBaseGas` and `DefaultBaseTxBytes`; the app passes them with the ceilings `app.FeeExemptMaxGas` (700,000) and `app.FeeExemptMaxTxBytes` (50,000). The measurement test lifts the limits by swapping the app's gate in place for one with very large base figures. `x/network`'s 2→3 test now starts from the release's captured bytes rather than a copy of the version 2 type. |
| 2 | `Message.MaxPerTx`; the quantity and message size checks in the caps decorator, walking the messages in order; `ante.MsgSize`; `x/network`'s quantities 10, 10 and 1. The measurement test sizes the largest status update by its message (at most 2,048 bytes) as well as by its transaction, and asserts every measured message is within its type's `MaxBytes`. |
| 3 | `x/feeexempt` moved to `feeexempt/`, its own Go module `github.com/nodelabs-sdk/nodelabs/feeexempt` with no requirement on any other module of this repository; `types` became the root package. Imports, `go.mod` requirements and local replaces (root and `x/network`), `MODULES` in the `Makefile` and the CI workflow, and the workflow's `gofmt` directories (`feeexempt` added) follow. There is no `go.work`. |
| 4 | The tests of section 9, the migration test `MigrationFromV040Alpha2`, `feeexempt/README.md` (wiring, the four limits, publishing a list, a module's own off switch, client guidance, upgrade guide, release notes), `x/network/README.md`, `docs/module-params.md`, and a local chain run with `scripts/testnet.sh`. The code audit and the pull request description are not part of this build. |

Corrections building made to this plan:

- Stage 4's "done when" asked for a live upgrade from a binary built from `main`. This app ships no upgrade handler, so that cannot be run; it is covered by the migration test instead (the row above now says so).
- The repository has no changelog or release-notes file; the release notes are in `feeexempt/README.md`.
- The measured figures did not change. With the message size check, the largest zero-fee status update is bounded by its 2,048-byte message, not by its 2,304-byte transaction: it now measures 96,459 / 83,053 gas (secp256k1) and 117,361 / 103,691 gas (eth_secp256k1), transactions of 2,245 to 2,258 bytes, against 97,049 / 83,623 and 117,841 / 104,151 before.

## 9. What the tests must show

| Point | Tests |
|---|---|
| Skipping the fee | A transaction mixing a listed and an unlisted message is not zero-fee. A listed message inside an authz or group execution is not zero-fee. A zero-fee transaction with no messages is not zero-fee. A fee-exempt message cannot arrive as an Ethereum transaction. |
| Denial of service | The caps reject before a gas meter is handed out. A rejection reports `gas_wanted` 0. Zero-fee transactions get priority zero. Quota is used when the message later fails. An over-quota message is rejected at `CheckTx`. |
| The four limits | Boundary tests for quantity, message size, transaction gas and transaction size, with and without ceilings. Sums that would overflow saturate. |
| Wiring | `NewGate` refuses a zero base figure, a duplicate message, a type URL without a leading `/`, a zero figure in an entry, a registration with no admission check and a ceiling no transaction fits. The app refuses a listed type URL with no message handler, and ante options without the dynamic fee checker. |
| Checks that run only at admission | For each `x/network` admission check, a test that the handler makes the same check, so a paid transaction cannot skip it. |
| Ordering | An app-level test fixes the order: caps before `SetUpContextDecorator`, the fee-floor skip, admission after signature verification. |
| Measurements | Every figure in a module's list is at least its measured cost. The base figures equal the measurement plus headroom. Every measured message is within its `MaxBytes` by its bytes as sent. |

Breaking changes for the release notes:

- `x/network/ante` is gone. Import `feeexempt/ante` and build a gate.
- `x/network` settings no longer have `max_gasless_gas`, `max_gasless_msgs` or `max_gasless_tx_bytes`. Genesis files that set them are rejected. Governance can no longer change these limits.
- A zero-fee transaction's limits depend on its messages. A client that declares a fixed gas limit above its transaction's limit is rejected.
- A zero-fee transaction may carry one status update. One carrying more is rejected; `main` accepts up to ten.
- A module with fee-exempt messages of its own must publish the four figures for each and implement `AdmitFeeExempt`.

## 10. Open questions

| # | Question | Lean |
|---|---|---|
| FE-9 | A chain's own modules with fee-exempt messages must publish a list and an admission check in the same upgrade. On TSC that is the attestation module, which carries most of the zero-fee traffic. | The README's upgrade guide says so. The work is in that chain's repository. |
| FE-6 | One `x/network` check runs only at admission: on a node's first status update of each UTC day, its operator must still be licensed for the node's type. A status update sent with a fee skips it. On `main` today. | Repeat the check in the handler, as its own change. |
| FE-7 | A node type id has no length limit. The activation figures assume 64 bytes, so a longer registered id makes that type's activations exceed them. On `main` today. | Give node type ids a maximum length in `x/network`, as its own change. |
| FE-3 | Do quotas also apply to transactions that pay a fee? Today a paid transaction skips admission, so it is not counted. | Not changed for `x/network`. Open in the design. A module that wants paid messages counted can now count them in its handler (section 14). |
| FE-4 | Should a zero-fee transaction be allowed a memo, a fee granter or a timeout height? | Not changed by this work. The README records what the code allows. |

Answered and in force: FE-1 (what the node software sends, section 3.5), FE-2 (no upgrade handlers in this app), FE-5, FE-8 and FE-10 (section 2), FE-11 (one status update a transaction; ten activations or deactivations), FE-12 (no off switch for `x/network` in this work) and FE-13 (the package moves to `feeexempt`).

## 11. The audit of the previous design

The branch was audited on 2026-12-03 and its ten findings were fixed in commit `6455750`. What becomes of each under this revision:

| # | Finding | Now |
|---|---|---|
| 1 | Two upgrade names shared a handler that halted the chain if both ran | The handlers were deleted; no copy step remains at all |
| 2 | A rejection by the caps reported `gas_wanted` of -1 | The fix stays |
| 3 | The off-switch lookup relied on a sorted list | The off switch is removed |
| 4 | The same-transaction check could panic | The check is removed with the settings read |
| 5 | Tests that asserted less than their names said | The Ethereum-path test stays; the settings-read test goes with the settings |
| 6 | The README said the size limit was per message when it was per transaction | The message size check now makes it per message |
| 7 | A settings-read failure returned an unregistered error | No settings are read |
| 8 | The measured base gas constant was wrong | The corrected value stays, as the default base figure |
| 9 | The module's message list was optional under dependency injection | No module |
| 10 | Unused keeper fields and a wrong comment | The keeper is removed; the corrected comment stays. `networktypes.SameDay` is kept because a consuming chain's module calls it |

The audit's open note, that the settings message could switch a message back on, no longer applies: there is no settings message.

## 12. The second audit

A second read-only audit of the reworked code (commit `ccf06a6`) ran on 2026-12-04. It covered the `feeexempt` package, the gate's wiring in the app's ante chain, `x/network`'s list and the app's tests, with reproduction tests against the real app. It found no way to get a fee waived wrongly, or to get a zero-fee transaction past its quantity, gas or transaction-size limits. Its eight findings and what was done:

| # | Finding | Done |
|---|---|---|
| 1 | Simulating a to-be-paid transaction with fee zero takes the zero-fee path (its limits and admission) | Documented, not changed: a paid send simulates with a non-zero fee or sets its gas by hand. An app test pins the behaviour. |
| 2 | The message size limit did not see bytes the decoder drops: a 2,118-byte activation passed a 384-byte limit | Each message is also measured by its bytes as sent, read from the transaction bytes; a zero-fee transaction whose messages cannot be read that way is rejected. Tests at CheckTx and in a block. |
| 3 | Documents said changing a limit "takes a release"; the limits are consensus rules | Reworded: a coordinated chain upgrade at a height. |
| 4 | `DynamicFeeChecker: false` passed `Validate` and then panicked on every Cosmos transaction | `Validate` rejects it. |
| 5 | Tests that could not fail for what their names said (ante order by an unchanged counter, an "accounts hold no coins" assertion on accounts never funded, the base figures asserted four ways) | Rewritten: the ordering test fails if admission runs before signature verification; the coin assertion is made where coinless accounts have sent zero-fee transactions; one base-figure assertion. |
| 6 | Comments said the transaction size check is skipped under simulation; it is not | Reworded: it applies whenever the transaction bytes are present, simulation included. |
| 7 | `NewGate` accepted settings that cannot work | Rejects a ceiling no transaction fits and a type URL without a leading `/`; `WithHeadroom(x, 0)` is safe; the app checks every listed type URL has a handler at start-up. |
| 8 | Leftovers: an unused context parameter, two copies of one function, a map duplicating another | Removed or merged. |

Decisions taken: document the simulation behaviour rather than change it; measure each message's bytes as sent as well as its re-encoding.

Not covered: no local chain was run by the audit, and no multi-signer or multisig zero-fee transactions were tried.

After the fixes, a local chain run with `scripts/testnet.sh` (2026-12-04) showed: a zero-fee activation and a zero-fee status update from coinless keys succeed; an activation padded with an unknown field 1024 to 431 bytes as sent (385 bytes in a second try), in a transaction within its 640-byte limit, is rejected at `CheckTx` with code 21, and the same padded to exactly 384 bytes is accepted; a 2,049-byte status update simulated with fee 0 is rejected and simulated with a fee of one unit returns an estimate (115,366 gas), with which it is then delivered paid.

Found while fixing: the decoded transaction does not hold the bytes as sent (the SDK's decoder re-encodes each message as it unpacks it), so they are read from the transaction bytes rather than from `GetProtoTx()`. Padding outside a message's value (an unknown field in its `Any` wrapper or in the body) is still not attributed to any message; like the memo and the signatures it is bounded only by the transaction size limit.

## 13. Not in this plan

- The Distro Module registering its messages. That happens on its own branch after the rebase. Its "one vote per transaction" rule can be stated as a quantity of 1.
- Fee-exempt voting-agent grants and self-claims, and accounts that do not exist yet. Open in the design.
- A query that lists a module's fee-exempt messages and their figures.
- Any change to what `x/network` checks at admission, beyond the rename.

## 14. Two additions (2026-12-07)

Built on 2026-12-07 for a module whose handlers apply the same limits to paid messages. `x/network` does not use either.

| Addition | What it is |
|---|---|
| The admitted mark | When the admission decorator has admitted a zero-fee transaction (every message passed its check), it marks the context it passes on. `feeexempt.Admitted(ctx context.Context) bool` reads the mark. It is false for a paid transaction, even one made only of listed messages, and for a transaction the gate rejected. A handler counts a paid message itself when the mark is false, so a zero-fee message is not counted twice. |
| `Gate.IsFeeExempt(typeURL string) bool` | Whether a message type is in the gate's list. It reads no state. A module can call it at start-up and refuse to run if one of its messages is not fee-exempt. |

The mark:

- is not part of the transaction. It comes from the transaction and the ante chain's result, so every node sees the same value;
- reaches the message handlers. In the SDK's `baseapp` (v0.53.8), `runTx` runs the messages with a context built from the one the ante handler returns. Messages run in a block and in simulation; `CheckTx` runs the ante chain only;
- does not carry to the next transaction. `baseapp` builds each transaction's context afresh from the block's state, the decorator does not change the context it is given, and it clears the mark for any transaction it does not admit;
- cannot be set by another module by accident. Its context key is in `feeexempt/internal/admitted`, which Go lets no other module import. This is not a security boundary against code compiled into the node: such code can build a gate of its own to get a marked context, or copy a marked context's base context onto another.

Tests: the gate's tests show the mark in the next decorator and in a handler's context only for an admitted zero-fee transaction, its absence after a paid, mixed or rejected transaction, and that it does not carry from one transaction to the next. An app test runs a paid, a zero-fee and a paid activation in one block, and the same in simulation, and reads the mark from the context the message runs with: it is set only for the zero-fee one.

Not built: any check of transactions at block proposal (`PrepareProposal`, `ProcessProposal`).

Audit fixes (2026-12-07): the docs now say the mark is true for everything run in an admitted transaction's context, including messages a handler dispatches, so a fee-exempt message's handler must not execute other messages whose handlers count; the admission decorator clears the mark for any transaction it does not admit, and a rejected one returns an unmarked context; `feeexempt.Admitted` returns false for a nil context and a zero-value `sdk.Context` instead of panicking; the docs no longer call the internal key a security boundary; and the README notes that a zero-fee transaction can pass `CheckTx` and fail admission in the block once a module counts paid messages in its handler.

## 15. The exception for nodes on older software (2026-12-18)

Design feedback FB-7 reported that nodes on today's Node Software stop working after an upgrade to this package. The owner decided on 2026-12-18 that they must keep working, that the values they read are fixed in each chain's code, and that the exception has no end date in the upgrade that brings it in.

What the older software does, read from its code (`node-sdk`, `network/status.go`, `activate.go`, `deactivate.go`, `build.go`):

- Before every zero-fee transaction it reads `x/network`'s `Params` query.
- It declares `max_gasless_gas` as the transaction's gas. With the field gone it reads zero and declares zero gas.
- It refuses to send a transaction with more messages than `max_gasless_msgs`. With the field gone it reads zero and sends nothing.
- A status transaction carries one status update. An attestation transaction carries only the chain's own messages.

What was built, in two parts that a chain turns on together:

| Part | What it does |
|---|---|
| `x/network` | `Params` has `max_gasless_gas` (field 8) and `max_gasless_msgs` (field 9) again, marked deprecated. A chain passes the two values when it builds the keeper: `NewKeeper(..., keeper.WithLegacyGaslessParams(gas, msgs))`. Only the `Params` query fills them in. |
| The gate | `Options.LegacyGas` and `Options.LegacyTypeURLs`. A zero-fee transaction with at least one message, whose every message is of a listed type, has a gas limit of the larger of its normal limit and `LegacyGas`. |

Rules:

- **Off by default.** Without the keeper option the query returns zero in both fields. Without the gate options the gate behaves as before. This repository's app turns neither on.
- **Never stored.** One function, `setParams`, is the only write of the settings in the module's code. It clears both fields first. `MsgUpdateParams`, `MsgTransferOwnership`, genesis import and the 2→3 migration all go through it. An update or a genesis file that sets the fields is not refused; the values are ignored.
- **Not readable anywhere else.** Every read of the settings but the `Params` query sees zero, and a genesis export shows zero.
- **Checked.** `CheckInvariants` reports a stored record that carries either field (`CheckStoredParams`).
- **No store change.** The stored bytes are what they were, so `x/network` stays at consensus version 3.
- **Only the gas limit moves.** The per-type quantity, the message size, the transaction size and the admission check apply as to any other zero-fee transaction. The legacy figure never lowers a limit.
- **Any other message keeps its own limit.** A transaction that carries a message outside the list, an `x/distro` vote for example, alone or beside a listed message, gets its normal gas limit.
- **`NewGate` refuses** one of the two options without the other, a type URL that is not a listed fee-exempt message, a type URL named twice, and a `LegacyGas` above a non-zero `MaxGas`.
- **A rejection says so:** `its limit is 700000: the legacy gas for old node software (base gas 80000 + max gas 68000 of its 1 msgs is smaller)`.
- **The values are consensus rules,** like the other figures: changing or removing them needs a coordinated chain upgrade.

What it costs: until a chain removes the exception, a zero-fee transaction of the listed messages can reserve as much of a block's gas as one could before this package, although it uses only the gas it needs.

Known limits:

- **A genesis file exported by this code names the two fields,** with the value zero. A binary from before this revision rejects such a file, since it treats the names as removed.
- **A chain built with depinject cannot turn the keeper option on.** The module's depinject provider passes no options.
- **`LegacyGas` has no upper bound when the chain sets no `MaxGas` ceiling.**
- **Not run against a live node on the older software.** The reading above is from its code, and the tests build the query response and read it by the old field numbers.
- **Older software is still rejected** when it sends a status update above 2,048 bytes, two status updates in one transaction, or more of one message type than the type's quantity. The exception changes none of these.

Tests: the gate's tests show the limits without the exception unchanged; exactly the legacy figure accepted and one more rejected; a mixed transaction, in either order, and a transaction outside the list keeping their limits; the figure never lowering a higher limit; the quantity, message size and transaction size limits still applied; each configuration `NewGate` refuses; and the gate keeping its own copy of the list. `x/network`'s tests show the query returning the chain's values; the stored bytes holding none of fields 8 to 10 after an update, an ownership transfer, a genesis import and the migration from version 2 bytes written field by field; the invariant reporting a planted record; and a response read by the old field numbers alone giving the two values. An app test shows this app with both parts off, and a vote keeping its own limit when the exception is on for `x/network`'s three messages.

Checked on 2026-12-18 by undoing each rule and running the tests; the record is stage 18 in `docs/distro-v2-implementation-plan.md`, section 6. Thirty-one edits by the reviewer: twenty-six caught at once, one that did not compile, one that changes no behaviour, and three in the invariant that were caught after a test was added.
