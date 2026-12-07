# Licenses Module

The `x/license` module provides on-chain license management for Cosmos SDK chains. A module owner delegates the rights to define license types and to issue and revoke licenses; the addresses it grants them to exercise them.

## Overview

- **Vote weights** give each license type a weight and each holder a capped share of a chain-wide total, for consumers such as `x/distro`
- **License Types** define templates (e.g. `node.license`, `validator.license`) with optional max supply and a declarative transferrability flag
- **Licenses** are individual instances issued to holders with start/end dates and active/revoked status
- **Ownership and access grants** live in this module: the owner is the `owner` parameter, and per-type `issue`/`revoke` grants plus a module-wide `type.create` grant are stored alongside the licenses themselves. The owner grants these rights rather than holding them implicitly. The grant machinery is the shared [`access`](../../access) library
- **An EVM precompile** exposes the license-type and license transactions and queries to Solidity contracts, routed through the same handlers (not ownership, grants or vote weights)
- **Downstream consumers** read licenses through a narrow keeper surface — [`x/network`](../network/README.md) derives its per-node-type activation limits from a holder's active license count

## Installation

### As a dependency in another Cosmos SDK chain

The module is its own Go module (and the EVM precompile another):

```bash
go get github.com/nodelabs-sdk/nodelabs/x/license
go get github.com/nodelabs-sdk/nodelabs/x/license/precompile
```

### Wiring into app.go (manual)

```go
import (
    license "github.com/nodelabs-sdk/nodelabs/x/license"
    licensekeeper "github.com/nodelabs-sdk/nodelabs/x/license/keeper"
    licensetypes "github.com/nodelabs-sdk/nodelabs/x/license/types"
)
```

1. Add the store key:

```go
keys := storetypes.NewKVStoreKeys(
    // ... existing keys
    licensetypes.StoreKey,
)
```

2. Create the keeper. It consumes the account keeper (holder accounts are
   created on issuance), so it is constructed after it:

```go
app.LicenseKeeper = licensekeeper.NewKeeper(
    appCodec,
    runtime.NewKVStoreService(keys[licensetypes.StoreKey]),
    logger,
    authAddr, // governance authority address
    app.AccountKeeper,
)
```

3. Register the module:

```go
app.ModuleManager = module.NewManager(
    // ... existing modules
    license.NewAppModule(appCodec, app.LicenseKeeper),
)
```

4. Add to genesis ordering. Grants live in this module's own genesis and are
   imported after its license types, so no cross-module ordering constraint
   applies:

```go
genesisModuleOrder := []string{
    // ... existing modules
    licensetypes.ModuleName,
}
```

### Wiring via depinject

The module supports dependency injection. Add the module proto config to your app config and import the package:

```go
import _ "github.com/nodelabs-sdk/nodelabs/x/license"
```

The `init()` function in `depinject.go` automatically registers the module. The
`ProvideModule` function resolves the codec, store service, and account keeper
from the DI container.

## Concepts

### Module Owner

The module owner is the `owner` parameter. It is the only address that can:
- Update license types
- Grant and revoke access (`MsgGrantAccess`, `MsgRevokeAccess`)
- Hand the module over (`MsgTransferOwnership`)

Ownership confers no other rights. Creating license types is gated on the
`type.create` grant exactly as issuing is gated on `issue`, so a new chain's
first step after setting the owner is for that owner to grant `type.create` —
to itself, to a separate admin address, or both.

The owner is empty until it is set, and while empty the module fails closed:
every owner-gated message returns `ErrOwnerNotSet`, which callers can tell
apart from "you are not the owner". It is set in genesis or by governance
(`MsgUpdateParams`, which is also the recovery path for a lost or compromised
key), and can be handed off directly by the current owner
(`MsgTransferOwnership`).

`MsgTransferOwnership` is the one message that lets a non-authority signer
write a parameter. It reads the current parameter set back and replaces only
`owner`, so a handoff can never reset an unrelated parameter.

