# Licenses Module

The `x/license` module provides on-chain license management for Cosmos SDK chains. A module owner delegates the rights to define license types and to issue and revoke licenses; the addresses it grants them to exercise them.

## Overview

- **License Types** define templates (e.g. `node.license`, `validator.license`) with optional max supply and a declarative transferrability flag
- **Licenses** are individual instances issued to holders with start/end dates and active/revoked status
- **Ownership and access grants** live in this module: the owner is the `owner` parameter, and per-type `issue`/`revoke` grants plus a module-wide `type.create` grant are stored alongside the licenses themselves. The owner grants these rights rather than holding them implicitly. The grant machinery is the shared [`access`](../../access) library
- **An EVM precompile** exposes the license-type and license transactions and queries to Solidity contracts, routed through the same handlers (not ownership or grants)
- **Downstream consumers** read licenses through a narrow keeper surface — [`x/network`](../network/README.md) derives its per-node-type activation limits from a holder's active license count, and `x/distro` adds up the license group's voting total at each tally from the active counts. The module keeps no vote weights, totals or license holds: vote weights and the per-holder cap are in the Distro Module's coded configuration, and a network that needs holds keeps them in its own code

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
- Grant and revoke access (`MsgGrantAccess`, `MsgRevokeAccess`) and clear every grant (`MsgClearAccess`)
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
| `holder` | Bech32 address of the holder, in canonical (lower-case) form. Issue and genesis import reject any other spelling: holder state is keyed by the address string, so an alias would split one account into two holders, each with its own count |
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

### Actions

The module's action vocabulary is `issue`, `revoke` and `type.create`. The
owner delegates `issue` and `revoke` per license type:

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
`type.create` cannot be granted in the same command as the scoped actions.
Supplying a scope for it is rejected at grant time, so the grant only ever
exists under the empty scope and the keeper checks it as
`k.Grants.HasGrant(ctx, addr, "type.create", "")`.

Query the vocabulary with:

```bash
nodelabsd query license actions
```

It lists every action in ascending order of id, each with the type of scope
its grants name: `scope_type` is `license_type` for `issue` and `revoke`, and
unset (`null` over REST) for `type.create`, which takes the empty scope. It is
read from the same access configuration the grant path checks, so it is what a
grant accepts:

```json
{
  "actions": [
    { "id": "issue", "scope_type": "license_type" },
    { "id": "revoke", "scope_type": "license_type" },
    { "id": "type.create", "scope_type": null }
  ]
}
```

### Removing grants

Grants are removed three ways:

| Message | Signer | Removes |
|---|---|---|
| `MsgRevokeAccess` | the owner | the listed pairs of one account, or with `all` every grant it holds |
| `MsgClearAccess` | the owner | every grant in the module, whoever holds it |
| `MsgRenounceAccess` | the holder | the signer's own listed pairs, or with `all` every grant it holds |

A revoke or renounce lists pairs or sets `all`, never both and never neither
(`ErrInvalidRequest`), and lists at most 100 pairs, each action's name not
empty and only lowercase letters, digits, `.`, `_` and `-`
(`ErrInvalidRequest`). A pair whose action the module doesn't have and the
account doesn't hold fails the whole message with Module Access's
`ErrInvalidAction`, so a mistyped name such as `isue` is noticed instead of
succeeding and removing nothing; then nothing is removed and no event is
emitted. A pair the account holds can always be removed, even if the
vocabulary no longer has its action. A pair of a real action that isn't
held is ignored, so each message can be re-sent safely. `all`
and clear name no action, and also remove grants of actions the vocabulary
no longer has. A
renounce has no field naming another account, so it can never touch anyone
else's grants, and needs no owner: a holder whose key is compromised can give
its actions up at once.

Each removal emits a `revoke_access` event naming the account and the pairs
actually removed; a clear emits one per account, in key order. When nothing
was removed there is no event. The work of `all` and of a clear grows with the
number of grants and is paid in gas by the sender.

Grants stay when the owner changes; the new owner can clear them. After a
clear nobody can send a message that needs an action until the owner grants
again.

```bash
nodelabsd tx license renounce-access issue:node.license --from admin
nodelabsd tx license revoke-access nodelabs1admin... --all --from owner
nodelabsd tx license clear-access --from owner
nodelabsd tx license renounce-access --all --from admin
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
Update an existing license type's `transferrable` flag. `max_supply` is
fixed at creation and cannot be changed by a message. The flag is declarative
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
Issuing to the address of a module account the app declares (its module
account permissions) with no account stored there is refused with
`ErrModuleAccountAddress` (code 1129), and nothing is issued: an ordinary
account at a module's address would make the bank keeper panic when that
module uses its account. Where an account already exists, it is left as it
is.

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
| `Actions` | The action vocabulary, with each action's scope type | `nodelabsd q license actions` |
| `Grants` | Every access grant (paginated) | `nodelabsd q license grants` |
| `GrantsByGrantee` | Grants held by an address (paginated) | `nodelabsd q license grants-by-grantee nodelabs1...` |
| `GrantsByScope` | Grants applying to a license type (paginated) | `nodelabsd q license grants-by-scope node.license --action issue` |
| `Can` | Whether a grantee holds an (action, scope) grant | `nodelabsd q license can nodelabs1... issue node.license` |

The holder queries (`LicensesByHolder`, `LicensesByHolderAndType`) accept any
spelling of a valid address and read it in its canonical form; an address that does not decode is rejected. The grant queries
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
through the precompile moves the per-holder counts exactly as the Cosmos path
does. Ownership and access grants are **not** exposed through this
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

// The reads x/distro's license-group tally uses (it keeps the vote weights
// and the per-holder cap in its own coded configuration and adds the group's
// total up at each tally; this module keeps no weights or totals). Holders
// are the canonical bech32 string, the form the module stores, not
// sdk.AccAddress, so a walk over many holders decodes no addresses.
//
// One holder's active count for one license type: one read, 0 for none.
n, err := k.CurrentCount(ctx, holder, "node.license")
// Every holder's active count for each license type, in (holder, license
// type) byte order, so each holder's entries come in one run. Counts of 0
// are never passed. Return true to stop.
err = k.IterateActiveCounts(ctx, func(holder, licenseType string, count uint64) bool {
    return false
})

// One holder's active licenses of one type, in license id order, for a
// network's own checks (e.g. an active license with a given start date).
err = k.IterateActiveLicenses(ctx, holder, "node.license", func(l licensetypes.License) bool {
    return false
})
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
    ]
  }
}
```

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
| `transfer_ownership` | `module`, `owner` (the new owner) |
| `grant_access` | `module`, `grantee`, `actions` (comma-joined), `scopes` (per-action scope lists, comma-joined within an entry and semicolon-joined between entries) |
| `revoke_access` | `module`, `grantee`, `actions` (comma-joined), `scopes` (comma-joined, positionally paired with `actions`): the pairs actually removed by `MsgRevokeAccess` or `MsgRenounceAccess`, or one event per account for `MsgClearAccess`; none when nothing was removed |

The ids one issue entry is given are consecutive, so `first_license_id` and
`last_license_id` name every one of them and the event stays the same size
however large `count` is. A revoke names each license, but carries at most
`MaxRevokeBatchSize` (100), which bounds its size. The licenses in one revoke
may belong to different holders, so each `license_id` is followed by its own
`holder`.

## Metrics

The module records Prometheus metrics through the Cosmos SDK's telemetry
package: every message's result, and licenses issued and revoked.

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
computes the same blocks as one with them off. Everything is recorded only in a block's execution (`FinalizeBlock`), never in `CheckTx`, gas simulation or a query, so a transaction is counted once. Labels only take
values from fixed sets defined in code (message names, results, error
codespaces and codes, type IDs, statuses, reasons); never an address, a date,
a height, a root, an ID, an amount or free text. Amounts are approximate:
they are base units held as 32-bit floats, good for trends and alerts; use
the module's queries for exact figures.

A message counted `ok` can still be undone: when a later message in the same
transaction fails, the whole transaction is reverted, but the count stays.
Compare with the transaction's result when that matters.

### The metrics

| Name | Type | Labels | Meaning |
|---|---|---|---|
| `license_msg` | counter | `msg`, `result`, `codespace`, `code` | One per message the module handled. `msg` is the handler's name (`ClearAccess`, `CreateLicenseType`, `GrantAccess`, `IssueLicenses`, `RenounceAccess`, `RevokeAccess`, `RevokeLicenses`, `TransferOwnership`, `UpdateLicenseType`, `UpdateParams`). `result` is `ok`, `error` or `panic` (the handler panicked, usually out of gas). `codespace` and `code` are the error's (`""` and `0` when `ok`; an error the SDK does not know is codespace `undefined`, code `1`). |
| `license_msg_duration` | summary | `msg` | How long each handler took, in milliseconds. |
| `license_issued` | counter | `license_type` | Licenses issued, by license type. |
| `license_revoked` | counter | `license_type` | Licenses revoked, by license type. |

Licenses the EVM precompile issues or revokes are counted the same way, under
the message name of the handler the precompile calls.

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
| `Params` | (item) | `Params` (module owner) |
| `Grants` | `(string, string, string)` (grantee, action, scope) | (keyset, no value) |

The grant key order makes a check a point-read and a grantee's holdings a
prefix walk. The action vocabulary is **not** state: it is compiled into the
binary and served by the `actions` query.

Store prefixes 6, 7, 13, 14 and 15 are **retired** and never to be reused.
Pre-release builds kept the vote settings (6), the license holds (7), each
holder's vote weight (13), the capped total (14) and the index of unreleased
holds (15) there; those builds ran only on test networks, which are rebuilt
from scratch. The removed message fields (`License` 7 `hold_day`,
`LicenseType` 7 `hold_days`, `GenesisState` 6 `vote_settings` and 7
`license_holds`, `MsgCreateLicenseType` 5 `hold_days`, `IssueLicenseEntry` 6
`hold`) are `reserved` in the protos, and the error codes 1121 to 1128, 1130
and 1131 and the action name `hold.release` are not reused.

## Module Versioning

The module uses Cosmos SDK's consensus versioning. The current version is `2`,
the version mainnet runs. The 1→2 migration backfills `ActiveLicenseCounts`
from `ActiveLicensesByHolder`; it is the only migration.

Pre-release builds raised the version to 3 (vote weights) and 4 (license
holds). Both features left the module, so its stored state is the version 2
shape again, and the test networks that ran 3 and 4 are rebuilt from scratch:
no upgrade path from them is kept. `module_test.go` pins the version at 2 with
the one migration; raise it only with a real state change and a migration from
mainnet's version 2.

After `v0.4.3-alpha.12`, the `Actions` query's response is one list of
`Action` (`id`, `scope_type`) as field 3, in place of the list of names
(field 1) and the `unscoped` list (field 2); both fields and the name
`unscoped` are reserved. A client that read `unscoped` reads the actions whose
`scope_type` is unset. Nothing stored changes, there is no migration, and the
version stays 2.

`CheckInvariants` runs `CheckActiveLicenseCounts` (the counts agree with
`ActiveLicensesByHolder`).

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

Tests cover all message handlers, query handlers, genesis validation, the
reads other modules use (`CurrentCount`, `IterateActiveCounts`,
`IterateActiveLicenses`), the invariants, the migration and version, and the
EVM precompile (ABI conformance, transaction and query methods, type
conversion).