### License Types

A license type is a template with:

| Field | Description |
|-------|-------------|
| `id` | Unique string identifier (e.g. `node.license`) |
| `transferrable` | Declares whether licenses of this type may change hands. This module has no transfer message, so nothing on chain reads it — it is metadata for consumers to enforce |
| `max_supply` | Maximum number of *outstanding* licenses, checked against `active_count`. `0` = unlimited |
| `issued_count` | Lifetime licenses issued. May exceed `max_supply`, since revoking frees a slot |
| `active_count` | Currently active licenses. This is what `max_supply` caps |
| `revoked_count` | Licenses revoked to date |

The address that created a type is **not recorded**. The `type.create` grant is
the whole authorization for creating one, and it confers no continuing
authority over the result — downstream modules gate on their own grants, not on
who created a license type. `x/network`, for instance, gates node type
registration on its `nodetype.create` grant and only checks that the license
type exists.

### Licenses

Each license is an instance of a license type:

| Field | Description |
|-------|-------------|
| `id` | Auto-incremented uint64, unique chain-wide across all license types |
| `type` | The license type ID this belongs to |
| `holder` | Bech32 address of the holder, in canonical (lower-case) form. Issue and genesis import reject any other spelling: holder state is keyed by the address string, so an alias would split one account into two holders, each with its own count, vote weight and cap |
| `start_date` | Start date in `YYYY-MM-DD` format |
| `end_date` | End date in `YYYY-MM-DD` format (empty = no expiry). Revocation overwrites it with the block date of the revocation |
| `status` | `LicenseStatus` enum: `active` or `revoked` |

Licenses are stored under their `id` alone and never deleted; revocation sets
`status` to `revoked` and overwrites `end_date` with the revocation date, so
the issued expiry is not kept.
Because ids are unique chain-wide, **a bare id is a complete handle** — the
single-license query takes only an id, and the type comes off the stored
record.

Two secondary indexes support the listing queries:

- `(type, id)` lists a type's licenses, active and revoked alike. A license's
  type never changes, so entries are written once at issuance and never moved
  or removed.
- `(holder, type, id)` tracks **active** licenses only — written on issue,
  removed on revoke. A license's holder never changes, so no entry is ever
  moved. This powers the holder queries.
  Alongside it, a per-(holder, type) count of the same entries is kept in step,
  so counting a holder's active licenses is one read.

The next-id sequence is a single chain-wide counter and is its own piece of
state (exported in genesis as `next_license_id`), independent of the
`issued_count` stats counter on the license type. Ids start at 1, so `0` is
never a valid license id. Ids are never reused: revoking frees a `max_supply`
slot but not an id, so a reissued license always gets a fresh number.

### Vote weights

Each license type can carry a **vote weight**, and each holder a capped share
of the total. These are what `x/distro` reads as the license group's voting
weight. The settings are kept apart from `Params`, so changing them never
touches the owner:

| Setting | Description |
|---------|-------------|
| `weights` | `{license_type_id, weight}` entries. A weight is a whole number from 1 to `MaxLicenseVoteWeight` (1,000,000). A type with no entry weighs 0. Each type appears once and must exist |
| `max_weight_per_holder` | The per-holder cap, in the same units. `0` = no cap |

From them the module keeps two derived figures:

- **A holder's weight**, stored per holder: the sum over license types of the
  holder's active count times that type's weight, before the cap. The capped
  weight is that figure, or `max_weight_per_holder` if it is set and lower.
- **The capped total**, one stored number: the sum over every holder of their
  capped weight.

Both are adjusted wherever the per-holder counts are written, so on every
issue and revoke, the EVM precompile's included (it goes through the same msg
server). A license of weight `w` moves its holder's weight by `w`, and the
total by the change in the holder's capped weight: a holder at the cap gains
nothing from another license and loses nothing until its weight drops below
the cap. A zero weight is removed rather than stored.

When governance replaces the settings (`MsgUpdateVoteSettings`), every
holder's weight and the total are recomputed from the stored counts in the
same transaction. This walks every (holder, license type) count; see the
benchmark below.

The rebuild is meant to run from governance, where proposal execution is not
metered. If a chain sets the module's authority to an account that signs
ordinary transactions, the rebuild is metered like any other transaction: at
around 50,000 holders it costs on the order of 200 million gas, which a block
gas limit will likely refuse. With no
weights set, every holder's weight and the total are zero.

All figures are `uint64`. A holder's weight is at most its active licenses
times 1,000,000, and the total at most every active license times 1,000,000,
so nothing can overflow below about 1.8 * 10^13 active licenses chain-wide.
The arithmetic is checked anyway: an overflow fails the transaction with
`ErrVoteWeightOutOfRange` rather than wrapping.

### Actions

The module's action vocabulary is `issue`, `revoke`, and `type.create`. The
owner delegates `issue`/`revoke` per license type:

```bash
nodelabsd tx license grant-access nodelabs1admin... issue,revoke node.license,validator.license --from owner
nodelabsd tx license revoke-access nodelabs1admin... issue:node.license --from owner
nodelabsd query license grants-by-grantee nodelabs1admin...
```

Each grant's scope must refer to an existing license type. Wildcards are not
supported — grants must explicitly name each license type. The keeper answers
"may X issue Y?" with a single point-read via
`k.Grants.HasGrant(ctx, addr, "issue", licenseTypeID)`.

`type.create` is the exception. It authorizes creating license types, so there
is no existing id to scope it to — the module declares it **unscoped**, and it
is granted with `-` in place of a scope list:

```bash
nodelabsd tx license grant-access nodelabs1admin... type.create - --from owner
```

Because one invocation applies the same scopes to every action it names,
`type.create` cannot be granted in the same command as `issue`/`revoke`.
Supplying a scope for it is rejected at grant time, so the grant only ever
exists under the empty scope and the keeper checks it as
`k.Grants.HasGrant(ctx, addr, "type.create", "")`.

Query the vocabulary, including which actions are unscoped, with:

```bash
nodelabsd query license actions
```

## Messages

### MsgCreateLicenseType
Create a new license type. Signer must hold the module-wide `type.create`
grant; owning the module is not sufficient on its own.

```bash
# One-time, from the module owner:
nodelabsd tx license grant-access nodelabs1admin... type.create - --from owner

# max_supply is a flag, not a positional arg; it defaults to 0 (unlimited).
nodelabsd tx license create-license-type node.license true --max-supply 1000 --from admin
```

### MsgUpdateLicenseType
Update an existing license type's `transferrable` flag. `max_supply` is fixed
at creation and cannot be changed. The flag is declarative
— this module has no transfer message — so changing it signals intent to
consumers rather than altering any on-chain behaviour.

```bash
nodelabsd tx license update-license-type node.license true --from owner
```

### MsgIssueLicenses
Issue licenses in a single transaction. Each entry carries its own license
type, holder, dates, and count, so one message can issue to multiple holders
across multiple license types. Signer must hold the `issue` grant for every
referenced license type. Returned ids are flattened in entry order.

```bash
nodelabsd tx license issue-licenses \
  node.license:nodelabs1aaa...:1:2026-01-01:2027-01-01 \
  validator.license:nodelabs1bbb...:3:2026-01-01 \
  --from admin
```

Each entry is `license_type_id:holder:count:start_date[:end_date]`. A message
carries at most `MaxIssueBatchSize` (100) entries.

All entries are validated — grants, addresses, dates, counts — and supply
caps are checked with the requested counts aggregated per license type, before
any license is issued, so a message that would breach a cap issues nothing.

Issuance **creates the holder's account** if it does not exist, so a wallet
holding only a license can sign a zero-fee transaction (e.g. the fee-exempt msgs
in [`x/network`](../network/README.md)) without a prior funding transfer. Paid
transactions, including authorizing an activation key, still need funds.

### MsgRevokeLicenses
Revoke licenses of one license type by id. Each id must be an active license
of that type, and an id may appear only once; at most `MaxRevokeBatchSize`
(100) ids per message. Every id is checked before any is revoked, so a message
with one bad id revokes nothing. Each license's status becomes `revoked` and
its `end_date` is overwritten with the current block date. The licenses may
belong to different holders. Signer must hold the `revoke` grant for the
license type.

```bash
# ids are comma-delimited
nodelabsd tx license revoke-licenses node.license 12,13,27 --from admin
```

### MsgUpdateVoteSettings
Replace the license vote weights and the per-holder cap, in full.

> **Warning:** the message replaces everything. A license type it leaves out
> drops to weight 0, and a message that leaves `max_weight_per_holder` out (or
> sets it to 0) **removes the cap**. To change one weight, resend every weight
> and the cap.
 Signer must be the module authority (governance), so it
is submitted in a governance proposal, not from the CLI. Every holder's vote
weight and the capped total are recomputed before the message returns. The
module owner is not touched.

```json
{
  "@type": "/license.v1.MsgUpdateVoteSettings",
  "authority": "nodelabs1govmoduleaddress...",
  "vote_settings": {
    "weights": [
      { "license_type_id": "node.license", "weight": "1" },
      { "license_type_id": "validator.license", "weight": "5" }
    ],
    "max_weight_per_holder": "20"
  }
}
```

Rejected with `govtypes.ErrInvalidSigner` from any other signer (the owner
included), `ErrLicenseTypeNotFound` for a type that does not exist, and
`ErrInvalidVoteSettings` for a weight of 0 or above 1,000,000, an empty type
id, or a type listed twice.

## Queries

All queries are available via gRPC, REST, and CLI (auto-generated via autocli).

| Query | Description | CLI |
|-------|-------------|-----|
| `LicenseType` | Single license type by ID | `nodelabsd q license license-type node.license` |
| `LicenseTypes` | All license types (paginated) | `nodelabsd q license license-types` |
| `License` | Single license by ID | `nodelabsd q license license 1` |
| `Licenses` | All licenses across all types (paginated) | `nodelabsd q license licenses` |
| `LicensesByType` | All licenses for a type (paginated) | `nodelabsd q license licenses-by-type node.license` |
| `LicensesByHolder` | Active licenses for a holder (paginated) | `nodelabsd q license licenses-by-holder nodelabs1...` |
| `LicensesByHolderAndType` | Active licenses by holder + type (paginated) | `nodelabsd q license licenses-by-holder-and-type nodelabs1... node.license` |
| `Params` | Module parameters, including the owner | `nodelabsd q license params` |
| `Actions` | The action vocabulary and which actions are unscoped | `nodelabsd q license actions` |
| `Grants` | Every access grant (paginated) | `nodelabsd q license grants` |
| `GrantsByGrantee` | Grants held by an address (paginated) | `nodelabsd q license grants-by-grantee nodelabs1...` |
| `GrantsByScope` | Grants applying to a license type (paginated) | `nodelabsd q license grants-by-scope node.license --action issue` |
| `Can` | Whether a grantee holds an (action, scope) grant | `nodelabsd q license can nodelabs1... issue node.license` |
| `VoteSettings` | The license vote weights and the per-holder cap | `nodelabsd q license vote-settings` |
| `HolderVoteWeight` | A holder's vote weight before (`weight`) and after (`capped_weight`) the cap | `nodelabsd q license holder-vote-weight nodelabs1...` |
| `TotalCappedVoteWeight` | The sum over all holders of their capped weight | `nodelabsd q license total-capped-vote-weight` |

The holder queries (`LicensesByHolder`, `LicensesByHolderAndType`,
`HolderVoteWeight`) accept any spelling of a valid address and read it in its
canonical form; an address that does not decode is rejected. The grant queries
take the grantee as given.

`GrantsByScope` is a filtered walk — scope is the last key component — so
prefer `GrantsByGrantee` or `Can` on hot paths.

### REST endpoints

All queries are available at `http://localhost:1317/nodelabs/license/...`:

```
GET /nodelabs/license/license_type/{id}
GET /nodelabs/license/license_types
GET /nodelabs/license/license/{id}
GET /nodelabs/license/licenses
GET /nodelabs/license/licenses_by_type/{type_id}
GET /nodelabs/license/licenses_by_holder/{holder}
GET /nodelabs/license/licenses_by_holder/{holder}/{type_id}
GET /nodelabs/license/params
GET /nodelabs/license/actions
GET /nodelabs/license/grants
GET /nodelabs/license/grants/{grantee}
GET /nodelabs/license/grants_by_scope/{scope}
GET /nodelabs/license/can/{grantee}/{action}
GET /nodelabs/license/vote_settings
GET /nodelabs/license/holder_vote_weight/{holder}
GET /nodelabs/license/total_capped_vote_weight
```

## EVM precompile

The module ships an EVM precompiled contract that exposes the same transactions
and queries to Solidity contracts. The interface is
[`LicenseI.sol`](precompile/LicenseI.sol); its ABI is embedded from
[`abi.json`](precompile/abi.json).

Default address (`licensetypes.PrecompileAddress`):

```
0x6E6F64656c616273000000000000000000000001
   ^ ascii("nodelabs")                ^ per-precompile slot id
```

The ASCII prefix puts the address far above any plausible upstream
`cosmos/evm` precompile, so silent collision with a future upstream release is
effectively impossible. Operators may register it elsewhere; app wiring panics
at start-up if the EVM keeper's static precompile map already holds this
address.

```go
licensePrecompile := licenseprecompile.NewPrecompile(
    app.LicenseKeeper,
    evmAddrCodec,
    common.HexToAddress(licensetypes.PrecompileAddress),
)
// add to staticPrecompiles before constructing the EVM keeper
```

| Kind | Methods |
|---|---|
| Transactions | `createLicenseType`, `updateLicenseType`, `issueLicenses`, `revokeLicenses` |
| Queries (`view`) | `licenseType`, `licenseTypes`, `license`, `licenses`, `licensesByType`, `licensesByHolder`, `licensesByHolderAndType` |

Calls route through the same msg and query servers as the Cosmos path, so every
authorization rule above applies unchanged — the EVM caller address is
converted to bech32 and becomes the message signer — and issuing or revoking
through the precompile moves vote weights exactly as the Cosmos path does.
Ownership, access grants and vote weights are **not** exposed through this
precompile; manage and query them with this module's own messages and queries.

The precompile emits its own Solidity events alongside the module's events:
`LicenseTypeCreated(id, transferrable, maxSupply)`,
`LicenseTypeUpdated(id, transferrable)`,
`LicenseIssued(issuer, holder, licenseTypeId, count)` (one per entry) and
`LicenseRevoked(revoker, licenseTypeId, licenseIds)`. The Solidity events
carry neither the issued ids nor the revoked licenses' holders; the module's
events do.

## Consumed keeper surface

Other modules read license state through a narrow surface rather than the
records themselves:

```go
// Exact count of a holder's active licenses across license types: one read
// per type, whatever the holdings. stopAt is ignored; it bounded an index walk
// before the counts existed and is kept so the interface is unchanged.
count, err := k.CountActiveLicenses(ctx, holder, []string{"node.license"}, 0)

// Existence — the check x/network runs before binding a node type to a type.
found, err := k.HasLicenseType(ctx, "node.license")

// The full record; the grant store's scope validator only needs existence.
lt, found, err := k.GetLicenseType(ctx, "node.license")

// Vote weights, as x/distro reads them. With no weights set both are zero.
// holder is the canonical bech32 string, as for CountActiveLicenses.
// A holder's capped weight: two reads, the holder's weight and then the
// settings for the cap (the second is skipped for a holder with no weight).
capped, err := k.GetHolderCappedVoteWeight(ctx, holder)
// For many holders at once: one read of the settings, then a function giving
// each holder's capped weight in one read. Its figures equal
// GetHolderCappedVoteWeight's while the settings are unchanged.
cappedOf, err := k.CappedVoteWeightReader(ctx)
capped, err = cappedOf(ctx, holder)
// The capped total over all holders: one read.
total, err := k.GetTotalCappedVoteWeight(ctx)

// Also available: the weight before the cap (one read) and the settings.
weight, err := k.GetHolderVoteWeight(ctx, holder)
settings, err := k.GetVoteSettings(ctx)
```

"Active" means "not revoked": this module never enforces `end_date`, so an
expired-but-unrevoked license still counts. License types meant for counting
should be issued with an empty `end_date` (revocation-only lifecycle).

## Genesis

Example genesis configuration:

```json
{
  "license": {
    "license_types": [
      {
        "id": "node.license",
        "transferrable": true,
        "max_supply": "100",
        "issued_count": "0",
        "active_count": "0",
        "revoked_count": "0"
      }
    ],
    "licenses": [],
    "next_license_id": "1",
    "params": {
      "owner": "nodelabs1owneraddress..."
    },
    "grants": [
      { "grantee": "nodelabs1adminaddress...", "action": "type.create", "scope": "" },
      { "grantee": "nodelabs1adminaddress...", "action": "issue", "scope": "node.license" }
    ],
    "vote_settings": {
      "weights": [{ "license_type_id": "node.license", "weight": "1" }],
      "max_weight_per_holder": "0"
    }
  }
}
```

`vote_settings` are validated like `MsgUpdateVoteSettings`, against the
license types declared in the same document. Each holder's vote weight and the
capped total are not exported: they are rebuilt on import from the active
licenses and the settings, as the per-holder counts are.

Grants and the license types they scope to are in one document, so stateless
validation checks the reference: a grant naming a license type that is not
declared above is rejected before import. On import, license types are written
before grants for the same reason.

License types listed in genesis are written directly and need no `type.create`
grant — that grant gates the `MsgCreateLicenseType` handler, which genesis
import does not go through. The grant is what lets types be added once the
chain is running.

## Events

Every state-changing message except `MsgUpdateParams` emits an event:

| Event | Attributes |
|-------|------------|
| `create_license_type` | `license_type_id` |
| `update_license_type` | `license_type_id` |
| `issue_licenses` | `license_type_id`, `holder`, `count`, `first_license_id`, `last_license_id` (one event per entry) |
| `revoke_licenses` | `license_type_id`, `count`, then for each revoked license `license_id` followed by its `holder` |
| `update_vote_settings` | `max_weight_per_holder`, `total_capped_vote_weight` (after the rebuild) |
| `transfer_ownership` | `module`, `owner` (the new owner) |
| `grant_access` | `module`, `grantee`, `actions` (comma-joined), `scopes` (per-action scope lists, comma-joined within an entry and semicolon-joined between entries) |
| `revoke_access` | `module`, `grantee`, `actions` (comma-joined), `scopes` (comma-joined, positionally paired with `actions`) |

The ids one issue entry is given are consecutive, so `first_license_id` and
`last_license_id` name every one of them and the event stays the same size
however large `count` is. A revoke names each license, but carries at most
`MaxRevokeBatchSize` (100), which bounds its size. The licenses in one revoke
may belong to different holders, so each `license_id` is followed by its own
`holder`.

## State Storage

The module uses the `cosmossdk.io/collections` framework for type-safe state management:

| Collection | Key | Value |
|------------|-----|-------|
| `LicenseTypes` | `string` (type ID) | `LicenseType` |
| `Licenses` | `uint64` (license ID) | `License` |
| `NextLicenseID` | (item) | `uint64` (chain-wide next-id sequence, exported in genesis as `next_license_id`) |
| `LicensesByType` | `(string, uint64)` (type ID, license ID) | (keyset, no value; active and revoked) |
| `ActiveLicensesByHolder` | `(string, string, uint64)` (holder, type ID, license ID) | (keyset, no value; active licenses only) |
| `ActiveLicenseCounts` | `(string, string)` (holder, type ID) | `uint64` (entries under that `ActiveLicensesByHolder` prefix; rebuilt on genesis import) |
| `HolderVoteWeights` | `string` (holder) | `uint64` (weight before the cap; zero weights are removed; derived, rebuilt on genesis import) |
| `TotalCappedVoteWeight` | (item) | `uint64` (sum over holders of their capped weight; derived) |
| `VoteSettings` | (item) | `VoteSettings` (weights and per-holder cap) |
| `Params` | (item) | `Params` (module owner) |
| `Grants` | `(string, string, string)` (grantee, action, scope) | (keyset, no value) |

The grant key order makes a check a point-read and a grantee's holdings a
prefix walk. The action vocabulary is **not** state: it is compiled into the
binary and served by the `actions` query.

## Module Versioning

The module uses Cosmos SDK's consensus versioning. The current version is `3`.
The 1→2 migration backfills `ActiveLicenseCounts` from `ActiveLicensesByHolder`.
The 2→3 migration introduces the vote settings: a version 2 store has none, so
no license carries weight and there is nothing to compute — it sets the capped
total to zero and leaves every existing record as it is.

`CheckInvariants` runs `CheckActiveLicenseCounts` (the counts agree with
`ActiveLicensesByHolder`) and `CheckVoteWeights` (every stored holder weight
and the capped total agree with a recomputation from the counts and the
settings).

To add a state migration:

1. Bump `ConsensusVersion` in `module.go`
2. Add the migration function to `keeper/migrator.go`
3. Register the migration in `RegisterServices`
4. In the chain that runs the module, add an upgrade handler that calls
   `RunMigrations` (this repository's app ships none)

See the [Cosmos SDK migration docs](https://docs.cosmos.network/main/build/building-modules/upgrade) for details.

## Testing

`x/license` and `x/license/precompile` are separate Go modules, so run their
tests from each directory:

```bash
(cd x/license && go test ./...)
(cd x/license/precompile && go test ./...)
```

Tests cover all message handlers, query handlers, genesis validation, the vote
weights (including a randomized comparison against a recomputation from the
license records), the invariants, the migrations, and the EVM precompile (ABI
conformance, transaction and query methods, type conversion).

`keeper/vote_weight_bench_test.go` benchmarks the vote-weight rebuild and an
issue with weights and a cap in force:

```bash
(cd x/license && go test ./keeper -run XXX -bench 'VoteWeights|IssueOneLicense' -benchtime=5x)
```

On an Apple M3 Pro, with three weighted license types per holder (IAVL store
in memory; gas on an infinite meter):

| Case | Time | Gas | Store operations |
|------|------|-----|------------------|
| Rebuild, 10,000 holders | ~30 ms | ~43-45 M | 30,000-40,000 iterator steps, 10,002 writes |
| Rebuild, 50,000 holders | ~200 ms | ~213-223 M | 150,000-200,000 iterator steps, 50,002 writes |
| Issue one license, no weights | ~39 µs | 26,586 | 6 reads, 6 writes |
| Issue one license, weights, no cap | ~61 µs | 34,755 | 8 reads, 8 writes |
| Issue 100 licenses in one entry, no weights | ~0.8 ms | 1,952,211 | 204 reads, 501 writes |
| Issue 100 licenses in one entry, weights, no cap (worst case) | ~1.6 ms | 2,760,201 | 404 reads, 701 writes |
| Issue 100 licenses in one entry, weights, cap 12 (the holder reaches the cap at the third license, so the other 97 skip the total's write) | ~1.4 ms | 2,440,398 | 307 reads, 604 writes |

The vote settings are read once per issue or revoke message, not once per
license.

