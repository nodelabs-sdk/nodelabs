# Distro Module

The `x/distro` module pays a chain's daily rewards. Each day, for each
distribution type a network defines in code, it records a snapshot height,
lets node operators vote on the root of a rewards tree computed off chain,
approves the root that enough voters agree on, holds it open to challenge,
finalizes it, and then pays each reward when someone claims it with a Merkle
proof. It mints what it pays, within limits the network writes in code.

Its state version is 1. The releases `v0.4.3-alpha.1` to
`v0.4.3-alpha.4` are pre-releases whose state is not readable by this code
(see [Versioning](#versioning)).

## Contents

- [Overview](#overview)
- [Installation and wiring](#installation-and-wiring)
- [Concepts](#concepts)
- [Messages](#messages)
- [Queries](#queries)
- [Events](#events)
- [Metrics](#metrics)
- [Errors](#errors)
- [Genesis](#genesis)
- [State storage](#state-storage)
- [Tree format](#tree-format)
- [Guide for wallets and claim services](#guide-for-wallets-and-claim-services)
- [Guide for indexers and explorers](#guide-for-indexers-and-explorers)
- [Known limits](#known-limits)
- [Versioning](#versioning)
- [Testing](#testing)

## Overview

- **Algorithms** are written in the network's code, not voted on. Each has
  a number, an effective date, and the *distribution types* it lists
  (`network`, `staking`) with their reward types (`network.node.lite`,
  `staking.delegator`, ...). A type's first and last dates follow from the
  algorithms. The module creates one *distribution* per type per UTC date,
  from the type's first date on, and each date's votes and claims use the
  algorithm the code gives that date.
- **Snapshots.** After each UTC midnight, the first block records the height
  of the block before it as the snapshot of the date that just ended. Every
  tree for that date is computed at that height.
- **Voting.** An operator authorizes up to five of its own active nodes in
  `x/network` as *voting agents*. An agent votes for a root, the operator's
  one vote per date. A vote is free of fees.
- **Tally and approval.** At set times the module counts the votes by four
  voter groups (license holders, validators, trusted operators and
  stakeholders). The first root that meets every enabled group's threshold,
  is within its type's allocation read at that tally, and passes the
  network's own summary check, is approved.
- **Challenges.** Anyone who pays a bond can challenge a date from when voting
  opens until it is finalized. Accounts granted the right review and rule on
  challenges. An upheld challenge makes the date and the later voting or
  approved dates *stale*; a stale date is reset and voted again.
- **Finalization.** After the challenge period, a date with no open challenge
  is finalized, in date order.
- **Claims.** Anyone may claim any leaf of a finalized date's rewards tree;
  the reward goes to the leaf's recipient. The module mints the amount. A date
  is *closed* when every leaf is paid. A network may let a recipient claim its
  own rewards with no fee (`fee_exemptions.self_claims`, D-203).
- **Holds.** Accounts granted the right can pause a type's dates; a claim
  naming a paused date fails. A network can add a claim check of its own, in
  code, that makes a reward *ineligible* for its own reasons, so it waits
  (TSC holds Nano rewards this way). The module holds no wallets: a network
  that holds wallets does so in its claim check (D-204).
- **Emission limits** are code: each network writes its own schedule and
  limit rules, which give each type's *allocation* for a date, and its own
  *summary check* for any limit within a type. The module provides neither.
  Nothing about them is stored: the module reads a date's limits from the
  rules each time it checks them, until the date is finalized. The rules
  also give the network's whole schedule, which bounds each date's types
  together at finalization and what the module has minted at each claim. A maximum supply of the reward coin, `supply.max_supply`,
  is coded configuration too.
- **Ownership and access** follow the shared [`access`](../../access)
  library: an owner grants actions to accounts; nobody, the owner included,
  holds an action by default.

## Installation and wiring

The module is its own Go module:

```bash
go get github.com/nodelabs-sdk/nodelabs/x/distro
```

It depends on `x/network` (voting agents), `x/license` (active license
counts, for the license group), `x/staking` (validator power and stake), `x/bank` and
`x/auth` (bonds, minting), and optionally `x/distribution` (the community
pool, for slashed bonds). This repository's app, `app/app.go`, is the
reference wiring; the snippets below follow it.

### Store key and keeper

```go
import (
    distro "github.com/nodelabs-sdk/nodelabs/x/distro"
    distroante "github.com/nodelabs-sdk/nodelabs/x/distro/ante"
    distrokeeper "github.com/nodelabs-sdk/nodelabs/x/distro/keeper"
    distrotypes "github.com/nodelabs-sdk/nodelabs/x/distro/types"
)

keys := storetypes.NewKVStoreKeys(
    // ... existing keys
    distrotypes.StoreKey, // "distro"
)
tkeys := storetypes.NewTransientStoreKeys(
    // ... existing transient keys
    distrotypes.TransientStoreKey, // "transient_distro"
)
// Mount them with the app's other stores (app.MountKVStores(keys),
// app.MountTransientStores(tkeys)).

distroCfg := DistroConfig() // types.Config, in code
app.DistroKeeper = distrokeeper.NewKeeper(
    appCodec,
    runtime.NewKVStoreService(keys[distrotypes.StoreKey]),
    runtime.NewTransientStoreService(tkeys[distrotypes.TransientStoreKey]),
    logger,
    authAddr, // "" means the gov module account
    app.NetworkKeeper,
    app.LicenseKeeper,
    app.StakingKeeper,
    distrotypes.BondKeepers{Bank: app.BankKeeper, Account: app.AccountKeeper, CommunityPool: app.DistrKeeper},
    distroCfg,          // types.Config, in code
    DistroAlgorithms(), // []types.Algorithm, in code
    DistroLimitRules,   // types.LimitRules: the network's own schedule and limits
    DistroSummaryCheck, // types.SummaryCheck: the network's own, or types.NoSummaryCheck{}
    nil,                // types.ClaimCheck: the network's own, or nil
    nil,                // []types.NetworkAction: the network's own, or nil
    DistroTreeFormats(), // types.TreeFormats, in code
)
```

The keeper must be built after the network, license, staking, bank, account
and distribution keepers, and before the fee-exemption gate (below).

### NewKeeper arguments

```go
func NewKeeper(cdc codec.BinaryCodec, storeService storetypes.KVStoreService, transientStoreService storetypes.TransientStoreService,
    logger log.Logger, authority string,
    networkKeeper types.NetworkKeeper, licenseKeeper types.LicenseKeeper, stakingKeeper types.StakingKeeper,
    bonds types.BondKeepers,
    config types.Config, algorithms []types.Algorithm, limitRules types.LimitRules, summaryCheck types.SummaryCheck,
    claimCheck types.ClaimCheck, networkActions []types.NetworkAction, treeFormats types.TreeFormats) Keeper
```

The network's own parts come last, in the order the design gives them:
config, algorithms, limit rules, summary check, claim check, network actions,
tree formats.

| Argument | What it is | If missing or wrong |
|---|---|---|
| `cdc` | The app codec. | |
| `storeService` | The KV store service for `distro`. | Nil panics. |
| `transientStoreService` | The transient store service for `transient_distro` (`types.TransientStoreKey`), which holds `FreeClaimRewards` (see [Zero-fee claims of one's own rewards](#zero-fee-claims-of-ones-own-rewards)) and `DistributionsToClose` (see [Closing](#closing)) for one block. The app mounts the transient store. | Nil panics. |

| `logger` | The app logger; the keeper logs under `x/distro`. | |
| `authority` | The account that may send the authority messages (parameters, owner), and the trusted-operators messages, which holders of `trusted.operators.add` and `trusted.operators.remove` may also send. | `""` means the gov module account. |
| `config` | The network's `types.Config` (below), voter groups included. | Panics if `config.Validate()` fails. |
| `algorithms` | The network's algorithms (below): the distribution types and reward types, and the dates each applies from. | Required: an empty list panics (`ErrInvalidConfig`). Panics if `types.NewTypeDefinitions` refuses them (`ErrInvalidConfig`). An algorithm may define no type: then no distribution is created on its dates. |
| `limitRules` | The network's own emission schedule and limits, a `types.LimitRules` (see [Limit rules](#limit-rules)). | Required, even with no type defined: nil panics (`ErrInvalidConfig`). |
| `summaryCheck` | The network's check of each distribution summary, a `types.SummaryCheck` (see [The summary check](#the-summary-check)). | Required: nil panics (`ErrInvalidConfig`). A network with no such rules passes `types.NoSummaryCheck{}`. Panics if a listed reason is badly named, too long or listed twice. |
| `treeFormats` | The network's SDK Tree Format versions, each with its effective date, a `types.TreeFormats` list (see [Tree formats](#tree-formats)). | Required, even with no type defined: an empty list, a version of 0 or effective dates that do not strictly increase panic. |
| `claimCheck` | The network's own claim check, a `types.ClaimCheck` (see [The claim check](#the-claim-check)). | Optional: nil for none. |
| `networkActions` | The network's own actions, `[]types.NetworkAction` (see [Network actions](#network-actions)). | Optional: nil for none. Panics if `types.ValidateNetworkActions` refuses them (`ErrInvalidConfig`). |
| `networkKeeper` | `x/network`: `GetNodeOperator`, `IsActiveNodeOf`. | May be nil only on a chain with no voting: authorizing a voting agent and voting fail with a logic error, and a tally counts no vote. |
| `licenseKeeper` | `x/license`: `CurrentCount`, `IterateActiveCounts`, `HasLicenseType`. The module turns counts into weights with the config's license weights. | Nil makes every license weight and the license group's eligible total read zero, so an enabled license group is never met. Claims do not use it. |
| `stakingKeeper` | `x/staking`: `GetLastValidatorPower`, `GetLastTotalPower`, `ValidatorAddressCodec`, `IterateBondedValidatorsByPower`, `IterateDelegations`, `TotalBondedTokens`, `GetValidator`. | Nil makes validator power and stake read zero, so an enabled validator or stakeholder group is never met. |
| `bonds` | `types.BondKeepers{Bank, Account, CommunityPool}`. | `Bank` and `Account` are required (panic). `CommunityPool` (`FundCommunityPool`) is optional: without it, the `COMMUNITY_POOL` slash destination is refused. |

`NewKeeper` also panics when the account keeper has no module account
permissions for `distro` or for `distro_bonds`, or when `distro`'s do not
include `Minter`.

After the gate is built, give it to the keeper. Without it the node refuses to
start:

```go
app.DistroKeeper.SetFeeExemptChecker(app.FeeExemptGate)
```

### Module accounts, permissions and blocked addresses

The module has two module accounts (D-226): `distro`
(`types.ModuleName`), which mints the rewards claims pay, and
`distro_bonds` (`types.BondAccountName`), which holds the bonds of the
challenges not yet ruled on and nothing else. Claims never touch
`distro_bonds`, and bonds never pass through `distro`. A module cannot give
itself permissions, so the app sets both from the module's map:

```go
maps.Copy(perms, distrotypes.ModuleAccountPermissions(true))
```

`ModuleAccountPermissions(burn bool)` returns `distro` with `Minter` and
`distro_bonds` with `Burner` when `burn` is true, or with no permission when
it is false. Without `Burner` on `distro_bonds`, the `BURN` slash destination
is refused when parameters or genesis set it. This app passes `true`.

Add both accounts to the bank module's blocked addresses, so nobody can send
to them directly:

```go
for name := range distrotypes.ModuleAccountPermissions(true) {
	blocked[authtypes.NewModuleAddress(name).String()] = true
}
```

`InitGenesis` (and so `ReplaceEarlierModule`) stores the `distro` module
account with these permissions when no account is stored at its address, so
no ordinary account can be created there afterwards. An ordinary account at
that address would make the bank keeper panic whenever the module mints, so
no claim would work. An account already stored there that is not the
`distro` module account (an ordinary account, or another module's) makes
`InitGenesis` fail with `ErrMinterUnavailable`, writing nothing; an upgrade
handler rewrites it as the module account first. A stored `distro` module
account is kept with the permissions it has; claims check for `Minter` when
they mint.

`InitGenesis` sets up `distro_bonds` the same way, but never fails for it:
with no account stored at its address it stores the bond account; a stored
`distro_bonds` module account is kept as it is; and any other account stored
there (an ordinary account someone sent coins to, a vesting account, another
module's account) is turned into the bond account with the app's
permissions, keeping its account number, its sequence and its balance, and
the node logs that it did. The bonds of the challenges not yet ruled on are
checked against `distro_bonds`' balance alone, whatever `distro` holds.

### Config

The config is code, not state. A change takes a software upgrade. Query it
with `nodelabsd query distro config`. Durations must be whole minutes.

| Field | Default | Range |
|---|---|---|
| `reward_denom` | none: the app must set it | 1 to 32 bytes, a valid denom |
| `approval.voting_period_tolerance` | 10m | 0 to 60m |
| `approval.lockstep` | false | must be false |
| `extensions.challenge.min` / `.max` | 6h / 30d | min 0 to 24h, so never more than the shortest challenge period a network sets; max 0 to 90d; min at most max |
| `extensions.resume.min` / `.max` | 6h / 30d | each 0 to 90d, min at most max |
| `limits.max_challenge_summary_bytes` | 512 | 32 to 4096 |
| `limits.max_evidence_summary_bytes` | 1024 | 64 to 4096 |
| `limits.max_evidence_entries` | 10 | 1 to 50 |
| `limits.max_resolution_summary_bytes` | 512 | 32 to 4096 |
| `limits.max_implementation_id_bytes` | 32 | 16 to 64 |
| `limits.max_uri_bytes` | 256 | 32 to 2048 |
| `limits.max_proof_depth` | 32 (up to 2^32 leaves) | 1 to 64 |
| `limits.max_claims_per_msg` | 50 | 1 to 500 |
| `limits.allow_long_reward_type_ids` | false | true or false; see [Reward type ids in the leaves](#reward-type-ids-in-the-leaves) |
| `performance.max_finalizations_per_block` | 10 | 1 to 1000 |
| `pruning.votes` | false | true or false; when on, finalized distributions' votes are pruned (see [Pruning](#pruning)) |
| `pruning.vote_counters` | false | true or false; when on, finalized distributions' vote counters are pruned |
| `pruning.claim_chunks` | false | true or false; when on, a closed distribution's claim chunks are pruned once every reward is paid |
| `pruning.interval` | 10 | 1 to 1000 when a kind is on (checked only then): pruning runs only in blocks whose height is a multiple of it |
| `pruning.max_records_per_block` | 500 | 1 to 10000 when a kind is on (checked only then): the most records one pruning block deletes, across every type and kind |
| `supply.max_supply` | 0 (no maximum) | at least 0, in base units; when above 0, a claim fails if the reward coin's whole supply plus what it pays would pass it (see [Emission limits and the maximum supply](#emission-limits-and-the-maximum-supply)) |
| `voting.groups.{license,validator,stakeholder,trusted}` | none: the app must define all four (D-202) | each defined; see [Voter groups](#voter-groups-and-thresholds) |
| `voting.groups.*.enabled` | none | at least one on |
| `voting.groups.*.threshold` | none | in (0.5, 1] when enabled, 0 when disabled; at least one enabled group above 0.5 |
| `voting.groups.license.weights` | none | each `{license_type, weight}` once, weight above 0 and at most 10^18 (18 decimal places); at least one while the group is on, none while it is off |
| `voting.groups.license.max_weight_per_holder` | none | 0 (no cap) to 10^18 while the group is on; 0 while it is off |
| `fee_exemptions.voting_agent_messages` | false | true or false; when on, the app's gate must exempt `MsgAuthorizeVotingAgent` and `MsgRevokeVotingAgent` (D-143) |
| `fee_exemptions.self_claims` | false | true or false; when on, the app's gate must exempt `MsgClaim` for the sender's own rewards (D-203) |

The voter groups are part of the config (D-178): a change to a group, a
threshold or a weight takes a software upgrade, and `MsgUpdateParams` cannot
make one. The module has no default groups (D-202): `DefaultConfig()` leaves
all four undefined, so it is not valid until the app defines every one,
enabled or not. A disabled group is `{Enabled: false, Threshold: 0}`; a
disabled license group has no weights and no cap. This app's
(`app/distro_types.go`):

```go
func DistroConfig() distrotypes.Config {
    c := distrotypes.DefaultConfig()
    c.RewardDenom = "anodelabs"
    c.Voting.Groups = distrotypes.VoterGroups{
        License: &distrotypes.LicenseVoterGroup{
            Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.667"),
            Weights:            []distrotypes.LicenseWeight{{LicenseType: "nodelabs.node", Weight: math.LegacyOneDec()}},
            MaxWeightPerHolder: math.LegacyZeroDec(),
        },
        Validator:   &distrotypes.VoterGroup{Enabled: true, Threshold: math.LegacyMustNewDecFromStr("0.667")},
        Stakeholder: &distrotypes.VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
        Trusted:     &distrotypes.VoterGroup{Enabled: false, Threshold: math.LegacyZeroDec()},
    }
    return c
}
```

A group left undefined is refused when the keeper is built
(`ErrInvalidConfig`, naming the group), so the node does not start.

`fee_exemptions` says which optional messages the network makes free of
fees; both are off by default. Each must match the app's fee-exemption gate,
which the app builds from it (see [Fee exemption](#fee-exemption)): a value
that is on while the gate does not exempt its messages, or off while it
does, stops the node at start-up, naming the value.

A license type the weights name that `x/license` does not have counts 0; the
node logs it at start (see [Start-up checks](#start-up-checks)).

### Node options

Each node's operator sets five options in that node's `app.toml`, in a
`[distro.queries]` section. They decide only what that node's query service
answers: they are never stored, never reach consensus, and two nodes with
different options keep the same state and emit the same events.

| Option | Default | What it does |
|---|---|---|
| `distro.queries.max-page-size` | 1000 | The largest page a paged query returns. At least 100: a smaller value stops the node at start, with the reason. A request above it fails with `ErrPageTooLarge` |
| `distro.queries.tally-preview` | false | Whether the node answers `TallyPreview` |
| `distro.queries.challenge-support` | false | Whether the node answers `ChallengeSupport` |
| `distro.queries.module-audit` | false | Whether the node answers `ModuleAudit` |
| `distro.queries.distribution-audit` | false | Whether the node answers `DistributionAudit` |

A query that is off fails with `ErrQueryDisabled`, which names its option,
before it reads anything.

- **`TallyPreview`: it's off by default.** It reads every vote in the round
  and each voter's weights, and every license holder if the license group
  is enabled. A node's operator turns it on in that node's `app.toml`, with
  `distro.queries.tally-preview = true`. Leave it off on a public node,
  where anyone could send it again and again. It never affects the chain or
  other nodes.
- **`ChallengeSupport`: it's off by default.** It reads the weights of
  every supporter, and there's no limit on how many there can be. A node's
  operator turns it on in that node's `app.toml`, with
  `distro.queries.challenge-support = true`. Leave it off on a public node,
  where anyone could send it again and again. It never affects the chain or
  other nodes.
- **`ModuleAudit`: it's off by default.** It reads everything, so it can
  take a long time and slow the node that answers it. A node's operator
  turns it on in that node's `app.toml`, with
  `distro.queries.module-audit = true`. Leave it off on a public node,
  where anyone could send it again and again. It never affects the chain or
  other nodes.
- **`DistributionAudit`: it's off by default.** It reads all of a
  distribution's votes, vote counters and claim chunks each time. A node's
  operator turns it on in that node's `app.toml`, with
  `distro.queries.distribution-audit = true`. Leave it off on a public
  node, where anyone could send it again and again. It never affects the
  chain or other nodes.

Until `v0.4.3-alpha.12` the module audit's option was
`distro.queries.audit`. A node whose `app.toml` still has
`distro.queries.audit = true` does not start, and the error names
`distro.queries.module-audit`; `distro.queries.audit = false`, as an earlier
`init` wrote it, is ignored. `FinalizationPreview` has no option: it reads
only a few records, and is always on.

These queries, and `VoteSummary`, also stop when the caller gives up or the
node's own `query-gas-limit` (the SDK's, in `app.toml`) is reached: every
store read they make, in this module or in a keeper they call, consumes
query gas and first checks the caller's context.

```toml
[distro.queries]
max-page-size = 1000
tally-preview = false
challenge-support = false
audit = false
```

The app reads them when it builds the keeper, and gives them to it with
`SetQueryOptions`, the keeper's one way to receive them:

```go
app.DistroKeeper = distrokeeper.NewKeeper(...)
queries, err := distrotypes.ReadQueryOptions(appOpts) // the node's app.toml, flags and environment
if err == nil {
    err = app.DistroKeeper.SetQueryOptions(queries)
}
if err != nil {
    panic(fmt.Sprintf("distro: the node cannot start: %s", err))
}
```

`ReadQueryOptions` takes each key by its full name; a key not set keeps its
default. A keeper that is never given options has the defaults. `init`
writes the section into a new `app.toml` when the app's config template
includes `distrotypes.QueryOptionsTemplate`, with `distrotypes.AppConfig`
(`DefaultAppConfig()`) under the `mapstructure` key `distro` of the app's
config struct; this app does so in `config.InitAppConfig`. A node whose
`app.toml` predates the section has the defaults until the operator adds it.

### Algorithms, distribution types and reward types

Algorithms are code, and only code (D-190): nothing about them is stored or
registered on chain. `types.Algorithm` has a `number`, an `effective_day`
(a Unix day number) and the `distribution_types` it lists, each a
`types.AlgorithmDistributionType` with an `id` and its `reward_types`.
`types.AlgorithmRewardType` has an `id` and `attribute_fields`. Each
attribute field has a `name`, a `kind` and `optional`: an optional field may
have no value in a leaf (see [Attributes](#attributes)). There are no
descriptions.

```go
start, _ := distrotypes.DayFromDate("2026-12-07")
algorithms := []distrotypes.Algorithm{{
    Number:       1,
    EffectiveDay: start,
    DistributionTypes: []distrotypes.AlgorithmDistributionType{{
        Id: "network",
        RewardTypes: []distrotypes.AlgorithmRewardType{
            {Id: "network.node.lite"},
            {Id: "network.node.trust"},
        },
    }},
}}
```

The algorithm for a date is the one with the latest effective date on or
before it. A date before the first algorithm's effective date has none.

A distribution type's dates follow from the algorithms, worked out once when
the keeper is built:

- its **first date** is the effective date of the first algorithm that lists
  it;
- its **last date**, if any, is the day before the effective date of the
  first later algorithm that leaves it out. A type an algorithm leaves out
  never returns: no later algorithm may list it (D-193).

The module creates a type's distributions from its first date through its
last, and none outside them.

How the module uses the algorithms:

- A vote's summary must name the algorithm the code gives its date (D-194):
  one the code does not define fails with `ErrUnsupportedAlgorithm`, and
  another defined one with `ErrWrongAlgorithm`. Its reward types must all be
  in that algorithm's list for the distribution type
  (`ErrUnknownRewardType`).
- A tally never approves a root whose summary names another algorithm than
  the code's for the date, whatever its weight: after an upgrade that moves
  a date to another algorithm, apps vote again under the new one.
- Finalization blocks an approved date whose summary names another
  algorithm, with the reason `wrong_algorithm`. It is a defensive check:
  the start-up check below stops a node with such a date first.
- A claim uses the algorithm its distribution's approved summary names. The
  code must still define it and give it for the date (`ErrUnsupportedAlgorithm`,
  `ErrWrongAlgorithm`); no skip applies to this check. That algorithm's list
  must hold the claimed reward type (`ErrUnknownRewardType`), and its
  attribute fields encode the leaf. Whether the leaf is paid now is the
  claim's eligibility checks (see [Claims](#claims-and-claim-chunks)).
- A node does not start, at genesis import or at a restart, while a date
  still to be paid, APPROVED, or FINALIZED and not CLOSED, has an approved
  summary under an algorithm the code does not define or does not give for
  the date (`ErrInvalidConfig`, naming each such date). A VOTING date
  and a CLOSED date are not checked.

An algorithm that a date has been voted under must never change, because
votes and claims on its dates rely on it. To change a reward type, add a
new algorithm, with a later number and a later effective date, with the new
definitions. Once an algorithm takes effect it is never removed from the
code (D-192), so there is nothing to check before a release.

What happens if a release changes the algorithms anyway:

- **An algorithm dropped, or its effective date moved, while a date to be
  paid was approved under it.** The node does not start; the error names
  the dates.
- **A reward type dropped from an algorithm.** No node stops, and nothing is
  logged. Votes may no longer name it, and claims of it on that algorithm's
  dates fail with `ErrUnknownRewardType`, until a release defines it again.
- **A field changed in place.** Nothing detects it on chain. Leaves built
  with the old fields no longer match their proofs, so their claims fail.
  The comparison test below catches this before release.

#### Compare the algorithms with a written-out copy

A network keeps a written-out copy of its algorithms, by hand, in a test,
and compares the code with it field by field, so any change to a released
algorithm fails before it ships. `networktest.CheckNetwork` takes the copy
and calls `networktest.CheckAlgorithmsMatch`, which names the first difference (an
algorithm missing, an effective date, a type or reward type added or
removed, an attribute field's name, kind or whether it is optional). The
order in which the code lists the types and reward types does not count.
This repository's app does it in `TestDistroNetworkCheck`:

```go
var writtenDistroAlgorithms = []distrotypes.Algorithm{{
    Number:       1,
    EffectiveDay: 20794, // 2026-12-07
    DistributionTypes: []distrotypes.AlgorithmDistributionType{
        {Id: "network", RewardTypes: []distrotypes.AlgorithmRewardType{
            {Id: "network.node.lite"}, {Id: "network.node.trust"},
        }},
        ...
    },
}}
```

If that comparison fails, do not change the copy to make it pass. Add a new
algorithm instead. Only an algorithm no chain has used may be changed in
place.

#### The rules

`types.ValidateAlgorithms` checks the algorithms when the keeper is built:

- Numbers are at least 1 and unique. Effective dates are at least 1
  (1970-01-02). Numbers and effective dates both strictly increase: in
  number order, each algorithm takes effect after the one before.
- Each algorithm lists a type at most once, and at least one reward type for
  each type it lists. At most 32 types across every algorithm. A type id
  matches `[a-z0-9_]{1,32}`.
- A type an algorithm leaves out is not listed by a later one (D-193).
- At most 32 reward types per type in each algorithm. A reward type id
  matches `[a-z0-9._]{1,64}`, starts with its type's id and a dot, and
  appears once in an algorithm. By default it is at most 32 bytes (below).
- At most 16 attribute fields, with distinct names matching
  `[a-z0-9_]{1,64}` (so no name has a comma or an equals sign, which
  `reward_claimed`'s `name=value` list needs; no value of any kind has
  either), each of kind `ATTRIBUTE_KIND_DATE`, `ATTRIBUTE_KIND_UINT`,
  `ATTRIBUTE_KIND_ADDRESS` or `ATTRIBUTE_KIND_BYTES32`, required or optional.

A type's last date stops new dates and nothing else. Once a type has
distributions, its first date cannot move and its last date cannot be set
before its newest distribution: the node refuses to start. A type with state
may not be removed from code.

#### Reward type ids in the leaves

A tree leaf holds each type id in one 32-byte word. An id of at most 32
bytes goes in as its UTF-8 bytes, padded on the right with zero bytes. A
longer id goes in as its SHA-256. This applies to the reward leaf's
distribution type and reward type, the summary leaf's distribution type, and
the reward-type ids in the summary's totals hash. The chain ID is always
hashed.

Distribution type ids are at most 32 bytes, so they are always plain. Reward
type ids may be up to 64 bytes, but the config value
`limits.allow_long_reward_type_ids` is false by default, and then the module
refuses any reward type id over 32 bytes when the keeper is built. Every
reward type id is then plain text in the leaves. A network that needs longer
ids sets the value to true; those ids go into the leaves hashed.

This repository's app defines algorithm 1 (`app.DistroAlgorithms`), which
lists `network`, with `network.node.lite` and `network.node.trust`, and
`staking`, with `staking.delegator`, `staking.extended.delegator` and
`staking.validator`. It takes effect, and both types start, on
`app.DistroStartDate` (default `2026-12-07`; a build may set it with
`-X github.com/nodelabs-sdk/nodelabs/app.DistroStartDate=...`, which the
Makefile does from `DISTRO_START_DATE`).

### Limit rules

The module provides no emission schedule and no limit rules of its own. Each
network writes both in its own code, as a `types.LimitRules`:

```go
type LimitRules interface {
    // The most the network can emit on day, every distribution type together.
    AllocationForDay(day uint32) (math.Int, error)
    // The most it can emit from its schedule's first day through day,
    // inclusive; 0 before the first day. Asked at every claim that pays: no
    // loop over days.
    AllocationThroughDay(day uint32) (math.Int, error)
    // The most one distribution type can pay for day.
    DistributionTypeAllocationForDay(distributionType string, day uint32) (math.Int, error)
}
```

The methods take no context, so they cannot read chain state, and no
algorithm. A network that ties its limits to an algorithm looks it up from
the day with `types.AlgorithmForDay(algorithms, day)` over its own
algorithms.

The module limits only two things:

- a distribution's `reward_total` to its type's allocation for the date,
  `DistributionTypeAllocationForDay`: at each vote, at the tally that would
  approve a root, and at finalization (`ErrAllocationExceeded`);
- a date's distributions together to the date's `AllocationForDay`, at
  finalization (see [Finalization](#finalization)), and what it mints in all
  to `AllocationThroughDay`, at each claim that pays (see
  [Emission limits and the maximum supply](#emission-limits-and-the-maximum-supply))
  and in the `Totals` query.

Any limit within a distribution type, such as a share of the allocation for
some of its reward types, is the network's own, in its summary check (see
[The summary check](#the-summary-check)).

Nothing about the limits is stored. The module reads a date's limits from
the rules each time it checks them. A software upgrade that changes the
rules therefore changes the limits of every date not yet finalized. After
finalization the approved total is the only limit on a distribution's
claims, and its type's allocation is not asked again.

Amounts are in base units of the reward coin, already truncated to the
network's precision. The module never truncates a reward amount, and the
chain records and checks no precision and no decimals: the network's own
test checks its schedule against amounts written out by hand (see
[Check the network in its own tests](#check-the-network-in-its-own-tests)).

The module calls the rules, and the summary check, under a recover, so they
cannot stop a block. Everything that touches what they supply runs under
it: the calls themselves, the message of an error they return, and the
checks on their answer; only copies of the amounts leave it. A failure
never halts the chain:

- an error, or an answer the module cannot use (a nil or negative amount):
  the reason is `error`, with the message, cut to 256 bytes on a UTF-8
  boundary;
- a panic: the reason is `panic`, with no message, so every node records
  the same bytes.

A vote then fails with `ErrLimitUnavailable`. A tally approves nothing and
tallies again after `approval.tally_interval`: its `blocked_reasons` give
`limit_unavailable` (the limit rules) or `summary_check_unavailable` (the
summary check), and the node writes an error log line naming the
distribution type, date and round, the source (`limit_rules` or
`summary_check`), the reason (`error` or `panic`) and the error's text, once
for each failure at each tally. No event is emitted for it. A finalization
emits `finalization_blocked` once, with the reason `limit_unavailable` or
`summary_check_unavailable`, writes the same log line, and is checked again
in later blocks. On a transaction's path, where the gas meter has a limit,
an out-of-gas panic (`storetypes.ErrorOutOfGas`, `ErrorGasOverflow`) is not
recovered: it is the transaction running out of the gas it paid for, and the
SDK reports it as such. In a block, whose meter has no limit, it is
recovered like any other panic.

Code that never returns, or that exhausts memory, cannot be guarded: a
recover does not reach it. That is why the rules must be simple arithmetic
that reads no state.

This app's rules (`app/distro_limits.go`) are an example. The schedule runs
in four-calendar-year cycles from 2025-03-29: cycle n runs from March 29 of
year 2025 + 4n to March 28 four years later, so a cycle has 1,461 days with a
leap day and 1,460 without (2097-03-29 to 2101-03-28, as 2100 is not a leap
year). The first cycle emits 10,500,000 tokens, each later cycle half the
one before, spread evenly over its days, and each day's amount is truncated
to 8 decimal places. The `network` type gets 0.80 of a day's amount and
`staking` 0.20, each truncated the same way:

```go
var DistroLimitRules distrotypes.LimitRules = distroLimits{}

func (distroLimits) AllocationForDay(day uint32) (math.Int, error) {
    return DistroScheduleForDay(day), nil
}
func (distroLimits) AllocationThroughDay(day uint32) (math.Int, error) {
    return DistroScheduleThroughDay(day), nil // a sum per cycle, at most 64 steps
}
func (distroLimits) DistributionTypeAllocationForDay(distributionType string, day uint32) (math.Int, error) {
    return DistroTypeAllocationForDay(distributionType, day) // an unknown type is an error
}
```

Its test (`TestDistroSchedule` in `app/distro_test.go`) checks these against
amounts written out as literals, never worked out from the schedule's own
constants.

The `Allocations` query reads each type's allocation for a date, and the
date's limit, as a check would.

### The summary check

Every network supplies a `types.SummaryCheck`, its own rules on each
distribution summary:

```go
type SummaryCheck interface {
    // Every reason CheckSummary can give.
    Reasons() []string
    // Why the summary breaks the network's rules, or none. An error means the
    // check itself failed.
    CheckSummary(distributionType string, day uint32, summary DistributionSummary) (reasons []string, err error)
}
```

A network with no rules of its own passes `types.NoSummaryCheck{}`, which
lists no reason and never gives one.

`NewKeeper` reads `Reasons` once. Each reason follows the rules a claim
check's reasons follow: named like a network action (for example
`nodelabs.staking.standard_over_half`), at most 128 bytes, not starting with
`claim`, none listed twice. A reason that breaks them stops the node
(`ErrInvalidConfig`).

The module calls `CheckSummary` after the allocation check:

- at each vote: a reason fails the vote with `ErrSummaryCheckFailed`, whose
  text names the reasons;
- at the approving tally, for the root that meets every enabled group: a
  reason means the root does not qualify, and the date is not approved;
  the network's reasons are the tally's `blocked_reasons`, in the order
  the check gave them, after the module's own;
- at finalization: a reason holds the date back, with
  `finalization_blocked` whose `reasons` list the network's own reasons,
  in the order the check gave them, after the module's own and each once,
  as `FinalizationPreview` gives them.

It is never called at a claim, and not at start-up, where there is no
summary to give it. It is given a copy of the summary, so it cannot change
the one the module goes on to use, and it runs under the same recover as the
limit rules. An error, a panic, a reason `Reasons` does not list, or a
reason given twice in one answer is a failure of the check. A vote fails
with `ErrSummaryCheckUnavailable`, the check's own error; a tally gives
`summary_check_unavailable` in its `blocked_reasons` and logs it, and
finalization blocks the date with the reason `summary_check_unavailable`.

This app's check is an example: on the `staking` type, the standard
staking rewards (`staking.validator` and `staking.delegator` together) and
the extended ones (`staking.extended.delegator`) may each be at most half
of the type's allocation for the date, the half truncated to 8 decimal
places. The reasons are `nodelabs.staking.standard_over_half` and
`nodelabs.staking.extended_over_half`.

### Check the network in its own tests

`networktest.CheckNetwork` (package `x/distro/networktest`) catches, before
release, what the module would refuse at genesis import, log at a restart,
or meet only on a later date, where it would fail votes and hold back
approval and finalization until an upgrade fixed the rules. It reports every
problem, not just the first:

```go
var writtenDistroSchedule = []networktest.ScheduleAmount{
    {Day: 20176, ForDay: amount("7186858316220000000000"), ThroughDay: amount("7186858316220000000000")},
    // ... more days, written out as literals
}

func TestDistroNetworkCheck(t *testing.T) {
    network := distrotypes.Definitions{Config: DistroConfig(), Algorithms: DistroAlgorithms()}
    require.NoError(t, networktest.CheckNetwork(network, writtenDistroAlgorithms, DistroLimitRules, DistroSummaryCheck,
        DistroTreeFormats(), writtenDistroSchedule, distrotypes.DefaultGenesis()))
}
```

`writtenDistroAlgorithms` is the written-out copy (see
[Compare the algorithms with a written-out copy](#compare-the-algorithms-with-a-written-out-copy)),
and `writtenDistroSchedule` amounts of the schedule written out in the test:
at least one is required.

It checks:

- that the algorithms match the written-out copy;
- the config and the algorithms, as `NewKeeper` does;
- the tree formats: the list as `NewKeeper` checks it, every version one
  this build supports, and no distribution type starting before the first
  version takes effect;
- that limit rules and a summary check are given, and that the summary
  check's reasons pass the keeper's rules;
- the start-up check of the limit rules (see [Start-up checks](#start-up-checks)):
  each type's allocation on its first date not yet finalized, read from the
  genesis's type states when it records them;
- on each written day, that the rules give exactly the written
  `AllocationForDay` and `AllocationThroughDay`, and that the total through
  the day less the total through the day before is the day's amount;
- on every written day, every algorithm's effective date and every type's
  first date, that each type with a distribution that day has an allocation
  the module can use, and that together they stay within the day's
  `AllocationForDay`, the check the module makes at each finalization.

With a genesis it also checks that the genesis is valid for the algorithms.
The rules and the check are called as the module calls them, and a panic is
reported as a failure.

### Tree formats

`types.TreeFormats` is a list, passed to `NewKeeper` as the algorithms are:

```go
type TreeFormats []TreeFormat // TreeFormat{Number, EffectiveDay}
```

It says which SDK Tree Format version (see [Tree format](#tree-format)) each
date's trees use: each entry is a version and the first date it applies to
(a Unix day number), in strictly increasing order. A date gets the version
of the last entry on or before it, and none before the first. It is in the
network's code and changes only with a software upgrade, separately from
the algorithms, which name no format: an upgrade adds an entry with a later
effective date and never removes one. The module asks it:

- at each vote: the summary's `tree_format` must be the date's
  version (`ErrWrongTreeFormat`), and this build must support that version
  (`ErrUnsupportedTreeFormat`);
- at each tally: a root whose summary states another version never
  qualifies, so after an upgrade that changes a date's version the dates not
  yet approved are voted again in the new one;
- in the `tree-formats` query, which returns the whole list with each
  version's effective date.

Claims never ask it: they use the version stored with the approved summary,
so an upgrade cannot change how an approved root is checked. A claim under a
stored version this build does not support fails with
`ErrUnsupportedTreeFormat`.

`NewKeeper` stops the node for an empty list, a version of 0 or effective
dates that do not strictly increase (`TreeFormats.Validate`). It allows a
version this build does not support: the votes and claims that need it fail,
and the node never stops for it (D-151). A date before the first entry has
no version, and its votes fail with `ErrUnsupportedTreeFormat`.
`networktest.CheckNetwork` catches both before release. This app uses
version 1 from its first date (`app/distro_types.go`):

```go
func DistroTreeFormats() distrotypes.TreeFormats {
    start, _ := distrotypes.DayFromDate(DistroStartDate)
    return distrotypes.TreeFormats{{Number: 1, EffectiveDay: start}}
}
```

This build supports SDK Tree Format version 1 only
(`merkle.SupportedFormatVersions`). An upgrade that schedules a new version
for later dates should start it far enough ahead for apps to update.

### BeginBlock

```go
app.ModuleManager.SetOrderBeginBlockers(/* ... */, distrotypes.ModuleName)
```

The module's work happens in `BeginBlock`, in any position among the app's
begin blockers; this app lists it last. In genesis order it must come after
`x/bank`, whose balances it checks for the bonds of open challenges; this app
places it after `x/license` and `x/network`. An error in `BeginBlock` stops
the chain.

### Memo decorator

Only a claim may carry a memo. Add the decorator after the SDK's memo check:

```go
ante.NewValidateMemoDecorator(options.AccountKeeper),
distroante.NewMemoDecorator(), // no memo with distro msgs other than claims
```

It refuses (`ErrMemoNotAllowed`) a transaction with a memo that carries any
distro message other than `MsgClaim`, including one nested in an authz
execution or a governance or group proposal, up to 8 levels deep. A wrapper
whose nested messages cannot be read, or that is nested deeper, is refused
too.

### Fee exemption

Votes are free of fees. The module publishes its fee-exempt messages for the
app's fee-exemption gate (see [`feeexempt`](../../feeexempt/README.md)):

| List | Message | Measured gas / bytes | Published `MaxGas` / `MaxBytes` | Per tx |
|---|---|---|---|---|
| `RequiredFeeExemptMessages()` | `MsgVote` | 255,587 / 6,222 | 320,000 / 7,808 | 1 |
| `OptionalFeeExemptMessages()` | `MsgAuthorizeVotingAgent` | 65,030 / 161 | 82,000 / 256 | 1 |
| `OptionalFeeExemptMessages()` | `MsgRevokeVotingAgent` | 11,688 / 158 | 15,000 / 256 | 1 |
| `SelfClaimFeeExemptMessages()` | `MsgClaim` | 495,568 / 14,574 | 620,000 / 18,240 | 1 |

Each published figure is the measured one plus 25%, rounded up to 1,000 gas
or 64 bytes (`feeexempt.WithHeadroom`). The measurement tests in `app/`
(`TestDistroVoteMeasure`, `TestDistroAgentsMeasure`,
`TestDistroSelfClaimMeasure`) pin both.

`FeeExemptMessages(f types.FeeExemptionsConfig)` returns the required list,
plus the voting-agent messages when `f.VotingAgentMessages` is on and
`MsgClaim` when `f.SelfClaims` is on, each on its own. Pass the coded
configuration's `fee_exemptions`: the node refuses to start when the gate
and the configuration differ. This app turns both off, so authorizing and
revoking a voting agent, and every claim, pay a fee:

```go
app.FeeExemptGate, err = feeexemptante.NewGate(
    feeexemptante.Options{
        BaseGas: feeexempt.DefaultBaseGas, BaseTxBytes: feeexempt.DefaultBaseTxBytes,
        MaxGas: FeeExemptMaxGas, MaxTxBytes: FeeExemptMaxTxBytes,
    },
    // ... other modules
    feeexemptante.Registration{Messages: distrotypes.FeeExemptMessages(distroCfg.FeeExemptions), Admission: app.DistroKeeper},
)
app.DistroKeeper.SetFeeExemptChecker(app.FeeExemptGate)
```

The app must also:

1. Install the same gate in its Cosmos ante chain. A gate the keeper is given
   but the ante chain does not use exempts nothing.
2. Register the messages with the distro keeper as their admission check
   (`Admission: app.DistroKeeper`). `Keeper.AdmitFeeExempt` makes the vote's
   checks and counts the agent's allowance, makes an authorization's or
   revocation's checks and counts the operator's free changes for the day,
   or makes a zero-fee claim's checks and keeps the rewards it will pay for
   the rest of the block. The vote handler counts nothing for a transaction
   the gate admitted, and the voting-agent handlers never count, so any
   other admission check would let zero-fee messages through uncounted.
3. Never make fee-exempt a message that carries other messages (authz or
   group `MsgExec`).

With this app's base figures (80,000 gas, 256 bytes), a zero-fee transaction
with one vote may declare at most 80,000 + 320,000 = **400,000 gas** and be at
most 256 + 7,808 = **8,064 bytes**, signature included. A vote that pays a fee
has no such limit, and a paid transaction may carry several votes.

### Zero-fee claims of one's own rewards

With `fee_exemptions.self_claims` on (D-203), a transaction with no fee may
carry one `MsgClaim` whose every item pays the claimer. The gate limits it
to 80,000 + 620,000 = **700,000 gas** and 256 + 18,240 = **18,496 bytes**
with this app's base figures, enough for **12 rewards** each in a date of
its own with 32 proof hashes (the costliest this app allows); rewards of
fewer dates or with shorter proofs cost less. A claim the limits do not fit
pays a fee, as does a claim for anyone else and every claim when the value
is off. Paid claims do not change.

Admission (`Keeper.AdmitFeeExempt`), in this order:

1. `fee_exemptions.self_claims` is on (`ErrUnauthorized` otherwise; with it
   off the gate does not list `MsgClaim`, so this is not reached).
2. The claimer is the recipient of every item, compared as text
   (`ErrFeeExemptClaimForOthers`, 1176).
3. Every check of a claim passes (those of [MsgClaim](#msgclaim), with the
   same errors), with the rewards already in `FreeClaimRewards` treated as
   already paid.
4. At least one item would be paid; otherwise `ErrClaimIneligible` if any
   reward was ineligible, else `ErrClaimAlreadyPaid`, even when `skip`
   names every reason.

Each item that would be paid is then added to `FreeClaimRewards`, a key set
of (type, day, index) in the module's transient store, which the store
clears after every block and which is never exported. Only admission reads
or writes it: the handler, paid claims, queries, genesis and the block step
never touch it, so no call from an EVM precompile, which is given only the
persistent stores, can reach it. It makes a copy of an admitted claim, with
another sequence, fail at admission until the block ends, in `CheckTx` as
in a block, where the first copy is not yet paid.

What a node does for a refused zero-fee claim, for free: the gate's checks,
the signature check, then the reads of the claim's checks (the date and
type records, the approved root's candidate root and the claim chunk of each
date, the network's claim check
once per unpaid item, and one `FreeClaimRewards` read per unpaid item) and
every item's proof hashes. The reads are metered by the transaction's gas
meter, which the gate holds to 700,000; the proof hashes are not metered,
and the size limit bounds them to about 570 (18,240 bytes of 32-byte
hashes). A refused transaction uses no sequence, so a sender can send it
again to `CheckTx` as often as it likes, as with any transaction refused
before its fee is taken; it is not gossiped. In a block, a zero-fee claim
admitted in `CheckTx` can still fail at admission if an earlier transaction
in the block paid its rewards (a paid claim, say); it is then refused with
no fee and no sequence used, and costs its block space and the work above.
A zero-fee claim that declares enough gas for admission but too little for
its handler passes admission and runs out of gas in its handler: it fails
in the block with no fee, its sequence is used and its rewards stay unpaid.
`FreeClaimRewards` is empty again in the next block, so the same sender can
send it again there with its next sequence: one free failing transaction
per unpaid reward per block, each taking block space and up to its
declared gas. Votes do not have this, as admission counts their allowance.
The design rejects a daily limit and a one-claim-per-recipient-per-block
rule; there is none.

### Start-up checks

The keeper runs its start-up checks at `InitGenesis` and in the first
`BeginBlock` of each process. The node refuses to start (the block fails)
when:

- the fee-exempt checker is not set, or does not exempt `MsgVote`
  (`ErrInvalidConfig`);
- a value of `fee_exemptions` is on while the checker does not exempt every
  one of its messages, or off while it exempts any (`ErrInvalidConfig`,
  naming the value and the message);
- a type with state is no longer in code, a type with distributions has a
  different first date, or a type's last date is before its newest
  distribution (`ErrInvalidConfig`);
- an APPROVED date, or a FINALIZED date not yet CLOSED, has an approved
  summary under an algorithm the code does not define or does not give for
  the date (`ErrInvalidConfig`, D-194; see
  [Algorithms, distribution types and reward types](#algorithms-distribution-types-and-reward-types)).
  It walks every distribution once per node start, about one record per
  type per day of the chain's life, outside any transaction; the error names
  every such date. Nothing else about reward types stops a node.

The algorithms themselves are checked when the keeper is built
(`types.ValidateAlgorithms`): invalid ones panic in `NewKeeper`, before any
block.

One check, on the network's limit rules, refuses **only at
`InitGenesis`**, and at the first block after a restart is **only logged**:
for each type, the rules are asked its allocation
(`DistributionTypeAllocationForDay`) on its first date not yet finalized
(the day after its `last_finalized_day`, or its first date in code when it
has no state record yet). An error, a panic, or an answer the module cannot
use (a nil or negative amount) fails (`ErrInvalidConfig`). A type whose
last date is before that date is skipped. Nothing reads a finalized date's
allocation again, so a network may drop finalized dates from its rules in an
upgrade; the date checked is the next one to be voted, approved and
finalized. Nothing about the rules' decimals or precision is checked: the
chain records none (see [Limit rules](#limit-rules)). The summary check is
not run at start-up: there is no summary to give it.

Every node imports a genesis in the same block, so a refusal there stops
them all together, before the chain has run. After that, rules that fail
must not stop a node or the chain: only a restarted node runs the start-up
checks, and refusing would leave it stopped while the others carry on. A
restarted node therefore logs each failure once, at error level, with the
type, the date, the reason and the bounded detail, and goes on. It writes
no state and emits no event for it, so it stays in step with nodes that did
not restart. The chain meets the same failure where every node does, in the
blocks and votes that read the limits (see [Limit rules](#limit-rules)):
votes for the type fail, and its tallies and finalizations wait until an
upgrade fixes the rules. A failed store read is not a rule failure and still
fails the block. `ReplaceEarlierModule`, which runs `InitGenesis` in an
upgrade block, refuses as genesis import does.

One check is **only logged**, at genesis too: each license type in
`voting.groups.license.weights` that `x/license` does not have is logged at
error level. Such a type counts 0 at every tally, so a license type removed
later cannot stop the chain. It writes and emits nothing.

There is no start-up check on SDK Tree Format versions. A stored summary in a
version this build does not support, or a date whose version the network's
code gives as one this build does not support (or as none), does not stop a
node: the claims or votes that need it fail with
`ErrUnsupportedTreeFormat`, and such a date is not approved.

Every block also gives each type in code a state record. A new type gets one;
a type with no distributions whose first date moved in code gets the new
date. Neither emits an event (D-79): read `distribution-types` after
genesis and after each upgrade (see [Events](#events)). A type
whose first date has already ended is accepted only if snapshots cover its
dates; otherwise the block fails with `ErrInvalidConfig`.

### Upgrade helpers

This repository's app ships no upgrade handler. A network's own handler can
call:

- **`ReplaceEarlierModule(ctx, gs *types.GenesisState) error`** replaces an
  earlier module stored under the same name and store key. It validates `gs`
  against the types in code, then, on a cached copy of the store, deletes every
  key in the `distro` store, the network's own keys from prefix 100 up
  included, and runs `InitGenesis` with `gs`. The snapshots
  in `gs` must meet `SeedSnapshots`' rules for a seed into an empty store
  (below), or `ErrInvalidSnapshot`. Nothing is written or emitted on
  error. The handler sets the module's entry in the
  version map itself, and must rewrite the module account's permissions first
  where an earlier module left an account without `Minter`, or an account
  that is not the `distro` module account (refused with
  `ErrMinterUnavailable`). With no account stored, the module account is
  created. The bond account, `distro_bonds`, is set up as `InitGenesis` does
  and needs nothing from the handler; the bonds of open challenges in `gs`
  must be in `distro_bonds` already. Last, on the same copy, it runs `UpgradeAudit`, and keeps nothing
  if the audit finds a problem. Memory in the
  upgrade block grows with the size of the old store.
- **`UpgradeAudit(ctx) error`** runs the module audit (`Keeper.Audit`, the
  one the `ModuleAudit` query runs): it checks every invariant over
  everything the module has stored, every type and date, closed ones
  included, and returns
  `ErrRecordMismatch` with how many problems it found and the first 10, or
  nil. Every upgrade that changes the module's state calls it last, after
  all its own changes, and returns its error, so nothing the upgrade wrote
  is kept. It only reads; its work grows with the whole state. It does not
  validate the state as genesis: a backfilling upgrade rightly leaves its
  dates to the first BeginBlock.
- **`AuditDistribution(ctx, key, d)`** makes the module audit's checks of
  one distribution and the records stored under its type and date, the
  same code the module audit runs for each distribution, and returns its
  problems and its record counts. The `DistributionAudit` query calls it.
- **`CloseDistribution(ctx, type string, day uint32) (bool, error)`** runs
  the closing step (see [Closing](#closing)) on one date, for an upgrade
  that corrected why its closing was blocked: it closes it and returns
  true, or leaves it with `closing_blocked` and returns false;
  `ErrDistributionNotFound` for a date with no distribution.
- **`SeedSnapshots(ctx, []types.Snapshot) error`** records past snapshots, for
  a type added in code whose first date has already ended. The snapshots must
  be for ended dates, in order with no gap, with heights not decreasing and
  below the current height, none already recorded, and must join the recorded
  run: ending the day before the oldest, or starting the day after the newest.
  A seed after the newest, or into an empty store, must end on yesterday.
  Otherwise `ErrInvalidSnapshot` and nothing is written. It emits no event:
  read `snapshots` after the upgrade.
- **`CorrectSnapshot(ctx, types.Snapshot) error`** replaces a recorded height
  that was wrong. The date must have a snapshot; the new height must be from 0
  to below the current height, differ from the recorded one, and lie between
  the neighbouring dates' heights; and every distribution of the date must be
  `WAITING` or `STALE`. Otherwise `ErrInvalidSnapshot`. It emits no event:
  read `snapshots` after the upgrade. The usual course: the wrong height shows in the
  metric `distro_vote_snapshot_mismatch` and in the stored summaries of the
  roots voted for (`candidate-roots`, whose `snapshot_height` differs from
  the date's `snapshot`), and in a tally's `wrong_snapshot_height` blocked
  reason; the dates are challenged and upheld (so they are stale), the upgrade fixes the code and corrects the snapshot, and
  the dates are reset and voted again.

#### First date before the upgrade day

A deploying upgrade can start a type on a first date that has already ended
and pay those dates in the same upgrade. For example, the types in code start
on Jan 1 and the upgrade runs on Jan 9:

1. The handler puts one snapshot per ended date in the genesis it passes to
   `ReplaceEarlierModule`: Jan 1 to Jan 8, first date to yesterday, in date
   order with no gap. With no snapshots, or a run that starts after the first
   date, `InitGenesis` refuses the type with `ErrInvalidConfig`.
2. Each height is the last block before that date's midnight. The module
   cannot check this: it only refuses heights that decrease or that are not
   below the upgrade block's, dates that have not ended, and a run that stops
   before yesterday (`ErrInvalidSnapshot`). Votes at any other height
   are stored, but their roots can never be approved: the metric
   `distro_vote_snapshot_mismatch` counts them, and their roots' stored
   summaries state the height they used.
3. The upgrade block's `BeginBlock` creates and opens every date from Jan 1 to
   Jan 8 of each type, in date order, and nothing for Jan 9. The first block
   after the next midnight records Jan 9 at the previous block's height and
   creates it, as on any day.

The chain must not have paid those dates another way, an earlier module for
instance: the module mints what each date's claims pay, within its limit,
and cannot see what was paid outside it.

### Consensus version offset

The module reports `ConsensusVersion` (1) to the module manager unless the
app sets an offset, which is added to it:

```go
distroModule := distro.NewAppModule(appCodec, app.DistroKeeper).
    WithConsensusVersionOffset(2) // reports 3
```

A network sets one when the `distro` store already holds an earlier module
whose stored version is at or above 1, so the stored number never goes down
(TSC: the module it replaces is at 2 on mainnet, so it sets 2 and the module
reports 3). The module's own migrations are registered with the same offset
(`registerMigrations` in `module.go`, the only place the module registers
one): with offset 2, a later migration of the module's own versions 1 to 2
runs as 3 to 4. The offset is app wiring: keep it the same on every node and
in every later release. With no offset, the module reports 1, as before. The
upgrade handler that replaces an earlier module sets the module's entry in
the version map to the version the module reports
(`AppModule.ConsensusVersion()`), not to `ConsensusVersion`: with a target
above 1 and another stored version, `RunMigrations` looks for a registered
migration and fails without one.

### Wiring via depinject

The module registers `distro.module.v2.Module` (field `authority`) with
`ProvideModule`. Inputs:

| Input | Required |
|---|---|
| `*modulev2.Module`, `codec.Codec`, `store.KVStoreService`, `log.Logger` | yes |
| `types.Definitions{Config, Algorithms, ClaimCheck, NetworkActions}` | yes (the claim check and actions may be nil) |
| `types.LimitRules`, `types.SummaryCheck` (`types.NoSummaryCheck{}` for none), `types.TreeFormats` | yes |
| `types.BankKeeper`, `types.AccountKeeper` | yes |
| `types.NetworkKeeper`, `types.LicenseKeeper`, `types.StakingKeeper`, `types.CommunityPoolKeeper` | optional |
| `distro.ConsensusVersionOffset` | optional (0) |

`distro.Authority(cfg)` turns the configured authority into an address (empty
means the gov module account). The gate cannot be an input; call
`SetFeeExemptChecker` once the app is built.

### Default genesis

This app uses the module's own default genesis, which holds nothing about
emission: the chain records no precision and no decimals. Algorithms are not
in genesis (they
are code: `DistroAlgorithms` gives algorithm 1 from `DistroStartDate`), nor
is the SDK Tree Format version: `DistroTreeFormats` gives version 1 from
`DistroStartDate`.

The default parameters (`types.DefaultParams()`) send slashed bonds to the
community pool: `challenges.slashing.destination` is
`SLASH_DESTINATION_COMMUNITY_POOL`. An app built without a community pool
keeper (`BondKeepers.CommunityPool` nil, or no `types.CommunityPoolKeeper`
under depinject) must set another destination in its genesis:
`SLASH_DESTINATION_BURN`, with `distro_bonds`' `Burner` permission, or
`SLASH_DESTINATION_RECIPIENT` with `challenges.slashing.recipient`. Otherwise
`InitGenesis` refuses the genesis with `ErrSlashDestinationUnavailable`.

## Concepts

### Dates and day numbers

Messages, queries and events write dates as `YYYY-MM-DD` (UTC). Anything else,
or a non-canonical form, fails with `ErrInvalidDate`. Records and genesis hold
*Unix day numbers*: days since 1970-01-01, so 2026-12-07 is 20,794. A date
*ends* at the next UTC midnight; "yesterday" is the last date that has ended
at a block's time.

### Snapshots

A snapshot is a date's height: the last block before the midnight that ends
it. The first block after midnight records yesterday at its own height less
one (`snapshot_recorded`). After a halt across several midnights, the dates
missed all get that height. Snapshots run every day, without a gap, from the
earliest first date of any type. Query them with `snapshot` and `snapshots`.

A vote names the height its tree was computed at. A vote with another height
is recorded, with the usual `vote_recorded` event, but its root can never be
approved. The root's stored summary states the height, and the metric
`distro_vote_snapshot_mismatch` counts such votes.

### Algorithms

An algorithm (`number`, `effective_day`, the distribution types it lists
and their reward types) says how trees are computed from a date on. It is
defined only in the network's code, and changes only with a software
upgrade (see
[Algorithms, distribution types and reward types](#algorithms-distribution-types-and-reward-types)).
It names no tree format: the SDK Tree Format version of each date is the
network's, in its code (see [Tree formats](#tree-formats)). The precision
amounts are truncated to is not part of it either: it is the network's, in
its limit rules (see [Limit rules](#limit-rules)). The algorithm for a date
is the one with the latest `effective_day` on or before it. A vote must
name it, and a claim uses the one its date's approved summary names, which
must still be the code's for the date.

### Lifecycle of a distribution

```
created after the date ends
          │
          ▼
       WAITING ◀────────────── reset ─────────────── STALE
          │                                            ▲
          │ opened: round + 1                          │ uphold
          ▼                                            │
       VOTING ─────────────────────────────────────────┤
          │                                            │
          │ a tally approves a root                    │
          ▼                                            │
       APPROVED ───────────────────────────────────────┘
          │
          │ challenge period over, no open challenge, not paused,
          │ in date order
          ▼
       FINALIZED
          │
          │ last leaf claimed (at once if there are no leaves)
          ▼
       CLOSED
```

| Status | Meaning | Leaves it when |
|---|---|---|
| `DISTRIBUTION_STATUS_WAITING` | Created, or reset. No round open. | The block step opens it, unless an earlier date of its type is `STALE`. |
| `DISTRIBUTION_STATUS_VOTING` | Round open; agents vote. | A tally approves a root; or an uphold makes it `STALE`. |
| `DISTRIBUTION_STATUS_APPROVED` | Root approved; challenge period running. | Finalized; or an uphold makes it `STALE`. |
| `DISTRIBUTION_STATUS_STALE` | Marked wrong by an upheld challenge. Refuses votes; holds back later dates. | A reset returns it to `WAITING`. |
| `DISTRIBUTION_STATUS_FINALIZED` | Claims pay. | Its last leaf is claimed. |
| `DISTRIBUTION_STATUS_CLOSED` | Every leaf paid (or none to pay). Never changes again. | |

`FINALIZED` and `CLOSED` never go back.

### The block step

Each `BeginBlock`, in order:

1. The start-up checks (first block of the process only), then a state record
   for each type in code.
2. Record yesterday's snapshot, and any missed dates, if not yet recorded.
3. Create each type's due distributions, from the day after its newest (or its
   first date) to yesterday or its last date, as `WAITING` in round 0
   (`distribution_created`). Nothing about the limits is stored or asked
   for. A new type whose first date has passed creates its whole backlog at
   once.
4. For each type, walk its unfinalized dates:
   - **finalize** each due `APPROVED` date in date order, up to
     `performance.max_finalizations_per_block`, stopping at the first that is
     not finalized;
   - **tally** at most one date: the first that is not `APPROVED`, if it is
     `VOTING`, due and not paused;
   - **open** each `WAITING` date, stopping at the first `STALE` one.
5. **Prune**, only in a block whose height is a multiple of
   `pruning.interval`, the kinds the network turned on: each type's votes,
   then its vote counters, of finalized dates, then the claim chunks of
   closed dates, at most `pruning.max_records_per_block` in all.

On a block with nothing due, the step writes nothing.

`EndBlock` closes the distributions whose last reward was claimed in the
block (see [Closing](#closing)). The app must put the module after the
governance module in its `EndBlock` order, and after any other module that
runs messages at the end of a block: a passed proposal can carry a claim.
`types.ValidateEndBlockerOrder` checks it; this app panics at start-up if it
fails.

**Records that agree with the status.** A distribution that is not
`FINALIZED` or `CLOSED` must have a `finalized_height` of 0 and a date after
its type's `last_finalized_day`. `finalized_height` alone never makes a date
finalized: only the status does. Before a block step creates, opens,
approves or finalizes a date, it checks this; a date whose records disagree
is skipped, its type's later dates wait, and the chain carries on. Creating,
opening and tallying write a `record mismatch` line to the node's log in
every block, naming the record and field (see
[The node's log](#the-nodes-log)); no event is emitted, since nothing
changes. Finalizing emits `finalization_blocked` once, with the reason
`record_mismatch`. Opening also never overwrites a round record that is
already there: it writes the line with `record` `round` and `fields`
`already_exists`, and leaves the record as it is. A reset, and an
uphold that would make such a date stale, fail with `ErrRecordMismatch`
before anything changes, the bond included.

### Rounds and tally times

Opening a date adds one to its round, sets `VOTING`, writes a round record
(`opened_height`, `opened_time`) and sets the first `next_tally_time` to the
latest of:

- the end of the date plus `approval.voting_period`;
- the opening time plus `approval.voting_period` less
  `config.approval.voting_period_tolerance`;
- the previous approval of the type plus `approval.min_interval`.

A tally runs when the block time reaches `next_tally_time`, if the date is
not paused and both minimums (the voting period less the tolerance since
opening, and `approval.min_interval` since the type's previous approval) have
passed; otherwise `next_tally_time` moves to when they will. A tally that
approves nothing sets the next one `approval.tally_interval` later. An
approval clears `next_tally_time`, which is set only while a date is
`VOTING`, and starts a full challenge period: a ruling before approval
moves no time. An approval changes no other date: the check above, when a
later date's tally comes due, keeps approvals of a type at least
`approval.min_interval` apart. So dates of a type are approved in date order,
at most one per block.

Votes are kept per round, keyed (type, date, round, operator). A tally reads
only the current round's votes, so votes from an ended round no longer count,
but they are kept until the date is finalized. A reset ends a round and
deletes nothing; the date reopens in the next round with a full voting
period.

### Voter groups and thresholds

A tally weighs each counted vote in four groups, each enabled or disabled in
the coded config (`voting.groups`, D-178) with a threshold in (0.5, 1]:

| Group | A voter's weight | Eligible total |
|---|---|---|
| `license` | The operator's license weight: the sum, over the license types in `voting.groups.license.weights`, of its current active count of that type (`x/license`) times the type's weight, then capped at `max_weight_per_holder` (0 for no cap). A decimal with 18 places. | The same weight of every holder, summed (D-177). |
| `validator` | The last validator power of the operator's address as a validator. | The last total power. |
| `trusted` | 1 if the operator is a trusted operator. | The number of trusted operators. |
| `stakeholder` | Stake delegated to bonded validators, counted as `x/gov` counts it: a validator whose vote counts carries its delegators' shares, less those of delegators whose own vote counts. | Bonded tokens. |

A root meets a group when `total ≥ threshold × eligible`, compared exactly:
for the license group, with each decimal's integer form (the value × 10^18),
`total × 10^18 ≥ threshold × eligible` in whole numbers. A group whose
eligible total is zero is never met. At least one group must be enabled and
at least one enabled group's threshold must be above 0.5. Each enabled
group's threshold is in (0.5, 1], and each disabled group's is 0 (D-156).
While the license group is on it needs at least one weight; each weight is
above 0 and at most 10^18, so a group total stays far inside a decimal. A
config that breaks any of this is refused when the keeper is built
(`ErrInvalidConfig`), so the node does not start. Changing the groups takes a
software upgrade. An enabled group whose threshold is outside (0.5, 1], 0
included, is never met: it stays enabled and blocks approval (D-155).

The tally adds up the license group's eligible total by walking every
holder's active counts in `x/license` once per tally (`IterateActiveCounts`),
and reads a voter's weight with one count read per weighted license type
(`CurrentCount`).

Defaults (`DefaultConfig`): `license` enabled at 0.667 with no weights (the
app must add them), `validator` enabled at 0.667, `stakeholder` disabled
(0), `trusted` disabled (0). This repository's app weighs each
`nodelabs.node` license at 1, with no cap.

A root with no weight in any enabled group is left out of the root tallies
(its votes stay stored): it could never be approved. A disabled group's
weight is 0 in every root tally.

The first root, in byte order, that meets every enabled group is the one
the tally decides on. It is approved if its `CandidateRoots` record is there
and matches its key, round and root and the join of its halves; its voted
snapshot height equals the recorded one; its tree format version and
algorithm are the date's under the running code; its total is within its
type's allocation for the date, read from the rules at that tally; and the
network's summary check gives no reason for it. Every check that can be run
is run, so each reason is recorded, not only the first; the summary check is
asked only when the algorithm matches, and none of them when the candidate root
record does not match. Otherwise nothing is approved, the root is the
tally's `blocked_root` with its `blocked_reasons`, and the date is tallied
again after `approval.tally_interval`. The reasons are listed once each, in
the order of the checks: `wrong_snapshot_height`, `wrong_tree_format`,
`wrong_algorithm`, `allocation_exceeded` or `limit_unavailable` (the rules
failed), then the reasons the network's summary check gave, in its order
(each starts with the network's name and a dot), or
`summary_check_unavailable` (the check failed). A candidate root record that
does not match gives `candidate_root_mismatch` alone. Voter groups that
break the voter-group rule give `invalid_voter_groups` alone, with no
blocked root. `distribution_tallied` says so in `blocked_root` and
`blocked_reasons`. A tally that gives
any blocked reason also writes one `distribution blocked` line to the
node's log, with every reason and what explains each, a failure of the
rules or the check included (see [The node's log](#the-nodes-log)); no
event is emitted for the failure itself. Each tally rewrites the round's
root tallies and its `Tally`: the groups in force (only the enabled ones,
each with its threshold and total eligible weight), `approved`,
`approved_root`, `blocked_root` and `blocked_reasons`, read with the
`Tally` query.

### Trusted operators

A list of accounts kept by holders of the actions
`trusted.operators.add` and `trusted.operators.remove`, which the owner grants (`MsgAddTrustedOperators`,
`MsgRemoveTrustedOperators`; D-154). The authority (governance) may also send
both messages directly; the design leaves that open (Q-56), and this module
keeps it. They form the trusted group, each operator counted once. A change applies at the next tally, whoever made it. An approval
records the trusted operators and which of them voted for the root.

### Voting agents and the allowance

An operator votes through voting agents: nodes activated under it in
`x/network`. `MsgAuthorizeVotingAgent` authorizes an active node to vote for
its operator, up to `voting.agents.max_per_operator` agents (default 5).
`MsgRevokeVotingAgent` revokes it. Where a network makes the two messages
fee-exempt, each zero-fee authorization or revocation counts against
`voting.agents.max_changes_per_day` (default 5) for the operator, per UTC
day, both kinds together. It is counted at fee-exempt admission, and the
count stays even if the message then fails. A message that pays a fee is
not counted and has no daily limit (D-142): an operator at the limit can
still pay the normal fee to make a change, such as revoking an agent it no
longer trusts.

An operator has one vote per date and round; within a round a new vote
replaces the old one, whichever of its agents sends it. A new round leaves
the earlier rounds' votes as they were. Each agent may send at most
`voting.agents.max_votes_per_round` votes (default 5) per date and round, paid
and zero-fee together: its *allowance*. A zero-fee vote uses the allowance at
admission, so its use stays even if the vote then fails in the block. A vote
for the root the operator already has in this round, whichever agent sent
the earlier vote, is refused (`ErrDuplicateVote`) and uses nothing.

A validator votes through nodes activated under its own operator account,
which `x/network` activates only for a licensed account.

### The tally reads current state

Every vote in the current round counts at a tally, with the operator's
weights and the eligible totals read at that tally. Changing voting agents
does not affect votes already cast (D-221): a vote keeps counting after its
agent is revoked, its node deactivated or moved to another operator, or the
agent authorized again. The checks of the agent are made when a vote is
sent: it must be a voting agent of the operator and an active node of it,
so a revoked agent sends no new vote (`ErrNotVotingAgent`).

### Challenges

Anyone may challenge a `VOTING`, `APPROVED` or `STALE` date with
`MsgFileChallenge`: the challenge's own summary (at most
`limits.max_challenge_summary_bytes`), the bond, and optional evidence, a
summary with an optional `ipfs://` link. The message states the bond, which
must be exactly `challenges.bond`, so a challenger never posts an
amount they did not sign for; filing takes it from the challenger into the
bond account, `distro_bonds`. While the bond parameter is unset, nobody can
file. There is no limit on challenges per date or account. Every later
message about a challenge names its distribution type and date as well as
its id, and is refused unless they are the challenge's.

```
OPEN ──review──▶ UNDER_REVIEW ──uphold──▶ UPHELD    (bond returned; dates made STALE)
                              ──reject──▶ REJECTED  (part of the bond slashed, rest returned)
                              ──close───▶ CLOSED    (same as reject, without a finding)
```

- Filing records the challenger's support of its own challenge (D-224).
- While `OPEN`, the challenger may add evidence, up to
  `limits.max_evidence_entries` entries in all, any given at filing
  included; the first entry, at filing or later, is entry 0. Any account may
  support it once
  (D-29), and a supporter, the challenger included, may withdraw its support
  and support again (D-225). Support records who and when, with no weights
  (D-223): the challenge queries add up each supporter's weights in the
  enabled groups when asked. It changes nothing else.
- Reviewing (`challenge.review`) ends evidence, support and withdrawals.
- Each ruling needs its own action. Its explanation is optional: a short
  `resolution_summary` and a `resolution_uri` to a longer document on IPFS
  (D-126). The challenge records them and `slashed_amount`, the part of the
  bond actually slashed (0 for an uphold or a close), not who ruled, which
  is in the event. The events carry neither part of the explanation: the
  `Challenge` query returns them.
- An open or under-review challenge holds back its date's finalization, and
  so every later date of its type, and a reset.
- Only a rejection slashes. A close always returns the whole bond and never
  reads the slash destination, so `challenge.close` can be granted more
  widely than `challenge.reject` (D-53, D-54).
- A reject or close on an `APPROVED` date leaves at least
  `min_challenge_period_remaining` of its challenge period, and never less
  than `extensions.challenge.min`. The time given is at least
  `extensions.challenge.min` and at most `extensions.challenge.max` on an
  `APPROVED` date, or `finalization.challenge_period` on a `VOTING` or
  `STALE` one, where nothing moves, since approval starts a full challenge
  period (D-51). A ruling that gives no time works in every status.
- `MsgExtendChallengePeriod` (`challenge.extend`) moves an `APPROVED`
  date's challenge period end to now plus a given time, which must be later
  than its current end.

**Slashing.** A rejection's `slash_fraction` is required: `0` slashes
nothing. The slashed part, `truncate(bond × slash_fraction)` (recorded as
`slashed_amount`), goes to
`challenges.slashing.destination`: `SLASH_DESTINATION_COMMUNITY_POOL` (the
default), `SLASH_DESTINATION_BURN` or `SLASH_DESTINATION_RECIPIENT` (with
`challenges.slashing.recipient`). Parameters naming a destination the app
cannot send to are refused (`ErrSlashDestinationUnavailable`), and a slashing
ruling checks it again.

### Staleness and reset

An uphold makes the challenged date, if `VOTING` or `APPROVED`, and every
later `VOTING` or `APPROVED` date of the type `STALE`, one after a `STALE`
date included, with one `distribution_marked_stale` for each, in date
order. `WAITING` and `STALE` dates stay as they are and emit nothing. On
each date made stale it clears `root`, `summary_root`, `rewards_root` and
`summary` together (D-116), and `next_tally_time`; the round's record keeps
its approved root, and the challenge period stays until a reset. Before
anything changes, the bond included, it reads the challenged date and every
later date of its type, whatever its status, and checks that none shows it
was ever finalized: its status is `WAITING`, `VOTING`, `APPROVED` or
`STALE`, its `finalized_height` is 0, its date is after the type's
`last_finalized_day`, and it has no claims record. One that fails fails the
uphold with `ErrRecordMismatch`, naming the date and what does not agree.
The read is bounded by the type's unfinalized dates, at most one per day
since its last finalized date, and costs two reads for each. A `STALE` date
refuses votes, and holds back the opening, approval and finalization of
every later date of its type.

`MsgResetDistribution` (`distribution.reset`) returns a `STALE` date to
`WAITING`. It needs records that agree with its status, no claim paid and
no open challenge on the date. It clears the approval and the date's times and records the reset on the ended
round; the round's votes, roots, tallies and records are kept. The date
reopens in the next round once no earlier date of its type is `STALE`, so
dates may be reset in any order.

### Pause and resume

`MsgPauseDistributions` (`distribution.pause`) pauses a type's dates from a
date on, or all of them. A paused date is not approved or finalized, and a
claim naming any reward of it fails with `ErrDistributionPaused`, whatever it
skips and whether or not the reward is already paid; voting, challenges and
opening go on. A pause may only move earlier, and never releases a date. A
valid pause always succeeds: one naming dates already paused changes
nothing and emits nothing, so one transaction can pause every type.

`MsgResumeDistributions` (`distribution.resume`) releases the paused dates
through `through_date`, which leaves the type paused from the day after it,
or ends the pause with `resume_all`; it must give exactly one, and fails if
it would release nothing. Each released `VOTING` date after the type's last
finalized date gets a `next_tally_time` of at least now + MAX(`min_voting_period_remaining`,
`extensions.resume.min`), and each released `APPROVED` one a
`challenge_period_end_time` of at least now + MAX(`min_challenge_period_remaining`,
`extensions.resume.min`); a time already later stays. Claims are never held
up by a resume.

### Finalization

A type's `APPROVED` dates are finalized in date order. A date is finalized
when all of these hold:

1. the block time is at or after its `challenge_period_end_time`
   (set at approval to the later of the approval time plus
   `finalization.challenge_period` and, when
   `finalization.min_challenge_window` is above 0, the end of the date plus
   the window; or later if a ruling, an extension or a resume moved it);
2. it is not paused;
3. no challenge on it is `OPEN` or `UNDER_REVIEW`;
4. the type's previous date was finalized at least
   `finalization.min_interval` earlier;
5. its round record is usable; it matches its approved root: its `root` is
   the round's `approved_root`, SHA-256(`0x02` ‖ `summary_root` ‖
   `rewards_root`) is that root, and its `summary` equals, field by field,
   the summary in the approved root's `CandidateRoots` record; its
   total is within its type's allocation for the date read from the rules in
   that block, and the network's summary check gives no reason for its
   approved summary;
6. across every type of the date, with S the date's `AllocationForDay`:
   the sum of the allocations of every type with a distribution that date,
   and the sum of the `reward_total` of every `APPROVED`, `FINALIZED` or
   `CLOSED` distribution that date (this one included), are each at most S.

If check 5 or 6 fails, or the rules or the summary check fail for the date,
or the date's `AllocationForDay` or another type's allocation that date
cannot be read, the date is not finalized, stays `APPROVED` and
holds back the dates after it; the first block that finds it emits
`finalization_blocked`, writes one `distribution blocked` line to the
node's log with what explains each reason, and sets `finalization_blocked`
on the date. `FinalizationPreview` runs the same checks on request, and
gives the same reasons and details, without saving anything. A date
whose records disagree with its status (`record_mismatch`), or the date
before it, is reported the same way. When every other check passes, its
challenges are read too: one still `OPEN` or `UNDER_REVIEW` while
`open_challenge_count` is 0 blocks it with `record_mismatch`. It is
checked again in every later block in which it is otherwise due: rules that
work again, or a raised limit, let it finalize with no reset. A date blocked
by a lowered limit stays blocked until a challenge on it is upheld and the
date reset, after which a root within the new limit can be voted and
approved. Finalization adds the date's `reward_total` to `finalized_total`.
`distribution_finalized` carries the date's `reward_count` and
`reward_total`, not the allocation used. Finalizing creates the
date's claims record (`DistributionClaims`, D-222) with nothing claimed. A
date that already has a claims record or a claim chunk when it is due is
not finalized: `finalization_blocked` with `record_mismatch`, so
finalizing never overwrites what claims have paid. A date with no reward
leaves is closed at once, through the same closing step as below.

### Claims and claim chunks

A claim pays leaves of `FINALIZED` dates. Which leaves are paid is kept in
*claim chunks*: leaf `i` is bit `(i mod 256) mod 8`, counted from the lowest
bit, of byte `(i mod 256) / 8` of chunk `i / 256`. A chunk is 32 bytes and is
stored with its first claim. How many rewards are claimed, and how much, is
kept in the date's claims record (`DistributionClaims`: `claimed_reward_count`
and `claimed_reward_total`), which finalizing creates. A claim never writes
the distribution (D-222): it writes the claims record and the chunks, and
when `claimed_reward_count` reaches the reward count R it adds the date to
`DistributionsToClose`, which the end of the block closes (see
[Closing](#closing)).

The module mints what a claim pays into its own account and sends each
recipient its sum. Every leaf pays at least 1: a reward of 0 gets no leaf,
and an item of amount 0 fails with `ErrInvalidAmount`.

A claim pays every reward it names, or fails (D-180). Each valid reward is
one of:

| Result | Meaning |
|---|---|
| `PAID` | Paid by this claim. |
| `ALREADY_PAID` | Its leaf was paid before (its bit is set, or its date is `CLOSED`), with the reason `claim.already_paid`. |
| `INELIGIBLE` | It cannot be paid now, for the reasons given. |

An already paid reward is found first and is not checked for eligibility. A
reward is *ineligible* when the network's own claim check refuses it (the
network's reasons, in the order it gives them); every reason that applies is
given. The module has no eligibility reason of its own (D-204). A paused
date is not a reason: it fails the claim.

The sender chooses what to skip with `skip`, a list of reasons (D-180): each
must be `claim.already_paid` or a reason the network's claim check lists,
each once (`ErrInvalidSkipReason`). An ineligible reward
is skipped only when every one of its reasons is in `skip`; otherwise the
claim fails with `ErrClaimIneligible`. Then an already paid reward is
skipped when `claim.already_paid` is in `skip`; otherwise the claim fails
with `ErrClaimAlreadyPaid`. A skipped reward pays nothing and an ineligible
one stays claimable later. An invalid item always fails the claim. The
response gives each item's result and reasons. See [MsgClaim](#msgclaim).

A distribution's status must match what has been paid (D-187): a
`FINALIZED` one has `claimed_reward_count` at most its reward count R and no
`closed_height`, a `CLOSED` one has `claimed_reward_count` = R, and a claim
never takes `claimed_reward_count` above R; anything else fails with
`ErrRecordMismatch`. A finalized date with no claims record, or one stored
under another type or date, fails the claim with `ErrRecordMismatch` too:
it is never read as nothing claimed, and the claim does not create one.
Nothing clears `claimed_reward_count`, `claimed_reward_total` or
`finalized_height`.

### Closing

At the end of each block, `EndBlock` closes the distributions in
`DistributionsToClose`, a key set in the module's transient store that the
store empties after every block: the ones whose last reward was claimed in
the block. Each is checked, reading its claim chunks once (one read per 256
rewards):

| Check | Reason if it fails |
|---|---|
| It is `FINALIZED` | `not_finalized` |
| It has a claims record for its type and date | `claims_record_missing` |
| It matches its approved root, all three checks | `approved_root_mismatch` |
| `claimed_reward_count` = R | `claimed_count_mismatch` |
| Its claim chunks have exactly R bits set, one per reward | `claim_chunks_mismatch` |
| `claimed_reward_total` = `summary.reward_total` | `claimed_total_mismatch` |

If all hold, it becomes `CLOSED` with `closed_height` and `closed_time` of
the block, is added to `ClaimChunksToPrune` if it has claim chunks (whatever
the pruning settings), and `distribution_closed` is emitted. If any fails,
nothing is written and nothing halts: the claims stand, the date stays
`FINALIZED` and keeps its chunks, `closing_blocked` lists every reason
that applies, and one `distribution blocked` line in the node's log gives
them with what explains each. It is not tried again by the block steps: only an upgrade
could correct the cause, and `Keeper.CloseDistribution(ctx, type, day)`
runs the same step for that upgrade. Only `claimed_total_mismatch` can
happen without a fault in the state: the approved tree's rewards add up to
less than its summary's total.

### The claim check

A network can refuse a reward for its own reasons with a `types.ClaimCheck`
passed to `NewKeeper` (D-179), nil for none:

```go
type ClaimCheck interface {
    Reasons() []string
    CheckClaim(ctx context.Context, reward types.ClaimReward) (reasons []string, err error)
}
```

`Reasons` lists every reason the check may give, each of which a claim may
name in `skip`. It is read once, when the keeper is built: each reason has
at least two dot-separated parts of the characters an action name has, is
at most 128 bytes (`types.MaxSkipReasonBytes`, the longest reason `skip`
takes), is listed once, and does not start with `claim.` (the module's own
reasons); otherwise `NewKeeper` panics with `ErrInvalidConfig`.

`ClaimReward` gives the distribution type, the day, the algorithm the
approved summary names (`Algorithm`), the reward type, the recipient, the amount,
and the attributes by field name as the claim sent them (an optional field
with no value is left out).

- It runs once for each valid reward of a claim that is not already paid,
  even one already ineligible for a module reason, in the message's order.
- It runs on a cached copy of state that is thrown away: nothing it writes
  or emits is kept. The gas it uses counts.
- It returns reasons, which should start with the network's name (for
  example `example.claim.not_released`, D-183); the module reports them as
  given. No reasons means the reward can be paid. A reason `Reasons` does
  not list fails the whole message with `ErrClaimCheckUnavailable`, naming
  the item and the reason, whatever the sender chose to skip.
- An error fails the whole message with `ErrClaimCheckUnavailable`, naming
  the item and giving the check's error, whatever the sender chose to skip,
  so the module never pays a reward it could not check.
- A panic is not caught.

The check reads current state, so a refused reward can be claimed later. Its
state is the network's own, in the distro store from prefix 100 up (see
[State storage](#state-storage)), changed by the network's own messages,
gated on [network actions](#network-actions). TSC holds its Nano rewards
this way, in its own code; a network that holds wallets holds them here,
by the `recipient`. `app/distro_claim_hold_test.go` is a worked
example: a check that refuses a reward with an optional `issued` date until
a release record exists, and a release handler gated on a network action.

### Pruning

Nothing is pruned unless the network turns a kind on in its coded
configuration (D-169, D-188): `pruning.votes`, `pruning.vote_counters` and
`pruning.claim_chunks`, each off by default. With every kind off, or the
whole `pruning` group left out, nothing is pruned and `pruning.interval` and
`pruning.max_records_per_block` are not checked; with a kind on, each must
be in range or the node does not start.

Pruning runs only in blocks whose height is a multiple of
`pruning.interval` (default 10); other blocks read nothing for it. A pruning
block deletes at most `pruning.max_records_per_block` (default 500) records
in all, in this order:

- for each type, in ID order: its votes, then its vote counters, of every
  round of finalized dates, each in key order, so the oldest date goes
  first. Only finalization makes a date's votes and counters prunable:
  nothing is pruned when a date goes stale, is reset or reopens;
- then the claim chunks of each date in `ClaimChunksToPrune`, in key order,
  with what is left of the limit.

Each date pruned has a pruning record (`DistributionPruning`) with, for each
kind, `started_height`, the block of its first delete, and
`finished_height`, the block after which none is left. A kind with no
progress has all its records. Candidate roots, root tallies, tally records,
round records, claims records and pruning records are kept for good.

A date is added to `ClaimChunksToPrune` when it closes with chunks, whatever
the setting, so turning claim-chunk pruning on later prunes the dates closed
before, in any order they closed, in the same bounded batches. Before
pruning a date's chunks, in each block that reaches it, the module reads the
distribution and its claims record again and prunes only if it is `CLOSED`
with `claimed_reward_count` = R and `claimed_reward_total` =
`summary.reward_total`; otherwise it keeps the chunks, takes the date out of
`ClaimChunksToPrune` so it is not tried again, writes one `record mismatch`
line to the node's log, with the step `pruning`, naming the first record
that is wrong (the distribution's `status`, or the claims record's
`claimed_reward_count` or `claimed_reward_total`), and counts
`distro_claim_chunks_kept`. Pruning emits no event.

A query never answers from what pruning has left: once pruning of a date's
votes has started, finished or not, `Vote`, `Votes` and `VoteSummary` fail
with `ErrRecordsPruned` (`NotFound`); no query reads its vote counters,
because `VoteAllowance` answers only while a date is `VOTING` and counters
are pruned only once it is finalized; once its claim chunks' has,
`ClaimedRewards` gives null `bits` (every reward is paid: the date is
`CLOSED`). A finalized date pruning has not reached answers as before.

### Emission limits and the maximum supply

A date's limits are read from the rules, never stored (see
[Limit rules](#limit-rules)). A vote's total must be within its type's
allocation for the date (`ErrAllocationExceeded`), as read when the vote is
cast; the approving tally and finalization check the same against the
allocation read then. The network's summary check runs at the same three
points (see [The summary check](#the-summary-check)). Finalization also
checks the date's types together against the date's `AllocationForDay`
(see [Finalization](#finalization)). A distribution's claims are bound by its
approved `reward_total`; the module's mints in all are bound by the totals
and the schedule below.

Nothing about emission is stored: no precision, no decimals and no supply
cap. The rules' amounts are in base units of the reward coin, and the
maximum supply is coded config, `supply.max_supply` (D-189).

`ModuleTotals` holds two totals:

| Field | Meaning |
|---|---|
| `minted_total` | What the module's claims have minted: the sum of every claims record's `claimed_reward_total`. |
| `finalized_total` | The sum of the `reward_total` of every `FINALIZED` or `CLOSED` date, added at finalization. |

`minted_total` never passes `finalized_total`. Each claim that pays T > 0
checks, with Y the day before the block's UTC date:

| Check | Error |
|---|---|
| `minted_total` + T ≤ `finalized_total` | `ErrMintExceedsFinalized` |
| `minted_total` + T ≤ the schedule's emission from the earliest type's `start_day` through Y: `AllocationThroughDay(Y)` less `AllocationThroughDay(start_day − 1)` | `ErrMintExceedsSchedule` |
| the reward coin's whole supply, whoever minted it, + T ≤ `AllocationThroughDay(Y)` | `ErrSupplyExceedsSchedule` |
| when `supply.max_supply` is above 0: the reward coin's whole supply, whoever minted it, + T ≤ `supply.max_supply` | `ErrMaxSupplyExceeded` |
| the module account has the `Minter` permission | `ErrMinterUnavailable` |

The schedule is read with `AllocationThroughDay`; one the rules cannot
answer, or a total through the day before `start_day` above the total
through Y, fails the claim with `ErrLimitUnavailable`. A claim never asks a
type's allocation or the summary check. The reward coin's supply is read
once per claim that pays. The supply check is always on (D-164): the
schedule must cover the reward coin's whole supply, a genesis supply and
anything else that mints the coin included, or claims fail once it is
passed. `supply.max_supply` is coded config (see [Config](#config)). The
`Totals` query shows the totals and these limits, with `max_supply` when it
is set.

### Ownership and access actions

The owner is the `owner` parameter. It transfers ownership and grants and
revokes actions; it holds no action itself, so it must grant itself an
action to use it. A revoked action stops working at once. The authority (governance) sets
or clears the owner with `MsgSetOwner`.

Grants are removed three ways:

| Message | Signer | Removes |
|---|---|---|
| `MsgRevokeAccess` | the owner | the listed actions of one account, or with `all` every grant it holds, any held with a scope included (D-205) |
| `MsgClearAccess` | the owner | every grant in the module, whoever holds it (D-206) |
| `MsgRenounceAccess` | the holder | the signer's own listed actions, or with `all` every grant it holds (D-207) |

A revoke or renounce lists actions or sets `all`, never both and never
neither: an empty list is not "everything". An action the module doesn't
have and the account doesn't hold fails the whole message
(`ErrInvalidAction`), so a mistyped name such as `distribution.puase` is
noticed instead of succeeding and removing nothing. An action the account
holds can always be removed, even if the module no longer has it, and a real
action not held is ignored, so each can be sent again safely. Removing all,
and clearing, name no action, and also remove
grants of the network's own actions and of any action the vocabulary no
longer has. Each removal emits a `revoke_access` event naming the account
and the grants actually removed, and clearing emits one for each account in
key order; nothing removed means no event. The work of `all` and of
clearing grows with the number of grants and is paid in gas by the sender.

Grants stay when the owner changes (`MsgTransferOwnership`, `MsgSetOwner`);
the new owner can clear them. After a clear nobody can send a message that
needs an action until the owner grants again. Only the owner can clear:
neither a holder of every action nor the authority can, unless the
authority first makes itself the owner with `MsgSetOwner`.

| Action | Allows |
|---|---|
| `distribution.pause` | `MsgPauseDistributions` |
| `distribution.resume` | `MsgResumeDistributions` |
| `distribution.reset` | `MsgResetDistribution` |
| `challenge.review` | `MsgReviewChallenge` |
| `challenge.uphold` | `MsgUpholdChallenge` |
| `challenge.reject` | `MsgRejectChallenge` |
| `challenge.close` | `MsgCloseChallenge` |
| `challenge.extend` | `MsgExtendChallengePeriod` |
| `trusted.operators.add` | `MsgAddTrustedOperators` (the authority may send it too) |
| `trusted.operators.remove` | `MsgRemoveTrustedOperators` (the authority may send it too) |

Every action covers every distribution type: it is granted with no scope,
and a grant with a scope is refused (`access`'s `ErrInvalidScope`). An
action name is at least two dot-separated parts of lowercase letters,
digits, `_` and `-`, the first naming its category (D-183).

### Network actions

A network adds its own actions with `[]types.NetworkAction` passed to
`NewKeeper` (D-182), each a `Name`. Like the module's own they take no
scope, and they are granted, revoked, queried, exported and checked the same
way. A network's own message handler checks one with
`Keeper.RequireAction(ctx, signer, action)` (or `HasAction`). A name
must have the form above, start with the network's own name, and not start
with a category the module uses (`distribution`, `challenge`, `trusted`,
`claim`), nor repeat another action; `NewKeeper` panics otherwise
(`ErrInvalidConfig`). Nothing about them is stored except the grants. `scripts/testnet.sh` makes the `validator`
key the owner and grants it every action at genesis.

## Messages

The examples run against a chain started with `scripts/testnet.sh` (or
`make sh-testnet`): chain id `nodelabs`, keyring `test`, keys `validator`,
`dev0` and `dev1`, base fee 10,000,000 `anodelabs` per gas. Paid examples use:

```bash
FLAGS="--chain-id nodelabs --keyring-backend test --gas auto --gas-adjustment 1.5 --gas-prices 10000000anodelabs -y"
```

`DATE` is a date that has ended and has a distribution, for example
`DATE=2026-12-08`. Messages without a CLI command are sent by governance
proposal.

Every handler repeats the message's `ValidateBasic` checks first. Unless
noted, no message is fee-exempt, and only `MsgClaim` may carry a memo.

### Authority messages

Signer: the module authority (the gov module account on this app). No CLI
command; send them in a governance proposal. Find the authority with
`nodelabsd query auth module-account gov`.

| Message | Fields | Checks, in order | Event |
|---|---|---|---|
| `MsgUpdateParams` | `authority`, `params` | Signer is the authority (`ErrUnauthorized`); the parameters, with `owner` ignored and kept, pass validation (`ErrInvalidParams`); the slash destination is available (`ErrSlashDestinationUnavailable`). | `params_updated`, with only `signer`, on every success |
| `MsgSetOwner` | `authority`, `owner` | Authority; `owner` empty (clears it) or a canonical address (`ErrInvalidAddress`). Grants are unchanged. | `transfer_ownership` |

There are no messages for algorithms: they are code (see
[Algorithms, distribution types and reward types](#algorithms-distribution-types-and-reward-types)).
`MsgUpdateParams` replaces every parameter except `owner`:

| Parameter | Default | Range |
|---|---|---|
| `approval.voting_period` | 72h | 1h to 30d |
| `approval.min_interval` | 12h | 0 to 7d |
| `approval.tally_interval` | 60m | 1m to 24h |
| `finalization.challenge_period` | 72h | 0 to 30d |
| `finalization.min_interval` | 12h | 0 to 7d |
| `finalization.min_challenge_window` | 0 (off) | 0, or from `approval.voting_period` + `finalization.challenge_period` to 60d |
| `challenges.bond` | unset | a positive coin, or unset |
| `challenges.slashing.destination` | `SLASH_DESTINATION_COMMUNITY_POOL` | `BURN`, `COMMUNITY_POOL`, or `RECIPIENT` with a `recipient` |
| `voting.agents.max_per_operator` | 5 | 1 to 50 |
| `voting.agents.max_changes_per_day` | 5 | 1 to 1000 |
| `voting.agents.max_votes_per_round` | 5 | 1 to 1000 |

`finalization.min_challenge_window` (D-201) is the least time from the end
of a date to the end of its challenge period. At approval the challenge
period ends at the later of the approval time plus
`finalization.challenge_period` and the end of the date (midnight UTC after
it) plus the window when it is above 0. A
second approval after a reset ends no earlier than the first did by the
window. The parameters are checked together: a window above 0 below
`approval.voting_period` + `finalization.challenge_period`, or above 60
days, fails with `ErrInvalidParams` naming it, and so does a change of
either period that makes the window too short. Parameters stored without it
read as 0.

Example proposal (`proposal.json`), adding a trusted operator (see
[MsgAddTrustedOperators and MsgRemoveTrustedOperators](#msgaddtrustedoperators-and-msgremovetrustedoperators):
in a proposal the gov module account is the `signer`):

```json
{
  "messages": [{
    "@type": "/distro.v2.MsgAddTrustedOperators",
    "signer": "<gov module address>",
    "operators": ["<address>"]
  }],
  "deposit": "10000000anodelabs",
  "title": "Add a trusted operator",
  "summary": "Adds one account to the distro trusted voter group."
}
```

```bash
nodelabsd tx gov submit-proposal proposal.json --from validator $FLAGS
```

### MsgTransferOwnership

Signer: the owner. Fields: `owner`, `new_owner`. Checks: an owner is set and
is the signer (`ErrUnauthorized`); `new_owner` is a canonical address
(`ErrInvalidAddress`). Grants are unchanged. Event: `transfer_ownership`.

```bash
nodelabsd tx distro transfer-ownership $(nodelabsd keys show dev0 -a --keyring-backend test) --from validator $FLAGS
```

### MsgGrantAccess

Signer: the owner. Fields: `owner`, `grantee`, `grants` (each an `action`
with no `scopes`). Checks: owner (`ErrUnauthorized`); canonical grantee;
each action in the vocabulary (the module's actions and the network's own)
(`access`'s `ErrInvalidAction`); no scope, since every action covers every
type (`ErrInvalidScope`). All or none are granted. Event: `grant_access`.

The CLI takes comma-separated actions.

```bash
nodelabsd tx distro grant-access $(nodelabsd keys show dev1 -a --keyring-backend test) \
  challenge.review,challenge.reject,trusted.operators.add --from validator $FLAGS
```

### MsgRevokeAccess

Signer: the owner. Fields: `owner`, `grantee`, `actions` (each an `action`
with an empty `scope`), `all`. Checks: owner (`ErrUnauthorized`); canonical
grantee (`ErrInvalidAddress`); `actions` or `all`, never both and never
neither, at most 100 actions, and each action's name not empty and only
lowercase letters, digits, `.`, `_` and `-` (`ErrInvalidRequest`); no scope
(`ErrInvalidScope`); each action one the module has or the grantee holds
(`ErrInvalidAction`, Module Access's error as it is: codespace `access`,
code 1100). If any action fails, nothing is removed and no event is
emitted. An action the grantee holds is removed even if the module no
longer has it; a real action it doesn't hold is ignored. With `all`, every grant the grantee holds is
removed, the network's own actions, retired ones and any held with a scope
from an earlier build included (D-205). Event: `revoke_access` with the
grants removed, in the order named, or with `all` in key order; none when
nothing was removed.

The CLI takes actions, or `--all` with none.

```bash
nodelabsd tx distro revoke-access $(nodelabsd keys show dev1 -a --keyring-backend test) \
  challenge.review trusted.operators.add --from validator $FLAGS
nodelabsd tx distro revoke-access $(nodelabsd keys show dev1 -a --keyring-backend test) --all --from validator $FLAGS
```

### MsgClearAccess

Signer: the owner. Fields: `owner`. Checks: owner (`ErrUnauthorized`; the
authority only after making itself the owner). Removes every grant in the
module (D-206). It is a message of its own so that it cannot be sent by
mistake as a revoke. Until the owner grants again, nobody can send a
message that needs an action. Event: `revoke_access` for each account, in
key order, with its removed grants; none on an empty store.

```bash
nodelabsd tx distro clear-access --from validator $FLAGS
```

### MsgRenounceAccess

Signer: the holder. Fields: `grantee` (the signer), `actions`, `all`.
Checks: canonical grantee (`ErrInvalidAddress`); `actions` or `all`, the
list's limits and names, no scope, and each action one the module has or
the signer holds, as for `MsgRevokeAccess` (`ErrInvalidRequest`,
`ErrInvalidScope`, `ErrInvalidAction`; nothing removed if any fails). No
owner is needed. Removes the signer's own listed actions, ignoring real ones
not held, or
with `all` every
grant it holds (D-207); no field names another account, so another's grants
are never touched. An account holding nothing succeeds and changes nothing.
Event: `revoke_access` as for `MsgRevokeAccess`.

```bash
nodelabsd tx distro renounce-access challenge.review --from dev1 $FLAGS
nodelabsd tx distro renounce-access --all --from dev1 $FLAGS
```

### MsgAuthorizeVotingAgent

Signer: the operator. Fields: `operator`, `agent`. Optionally fee-exempt (not
on this app).

Checks, in order:

1. Both addresses canonical.
2. The agent was activated in `x/network` (`ErrNodeNotActive`), under this
   operator (`ErrNodeNotOwned`), and is active (`ErrNodeNotActive`).
3. The agent is not already a voting agent of any operator
   (`ErrVotingAgentAlreadyAuthorized`).
4. The operator has fewer than `voting.agents.max_per_operator` agents
   (`ErrTooManyVotingAgents`).
5. Only for a zero-fee message, at fee-exempt admission: the operator's
   zero-fee changes today are below `voting.agents.max_changes_per_day`
   (`ErrVotingAgentChangeLimitReached`). The message adds 1, which stays even if
   it then fails. A message that pays a fee skips this check and is not
   counted.

Event: `voting_agent_authorized`.

```bash
nodelabsd tx distro authorize-voting-agent $(nodelabsd keys show dev0 -a --keyring-backend test) --from validator $FLAGS
```

Here `dev0` must be a node activated under `validator` in `x/network` (see
the [network module](../network/README.md)).

### MsgRevokeVotingAgent

Signer: the operator. Fields: `operator`, `agent`. Optionally fee-exempt.
Checks: the agent is a voting agent (`ErrVotingAgentNotFound`) of the signer
(`ErrNotVotingAgentOperator`); for a zero-fee message only, the daily limit
at fee-exempt admission (`ErrVotingAgentChangeLimitReached`), as for authorizing.
The votes the agent already cast stay and keep counting (D-221); it can send
no new vote. Event: `voting_agent_revoked`.

```bash
nodelabsd tx distro revoke-voting-agent $(nodelabsd keys show dev0 -a --keyring-backend test) --from validator $FLAGS
```

### MsgVote

Signer: the agent. **Fee-exempt** (required): one vote per zero-fee
transaction.

| Field | Content |
|---|---|
| `agent` | The voting agent. |
| `distribution_type`, `date` | The date voted on (`YYYY-MM-DD`). |
| `round` | Its current round. |
| `root` | The 32-byte root: `SHA-256(0x02 ‖ summary_root ‖ rewards_root)`. |
| `rewards_root` | The 32-byte rewards subtree root. |
| `summary` | The `DistributionSummary`, exactly as stored: `reward_count`, `reward_denom`, `reward_total`, `reward_type_totals` (`reward_type`, `amount`, in any order), `algorithm` (the algorithm the code gives the date), `snapshot_height`, `summary_leaf_count` (the summary subtree's leaves, the distribution summary included, at least 1), `tree_format` (the date's SDK Tree Format version, at least 1). |
| `summary_proof` | The aunts of the distribution summary leaf, at position 0 of a summary subtree of `summary_leaf_count` leaves (at most 32). |
| `implementation` | Optional. If sent: `id` (required, 1 to `limits.max_implementation_id_bytes` characters from `[a-z0-9._-]`), `major`, `minor`, `patch` of the software that calculated the tree. |

Checks, in order:

1. Shape: canonical agent, type id, date, 32-byte roots,
   `tree_format` at least 1, amounts from 0 to 2^256 − 1, at most 32 reward-type totals with
   distinct ids, `reward_total` and every reward-type total 0 when
   `reward_count` is 0 (a tree with no leaves pays nothing), a denom of 1 to
   32 bytes (`ErrInvalidVote`); `summary_leaf_count` at least 1 and as many
   aunts as it needs (`ErrInvalidSummaryProof`); if an implementation is
   sent, an id of 1 to 64 characters from `[a-z0-9._-]`
   (`ErrInvalidImplementation`).
2. The coded limits (`MsgVote.CheckLimits`; no state is read): if an
   implementation is sent, its id is at most
   `limits.max_implementation_id_bytes` bytes (`ErrInvalidImplementation`),
   and `reward_count` is one whose every leaf
   a claim can prove: a leaf of a tree that size needs at most
   `limits.max_proof_depth` aunts, so at most 2^`max_proof_depth` leaves
   (2^40 at the default), and in any case at most 2^63 − 1, the largest tree
   whose proofs are checked (`ErrInvalidVote`).
3. The agent is a voting agent (`ErrNotVotingAgent`) and an active node of
   its operator (`ErrNodeNotActive`).
4. The distribution exists (`ErrUnknownDistributionType`,
   `ErrDistributionNotFound`) and is `VOTING` (`ErrDistributionNotVoting` if
   `WAITING` or `STALE`; `ErrDistributionApproved` if `APPROVED` or later).
5. `round` is the current round (`ErrWrongRound`).
6. Not the operator's counting vote for the same root again
   (`ErrDuplicateVote`).
7. For a paid vote, the agent's allowance (`ErrVoteLimitReached`); a
   zero-fee vote used it at admission, where checks 1 to 6 also ran.
8. `summary.reward_denom` is the chain's (`ErrWrongRewardDenom`).
9. The code defines `summary.algorithm` (`ErrUnsupportedAlgorithm`) and
   gives it for the date (`ErrWrongAlgorithm`, D-194). Then the date's SDK Tree Format version, from
   the network's code: none usable (0, or a panic) is
   `ErrUnsupportedTreeFormat`; `summary.tree_format` other than it
   is `ErrWrongTreeFormat`; a version this build does not support is
   `ErrUnsupportedTreeFormat`.
10. The distribution summary leaf and proof give a summary root
    (`ErrInvalidSummaryProof`)
    that joins with `rewards_root` to `root` (`ErrRootMismatch`).
11. The reward-type totals add up to `reward_total`
    (`ErrSummaryTotalsMismatch`), each reward type is in the algorithm's list
    for the type (`ErrUnknownRewardType`), and the total is within the
    type's allocation for the date, read from the rules when the vote is
    cast (`ErrAllocationExceeded`; `ErrLimitUnavailable` if the rules fail
    or give an answer the module cannot use).
12. The network's summary check gives no reason for the summary
    (`ErrSummaryCheckFailed`, naming the reasons;
    `ErrSummaryCheckUnavailable` if the check fails, panics or gives a
    reason it does not list).

The vote replaces the operator's previous one. A vote that sends no
implementation stores an empty one. The first vote for a root in a round
stores the root's distribution summary, whose `algorithm` is the
vote's. No weight is read. Event: `vote_recorded`, also when
`summary.snapshot_height` differs from the recorded snapshot (then the
metric `distro_vote_snapshot_mismatch` counts the vote).

The CLI reads a `MsgVote` in JSON (bytes in base64, 64-bit numbers as
strings); the agent is the `--from` key:

```json
{
  "distribution_type": "network",
  "date": "2026-12-08",
  "round": 1,
  "root": "<base64 32 bytes>",
  "rewards_root": "<base64 32 bytes>",
  "summary": {
    "reward_count": "120",
    "reward_denom": "anodelabs",
    "reward_total": "5749486652970000000000",
    "reward_type_totals": [{"reward_type": "network.node.lite", "amount": "5749486652970000000000"}],
    "algorithm": 1,
    "snapshot_height": "1234",
    "summary_leaf_count": 1,
    "tree_format": 1
  },
  "summary_proof": [],
  "implementation": {"id": "distributor", "major": 1, "minor": 0, "patch": 0}
}
```

```bash
# zero-fee: no fee, at most 400,000 gas, no memo
nodelabsd tx distro vote vote.json --from dev0 --chain-id nodelabs --keyring-backend test --gas 400000 -y
```

### MsgFileChallenge

Signer: anyone. Fields: `challenger`, `distribution_type`, `date`, `bond`
(required), `summary` (required), `evidence` (optional: an `EvidenceInput`,
its `summary` required and its `uri` optional). Response: `challenge_id`.

Checks: the date (`ErrInvalidDate`); the summary is at most
`limits.max_challenge_summary_bytes` and passes the text rule
(`ErrInvalidChallenge`, `ErrInvalidText`); the evidence, when given, has a
summary of at most `limits.max_evidence_summary_bytes` that passes the text
rule and a link empty or `ipfs://` with a valid CID and path, at most
`limits.max_uri_bytes` (`ErrInvalidEvidence`, `ErrInvalidText`); the
challenger is an address the chain can pay, since the bond may be returned to
it: one the bank module does not send to fails (`ErrInvalidAddress`); the
distribution exists and is `VOTING`, `APPROVED` or `STALE`
(`ErrNotChallengeable`); `challenges.bond` is set (`ErrChallengeBondNotSet`);
`bond` is exactly `challenges.bond`, the same denomination and amount
(`ErrWrongChallengeBond`, whose text gives the current bond: a message
signed before governance changed the bond fails and is sent again); the
challenger pays the bond (`ErrInsufficientBond`). No coin moves before every
check passes. The bond goes from the challenger to `distro_bonds`. The
challenge is stored with its summary; the evidence, when given, is its entry
0, and otherwise it has none yet. In the same step the challenger is recorded
as a supporter, whatever its weight (D-224). Events: `challenge_filed`, then
`challenge_supported` for the challenger, then, when evidence is given,
`challenge_evidence_added` with `evidence_index` 0.

*Text rule*: valid UTF-8; no control character except line feed; none of the
bidirectional controls U+202A to U+202E and U+2066 to U+2069; a required field
has at least one visible character, and an optional one is empty or has one.

```bash
nodelabsd tx distro file-challenge network $DATE 1000000000000000000000anodelabs "Rewards for node X are double counted" \
  --evidence-summary "Node X appears twice in the rewards tree" \
  --evidence-uri ipfs://bafybeigdyrzt5sfp7udm7hu76uh7y26nf3efuylqabf3oclgtqy55fbzdi --from dev0 $FLAGS
```

On `scripts/testnet.sh` the bond is 1,000 tokens (10^21 `anodelabs`), which
`dev0` and `dev1` hold.

### MsgAddChallengeEvidence

Signer: the challenger. Fields: `challenger`, `challenge_id`,
`distribution_type`, `date`, `evidence` (required, an `EvidenceInput` as for
filing). Response: `evidence_index`, the new entry's position. Checks: the
evidence as above (`ErrInvalidEvidence`); the challenge exists
(`ErrChallengeNotFound`); the type and date are the challenge's
(`ErrChallengeDistributionMismatch`); the signer filed it
(`ErrNotChallenger`); it is `OPEN` (`ErrChallengeNotOpen`,
`ErrChallengeResolved`); it has fewer than `limits.max_evidence_entries`
entries, counting any given at filing (`ErrTooManyEvidenceEntries`). Event:
`challenge_evidence_added`.

Every message about an existing challenge (adding evidence, supporting,
withdrawing support, review, uphold, reject, close) names the challenged
distribution's `distribution_type` and `date` after `challenge_id`. A missing
or malformed date fails with `ErrInvalidDate`; a missing type, or a type or
date that is not the challenge's, fails with
`ErrChallengeDistributionMismatch`, checked right after the challenge is
read and before anything else, so the message changes nothing.

```bash
nodelabsd tx distro add-challenge-evidence 1 network $DATE "Node X appears twice in the rewards tree" \
  --evidence-uri ipfs://QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG --from dev0 $FLAGS
```

### MsgSupportChallenge

Signer: any account (D-29). Fields: `supporter`, `challenge_id`,
`distribution_type`, `date`. Checks: the challenge exists
(`ErrChallengeNotFound`), names the distribution
(`ErrChallengeDistributionMismatch`) and is `OPEN`
(`ErrChallengeNotOpen`, `ErrChallengeResolved`); the account does not
support it already (`ErrAlreadySupported`; a challenger supports its own
from filing). Weight is not checked: the record holds who and when, and the
challenge queries add up each supporter's weights when asked (D-223). Event:
`challenge_supported` (the challenge and the supporter).

```bash
nodelabsd tx distro support-challenge 1 network $DATE --from validator $FLAGS
```

### MsgWithdrawChallengeSupport

Signer: a supporter, the challenger included. Fields: `supporter`,
`challenge_id`, `distribution_type`, `date`. Pays the normal fee. Checks: the
challenge exists (`ErrChallengeNotFound`), names the distribution
(`ErrChallengeDistributionMismatch`) and is `OPEN` (`ErrChallengeNotOpen`,
`ErrChallengeResolved`); the account supports it (`ErrNotSupporter`).
Effects: the support record is deleted (D-225); the challenge and its bond
do not change, and the account can support it again while it is `OPEN`.
Event: `challenge_support_withdrawn` (the challenge and the supporter).

```bash
nodelabsd tx distro withdraw-challenge-support 1 network $DATE --from validator $FLAGS
```

### MsgReviewChallenge

Signer: a holder of `challenge.review`. Fields: `signer`,
`challenge_id`, `distribution_type`, `date`; a review takes no reason.
Checks: the challenge exists; it names the distribution
(`ErrChallengeDistributionMismatch`); the grant (`ErrUnauthorized`); `OPEN`.
Effects: `UNDER_REVIEW`, with the block's height and time as
`reviewed_height` and `reviewed_time`. Event: `challenge_under_review` (the
challenge and the signer).

```bash
nodelabsd tx distro review-challenge 1 network $DATE --from validator $FLAGS
```

### MsgUpholdChallenge

Signer: a holder of `challenge.uphold`. Fields: `signer`, `challenge_id`,
`distribution_type`, `date`, `resolution_summary` and `resolution_uri` (both
optional, each without the other, D-126). Checks: the summary, at most `limits.max_resolution_summary_bytes` and
the text rule, and the URI, empty or `ipfs://` with a valid CID and path, at
most `limits.max_uri_bytes` (`ErrInvalidResolution`, `ErrInvalidText`); the
challenge exists; it names the distribution
(`ErrChallengeDistributionMismatch`); the grant;
`UNDER_REVIEW` (`ErrChallengeNotUnderReview`, `ErrChallengeResolved`); its
date counts it open and is `VOTING`, `APPROVED` or `STALE`
(`ErrRecordMismatch`); the challenged date and every later date of its
type, whatever its status, is `WAITING`, `VOTING`, `APPROVED` or `STALE`,
has a `finalized_height` of 0 and a date after its type's
`last_finalized_day`, and has no claims record (`ErrRecordMismatch`, naming
the date, before the bond is settled). Effects: the whole bond is returned
from `distro_bonds` and `slashed_amount` is 0 of the bond's coin; the date
and every later `VOTING` or `APPROVED` date of its type become `STALE`,
each with `root`, `summary_root`, `rewards_root`, `summary` and
`next_tally_time` cleared. Events: `challenge_upheld`, then one
`distribution_marked_stale` for each date made stale, in date order.

```bash
nodelabsd tx distro uphold-challenge 1 network $DATE --resolution-summary "Node X was counted twice" \
  --resolution-uri ipfs://QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG --from validator $FLAGS
```

The gas of an uphold grows with the dates it makes stale (about 6,200 gas a
date); `--gas auto` covers it.

### MsgRejectChallenge and MsgCloseChallenge

Signer: a holder of `challenge.reject` or `challenge.close`. Fields:
`signer`, `challenge_id`, `distribution_type`, `date`, for a rejection
`slash_fraction` (required, 0 to 1: `0` slashes nothing),
`min_challenge_period_remaining` (optional), `resolution_summary` and
`resolution_uri` (both optional, as for an uphold). A close has no
`slash_fraction`: closing always returns the whole bond, and slashing takes
a rejection (D-53, D-54).

Checks, in order: a rejection's fraction, given and from 0 to 1
(`ErrInvalidSlashFraction`); the summary and URI (`ErrInvalidResolution`,
`ErrInvalidText`); the challenge; its distribution
(`ErrChallengeDistributionMismatch`); the grant; `UNDER_REVIEW`; the date's
record (`ErrRecordMismatch`), and on an `APPROVED` date its
`challenge_period_end_time`; `min_challenge_period_remaining`, if given, at
least `extensions.challenge.min` and at most `extensions.challenge.max` on
an `APPROVED` date or `finalization.challenge_period` on a `VOTING` or
`STALE` one (`ErrInvalidDuration`, giving the limit); for a rejection that
slashes above zero, the destination (`ErrSlashDestinationUnavailable`). A
close never reads the destination. Effects: a rejection slashes
`truncate(bond × slash_fraction)` from `distro_bonds` to the destination
and returns the rest to the challenger; a close returns all of it; the
challenge records the slashed part as `slashed_amount` in the bond's coin
(0 when nothing is slashed, and always for a close). On an `APPROVED` date
`challenge_period_end_time` becomes the latest of its current value, now +
`extensions.challenge.min` and now + `min_challenge_period_remaining`; on
any other date no time moves. Events: `challenge_rejected` or
`challenge_closed`, then `challenge_period_extended` (cause `rejection` or
`close`) if the end moved.

```bash
nodelabsd tx distro reject-challenge 1 network $DATE --resolution-summary "The tree is correct" --slash-fraction 0.2 --min-challenge-period-remaining 24h --from validator $FLAGS
nodelabsd tx distro close-challenge 1 network $DATE --resolution-summary "A duplicate of challenge 2" --from validator $FLAGS
```

### MsgExtendChallengePeriod

Signer: a holder of `challenge.extend`. Fields: `signer`,
`distribution_type`, `date`, `min_challenge_period_remaining` (above 0, at
most `extensions.challenge.max`). Checks: the duration
(`ErrInvalidDuration`); the type (`ErrUnknownDistributionType`); the grant;
the date exists and is `APPROVED` (`ErrChallengePeriodNotExtendable`:
before approval there is no period to extend, and approval starts a full
one; a `STALE` date's reset would clear it); its `challenge_period_end_time`
is set (`ErrRecordMismatch`); now + `min_challenge_period_remaining` is
later than that end (`ErrInvalidDuration`, giving the current end): an
extension must move the end later, so one that would change nothing fails.
Effects: the end moves to now + `min_challenge_period_remaining`. Event:
`challenge_period_extended` (cause `extension`).

```bash
nodelabsd tx distro extend-challenge-period network $DATE 48h --from validator $FLAGS
```

### MsgPauseDistributions

Signer: a holder of `distribution.pause`. Fields: `signer`,
`distribution_type`, `from_date` (optional: the first date paused; empty
pauses every date). Checks: `from_date` is a date (`ErrInvalidDate`); the
type (`ErrUnknownDistributionType`); the grant (`ErrUnauthorized`). A valid
pause always succeeds (D-127):

| The type | Effect |
|---|---|
| Is not paused | Paused from `from_date`, stored as `pause.from_day` (0 for every date) |
| Is paused from a later date | The pause moves back to `from_date` |
| Is paused from the same or an earlier date | Nothing changes: the stored pause, its `updated_height`, `updated_time` and `updated_by` stay as they were, and no event is emitted |

So one transaction can pause every type, whether or not one is already
paused. A pause never releases a date: only a resume does. Event:
`distributions_paused`, when the pause starts or moves.

```bash
nodelabsd tx distro pause-distributions network --from-date $DATE --from validator $FLAGS
```

### MsgResumeDistributions

Signer: a holder of `distribution.resume`. Fields: `signer`,
`distribution_type`, `through_date` (the last date released; later dates,
including dates not yet created, stay paused), `resume_all` (true ends the
pause), `min_voting_period_remaining` and `min_challenge_period_remaining`
(both optional durations). The message says what it releases, so leaving a
field out never releases everything:

| `through_date` | `resume_all` | Result |
|---|---|---|
| given | false | Releases the paused dates through `through_date`; the pause's `from_day` becomes the day after it |
| empty | true | Ends the pause |
| given | true | Fails: `ErrInvalidResumeDate` |
| empty | false | Fails: `ErrInvalidResumeDate` |

Checks, in order: the four rows above (`ErrInvalidResumeDate`);
`through_date` is a date (`ErrInvalidDate`); each duration, when given, is
at least `extensions.resume.min` and at most `extensions.resume.max`
(`ErrInvalidDuration`; an explicit 0 fails unless the minimum is 0); the
type (`ErrUnknownDistributionType`); the grant (`ErrUnauthorized`); the type
is paused (`ErrNotPaused`); `through_date` is the first paused date or later
(`ErrInvalidResumeDate`: a resume that would release nothing fails). A
resume that fails changes nothing.

Effects (D-38, D-52): each released `VOTING` date's `next_tally_time`
becomes the latest of its current value and now + MAX(`min_voting_period_remaining`,
`extensions.resume.min`); each released `APPROVED` date's
`challenge_period_end_time` the latest of its current value and now +
MAX(`min_challenge_period_remaining`, `extensions.resume.min`). A duration
not given counts as `extensions.resume.min`; no time moves earlier. Claims
are never held up by a resume. Events: `challenge_period_extended` (cause
`resume`) for each `APPROVED` date whose end moved, then
`distributions_resumed`.

```bash
nodelabsd tx distro resume-distributions network --through-date $DATE --min-challenge-period-remaining 12h --from validator $FLAGS
nodelabsd tx distro resume-distributions network --resume-all --min-voting-period-remaining 24h --from validator $FLAGS
```

### MsgResetDistribution

Signer: a holder of `distribution.reset`. Fields: `signer`,
`distribution_type`, `date`.

Checks, in order: the type; the grant; the date exists; it is not
finalized (`ErrDistributionFinalized`) and is `STALE` (`ErrNotStale`); its
records agree with its status, a `finalized_height` of 0 and a date after
its type's `last_finalized_day` (`ErrRecordMismatch`); no
claim chunk (`ErrRecordMismatch`: a `STALE` date never has one); no open challenge
(`ErrChallengesOpen`); its round record matches and was not reset already
(`ErrRecordMismatch`). Event: `distribution_reset`.

```bash
nodelabsd tx distro reset-distribution network $DATE --from validator $FLAGS
```

### MsgClaim

Signer: anyone. **May carry a memo.** Fields: `claimer`, `items`, `skip`
(reasons to skip, default none). Each `ClaimItem` has `distribution_type`,
`date`, `index`, `recipient`, `reward_type`, `amount` (base units),
`attributes` (one value per field in the reward type's order, as text, `""`
only for an optional field with no value; or empty when the reward type has
no fields) and `proof` (the rewards-subtree aunts). The reward goes to each
leaf's `recipient`, whoever claims.

Response: `results`, one `ClaimItemResult` per item in message order
(`distribution_type`, `date`, `index`, `recipient`, `reward_type`, `amount`,
`result` and `reasons`), and `paid_total`, the total paid, a coin of the
reward denom (0 when every item was skipped). `result` is
`CLAIM_RESULT_PAID`, `CLAIM_RESULT_ALREADY_PAID` (reason
`claim.already_paid`) or `CLAIM_RESULT_INELIGIBLE` (with every reason).

A claim pays every reward it names or fails (D-180). An ineligible reward
fails the claim with `ErrClaimIneligible` unless every one of its reasons is
in `skip`; then an already paid reward (its bit set, or its date `CLOSED`)
fails it with `ErrClaimAlreadyPaid` unless `claim.already_paid` is in
`skip`. A skipped reward is not paid, not counted and emits no
`reward_claimed`. A message whose every item is skipped succeeds and mints
nothing, so a wallet that sends `claim.already_paid` in `skip` may resend a
claim whose first send it never saw confirmed.

Checks, all before any write, in this order:

1. The message: 1 to `limits.max_claims_per_msg` items (`ErrNoClaims`,
   `ErrTooManyClaims`); `skip` names only reasons this network has
   (`claim.already_paid` and those its claim check lists), each once, each at most 128 bytes (`ErrInvalidSkipReason`).
2. Each item on its own, each error starting with the item's position
   (`item 1: ` for the second): valid ids (`ErrUnknownDistributionType`,
   `ErrUnknownRewardType`) and date (`ErrInvalidDate`), a canonical recipient
   (`ErrInvalidAddress`), an amount from 1 to 2^256 − 1 (`ErrInvalidAmount`),
   at most `limits.max_proof_depth` aunts of 32 bytes (`ErrInvalidProof`),
   the type in code (`ErrUnknownDistributionType`), a recipient the leaf can
   encode; a recipient the chain can pay, one the bank module sends to
   (`ErrInvalidAddress`). No two items for the same leaf
   (`ErrDuplicateClaim`).
3. Each date: exists (`ErrDistributionNotFound`), its record under its own
   key (`ErrRecordMismatch`), `FINALIZED` or `CLOSED`
   (`ErrDistributionNotFinalized`). Then, over every date of the message,
   none is paused, whether or not its rewards are already paid
   (`ErrDistributionPaused`, naming every paused date). Then each date: its
   claims record there, matching its key, with its `claimed_reward_total`
   set (`ErrRecordMismatch`, D-222); its summary and three roots set
   (`ErrRecordMismatch`); its status matches what has been paid, a
   `FINALIZED` date with its claims record's `claimed_reward_count` at most
   R and no `closed_height` (a date fully paid stays `FINALIZED` until the
   block's EndBlock closes it), a `CLOSED` one with `claimed_reward_count`
   = R (`ErrRecordMismatch`, D-187); its round record
   matches (`ErrRecordMismatch`); pays in the chain's denom
   (`ErrWrongRewardDenom`); the SDK Tree Format version stored with its
   summary supported by this build (`ErrUnsupportedTreeFormat`; the
   network's code is not asked); it matches its approved root, once per
   date in the message: its `root` is the round's `approved_root`, its
   halves join to it, and its `summary` is the one in the approved root's
   `CandidateRoots` record (`ErrApprovedRootMismatch`); the algorithm its summary names defined by
   the code (`ErrUnsupportedAlgorithm`) and the one the code gives the date
   (`ErrWrongAlgorithm`, D-194); every index below the reward count
   (`ErrIndexOutOfRange`); each item's reward type in that algorithm's list
   for the type (`ErrUnknownRewardType`) and its attributes one per field and
   in canonical form (`ErrInvalidAttributes`). Then each item's proof
   against the rewards root, on a `CLOSED` date too (`ErrInvalidProof`). Any
   failure here fails the message whatever `skip` names.
4. Already paid: every item of a `CLOSED` date, whose chunk is not read (it
   may be pruned); else an item whose bit is set, the chunk's key fields
   matching (`ErrRecordMismatch`). Its reason is `claim.already_paid`; it is
   not checked for eligibility.
5. Eligibility of every other item: the network's
   [claim check](#the-claim-check)'s reasons, as it gives them. The check
   runs once per item, in message order; an error from it fails the
   message, and so does a reason it does not list
   (`ErrClaimCheckUnavailable`, naming the item, whatever `skip` names).
6. The sender's choice: any ineligible item with a reason not in `skip`
   fails with `ErrClaimIneligible`; then any already paid item, unless
   `claim.already_paid` is in `skip`, fails with `ErrClaimAlreadyPaid`. The
   others are skipped.
7. The totals, of the items paid only: each date's `claimed_reward_total`
   plus its paid items within its approved `reward_total`
   (`ErrClaimExceedsTotal`; the type's limits are not read) and its
   `claimed_reward_count` plus the number paid at most R
   (`ErrRecordMismatch`, D-187); once, when the message pays
   anything (T > 0), with Y the day before the block's UTC date:
   `minted_total` + T within `finalized_total` and 2^256 − 1
   (`ErrMintExceedsFinalized`); `minted_total` + T within the schedule's
   emission from the earliest type's `start_day` through Y
   (`ErrMintExceedsSchedule`); the reward coin's whole supply + T within
   the schedule's total through Y (`ErrSupplyExceedsSchedule`); a schedule the rules cannot answer
   (`ErrLimitUnavailable`); when `supply.max_supply` is above 0, the reward
   coin's whole supply + T within it (`ErrMaxSupplyExceeded`); and the
   module account has the `Minter` permission (`ErrMinterUnavailable`).

The error of `ErrClaimIneligible` or `ErrClaimAlreadyPaid` says how many of
the message's rewards stopped it and names up to 10 of them, in message
order, with their reasons, then how many more:

```
2 of 50 rewards can't be paid: network 2026-12-08 index 4117 (example.claim.not_released); network 2026-12-08 index 9 (example.claim.not_released): claim ineligible
1 of 3 rewards can't be paid: network 2026-12-08 index 60 (claim.already_paid): claim already paid
```

A claim chunk is written only if a bit in it changed. Events: one
`reward_claimed` per paid item, in message order, then `distribution_closed`
for each date closed, and `closing_blocked` for a fully paid date that a
closing check keeps `FINALIZED` (see [Closing](#closing)).

```bash
nodelabsd tx distro claim claim.json --from dev1 $FLAGS
nodelabsd tx distro claim claim.json --skip claim.already_paid --from dev1 $FLAGS
```

with `claim.json`:

```json
{"items": [{"distribution_type": "network", "date": "2026-12-08", "index": "4117",
  "recipient": "nodelabs1...", "reward_type": "network.node.lite", "amount": "1211693709",
  "attributes": [], "proof": ["3q2+7w...=", "..."]}]}
```

The claimer is the `--from` key. `--skip` lists the reasons to skip,
comma-separated or repeated, replacing the file's `skip`. A claim pays a
fee, unless the network has `fee_exemptions.self_claims` on and every item
pays the claimer: then it may be sent with no fee, one `MsgClaim` per
transaction, within the gate's limits (see
[Zero-fee claims of one's own rewards](#zero-fee-claims-of-ones-own-rewards)).

### MsgAddTrustedOperators and MsgRemoveTrustedOperators

Signer: the module authority (governance, by proposal) or a holder of
`trusted.operators.add` (to add) or `trusted.operators.remove` (to remove).
One action does not allow the other message, and the owner without a grant
is refused like any other account. Fields: `signer`, `operators`. Neither is
fee-exempt.

Checks: at least one operator (`ErrInvalidRequest`); each a canonical
address (`ErrInvalidAddress`); none listed twice (`ErrInvalidRequest`,
naming the address); the signer (`ErrUnauthorized`); then for an add, none
already a trusted operator (`ErrAlreadyTrusted`), and for a removal, each a
trusted operator (`ErrNotTrusted`). All or none. A genesis's
`trusted_operators` is held to the same address and repeat checks. The
change applies at the next tally. Events: one `trusted_operator_added` (or
`trusted_operator_removed`) per operator, in the message's order, each with
`operator` and `signer` (the authority or the grantee). They are emitted
after every operator is checked, so a message that fails emits none.

```bash
nodelabsd tx distro add-trusted-operators $(nodelabsd keys show dev0 -a --keyring-backend test) --from dev1 $FLAGS
nodelabsd tx distro remove-trusted-operators $(nodelabsd keys show dev0 -a --keyring-backend test) --from dev1 $FLAGS
```

## Queries

The module serves gRPC queries in the service `distro.v2.Query`, and REST
`GET` routes for each. Only queries have REST routes: the `Msg` service's
HTTP annotations in `tx.proto` are not registered.

- **Dates** are `YYYY-MM-DD` text in every request and response, in fields
  named `date` or ending in `_date`. A malformed one fails with
  `ErrInvalidDate`. Stored records, genesis and the store keep day numbers
  (days since 1970-01-01) in fields named `day` or ending in `_day`.
- **An address** in a request is checked first: a malformed one, or one
  with another chain's prefix, fails with `ErrInvalidAddress`.
- **A list in a request** is sent over REST by repeating the parameter, for
  example `status=DISTRIBUTION_STATUS_VOTING&status=DISTRIBUTION_STATUS_APPROVED`.
  An enum is sent over REST as its full name or its number; the command line
  takes the short name, several times: `--status voting --status approved`.
- **A value that is not set** is `null` over REST: a time that has not
  happened or does not apply (a date's `finalized_time` before it is
  finalized, `next_tally_time` once a date is no longer `VOTING`), a root a
  record does not have, a pause's `from_date` when it pauses every date,
  `max_supply` when there is none. A height that is not set is `"0"`. A
  stored record with a time missing where its state needs one is written
  to the node's log as a `record mismatch` line naming the field, and the
  date is left as it is.
- **Something that does not exist** fails with the gRPC status `NotFound`,
  a 404 over REST, or with the module's own not-found error where one
  exists (`ErrDistributionNotFound`, `ErrChallengeNotFound`,
  `ErrVotingAgentNotFound`, `ErrAlgorithmNotFound`), each with the gRPC
  code `NotFound`.
- **Pages.** A query that takes `pagination` returns 100 entries unless
  `pagination.limit` says otherwise; send the answer's `next_key` back as
  `pagination.key` for the next page. The CLI takes `--page-limit`,
  `--page-key`, `--page-offset`, `--page-count-total` and `--page-reverse`.
  A list is counted (`pagination.total`) only when the request sets
  `count_total`, which reads every entry; otherwise `total` is 0, with a
  limit or without one.
- **The largest page** is 1,000 entries, unless the node's operator has
  changed it (`distro.queries.max-page-size`, see
  [Node options](#node-options)). Asking for more fails with
  `ErrPageTooLarge`, and the error gives that node's maximum; the answer is
  never cut short instead. Every node allows at least 100, so to work with
  any node, either ask for 100 or fewer, or ask again with the maximum the
  error gives. Every paged query checks this first, before it reads
  anything, the grant queries included.
- **Queries a node may not answer.** `TallyPreview`, `ChallengeSupport`,
  `ModuleAudit` and `DistributionAudit` are off by default (see [Node options](#node-options)): a node
  that has not turned one on fails it with `ErrQueryDisabled`, which names
  the option, before reading anything. Each of them, and `VoteSummary`,
  stops when the caller gives up (the gRPC status `Canceled` or
  `DeadlineExceeded`) or when the node's query gas limit is reached
  (`ErrOutOfGas`, as the SDK gives it), and then gives no answer at all
  rather than part of one.
- **Every request is needed**: a nil request is refused.

| Query | CLI | REST (GET) |
|---|---|---|
| `Params` | `params` | `/nodelabs/distro/params` |
| `Config` | `config` | `/nodelabs/distro/config` |
| `TrustedOperators` | `trusted-operators` | `/nodelabs/distro/trusted_operators` |
| `Actions` | `actions` | `/nodelabs/distro/actions` |
| `Grants` | `grants` | `/nodelabs/distro/grants` |
| `GranteeGrants` | `grantee-grants [grantee]` | `/nodelabs/distro/grants/{grantee}` |
| `Allocations` | `allocations [date]` | `/nodelabs/distro/allocations/{date}` |
| `Totals` | `totals` | `/nodelabs/distro/totals` |
| `DistributionTypes` | `distribution-types` | `/nodelabs/distro/distribution_types` |
| `DistributionType` | `distribution-type [id]` | `/nodelabs/distro/distribution_types/{id}` |
| `Algorithms` | `algorithms` | `/nodelabs/distro/algorithms` |
| `Algorithm` | `algorithm [number]` | `/nodelabs/distro/algorithms/{number}` |
| `TreeFormats` | `tree-formats` | `/nodelabs/distro/tree_formats` |
| `Snapshots` | `snapshots --from-date --to-date` | `/nodelabs/distro/snapshots` |
| `Snapshot` | `snapshot [date]` | `/nodelabs/distro/snapshots/{date}` |
| `Distributions` | `distributions --distribution-type --status --from-date --to-date` | `/nodelabs/distro/distributions` |
| `Distribution` | `distribution [distribution-type] [date]` | `/nodelabs/distro/distributions/{distribution_type}/{date}` |
| `UnfinalizedDistributions` | `unfinalized-distributions --distribution-type` | `/nodelabs/distro/unfinalized_distributions` |
| `FinalizationPreview` | `finalization-preview [distribution-type] [date]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/finalization_preview` |
| `DistributionRounds` | `distribution-rounds [distribution-type] [date]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/rounds` |
| `DistributionRound` | `distribution-round [distribution-type] [date] [round]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/rounds/{round}` |
| `ClaimedRewards` | `claimed-rewards [distribution-type] [date]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/claimed_rewards` |
| `VotingAgents` | `voting-agents [operator]` | `/nodelabs/distro/operators/{operator}/voting_agents` |
| `VotingAgent` | `voting-agent [agent]` | `/nodelabs/distro/voting_agents/{agent}` |
| `Votes` | `votes [distribution-type] [date] [round]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/rounds/{round}/votes` |
| `Vote` | `vote [distribution-type] [date] [round] [operator]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/rounds/{round}/votes/{operator}` |
| `VoteSummary` | `vote-summary [distribution-type] [date] [round]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/rounds/{round}/vote_summary` |
| `VoteAllowance` | `vote-allowance [distribution-type] [date] [agent]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/vote_allowance/{agent}` |
| `CandidateRoots` | `candidate-roots [distribution-type] [date] [round]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/rounds/{round}/candidate_roots` |
| `Tally` | `tally [distribution-type] [date] [round]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/rounds/{round}/tally` |
| `RootTallies` | `root-tallies [distribution-type] [date] [round]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/rounds/{round}/root_tallies` |
| `TallyPreview` | `tally-preview [distribution-type] [date]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/tally_preview` |
| `Challenges` | `challenges [distribution-type] [date] --status` | `/nodelabs/distro/distributions/{distribution_type}/{date}/challenges` |
| `Challenge` | `challenge [challenge-id]` | `/nodelabs/distro/challenges/{challenge_id}` |
| `ChallengeSupporters` | `challenge-supporters [challenge-id]` | `/nodelabs/distro/challenges/{challenge_id}/supporters` |
| `ChallengeSupport` | `challenge-support [challenge-id]` | `/nodelabs/distro/challenges/{challenge_id}/support` |
| `ModuleAudit` | `module-audit` | `/nodelabs/distro/audit` |
| `DistributionAudit` | `distribution-audit [distribution-type] [date]` | `/nodelabs/distro/distributions/{distribution_type}/{date}/audit` |

Each answer about a stored record is a view of it: every field of the
record, in its order, with each day turned into a date
(`DistributionTypeView`, `DistributionTypePauseView`, `AlgorithmView`,
`TreeFormatView`, `SnapshotView`, `DistributionRoundView`, `VoteView`,
`TallyView`, `RootTallyView`, `ChallengeView`). A list of a round's records
(`votes`, `candidate-roots`, `root-tallies`) and `challenge-supporters` give
the type, date and round once at the top, and each entry without them
(`VoteItem`, `CandidateRootItem`, `RootTallyItem`,
`ChallengeSupporterItem`).

`--status` takes `waiting`, `voting`, `approved`, `stale`, `finalized` and
`closed` for distributions, and `open`, `under-review`, `upheld`,
`rejected` and `closed` for challenges, once for each status wanted. A
status of 0 (`UNSPECIFIED`), or a number that is no status, is an invalid
request.

**Configuration and access.** `trusted-operators` lists every trusted
operator in address order, in one answer. `actions` lists every action the
owner can grant, the module's own and then the network's, each as an `id`.
`grantee-grants` lists one address's grants.

**Emission and supply.** `allocations` reads the network's limit rules now
for a date: the algorithm the code gives the date, `limit` (the most every
type together can pay, `AllocationForDay`) and each type's allocation, in
id order. It fails whole with `ErrLimitUnavailable` when the schedule or any
type's rule fails; nothing is returned in part. Limits the network applies
in its summary check are not included. `totals` returns `start_date` (the
earliest type's first date), `through_date` (yesterday), `minted_total`,
`finalized_total`, `mint_limit` (the schedule's total from `start_date`
through `through_date`, which `minted_total` may not pass; 0 when
`through_date` is before `start_date`), `supply`, `supply_limit` (the
schedule's total through `through_date`; the supply check is always on) and
`max_supply` when `supply.max_supply` is above 0. When the schedule cannot
be read it fails with `ErrLimitUnavailable`, as a claim that pays then
does.

**Distribution types, algorithms and tree formats.** `distribution-type`
and `distribution-types` give each type as `id`, `last_finalized_date` (a
type the module has not started yet has the day before its first date) and
`pause` (`null` when the type is not paused; `from_date` is `null` when
every date is paused). The dates a type covers come from the algorithms that
list it. `algorithms` lists every algorithm in the running code, in number
order: its effective date, the distribution types it lists and their reward
types with their attribute fields; `algorithm` returns one, and fails with
`ErrAlgorithmNotFound` for a number the code does not define, 0 included.
`tree-formats` lists the SDK Tree Format versions in the app's code, each
with the date it takes effect (see [Tree formats](#tree-formats)).

**Snapshots.** `snapshot` returns a date's snapshot height (`NotFound` when
none is recorded). `snapshots` lists them in date
order, from `--from-date` through `--to-date` when given (`from_date` after
`to_date` is `ErrInvalidDate`); dates outside the range are not read.

**Distributions.** `distribution` returns a `DistributionView`: every field
of the record, `paused` (worked out from its type's pause) and what is
claimed (`claimed_reward_count`, `claimed_reward_total`). `distributions`
gives the same view for each, of one type or of each type in id order, from
`--from-date` through `--to-date`, so dates outside the range are not read;
the answer is in (type, date) order. Its checks run in order: an unknown
`--distribution-type` (`ErrUnknownDistributionType`), a bad status, then
`from_date` after `to_date` (`ErrInvalidDate`). It pages over the
distributions it selects: `--page-key` is the `next_key` of the last page (a
key from one type continues into the next); `--page-limit` defaults to 100;
`--page-count-total` counts every distribution selected, with no key; `--page-offset` skips that many
selected ones, and not with a key; `--page-reverse` walks in descending
(type, date) order.

`unfinalized-distributions` lists, flat and in (type, date) order, every
distribution after its type's last finalized date, of one type with
`--distribution-type` (`ErrUnknownDistributionType` for a type no algorithm
lists): its `distribution_type`, `date`, `status`, `snapshot_height`,
`round`, when the round opened (`round_opened_height`, `round_opened_time`,
from the round's record), `paused`, `next_tally_time`, `root` (only while
`APPROVED`) and `challenge_period_end_time`. It pages by key and limit
(default 100, at most the node's largest page); `offset` and `reverse` are
refused.

`distribution-rounds` lists a date's round records in round order;
`distribution-round` returns one. A round of 0 is an invalid request, and a
round above the date's current one, or one with no record, is `NotFound`.

`claimed-rewards` prints the date's `status`, `reward_count`,
`claimed_reward_count` and `claimed_indexes`, every claimed reward's index,
ascending, worked out from the query's `bits`: see
[ClaimedRewards](#claimedrewards).

**Voting.** `voting-agent` returns an agent's record
(`ErrVotingAgentNotFound` when it is not one); `voting-agents` lists every
voting agent of an operator, with no paging (an operator has at most
`voting.agents.max_per_operator`).

`votes`, `vote`, `candidate-roots`, `tally` and `root-tallies` need the
round, the argument after the date. Round 0 is an invalid request, and a
round above the date's current one is `NotFound`. `vote` returns the
operator's vote in that round as a `VoteView`. `votes` lists the round's
votes in operator order. `candidate-roots` lists the roots voted for in the
round, each with its summary. `tally` returns the round's latest `Tally`
and the approved root's totals; `root-tallies` each root's vote count and
weights at that tally. A vote of the current round counts at the next tally
whatever happened to its agent since (D-221), but only a `VOTING` date is
tallied. A vote record does not carry an algorithm: a vote's algorithm is in
its root's distribution summary, in the candidate root.

`vote-summary` gives who voted for what in a round: each root with at
least one vote, its `vote_count` and its `operators` in address order,
roots by `vote_count`, highest first, then by root. It has every
operator's current vote in the round, votes with no weight in any enabled
group included, so the root with the most votes is not always the one with
the most weight (`root-tallies` has the weights). It returns the whole
round at once, with no pages: each operator has at most one vote in a
round. It is not the distribution's summary, which `candidate-roots` gives.

`tally-preview` gives what a `VOTING` distribution's tally would find if it
ran now, in its current round: the same calculation as a real tally, with
the round's current votes and everyone's current weights, on a copy of the
state that is thrown away, so nothing is saved, approved or emitted, and
no metric moves. It returns the `height` it read, the `round`, the
`voter_groups` with their eligible totals now, `passing_root` (the root
that meets every enabled group and passes every check; `null` if none),
`blocked_root` and `blocked_reasons` (a tally's reasons), and
`root_tallies`, by `vote_count`, highest first, then by root. A passing
root is not approved yet: the real tally may still be waiting for the
voting period to end, for an earlier date, for the time between approvals
or for a pause to be lifted, and votes and weights can change before it
runs. A distribution that is not `VOTING` fails with
`ErrDistributionNotVoting`; read its real result with `tally`.

**It's off by default.** It reads every vote in the round and each voter's
weights, and every license holder if the license group is enabled. A
node's operator turns it on in that node's `app.toml`, with
`distro.queries.tally-preview = true`. Leave it off on a public node, where
anyone could send it again and again. It never affects the chain or other
nodes.

Once pruning of a date's votes has started, `vote`, `votes` and
`vote-summary` fail with `ErrRecordsPruned` (a gRPC `NotFound`): the
votes of a finalized date are pruned a few at a block, so what is left says
nothing about who voted. A finalized date that pruning has not reached
answers from its votes. No query reads vote counters once they can be
pruned: `vote-allowance` answers only while a date is `VOTING`.

`vote-allowance` gives the `distribution_type`, `date`, current `round`,
`agent`, its `operator`, `vote_count` (the votes the agent has used in the
round) and `vote_limit` (`voting.agents.max_votes_per_round`). Its checks
run in order: the address, the distribution (`ErrDistributionNotFound`), the
voting agent (`ErrVotingAgentNotFound`), whether the node is active under
its operator (`ErrNodeNotActive`), and whether the date is `VOTING`
(`ErrDistributionNotVoting`).

**Challenges.** `challenge` returns a `ChallengeView`, with the challenge's
own `summary` after its `bond` and its `evidence` entries in the order they
were added (none when it was filed without evidence and nothing was added
since). `challenges` lists a
date's challenges in id order, filtered by `--status` when given.
`challenge-supporters` lists who supports a challenge, in address order,
with when each supported it; it gives the challenge's `distribution_type`,
`date`, `round` and `challenge_id` once at the top, even when no one
supports it.

`challenge-support` gives how much weight supports an `OPEN` or
`UNDER_REVIEW` challenge now, in each voter group (`license_weight`,
`validator_weight`, `stakeholder_weight`, `trusted_operator_weight`), with
`supporter_count`, the supporters with weight in an enabled group, and the
`height` it was read at. Each weight is read from current state as a tally
reads it, so stake or a license moved to another supporter is counted once;
a disabled group's weight is 0. A resolved challenge fails with
`ErrChallengeResolved`: for the last block before it was resolved, ask a
node that has the query on and still has that block's state.

**It's off by default.** It reads the weights of every supporter, and
there's no limit on how many there can be. A node's operator turns it on in
that node's `app.toml`, with `distro.queries.challenge-support = true`.
Leave it off on a public node, where anyone could send it again and again.
It never affects the chain or other nodes.

**FinalizationPreview.** `finalization-preview` gives what would stop an
`APPROVED` distribution from being finalized if it were checked now: the
checks finalization itself makes (see [Finalization](#finalization)), with
every check that can be made, and nothing saved, emitted or logged; it does
not change `finalization_blocked`. It returns the `height`,
`distribution_type`, `date`, `round` and `problems`, one for each reason in
the order `finalization_blocked` gives them, each a `reason` and a `detail`
that explains it (the amounts compared, the record that is wrong, or an
error's message): the same detail the node's log line gives when the block
finds it. A summary the network's check refuses gives one problem for each
reason the check gave, the network's own reason as `reason` and `the
network's summary check refused the summary: ` and the reason as `detail`.
An empty list means every check passes, not that the date is due:
its challenge period, its open challenges, a pause and the time since the
previous finalization are left out, and so is the check of its challenges
themselves while its `open_challenge_count` is above 0. It fails with
`ErrDistributionNotFound` when there is no distribution, and with
`ErrDistributionNotApproved`, giving the status, when it is not `APPROVED`.
It is always on.

**ModuleAudit.** `module-audit` runs the same audit an upgrade runs last
(see [Upgrade helpers](#upgrade-helpers)) on the state at the query's
height, changes nothing, and returns the `height`, `problem_count` and the
first 100 `problems`, each a `code` and a `detail`, sorted by code and then
detail. A clean result means the records agree with each other: it cannot
tell whether rewards were calculated correctly. Finding problems is not a
failure. To check an earlier state, send the `x-cosmos-block-height` header
to a node that still has that height. It fails, with no list, if it is
stopped before it finishes, so an answer always covers everything. Its REST
path is still `/nodelabs/distro/audit`.

**It's off by default.** It reads everything, so it can take a long time
and slow the node that answers it. A node's operator turns it on in that
node's `app.toml`, with `distro.queries.module-audit = true`. Leave it off
on a public node, where anyone could send it again and again. It never
affects the chain or other nodes.

**DistributionAudit.** `distribution-audit` checks everything stored for
one distribution: its rounds, candidate roots, votes, vote counters,
tallies, root tallies, challenges (through `ChallengesByDistribution`),
claims record, claim chunks, pruning record and its place in
`ClaimChunksToPrune`. Its checks are the module audit's for that
distribution, written once and shared; it leaves out those that need more
than one distribution or record kind beyond it (the order of a type's
dates, the type's finalized run, the module totals, a challenge missing
from the index, the bonds held). It returns the `height`,
`distribution_type`, `date`, `problem_count`, the first 100 `problems`
sorted as `ModuleAudit`'s, `record_counts` (how many rounds, candidate
roots, votes, vote counters, tallies, root tallies, challenges and claim
chunks are stored under its type and date now, counted for each request)
and `pruning` (its `DistributionPruning` record's `votes`, `vote_counters`
and `claim_chunks`, unchanged, each null until pruning that kind starts).
It fails with `ErrDistributionNotFound` when there is no distribution, and
stops as `ModuleAudit` does.

**It's off by default.** It reads all of a distribution's votes, vote
counters and claim chunks each time. A node's operator turns it on in that
node's `app.toml`, with `distro.queries.distribution-audit = true`. Leave
it off on a public node, where anyone could send it again and again. It
never affects the chain or other nodes.

```bash
nodelabsd query distro distributions --distribution-type network --status voting --status approved
nodelabsd query distro distribution network $DATE
nodelabsd query distro root-tallies network $DATE 1
nodelabsd query distro distributions --from-date $DATE --page-limit 500
nodelabsd query distro claimed-rewards network $DATE
nodelabsd query distro challenges network $DATE --status open --status under-review
curl -s http://localhost:1317/nodelabs/distro/distributions/network/$DATE/claimed_rewards
curl -s "http://localhost:1317/nodelabs/distro/distributions?status=DISTRIBUTION_STATUS_FINALIZED&status=DISTRIBUTION_STATUS_CLOSED"
```

## Events

The module emits 32 events, all plain Cosmos SDK events: a name and a list
of text attributes. Each is emitted with every one of its attributes, in the
order the tables below give them; a value that is empty means "none". An
event is emitted with the change it reports, in the same block, and a
message that fails emits none. No event is emitted about algorithms: they
are code, checked when the keeper is built and at start-up (see
[Start-up checks](#start-up-checks)).

Every event about a distribution starts with `distribution_type`, `date`
(`YYYY-MM-DD`) and `round` (*distribution* below), except `reward_claimed`,
which has no `round`: a reward belongs to the distribution, not to one of
its rounds, and the round cannot change once rewards can be claimed. An
event that changes a distribution's status has the new one right after
`round`, as `status`, under its full name (`DISTRIBUTION_STATUS_VOTING`),
as stored. Every challenge event starts with `challenge_id`,
`distribution_type`, `date` and `round` (*challenge* below). Dates are
`YYYY-MM-DD`, times RFC 3339 in UTC, roots 64 lowercase hex digits, and a
coin is the amount in base units followed by its denomination
(`5000000000000000000000acoin`).

**From the block step** (the module's own work, with the block, never with
a transaction):

| Event | Attributes | When |
|---|---|---|
| `snapshot_recorded` | `date`, `snapshot_height` | A date's snapshot height is recorded. |
| `distribution_created` | distribution, `status` (`WAITING`) | A distribution is created, after its date ends (round 0). |
| `distribution_opened` | distribution, `status` (`VOTING`), `next_tally_time` | Voting opens, in its first round or after a reset. |
| `distribution_tallied` | distribution, `approved`, `approved_root`, `blocked_root`, `blocked_reasons`, `next_tally_time` | Every tally, approved or not. `approved_root` is the approved root, empty when none was; `next_tally_time` is empty when one was. `blocked_root` is the root that met every enabled group's threshold but was not approved, and `blocked_reasons` why, separated by commas, as in the round's `Tally`: each once and in the order of the checks, `wrong_snapshot_height`, `wrong_tree_format`, `wrong_algorithm`, `allocation_exceeded` or `limit_unavailable` (the limit rules failed), then the reasons the network's summary check gave, in its order (each starts with the network's name and a dot), or `summary_check_unavailable` (the check failed). `candidate_root_mismatch` is given alone when the root's `CandidateRoots` record does not match its votes, and `invalid_voter_groups` alone, with no blocked root, when the groups break the voter-group rule. The weights and votes behind it are in the round's `Tally` and `RootTallies`, read at the event's height (`tally`, `root-tallies`). |
| `distribution_approved` | distribution, `status` (`APPROVED`), `root`, `summary_root`, `rewards_root`, `reward_count`, `reward_total`, `challenge_period_end_time` | A tally approves a root; `distribution_tallied` comes first, for the same tally. |
| `distribution_finalized` | distribution, `status` (`FINALIZED`), `reward_count`, `reward_total` | A distribution is finalized, which opens its claims. |
| `finalization_blocked` | distribution, `reasons`, `root`, `summary_root`, `rewards_root`, `reward_count`, `reward_total` | A due distribution fails a check at finalization. It stays `APPROVED` and is checked again in later blocks, but the event is not repeated while it stays blocked. `root` is the round's approved root; `reward_count` and `reward_total` are empty when it has no summary. `reasons` lists, separated by commas, each once and in the order of the checks, exactly as `FinalizationPreview` gives them: `record_mismatch` (the date's records disagree with its status, it has no `challenge_period_end_time`, the date before it is missing, under another key, not finalized or without a `finalized_time`, its round record is missing or under another key, every other check passed and `open_challenge_count` is 0 but a challenge on the date is still `OPEN` or `UNDER_REVIEW`, or every other check passed but the date already has a claims record or a claim chunk, D-222), `approved_root_mismatch` (its `root`, the join of its halves, or its `summary` does not match the round's approved root and its `CandidateRoots` record, or it has no summary), `wrong_algorithm` (the approved summary names an algorithm the code does not define or does not give for the date, D-194), `allocation_exceeded`, the reasons the network's summary check gave for the approved summary (each the network's own, in its order), `limit_unavailable` (the limit rules failed, or the date's or another type's allocation could not be read), `summary_check_unavailable` (the summary check failed), `daily_allocation_exceeded` (the date's allocations, or its approved, finalized and closed totals, together over its `AllocationForDay`; a sum that would not fit in 256 bits counts as over), and `finalized_total_overflow` (the module's finalized total with the date's reward_total added would not fit in 256 bits; the date is blocked, never wrapped). What explains each reason (the amounts compared, the record and fields that are wrong, the error of the network's code) is in the node's `distribution blocked` line and in `FinalizationPreview`'s `detail`, never in the event. |
| `distribution_closed` | distribution, `status` (`CLOSED`), `reward_count`, `reward_total`, `claimed_reward_count`, `claimed_reward_total` | A distribution closes: at the end of the block of its last claim, or in the block that finalizes it when it has no rewards (D-222), then with counts `0` and totals `0` and the denomination. |
| `closing_blocked` | distribution, `reasons`, `reward_count`, `reward_total`, `claimed_reward_count`, `claimed_reward_total` | Every reward is claimed but a closing check fails; it stays `FINALIZED`, its chunks are kept, and it is not tried again. `reasons` lists, separated by commas and each once, `record_mismatch` (the date is not `FINALIZED`, its claims record is missing, its `claimed_reward_count` is not its `reward_count`, or its claim chunks do not hold exactly its paid rewards), `approved_root_mismatch` and `claimed_total_mismatch`. A count or total that could not be read is empty, never `0`: `reward_count` and `reward_total` with no summary, `claimed_reward_count` and `claimed_reward_total` with no claims record of the date. Never expected. |

`reward_total` is the summary's, with the summary's `reward_denom`;
`claimed_reward_total` is in the same denomination (the chain's reward
denomination when the distribution has no summary, which only
`closing_blocked` can meet).

**From messages** (with the transaction, or with the block in which a
governance proposal that sends the message passes):

| Event | Attributes | Message |
|---|---|---|
| `params_updated` | `signer` | `MsgUpdateParams`, on every success, even when no value changed. It lists no values: read them with the `params` query. |
| `trusted_operator_added` | `operator`, `signer` (the authority or the holder of `trusted.operators.add`) | `MsgAddTrustedOperators`, one per operator, in the message's order |
| `trusted_operator_removed` | `operator`, `signer` (the authority or the holder of `trusted.operators.remove`) | `MsgRemoveTrustedOperators`, one per operator, in the message's order |
| `transfer_ownership` | `module`, `owner` | `MsgTransferOwnership`, `MsgSetOwner` |
| `grant_access` | `module`, `grantee`, `actions`, `scopes` (empty) | `MsgGrantAccess` |
| `revoke_access` | `module`, `grantee`, `actions`, `scopes` (the pairs removed, positionally paired, each scope empty since every action is module-wide; none emitted when nothing was removed) | `MsgRevokeAccess`, `MsgRenounceAccess`; `MsgClearAccess` emits one per account |
| `voting_agent_authorized` / `voting_agent_revoked` | `operator`, `agent` | authorize / revoke |
| `vote_recorded` | distribution, `operator`, `agent`, `root` | `MsgVote`, the operator's first vote in the round or one replacing its earlier vote, also with another snapshot height. It does not say whether it replaced one: the operator's latest `vote_recorded` in the round is its vote. The summary is in the root's `candidate-roots` record and the implementation in the stored vote (`votes`). |
| `challenge_filed` | challenge, `challenger`, `bond`, `summary` (the challenge's own, in the challenger's words) | file |
| `challenge_evidence_added` | challenge, `challenger`, `evidence_index`, `evidence_summary`, `evidence_uri` (empty when the entry has no link) | add evidence; file with evidence (index 0, after `challenge_filed` and `challenge_supported`) |
| `challenge_supported` | challenge, `supporter` | file (for the challenger), support |
| `challenge_support_withdrawn` | challenge, `supporter` | withdraw support |
| `challenge_under_review` | challenge, `signer` | review |
| `challenge_upheld` | challenge, `signer`, `returned_amount` (the whole bond), `resolution_summary`, `resolution_uri` | uphold |
| `challenge_rejected` | challenge, `signer`, `slashed_amount` (the coin moved, `0` and the bond's denomination when nothing was), `slash_destination`, `slash_recipient`, `returned_amount`, `resolution_summary`, `resolution_uri` | reject |
| `challenge_closed` | challenge, `signer`, `returned_amount` (the whole bond), `resolution_summary`, `resolution_uri` | close |
| `distribution_marked_stale` | distribution, `status` (`STALE`), `challenge_id` | uphold, one per date made `STALE`, in date order, after `challenge_upheld` |
| `challenge_period_extended` | distribution, `cause` (`extension`, `rejection`, `close`, `resume`), `challenge_id`, `signer`, `challenge_period_end_time` | extend, reject, close, resume; only when the end moved |
| `distributions_paused` | `distribution_type`, `from_date` (empty: every date), `signer` | A pause that starts or moves; a pause that changes nothing emits none |
| `distributions_resumed` | `distribution_type`, `through_date` (empty with `resume_all`), `resume_all`, `signer` | resume |
| `distribution_reset` | distribution, `status` (`WAITING`), `signer` | reset; the ended round's record keeps its approved root |
| `reward_claimed` | `distribution_type`, `date` (no `round`), `index`, `recipient`, `reward_type`, `amount` (a coin), `attributes`, `claimer` | `MsgClaim`, one per paid item; a skipped item emits none |

`resolution_summary` and `resolution_uri` are the ruling's explanation and
its `ipfs://` link, each empty when the ruling gives none.
`slash_destination` is the destination's name, empty when nothing is
slashed; `slash_recipient` is the receiving address for
`SLASH_DESTINATION_RECIPIENT`, else empty. `challenge_period_extended` is
emitted only for an `APPROVED` date, the only status with a challenge period
end that moves; a ruling on a `VOTING` or `STALE` date moves no time.
`attributes` gives the reward's attributes as `name=value`, separated by
commas, in the order the distribution's algorithm lists the reward type's
attribute fields, each value as the claim gives it; an optional attribute
with no value is left out, so it is empty for a reward with none. No
attribute name or value holds a comma or an equals sign.

**What emits no event.** Counters (the allowance, daily changes) and pruning
emit none, except that kept claim chunks are written to the node's log. A
step skipped because of a stored record emits none either: it is written to
the node's log (see [The node's log](#the-nodes-log)). Genesis and software
upgrades emit none for what they set (D-79): a new type's state record, a
type's first date moved in code, and snapshots seeded or corrected are
written with no event. So read these queries once to start with, at the
chain's first block, and again at or after the height of each software
upgrade, from a node that runs the new release. The list comes from the
design's Event reference, which names what to read after genesis or an
upgrade:

| Query | What may have changed |
|---|---|
| `algorithms` | The algorithms, the distribution types they list, each type's first date, and its reward types |
| `distribution-types` | New types, and `last_finalized_date` for a type whose first date moved |
| `tree-formats` | The tree format version for each date |
| `config` | The config values, such as the voter groups and their thresholds |
| `params` | The parameters |
| `allocations` | The emission limits |
| `snapshots` | Heights added for past dates, and heights corrected |
| `actions` | The network's own actions |
| `trusted-operators`, `grants` | Set at genesis, or by the upgrade that adds the module |

`algorithms`, `tree-formats`, `config`, `allocations` and `actions` come
from the node's code, whatever height is asked. The SDK's upgrade module
emits no event either: its `current-plan` query gives a planned upgrade's
name and height, and `applied-plan` confirms that it ran. A chain started
from another chain's exported state can also have distributions, votes,
voting agents and challenges from the start: read those as well.

### The node's log

The module writes two kinds of line to the node's log, each as an error,
through the module's logger (`module=x/distro`). A line never affects a
block: it reads nothing from the store, and the same block writes the same
lines on every node that logs it.

**`distribution blocked`**, once each time a distribution is blocked: at
each tally that gives a blocked reason, when `finalization_blocked` is
emitted (so not again in every block), and when `closing_blocked` is
emitted. Its fields are `step` (`tally`, `finalization` or `closing`),
`distribution_type`, `date`, `round`, `reasons` (every reason, separated by
commas, as on the event; a summary the network's check refuses gives each
of the network's reasons, not `summary_check`) and `detail`, which explains
them, separated by `; `: the amounts compared for a total over its limit (with the reward
denom), the record and the fields that are wrong for a stored record, and
the error's message, or that it panicked, for the limit rules or the
summary check. At a tally the detail starts with `blocked_root` and the
root, when there is one. For finalization it is the `detail` of every
problem `FinalizationPreview` gives, in order. For example:

```
ERR distribution blocked module=x/distro step=finalization distribution_type=network date=2027-01-04 round=1 reasons=allocation_exceeded detail="reward_total 5000000000000000000000acoin is over the type's allocation, 4900000000000000000000acoin"
```

**`record mismatch`**, when a stored record that is missing or wrong makes
the module skip a step: creating, opening or tallying a distribution (in
every block, until the record is corrected), counting a vote (at each tally
that skips it), and pruning a closed distribution's claim chunks (once,
since it is not tried again). Its fields are `step` (`creation`,
`opening`, `tally`, `finalization` for a distribution under another key
that the finalize walk reads, or `pruning`), `distribution_type`, `date`
and `round` of the distribution that was skipped or whose tally skipped
the vote, then `record` (its kind: `distribution`, `distribution_type`,
`distribution_claims`, `round`, `vote` and so on), `key` (the key it is
stored under, such as `network/2027-01-04/1/cosmos1...` for a vote) and
`fields` (the fields that are wrong, separated by commas, or `missing` or
`already_exists`). For example:

```
ERR record mismatch module=x/distro step=tally distribution_type=network date=2027-01-04 round=1 record=vote key=network/2027-01-04/1/cosmos1... fields=operator
```

`distro_record_mismatch` counts these lines, but those of pruning, which
`distro_claim_chunks_kept` counts. A candidate root that does not match its
votes writes no line of its own: the tally's `distribution blocked` line
gives `candidate_root_mismatch`, and `distro_record_mismatch` counts it with
the record `candidate_root`.

## Metrics

The module records Prometheus metrics through the Cosmos SDK's telemetry
package. They show the block step's progress per distribution type, every
message's result, and the failures the module logs or reports and carries on
from, so an operator can alert on them. The events and queries stay the exact
record.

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
computes the same blocks as one with them off. Everything is recorded only in a block's execution (`FinalizeBlock`), never in `CheckTx`, gas simulation or a query, so a transaction is counted once. The block step's metrics follow the same rule. With optimistic execution on, a block that is executed and then thrown away can be counted as well. Labels only take
values from fixed sets defined in code (message names, results, error
codespaces and codes, type IDs, statuses, reasons); never an address, a date,
a height, a root, an ID, an amount or free text. Amounts are approximate:
they are base units held as 32-bit floats, good for trends and alerts; use
the module's queries for exact figures.

A message counted `ok` can still be undone: when a later message in the same
transaction fails, the whole transaction is reverted, but the count stays.
Compare with the transaction's result when that matters.

### The metrics

Names are as Prometheus shows them. `distribution_type` is a type ID from the
network's code.

**Messages**

| Name | Type | Labels | Meaning |
|---|---|---|---|
| `distro_msg` | counter | `msg`, `result`, `codespace`, `code` | One per message the module handled. `msg` is the handler's name (`AddChallengeEvidence`, `AddTrustedOperators`, `AuthorizeVotingAgent`, `Claim`, `ClearAccess`, `CloseChallenge`, `ExtendChallengePeriod`, `FileChallenge`, `GrantAccess`, `PauseDistributions`, `RejectChallenge`, `RemoveTrustedOperators`, `RenounceAccess`, `ResetDistribution`, `ResumeDistributions`, `ReviewChallenge`, `RevokeAccess`, `RevokeVotingAgent`, `SetOwner`, `SupportChallenge`, `TransferOwnership`, `UpdateParams`, `UpholdChallenge`, `Vote`). `result` is `ok`, `error` or `panic` (the handler panicked, usually out of gas). `codespace` and `code` are the error's (`""` and `0` when `ok`; an error the SDK does not know is codespace `undefined`, code `1`). |
| `distro_msg_duration` | summary | `msg` | How long each handler took, in milliseconds. |
| `distro_vote_accepted` | counter | `distribution_type` | Votes accepted. |
| `distro_vote_snapshot_mismatch` | counter | `distribution_type` | Votes accepted whose snapshot height is not the date's. No event says so: the root's stored summary states the height. |
| `distro_claim_rewards_paid` | counter | `distribution_type` | Rewards paid by claims. |
| `distro_claim_amount_paid` | counter | `distribution_type` | Amount paid by claims, in base units of the reward denom (approximate). |
| `distro_claim_rewards_skipped` | counter | `distribution_type`, `reason` | Rewards a successful claim did not pay, by reason (`claim.already_paid` or a reason the network's claim check lists). A reward skipped for two reasons counts under each. |
| `distro_challenge_filed` | counter | `distribution_type` | Challenges filed. |
| `distro_challenge_resolved` | counter | `distribution_type`, `outcome` | Rulings: `outcome` is `upheld`, `rejected` or `closed`. |
| `distro_challenge_bond_slashed` | counter | `distribution_type` | Bond amount slashed by rulings, in base units (approximate). |
| `distro_distribution_reset` | counter | `distribution_type` | Dates reset by `MsgResetDistribution`. |

**The block step: gauges, set for every distribution type in every block**

| Name | Type | Labels | Meaning |
|---|---|---|---|
| `begin_blocker` | summary | `module` (`distro`) | How long the module's block step took, in milliseconds, as the SDK's own modules report theirs. |
| `end_blocker` | summary | `module` (`distro`) | How long the module's end-of-block step (closing) took, in milliseconds. |
| `distro_last_finalized_day` | gauge | `distribution_type` | The type's last finalized day, as days since 1970-01-01 (0 before the first). |
| `distro_days_behind` | gauge | `distribution_type` | Days from the type's last finalized day to the last day that has ended (yesterday, or the type's end day), 0 when none. It rises by one a day while dates wait out voting and the challenge period; a steady rise beyond that means finalization has stalled. |
| `distro_type_paused` | gauge | `distribution_type` | 1 while the type has a pause, else 0. |
| `distro_first_open_status` | gauge | `distribution_type`, `status` | The status of the type's first date after its last finalized one: 1 for that status and 0 for the others. `status` is `WAITING`, `VOTING`, `APPROVED`, `STALE` or `NONE` (no such date read in this block). |
| `distro_first_open_round` | gauge | `distribution_type` | That date's round (0 for none). |
| `distro_first_open_finalization_blocked` | gauge | `distribution_type` | 1 when that date is blocked at finalization, else 0. |

**The block step: counters**

| Name | Type | Labels | Meaning |
|---|---|---|---|
| `distro_snapshot_recorded` | counter | none | Snapshots recorded (one per day). |
| `distro_distribution_created` | counter | `distribution_type` | Dates created. |
| `distro_distribution_opened` | counter | `distribution_type` | Dates opened for voting in a new round. |
| `distro_tally_run` | counter | `distribution_type`, `result` | Tallies. `result` is `approved`; `no_root` when no root has enough support yet; or the first that applied of these, which keep their earlier names, not the tally's blocked reasons: `voter_groups_invalid` (`invalid_voter_groups`), `candidate_root_mismatch`, `snapshot_mismatch` (`wrong_snapshot_height`), `tree_format_mismatch` (`wrong_tree_format`), `algorithm_mismatch` (`wrong_algorithm`), `over_allocation` (`allocation_exceeded`), `summary_check` (the network's summary check gave a reason), `limits_unavailable` (`limit_unavailable` or `summary_check_unavailable`). |
| `distro_distribution_finalized` | counter | `distribution_type` | Dates finalized. |
| `distro_distribution_closed` | counter | `distribution_type` | Dates closed, counted when they close: at finalization with no rewards, or at the end of the block in which their last reward was claimed (never by the claim itself). |
| `distro_closing_blocked` | counter | `distribution_type`, `reason` | A date whose closing checks failed at the end of the block of its last claim, or from `CloseDistribution`, once per failed check, by the check's own name (`not_finalized`, `claims_record_missing`, `approved_root_mismatch`, `claimed_count_mismatch`, `claim_chunks_mismatch`, `claimed_total_mismatch`): the event gives several of them as one `record_mismatch`. Never expected: alert on any. |
| `distro_claim_chunks_kept` | counter | `distribution_type` | A closed date whose claim chunks were not pruned because a check failed, counted where the chunks are kept, with the `record mismatch` line of the step `pruning`. Never expected: alert on any. |
| `distro_distribution_stale` | counter | `distribution_type` | Dates made `STALE` by an upheld challenge. |
| `distro_finalization_blocked` | counter | `distribution_type`, `reason` | A due date failing its checks at finalization, once per date as the `finalization_blocked` event, and once per failed check, by the check's own name, which the event may give under another reason: `record_mismatch`, `round_record`, `open_challenge_mismatch` and `claims_already_recorded` (all `record_mismatch` on the event), `approved_root_mismatch`, `algorithm_mismatch` (`wrong_algorithm`), `allocation_exceeded`, `summary_check`, `limit_unavailable` (the limit rules or the summary check failed: `limit_unavailable` or `summary_check_unavailable`), `scheduled_emission_exceeded` (`daily_allocation_exceeded`), `schedule_unavailable` (`limit_unavailable`), `finalized_total_overflow`. |
| `distro_summary_check_refused` | counter | `distribution_type`, `stage`, `reason` | A reason the network's summary check gave, by `stage`: `vote` (the vote was refused), `tally` or `finalization`. |
| `distro_limit_unavailable` | counter | `distribution_type`, `stage`, `source`, `reason` | The network's limit rules or summary check failed: `stage` is `tally` or `finalization`, `source` `limit_rules` or `summary_check`, `reason` `error` or `panic`. |
| `distro_record_mismatch` | counter | `distribution_type`, `record` | A record not matching its key (`vote`, `candidate_root`, `round`, `distribution`), a date without a time its status needs, or creating, opening or tallying a date whose records disagree with its status (`distribution`, `distribution_type`, `distribution_claims`) or opening onto a round record already there (`round`), with each `record mismatch` line in the node's log but those of pruning. Never expected: alert on any, then read the log. |
| `distro_pruned` | counter | `distribution_type`, `record` | Records pruned: `vote`, `vote_counter` or `claim_chunk`. |
| `distro_startup_limit_rules_failed` | counter | `distribution_type`, `reason` | The start-up check of a type's limit rules failed (`error` or `panic`). |
| `distro_startup_license_type_missing` | counter | `license_type`, `reason` | The start-up check found a license type of the voter groups `missing` or could not read it (`read_failed`). |

The start-up checks run in the first block after the node starts. Those run
by `InitChain` at genesis are not counted. A date blocked at finalization is
counted once, when it is first blocked, as its event is emitted once; the
`distro_first_open_finalization_blocked` gauge shows it while it stays
blocked.

Useful alerts: `distro_days_behind` above its usual level, any increase of
`distro_record_mismatch`, `distro_finalization_blocked`,
`distro_closing_blocked`, `distro_claim_chunks_kept`, `distro_limit_unavailable`
or `distro_startup_*`, and
`distro_msg{result="panic"}`.

## Errors

Codespace `distro`. The access library's errors have codespace `access`.
[ERRORS.md](ERRORS.md) lists every registered code with its exact text and
gRPC status, generated from the registered errors (a test fails when it is
out of date). A query for something that does not exist fails with the gRPC
status `NotFound` (404 over REST) for `ErrUnknownDistributionType`,
`ErrDistributionNotFound`, `ErrVotingAgentNotFound`, `ErrChallengeNotFound`
and `ErrAlgorithmNotFound`. Error texts name
statuses by their short names, such as `VOTING`.

| Code | Error | Raised when |
|---|---|---|
| 1100 | `ErrUnauthorized` | The signer is not the authority or owner, or lacks the action; a message given to `AdmitFeeExempt` is not one of the module's fee-exempt messages. |
| 1101 | `ErrInvalidParams` | A parameter is out of range. |
| 1102 | (retired) | Was `ErrInvalidVoterGroups`. The voter groups are coded config, refused with `ErrInvalidConfig` when the keeper is built; the code is never reused. |
| 1103 | `ErrInvalidDate` | A date is not canonical `YYYY-MM-DD`. |
| 1104 | `ErrInvalidAddress` | An address is not canonical; a claim recipient the leaf cannot encode, or the bank module will not pay; a challenger the bank module will not pay. |
| 1105 | `ErrInvalidConfig` | The config is invalid, voter groups and license weights included, or the algorithms (an attribute field's name not matching `[a-z0-9_]{1,64}` included), the network's actions or its claim check's reasons, or no algorithm, no limit rules or no summary check is given, or a summary check reason is badly named, too long or listed twice (`NewKeeper` panics with it); the start-up check finds the vote not fee-exempt; `ReplaceEarlierModule` gets no genesis; start-up checks on types; an APPROVED, or FINALIZED and not CLOSED, date whose approved summary names an algorithm the code does not define or give for the date (D-194, at genesis and at a restart); a date with no snapshot; limit rules that fail on a type's first date not yet finalized when the module's state is first set up (a restart logs it). Includes what was `ErrInvalidTypeConfig` (1109). |
| 1106 | `ErrAlreadyTrusted` | Adding a trusted operator who is one. |
| 1107 | `ErrNotTrusted` | Removing an account that is not one. |
| 1108 | `ErrUnknownDistributionType` | A type id is malformed or not in code. |
| 1109 | (retired) | Was `ErrInvalidTypeConfig`, merged into `ErrInvalidConfig`; the code is never reused. |
| 1110 | `ErrUnknownRewardType` | A reward type is malformed or not in the algorithm's list for the distribution type: for a vote, the algorithm the code gives its date; for a claim, the algorithm its distribution's summary names. |
| 1111 | (retired) | Was `ErrAlgorithmVersionExists`. Algorithms are code; the code is never reused. |
| 1112 | (retired) | Was `ErrAlgorithmVersionNotFound`; the code is never reused. |
| 1113 | (retired) | Was `ErrInvalidEffectiveDay`; the code is never reused. |
| 1114 | (retired) | Was `ErrInvalidPrecision`. Precision left the chain; the code is never reused. |
| 1115 | `ErrWrongAlgorithm` | A summary names an algorithm the code defines but does not give for the date: a vote, or a claim whose distribution's approved summary names it (D-194). Was `ErrWrongAlgorithmVersion`. |
| 1116 | (retired) | Was `ErrAlgorithmVersionInEffect`; the code is never reused. |
| 1117 | (retired) | Was `ErrNotLatestAlgorithmVersion`; the code is never reused. |
| 1118 | `ErrUnsupportedTreeFormat` | The SDK Tree Format version needed is not supported by this build: for a vote, the date's version from the network's code (or none usable: 0, or a panic); for a claim, the version stored with the approved summary. Genesis and start-up do not check whether a version is supported. Was `ErrUnsupportedFormatVersion`. |
| 1119 | (retired) | Was `ErrInvalidLimitRule`. The module has no limit rules of its own to validate; limit rules that fail when the module's state is first set up are refused with `ErrInvalidConfig`. The code is never reused. |
| 1120 | (retired) | Was `ErrInvalidEmissionSettings`. Nothing about emission is stored; the code is never reused. |
| 1121 | `ErrAllocationExceeded` | A vote's `reward_total` is over its type's allocation for the date, read now. |
| 1122 | `ErrDistributionNotFound` | No distribution for the type and date. |
| 1123 | `ErrDistributionNotVoting` | A vote on a `WAITING` or `STALE` date. |
| 1124 | `ErrDistributionApproved` | A vote on an `APPROVED`, `FINALIZED` or `CLOSED` date. |
| 1125 | `ErrNotVotingAgent` | The agent is not a voting agent. |
| 1126 | `ErrNodeNotActive` | The node is not active, or was never activated. |
| 1127 | `ErrNodeNotOwned` | The node is not activated under the operator. |
| 1128 | `ErrVotingAgentAlreadyAuthorized` | The agent is already a voting agent. Was `ErrAgentAlreadyAuthorized`. |
| 1129 | `ErrTooManyVotingAgents` | The operator has the most agents allowed. |
| 1130 | `ErrVotingAgentNotFound` | Revoking, or querying, an address that is not a voting agent. |
| 1131 | `ErrNotVotingAgentOperator` | The voting agent belongs to another operator. |
| 1132 | `ErrVotingAgentChangeLimitReached` | A zero-fee voting-agent change at fee-exempt admission when the operator's zero-fee changes for the day are used up. The same change with a fee works. Was `ErrVotingAgentChangeLimit`. |
| 1133 | `ErrWrongRound` | A vote names another round. |
| 1134 | `ErrDuplicateVote` | The operator's counting vote in this round is already for this root. |
| 1135 | `ErrVoteLimitReached` | The agent's allowance for the round is used up. |
| 1136 | `ErrInvalidImplementation` | A sent implementation's id is not 1 to 64 characters from `[a-z0-9._-]`, or is longer than `limits.max_implementation_id_bytes`. |
| 1137 | `ErrInvalidSummaryProof` | The summary proof has the wrong shape or does not verify, or `summary_leaf_count` is 0. |
| 1138 | `ErrRootMismatch` | The summary and rewards roots do not join to the vote's root. |
| 1139 | `ErrSummaryTotalsMismatch` | Reward-type totals do not add up to the reward total. |
| 1140 | (retired) | Was `ErrInvalidVoteLimit`, which nothing raised; the code is never reused. |
| 1141 | `ErrMemoNotAllowed` | A memo on a transaction with a distro message other than a claim. |
| 1142 | `ErrWrongRewardDenom` | A vote's or a date's denom is not the chain's. Was `ErrRewardDenomMismatch`. |
| 1143 | `ErrNotChallengeable` | Filing on a date not `VOTING`, `APPROVED` or `STALE`. |
| 1144 | `ErrChallengeNotUnderReview` | Ruling on an `OPEN` challenge. |
| 1145 | `ErrSlashDestinationUnavailable` | The app cannot send a slash where the parameters say. |
| 1146 | `ErrInsufficientBond` | The challenger cannot pay the bond. |
| 1147 | `ErrInvalidChallenge` | A bad challenge summary when filing: missing, too long or without a visible character. |
| 1148 | `ErrInvalidEvidence` | A bad evidence summary or link. |
| 1149 | `ErrNotChallenger` | Adding evidence to another's challenge. |
| 1150 | `ErrTooManyEvidenceEntries` | The challenge has `limits.max_evidence_entries` evidence entries, any given at filing included. |
| 1151 | `ErrChallengeNotFound` | No such challenge (ids start at 1). |
| 1152 | `ErrChallengeNotOpen` | Evidence, support or review on a challenge under review. |
| 1153 | `ErrChallengeResolved` | Acting on a ruled challenge. |
| 1154 | `ErrAlreadySupported` | The account already supports the challenge. |
| 1155 | (retired) | Was `ErrNoVotingWeight`: support needs no weight (D-223); the code is never reused. |
| 1156 | `ErrInvalidSlashFraction` | A rejection with no `slash_fraction` (required; 0 slashes nothing), or one outside 0 to 1. |
| 1157 | (retired) | Was `ErrBelowMinExtend`. A ruling's `min_challenge_period_remaining` outside its limits fails with `ErrInvalidDuration`; the code is never reused. |
| 1158 | `ErrInvalidDuration` | A duration negative, zero where it must be above 0, below its minimum or above its maximum (a resume's times against `extensions.resume`), or an extension that would not move the challenge period end later. |
| 1159 | (retired) | Was `ErrAlreadyPaused`. A valid pause always succeeds; one that changes nothing emits nothing. The code is never reused. |
| 1160 | `ErrNotPaused` | Resuming a type not paused. |
| 1161 | `ErrInvalidResumeDate` | A resume that gives neither `through_date` nor `resume_all`, gives both, or whose `through_date` is before the first paused date, so it would release nothing. |
| 1162 | `ErrDistributionPaused` | A claim names a reward of a paused date, whether or not it is already paid, whatever `skip` names. The error names every paused date. |
| 1163 | `ErrNotStale` | Resetting a date that is not `STALE`. |
| 1164 | `ErrDistributionFinalized` | Resetting a finalized date. |
| 1165 | (retired) | Was `ErrClaimsPaid`. A `STALE` date never has a claim chunk; resetting one that has fails with `ErrRecordMismatch`. The code is never reused. |
| 1166 | `ErrDistributionNotFinalized` | Claiming on a date not yet finalized. |
| 1167 | (retired) | Was `ErrDistributionClosed`. A closed date's rewards are already paid (`ErrClaimAlreadyPaid`); the code is never reused. |
| 1168 | `ErrIndexOutOfRange` | A leaf index at or above the reward count. |
| 1169 | (retired) | Was `ErrAlreadyClaimed`. An already paid reward fails with `ErrClaimAlreadyPaid` or is skipped (`claim.already_paid` in `skip`); the code is never reused. |
| 1170 | `ErrInvalidAttributes` | Attributes not one per field (or empty for a reward type with none), not canonical, empty for a required field. |
| 1171 | `ErrInvalidProof` | A proof too long, with aunts not 32 bytes, or not verifying. |
| 1172 | (retired) | Was `ErrClaimRuleNotMet`. Reward types have no claim rules; a network's own conditions are its claim check; the code is never reused. |
| 1173 | `ErrClaimExceedsTotal` | A date's claimed amount would pass its approved total. |
| 1174 | (retired) | Was `ErrSupplyCapExceeded`, for a stored supply cap. The maximum supply is coded config (`ErrMaxSupplyExceeded`); the code is never reused. |
| 1175 | `ErrTooManyClaims` | More than `limits.max_claims_per_msg` items. |
| 1176 | `ErrFeeExemptClaimForOthers` | A zero-fee claim names a reward whose recipient is not the claimer (D-203): a claim for others pays a fee. |
| 1177 | (retired) | Was `ErrClaimQuotaExceeded`, likewise; the code is never reused. |
| 1178 | (retired) | Was `ErrWalletAlreadyOnHold`. The module holds no wallets (D-204); the code is never reused. |
| 1179 | (retired) | Was `ErrWalletHoldNotFound`, likewise; the code is never reused. |
| 1180 | (retired) | Was `ErrTooManyWallets`, likewise; the code is never reused. |
| 1181 | `ErrInvalidVote` | A distribution summary out of shape, or stating a non-zero total with no reward leaves; a reward count whose leaves need more than `limits.max_proof_depth` aunts, or above 2^63 − 1. |
| 1182 | (retired) | Was `ErrInvalidSeededSnapshot`, merged into `ErrInvalidSnapshot` (1217); the code is never reused. |
| 1183 | `ErrRecordMismatch` | A stored record does not match its key or its date (state fault), or a `STALE` date being reset has a claim chunk. |
| 1184 | `ErrApprovedRootMismatch` | A date does not match its approved root: its `root` is not the round's `approved_root`, its summary and rewards roots do not join to it, or its `summary` is not the one in the approved root's `CandidateRoots` record. |
| 1185 | (retired) | Was `ErrInvalidReason`. No pause, resume or reset carries a reason; the code is never reused. |
| 1186 | `ErrInvalidText` | Text with a refused character. |
| 1187 | `ErrChallengesOpen` | Resetting a date with an open challenge. |
| 1188 | `ErrDuplicateClaim` | Two claim items for one leaf. |
| 1189 | `ErrMinterUnavailable` | The app gives the module account no `Minter` permission or the stored module account cannot mint (checked before a claim mints), or, at genesis, the account at the module address is not the `distro` module account. |
| 1190 | (retired) | Was `ErrInvalidSnapshotCorrection`, merged into `ErrInvalidSnapshot` (1217); the code is never reused. |
| 1191 | `ErrUnsupportedAlgorithm` | The running code does not define an algorithm: a vote naming it, or a claim whose distribution's approved summary names it. Was `ErrUnsupportedAlgorithmVersion`. |
| 1192 | `ErrLimitUnavailable` | The limit rules failed, panicked or gave an answer the module cannot use: a vote, the `allocations` and `totals` queries, or a claim that pays, whose schedule read (`AllocationThroughDay`) failed. At a tally nothing is approved (`limit_unavailable` in its `blocked_reasons`, and a log line); at finalization the date is blocked (`finalization_blocked` with `limit_unavailable`). |
| 1193 | `ErrMintExceedsFinalized` | A claim would take `minted_total` past `finalized_total`, or past 2^256 − 1. |
| 1194 | `ErrMintExceedsSchedule` | A claim would take `minted_total` past the schedule's emission from the earliest type's first date through yesterday. |
| 1195 | `ErrSupplyExceedsSchedule` | A claim would take the reward coin's whole supply past the schedule's total through yesterday (always checked, D-164). |
| 1196 | `ErrWrongTreeFormat` | A vote's summary states an SDK Tree Format version other than the date's version from the network's code. Was `ErrWrongFormatVersion`. |
| 1197 | `ErrClaimIneligible` | A claim names a reward that cannot be paid now (the network's claim check) with a reason not in `skip`, or a zero-fee claim would pay nothing and a reward was ineligible. The error names the rewards and their reasons. Was `ErrRewardsIneligible`. |
| 1198 | `ErrClaimAlreadyPaid` | A claim names a reward already paid (its bit set, or its date `CLOSED`) without `claim.already_paid` in `skip`. The error names the rewards. Was `ErrRewardsAlreadyPaid`. |
| 1199 | `ErrAlgorithmNotFound` | A query names an algorithm the running code does not define (`algorithm`, 0 included), or a date it gives no algorithm (`allocations`). |
| 1200 | `ErrNoClaims` | A claim with no items. |
| 1201 | `ErrInvalidSkipReason` | A claim's `skip` names a reason the network does not have, one twice, an empty one, or one over 128 bytes. |
| 1202 | `ErrMaxSupplyExceeded` | With `supply.max_supply` above 0, a claim would take the reward coin's whole supply past it. |
| 1203 | (retired) | Was `ErrNoWallets`. The module holds no wallets (D-204); the code is never reused. |
| 1204 | (retired) | Was `ErrDuplicateWallet`, likewise; the code is never reused. |
| 1205 | `ErrChallengeBondNotSet` | Filing a challenge while `challenges.bond` is unset. |
| 1206 | `ErrChallengePeriodNotExtendable` | Extending the challenge period of a date not `APPROVED`. |
| 1207 | `ErrInvalidAmount` | A claim item's amount below 1 or not fitting in 256 bits. |
| 1208 | `ErrSummaryCheckFailed` | The network's summary check gave a reason for a vote's summary; the text names the reasons. |
| 1209 | `ErrInvalidResolution` | A ruling's `resolution_summary` too long or `resolution_uri` not a valid `ipfs://` URI or too long. |
| 1210 | `ErrNotSupporter` | Withdrawing support from a challenge the account does not support. |
| 1211 | `ErrRecordsPruned` | A query needs records of a date whose pruning has started (`NotFound`): `Vote`, `Votes` and `VoteSummary`, once pruning of the date's votes has started. |
| 1212 | `ErrQueryDisabled` | `TallyPreview`, `ChallengeSupport`, `ModuleAudit` or `DistributionAudit` on a node whose operator has not turned it on; the text names the `app.toml` option (see [Node options](#node-options)). Nothing is read. |
| 1213 | `ErrPageTooLarge` | A paged query's `pagination.limit` is above the node's largest page (`distro.queries.max-page-size`, 1,000 unless changed); the text gives the maximum. Nothing is read. |
| 1214 | `ErrWrongChallengeBond` | A filing's `bond` is not exactly `challenges.bond`; the text gives the current bond. No coin moves. Was `ErrChallengeBondMismatch`. |
| 1215 | `ErrChallengeDistributionMismatch` | A message about a challenge names no distribution type, or a type or date that is not the challenge's. Nothing changes. |
| 1216 | `ErrSummaryCheckUnavailable` | A vote whose summary the network's summary check could not check: it failed, panicked, or gave a reason it does not list (or one twice). A tally gives `summary_check_unavailable` in its `blocked_reasons` and logs the failure; finalization blocks the date with `summary_check_unavailable`. |
| 1217 | `ErrInvalidSnapshot` | A snapshot an upgrade or a genesis supplies is not valid: `SeedSnapshots` or `CorrectSnapshot` refused (the text gives the date and why), `ReplaceEarlierModule` refused the genesis's snapshots, or a genesis's snapshots have a gap or a height below 0. Replaces `ErrInvalidSeededSnapshot` (1182) and `ErrInvalidSnapshotCorrection` (1190). |
| 1218 | `ErrClaimCheckUnavailable` | The network's claim check returned an error, or gave a reason its `Reasons` does not list. The whole claim fails whatever `skip` names, and nothing is paid; the text names the item and the check's error or reason. |
| 1219 | `ErrDistributionNotApproved` | `FinalizationPreview` of a distribution that is not `APPROVED`; the text gives its status. Ask again once it is approved; a finalized one has nothing left to check. |

Queries also return gRPC `NotFound` and `InvalidArgument` statuses.

## Genesis

```json
{
  "params": { ... },
  "trusted_operators": [],
  "grants": [],
  "module_totals": {"minted_total": "0", "finalized_total": "0"},
  "distribution_types": [],
  "snapshots": [],
  "distributions": [],
  "distribution_rounds": [],
  "votes": [], "candidate_roots": [], "root_tallies": [], "tallies": [],
  "vote_counters": [],
  "voting_agents": [], "agent_change_counters": [],
  "challenges": [], "challenge_supporters": [], "challenge_seq": "0",
  "claim_chunks": [],
  "distribution_claims": [], "distribution_pruning": []
}
```

Validation (`GenesisState.ValidateWithTypes`, which the module's genesis
validation and `InitGenesis` use) checks every record on its own and against
the others and the types in code: every vote has its candidate root and is in a
round from 1 to its date's current one, at most one per operator and round;
every approved date has its tally and a round record
whose root met the thresholds in force; every `FINALIZED` or `CLOSED` date
has exactly one claims record (`distribution_claims`) and no other date has
one, its `claimed_reward_count` at most the reward count and its
`claimed_reward_total` within its `reward_total`, a `CLOSED` date's both
equal to them; claim chunks agree with `claimed_reward_count` (a closed
date's chunks may have been pruned, if the network turns that on);
`minted_total` is the sum of `claimed_reward_total`,
`finalized_total` the sum of `reward_total` over `FINALIZED` and `CLOSED`
dates, and `minted_total` is at most `finalized_total`; each pruning record
(`distribution_pruning`) is of a date that exists, votes and counters only
of a finalized date and claim chunks only of a `CLOSED` one, with a
`finished_height` set exactly when none of that kind is left; the bonds of the
`OPEN` and `UNDER_REVIEW` challenges add up to at most 2^256 − 1 in each
denomination; every candidate root's reward types are named for its
distribution type (each id starts with the type's id and a dot), and an
`APPROVED` or `FINALIZED` date's summary names the algorithm the code gives
its date; a challenge has a `slashed_amount` exactly when it is resolved,
in its bond's denomination and at most the bond (0 when upheld); every
supporter's challenge exists and its support is no earlier than the filing;
and more.
Heights recorded in different blocks are not compared, only times: a chain
restarted from an export starts again at a lower height, so a date finalized
before the restart and closed after it has a `closed_height` below its
`finalized_height`. `InitGenesis` also checks that the
bond account, `distro_bonds`, holds the bonds of open challenges (bank's
genesis runs first; what `distro` holds does not count) and that the slash
destination is available, then runs the start-up checks. It refuses an
account at the module address that is not the `distro` module account,
stores the module account when none is stored, and sets up `distro_bonds`
(see
[Module accounts, permissions and blocked addresses](#module-accounts-permissions-and-blocked-addresses)).

The indexes `AgentsByOperator`, `ChallengesByDistribution` and
`ClaimChunksToPrune` are not exported; import rebuilds them. A genesis may start
a type whose first date has ended only if it carries snapshots for its dates.

## State storage

Collections in the `distro` store. Prefix 0 is never used; prefixes 25 to 32
and 36 to 99 are free for the module's own later use. Prefixes from 100 to
255 (`types.FirstNetworkPrefix`, T-12) are a network's own: the module never writes
them, and a network's code (its claim check, its own messages) may keep its
own records there with the store service it passed to the module.
`TestModulePrefixesBelowNetworkRange` checks that every collection of the
module is below 100. A network's keys are not in the module's genesis export
or invariants; `ReplaceEarlierModule` deletes them with the rest of the
store.

| Prefix | Collection | Key | Value |
|---|---|---|---|
| 1 | `Params` | (item) | `Params` |
| 2 | `Grants` | (grantee, action, scope; the scope always empty) | (key set) |
| 3 | `TrustedOperators` | address | (key set) |
| 4 | `ChallengeSeq` | (sequence) | last challenge id |
| 5 | `DistributionTypes` | type | `DistributionType` |
| 6 | (retired) | | Was `AlgorithmVersions`; never reused. |
| 7 | `Snapshots` | day | `Snapshot` |
| 8 | `Distributions` | (type, day) | `Distribution` |
| 9 | `DistributionRounds` | (type, day, round) | `DistributionRound` |
| 10 | `Votes` | (type, day, round, operator) | `Vote` |
| 11 | `CandidateRoots` | (type, day, round, root) | `CandidateRoot` |
| 12 | `RootTallies` | (type, day, round, root) | `RootTally` |
| 13 | `Tallies` | (type, day, round) | `Tally` |
| 14 | `VoteCounters` | (type, day, round, agent) | `VoteCounter` |
| 15 | `VotingAgents` | agent | `VotingAgent` |
| 16 | `AgentsByOperator` | (operator, agent) | (key set; rebuilt at genesis) |
| 17 | `AgentChangeCounters` | operator | `DailyCounter` |
| 18 | `Challenges` | challenge id | `Challenge` |
| 19 | `ChallengesByDistribution` | (type, day, challenge id) | (key set; rebuilt at genesis) |
| 20 | `ChallengeSupporters` | (challenge id, address) | `ChallengeSupporter` |
| 21 | `ClaimChunks` | (type, day, chunk) | `ClaimChunk` |
| 22 | (retired) | | Was `WalletHolds`; never reused. |
| 23 | (retired) | | Was `EmissionSettings`; never reused. |
| 24 | `ModuleTotals` | (item) | `ModuleTotals` |
| 33 | `ClaimChunksToPrune` | (type, day) | (key set; rebuilt at genesis) |
| 34 | `DistributionPruning` | (type, day) | `DistributionPruning` |
| 35 | `DistributionClaims` | (type, day) | `DistributionClaims` |

The transient store holds `FreeClaimRewards` (prefix 1) and
`DistributionsToClose` (prefix 2, (type, day), the dates a claim in this
block paid in full, closed by EndBlock).

`DistributionType` holds `last_finalized_day` and the pause. A `Distribution` holds its
status, round, `next_tally_time` (only while `VOTING`), its approved
`root`, `summary_root`, `rewards_root` and `summary` (set together at
approval, only while `APPROVED`, `FINALIZED` or `CLOSED`; no limits: those
are read from the rules), the end of its challenge period (set at
approval; no least end is stored before it), finalization and closing
heights and times, `finalization_blocked` and `open_challenge_count`; claims
never write it (D-222). A `DistributionClaims` record, written at
finalization and by claims only, holds `claimed_reward_count` and
`claimed_reward_total`. A `DistributionPruning` record holds, for `votes`,
`vote_counters` and `claim_chunks`, the `started_height` and
`finished_height` of their pruning. A `DistributionRound` holds
when it opened, its approved root and approval with the approving tally, and
its reset.

`keeper.CheckInvariants` runs the module's invariants: record keys, voting
indexes, voting records (an export validated as genesis, which checks each
`Tally` against its round, its groups following the voter-group rule unless
it gives `invalid_voter_groups`, and every approved, finalized or closed
distribution against its approved root), challenges and claims. They are keeper methods, not registered SDK invariants.

The transient store `transient_distro` (`types.TransientStoreKey`) holds one
collection, cleared after every block and never exported:

| Prefix | Collection | Key | Value |
|---|---|---|---|
| 1 | `FreeClaimRewards` | (type, day, index) | (key set; only zero-fee claim admission reads or writes it) |

## Tree format

The bytes every vote and claim is checked against. The
[`merkle`](merkle) package verifies them; [`merkle/merkletest`](merkle/merkletest)
builds trees for tests and tools. Golden vectors are in
[`merkle/testdata/vectors.json`](merkle/testdata/vectors.json), checked by an
independent script. This is SDK Tree Format version 1, the only version this
build supports. Which version a date uses is the network's, in its code (see
[Tree formats](#tree-formats)); a distribution summary states it in its
`tree_format` and in its leaf. A summary stored in another version
can be imported, and a node starts with it; claims under it fail with
`ErrUnsupportedTreeFormat` until an upgrade adds the version:

```bash
python3 -I x/distro/merkle/testdata/crosscheck.py x/distro/merkle/testdata/vectors.json
```

### Hashing

- Every field is 32 bytes. Integers are uint256, big-endian. The chain ID is
  `SHA-256` of its UTF-8 string. A type id (distribution type or reward
  type) of at most 32 bytes is its UTF-8 bytes, right-padded with zeros; a
  longer one is `SHA-256` of the string (see
  [Reward type ids in the leaves](#reward-type-ids-in-the-leaves)). Call this
  `id(x)` below.
- Each subtree is an RFC 6962 tree as CometBFT's `crypto/merkle` builds it:
  leaf hash `SHA-256(0x00 ‖ leaf)`, inner `SHA-256(0x01 ‖ left ‖ right)`,
  split at the largest power of two below n; an empty tree's root is
  `SHA-256("")`.
- A distribution's root is `SHA-256(0x02 ‖ summary_root ‖ rewards_root)`.
- The rewards subtree holds the R reward leaves in index order. The summary
  subtree holds `summary_leaf_count` leaves: the distribution summary leaf at
  position 0, then any further summary leaves. The count includes the
  distribution summary leaf, so it is at least 1.
- A proof lists the aunts from the leaf's sibling up. It must have exactly the
  number of aunts the position and tree size require. The position is the
  leaf's own index and the size is the stored reward count; the proof gives
  neither.

### Reward leaf: 9 fields, 288 bytes

| # | Field | Encoding |
|---|---|---|
| 1 | leaf type | `uint256(1)`: byte 31 is 1, the rest zero |
| 2 | chain id | `SHA-256("nodelabs")` on this chain |
| 3 | distribution type | `id(type id)` |
| 4 | day | Unix day number |
| 5 | index | the leaf's position, 0 to R − 1 |
| 6 | recipient | raw address bytes, left-padded with zeros |
| 7 | reward type | `id(reward type id)` |
| 8 | amount | base units, below 2^256 |
| 9 | attributes hash | see below |

### Distribution summary leaf: 12 fields, 384 bytes

| # | Offset | Field | Encoding |
|---|---|---|---|
| 1 | 0 | leaf type | `uint256(2)` |
| 2 | 32 | SDK Tree Format version | `uint256(tree_format)`: 1 |
| 3 | 64 | chain id | `SHA-256(chain id)` |
| 4 | 96 | distribution type | `id(type id)` |
| 5 | 128 | day | Unix day number |
| 6 | 160 | algorithm | the algorithm's number |
| 7 | 192 | snapshot height | |
| 8 | 224 | reward denom | UTF-8 bytes, right-padded with zeros (at most 32 bytes) |
| 9 | 256 | reward count | R |
| 10 | 288 | reward total | sum of all reward amounts |
| 11 | 320 | reward-type totals hash | `SHA-256` over `(id(reward type id) ‖ uint256 amount)` pairs, sorted by the reward type id strings' UTF-8 bytes, unsigned, ascending (not by the hashed id); a reward type at most once; 32 zero bytes when there are none |
| 12 | 352 | summary leaf count | the summary subtree's leaves, this leaf included: at least 1 |

A vote may list its reward-type totals in any order; the chain sorts them
before hashing.

The leaf type is the whole first field: 1 is a reward leaf, 2 the
distribution summary leaf, and 3 and above are reserved for later
versions; version 1 builds and reads none. Only the distribution summary leaf
carries the SDK Tree Format version; a reward leaf has no version field.

### Addresses

An address field holds the raw address bytes left-padded to 32. Only 20-byte
and 32-byte addresses are accepted, and **a 32-byte address that starts with
twelve zero bytes is refused**, as a recipient and as an address attribute:
its field would equal that of a 20-byte address, and anyone could then claim
a leaf to an address nobody controls.

### Attributes

A reward type's attribute fields are each required or optional (D-185). The
attributes hash, field 9, is (D-186):

```
attributes_hash = SHA-256(h_1 ‖ … ‖ h_F)
h_i             = SHA-256(word_i)    when field i has a value
                = 32 zero bytes      when optional field i has no value
```

over the fields in their declared order, each value encoded as one 32-byte
word. When no field has a value, or the reward type has no fields, the hash
is 32 zero bytes and nothing is hashed. No value and zero differ: zero
contributes `SHA-256` of 32 zero bytes. `merkle.AttributesHash` computes it;
the vectors in `merkle/testdata/vectors.json` include it. A claim gives the
attributes as text, one entry per field in the declared order, `""` for an
optional field with no value, each other value in one canonical form only:

| Kind | Text in a claim | Word |
|---|---|---|
| `ATTRIBUTE_KIND_DATE` | `YYYY-MM-DD` | uint256 of the Unix day number |
| `ATTRIBUTE_KIND_UINT` | decimal, no sign, no leading zero, below 2^256 | uint256 |
| `ATTRIBUTE_KIND_ADDRESS` | canonical bech32, 20 or 32 bytes, address rule above | left-padded raw bytes |
| `ATTRIBUTE_KIND_BYTES32` | 64 lowercase hex digits | the 32 bytes |

## Guide for wallets and claim services

### Steps

1. **Find claimable dates.** `nodelabsd query distro distributions
   --distribution-type network --status finalized`, or follow
   `distribution_finalized` events.
2. **Get the leaves and proofs** from the distributor service that computed
   the tree: for each leaf its index, recipient, reward type, amount,
   attributes and aunts. The chain stores only roots.
3. **Check them before sending.** Rebuild the leaf and verify the proof
   against the date's `rewards_root` (from the `distribution` query) with the
   stored `summary.reward_count`. Ask `claimed-rewards` which rewards are
   paid: one answer for the whole date.
4. **Batch.** Put up to `limits.max_claims_per_msg` (50) items in one
   `MsgClaim`. They may span dates, types and recipients. Grouping items of
   the same date makes each item cheaper.
5. **Send** with enough gas. Measured on this app with a tree of 120 leaves:
   one item 126,432 gas, 50 items 335,692 (this repository's app test, `TestDistroClaims`).
   Proofs are longer on larger trees. Use `--gas auto` or simulate. On a
   network with `fee_exemptions.self_claims` on, a claim of your own
   rewards alone may go with no fee: one `MsgClaim`, declaring at most the
   gate's gas limit (700,000 here); split a larger one.
6. **Choose what to skip.** List reasons in `skip`: `claim.already_paid`
   lets rewards someone already claimed pass without failing the message,
   and a reason of the network's own claim check lets the rewards it
   refuses for that reason pass. An ineligible reward passes only if every one of its reasons is
   listed; otherwise it fails the whole message. A paused date always fails
   the message: leave its rewards out until it resumes.
7. **Read the result.** The response gives each item's `result`
   (`PAID`, `ALREADY_PAID`, `INELIGIBLE` with its `reasons`) and
   `paid_total`. One `reward_claimed` per paid item; `distribution_closed`
   when a date's last leaf is paid. If you never saw a send confirmed,
   resend it with `claim.already_paid` in `skip`: items already paid are
   skipped, not paid twice. An ineligible reward stays claimable: send it again later.

Anyone may claim for anyone; each reward goes to the leaf's `recipient`, not
the claimer. A claim may carry a memo; no other distro message may.

### Attributes

Send `attributes` with one entry per field of the reward type, in the
reward type's order, each in the canonical text above, `""` for an optional
field the leaf has no value for; a reward type with no fields takes none. A
leaf must be claimed with the values it was built with. The fields are
those of the algorithm the distribution's summary names (`algorithm` in
`nodelabsd query distro distribution`). Find them with `nodelabsd query
distro algorithm <number>`, which lists each reward type's fields.

### ClaimedRewards

`ClaimedRewards` (type, date; `GET
/nodelabs/distro/distributions/{distribution_type}/{date}/claimed_rewards`) returns the
date's `status`, `reward_count` (R), `claimed_reward_count` and `bits`: one bit per
reward for the whole date, `ceil(R / 8)` bytes, base64 over REST. Reward
*i* is bit *i* mod 8, counting from the lowest, of byte *i* ÷ 8, and 1 means
paid; the bits past R in the last byte are 0. `claimed_reward_count`, from
the date's claims record, is the number of 1 bits. It is not paginated.


| Status | `reward_count` | `bits` |
|---|---|---|
| `WAITING`, `VOTING`, or `STALE` before approval | 0 | empty |
| `APPROVED`, or `STALE` after approval | R | all 0 |
| `FINALIZED` | R | the date's claim chunks joined in order, 0 for a chunk not stored |
| `CLOSED` | R | the date's claim chunks joined in order, all 1; null once pruning of its chunks has started (every reward is claimed) |

A reset clears the summary, so a reset date answers 0 and no bits until it
is approved again. A date with 10 rewards, of which 0, 1, 3 and 9 are paid,
gives `bits` `0B 02`, `CwI=` in base64. Read from the left, the same bits
would give rewards 4, 6, 7 and 14, also four, so test against the example.
An unknown type or a date with no distribution is `ErrDistributionNotFound`
(`NotFound`).

The answer grows with R: 1 KB for 8,192 rewards, about 6 KB for 50,000. R is
bounded only by the approved summary: at most 2^`limits.max_proof_depth`
(default 32). `claimed-rewards [distribution-type] [date]` prints the same
fields with the bits decoded into `claimed_indexes`.

### When a claim fails

The whole message fails; nothing is paid. Fix or drop the item and resend.
With every reason the rewards have in `skip`, only an invalid item, a paused
date or a failed total check fails the message.

| Error | Meaning | What to do |
|---|---|---|
| `ErrClaimAlreadyPaid` (1198) | A reward is already paid (its date may be `CLOSED`). The error names up to 10. | Drop them, or resend with `claim.already_paid` in `skip`. |
| `ErrClaimIneligible` (1197) | A reward cannot be paid now. The error names up to 10, each with the network's reasons. | Drop them, or resend with their reasons in `skip`, and claim them later. |
| `ErrDistributionPaused` (1162) | A date of the message is paused. The error names every paused date. | Drop its rewards; wait for `distributions_resumed`. |
| `ErrInvalidSkipReason` (1201) | `skip` names a reason the network does not have, or one twice. | Send only `claim.already_paid` and the network's own reasons. |
| `ErrFeeExemptClaimForOthers` (1176) | A zero-fee claim names a reward of someone else. | Pay the fee, or claim only your own rewards. |
| `ErrNoClaims` (1200) | The message has no items. | Add items. |
| `ErrInvalidAmount` (1207) | An amount below 1 or not fitting in 256 bits. | Get the reward's data again. |
| `ErrDistributionNotFinalized` (1166) | The date is not finalized yet. | Wait for `distribution_finalized`. |
| `ErrInvalidProof` (1171) / `ErrIndexOutOfRange` (1168) | The proof does not verify against the stored rewards root and reward count. | Get the leaf and proof again; check the date and index. |
| `ErrInvalidAttributes` (1170) | Attributes not one per field, not canonical, or empty for a required field. | Send the reward type's fields in order and in canonical text. |
| `ErrClaimExceedsTotal` (1173) | The date's paid amount would pass its committed total: the tree's leaves add up to more than it. | Report it; the date cannot close. |
| `ErrMaxSupplyExceeded` (1202) | The mint would take the reward coin's supply past `supply.max_supply`. | Report it; the `totals` query shows `max_supply`. |
| `ErrRecordMismatch` (1183) | A date's records disagree, or its status does not match what has been paid. | Report it. |
| `ErrMinterUnavailable` (1189) | The module account cannot mint. | Report it. |
| `ErrMintExceedsFinalized` (1193) / `ErrMintExceedsSchedule` (1194) / `ErrSupplyExceedsSchedule` (1195) | The mint would pass the finalized total, the schedule's emission to yesterday, or the supply the schedule allows. | Report it; the `totals` query shows the figures. |
| `ErrLimitUnavailable` (1192) | The network's rules could not give the schedule. | Report it; the `totals` query fails with the same error. |
| `ErrUnsupportedTreeFormat` (1118) | This node does not support the SDK Tree Format version stored with the date's summary. | Wait for an upgrade that supports it; `tree-formats` lists the versions in the running code. |
| `ErrInvalidAddress` (1104) | A recipient the bank module will not pay, or an address the leaf cannot encode. | The leaf cannot be paid. |
| `ErrDuplicateClaim` (1188) | Two items name one leaf. | Remove the duplicate. |
| `ErrTooManyClaims` (1175) | No items, or too many. | Split the batch. |

## Guide for indexers and explorers

### Events to follow

- Lifecycle: `distribution_created`, `distribution_opened`,
  `distribution_tallied`, `distribution_approved`, `distribution_finalized`,
  `distribution_closed`, `finalization_blocked`, `closing_blocked`,
  `distribution_marked_stale`, `distribution_reset`,
  `distributions_paused`, `distributions_resumed`,
  `challenge_period_extended`.
- Votes: `vote_recorded`, `voting_agent_authorized`, `voting_agent_revoked`.
- Challenges: `challenge_filed`, `challenge_evidence_added`,
  `challenge_supported`, `challenge_support_withdrawn`,
  `challenge_under_review`, `challenge_upheld`,
  `challenge_rejected`, `challenge_closed`.
- Payments: `reward_claimed`.
- Configuration: `params_updated`, `trusted_operator_added`,
  `trusted_operator_removed`, `snapshot_recorded`,
  `transfer_ownership`, `grant_access`, `revoke_access`. Genesis and
  software upgrades emit none: read the queries listed under
  [Events](#events) after each.

The events in the first table of [Events](#events) come from `BeginBlock`, not
from a transaction: read them from the block's finalize-block events. A
distribution is created and opened in the same block, the first after its
date ends.

### Rounds and resets

A date's `round` starts at 0 when created and goes up by one each time it
opens. Every distribution event carries the round. Votes are kept per round
(keyed by round and operator): a new round leaves the earlier rounds' votes
as they were, and they stay until the date is finalized, but they no longer
count. `distribution_reset` carries the ended round, its new status and the signer, no root,
and deletes nothing (the round's record keeps its approved root); the next `distribution_opened` carries the new round. Votes,
root tallies, tallies, candidate roots and round records can be queried
for any round up to the current one, the round given after the date;
`distribution-round` gives a round's `reset_height` and `reset_time` once it
was reset, and `distribution` the date's status (`STALE`).

### What is pruned

Pruning is off unless the network turns it on (see [Pruning](#pruning)).

- **Votes and vote counters of finalized dates, every round's**
  (`pruning.votes`, `pruning.vote_counters`). Once pruning of a date's votes
  has started, finished or not, `votes` and `vote` fail with
  `ErrRecordsPruned` (`NotFound`, "the votes of ... have been pruned")
  rather than answer from what is left. `vote-allowance` answers only while
  a date is `VOTING`, so it never reads pruned counters. Keep vote history
  from the `vote_recorded` events.
- **Claim chunks of closed dates** (`pruning.claim_chunks`).
  `claimed-rewards` gives null bits once pruning of a date's chunks has
  started; the date is `CLOSED`, so every reward is claimed.


Nothing is pruned when a date goes stale, is reset or reopens. Candidate roots,
root tallies, tallies, round records, distributions and claims records are
never pruned. Each date's `DistributionPruning` record gives, per kind, the
heights pruning started and finished. Pruning runs in BeginBlock at heights
that are a multiple of `pruning.interval`, at most
`pruning.max_records_per_block` records each time.


### Other notes

- `distribution_tallied` fires on every tally, approved or not.
- `finalization_blocked` fires once per date; the date's
  `finalization_blocked` field stays set until an uphold or reset.
- `challenge_period_extended` fires only when a time moved.

## Known limits

- **A zero-fee vote that fails in its handler uses its allowance.** Admission
  makes only the cheap checks; a wrong denom, version or root fails later.
- **An operator at its daily limit of free changes** must pay the normal
  fee to revoke an agent before the next UTC day.
- **Rotating agents multiplies the allowance**: the allowance is per agent.
- **A revoke and re-authorization in the vote's own block** lets the vote
  count again: within a block the rule has only the block time to order them.
- **A node's provider can drop an operator's vote** by deactivating the node in
  `x/network`; the vote stops counting at the next tally.
- **A multisig signer** may exceed the published vote size or gas, and must
  then pay a fee.
- **Group executions** of a stored proposal carry only its id, so the memo
  check cannot see a distro message inside (this app has no `x/group`). A
  governance proposal carrying distro messages may not have a transaction
  memo.
- **No separation of duties** on challenges: one grantee may review and rule,
  even on its own challenge.
- **Challenge supports are unbounded**, and the support totals are summed at
  query time.
- **An uphold has no cap** on the dates it makes stale: about 6,200 gas each,
  2.3 million for a year of dates.
- **The stakeholder group reads every delegation** of each voter.
- **A date whose leaves sum to more than its total never closes**: the claim
  that would pass it fails.
- **A leaf whose recipient the bank module refuses is never paid**, and its
  date never closes.
- **The address rule** narrows the tree format: a 32-byte address starting
  with twelve zero bytes cannot appear in a leaf.
- **Chunk pruning waits behind vote pruning** when the budget is spent on
  votes and vote counters.
- **A blocked date** keeps its approval when made stale, so an export of it
  does not import until it is reset.
- **Snapshot heights from before a restart** from an export may be above the
  new chain's heights and block a correction of a neighbouring date.
- **`ReplaceEarlierModule` trusts the given genesis** for what was minted
  before.
- **The module account must have `Minter` in state.** A chain replacing an
  earlier module must rewrite the stored account's permissions in its upgrade
  handler; a claim otherwise fails with `ErrMinterUnavailable`. An account at
  the module address that is not the module account must be rewritten too, or
  `ReplaceEarlierModule` refuses.
- **Lowering `limits.max_proof_depth` in code** below the depth of a tree
  already approved leaves that tree's deeper leaves unclaimable: a claim
  carries at most `max_proof_depth` aunts, and the vote check only guards
  trees voted after the change. Such a date never closes.
- **Limits are read again at every check.** A change to the limit rules in an
  upgrade applies to dates already voted or approved: a lowered limit blocks
  their approval or finalization, and a raised one lets them through.
- **A failing limit rule halts only the dates it fails for**: their tally
  tries again every `approval.tally_interval` and their finalization is
  checked again every block. Once a date is flagged `finalization_blocked`,
  a block in which its own checks still fail reads its round record, asks
  the rules for its type's allocation and, if it is within it, the summary
  check (one call each), and stops there. A flagged date whose own checks
  pass, held only by the day's checks across types, also reads the other
  types' distributions on the day, asks for every other type's allocation
  and the day's `AllocationForDay` (up to T+1 rule calls in all for T
  types) and reads the module's totals.
- **A change of a date's SDK Tree Format version** in an upgrade applies to
  dates not yet approved: votes already cast in the old version stop
  counting, and those dates are voted again in the new one. Approved dates
  keep the version stored with their summary.
- **Limit rules that do not cover a type or a date** fail the votes on it
  with `ErrLimitUnavailable`, and hold back its approval and finalization,
  until an upgrade fixes them. Only genesis refuses them, and only on each
  type's first date not yet finalized; the network's own test
  (`networktest.CheckNetwork`) checks more dates.
- **The license group's eligible total walks every holder's counts** in
  `x/license` at every tally, so a tally's cost grows with the number of
  holders and license types. An out-of-order walk (one holder's entries not
  in one run) is an error, and so is any error the license, staking or
  network keeper returns while a tally reads weights: the block step
  returns it, `FinalizeBlock` fails, and the chain stops at that height,
  again at every restart, until the cause is fixed. Unlike a failing limit
  rule, it does not only hold the date.
- **A network's claim check runs once per reward** that is not already paid,
  and its gas counts. A panic in it is not caught; an error fails the whole
  claim. Each of its reasons is at most 128 bytes
  (`types.MaxSkipReasonBytes`): `NewKeeper` refuses a longer one.
- **A license type the weights name that `x/license` lacks** counts 0 and is
  only logged at start.
- **A network's own state** belongs in a store of its own (Network
  implementation guide 8.1), which the module never reads, exports, checks
  or deletes; the network exports and checks it itself. The module leaves
  prefixes 100 to 255 of the `distro` store unused for a network, but a
  network's data there would not be in the module's genesis export,
  invariants or queries, and `ReplaceEarlierModule` would delete it.
- **Nothing on chain checks the limit rules' decimals or precision.** The
  chain records none: rules written for other decimals than the reward
  coin's give allocations off by a power of ten, and only the network's own
  test, which checks the schedule against amounts written out by hand
  (`networktest.CheckNetwork`), catches them.
- **A refused zero-fee claim is free work.** With
  `fee_exemptions.self_claims` on, a node checks a zero-fee claim before any
  fee: up to 700,000 gas of reads and about 570 unmetered proof hashes in
  `CheckTx`, again as often as the sender sends it. In a block, one that an
  earlier transaction made pay nothing fails with no fee and no sequence
  used. There is no daily or per-recipient limit (D-203).
- **A zero-fee claim that runs out of gas in its handler can be sent again
  for free in every block.** Once admitted, its rewards are reserved for the
  rest of the block even though its handler failed: another zero-fee claim
  for them fails until the next block, and a paid one pays them. The failed
  claim took no fee, used its sequence and left its rewards unpaid, so in
  the next block the sender can send it again with its next sequence: one
  free failing transaction per unpaid reward per block, each taking block
  space and up to its declared gas. There is no limit (D-203); a network
  should weigh this before turning `fee_exemptions.self_claims` on.
- **The supply check is always on**: a reward coin minted by anything else
  must be within the schedule, or claims fail (`ErrSupplyExceedsSchedule`).
- **The module limits only each type's allocation and the date's schedule.**
  Any limit within a type, such as on a group of reward types, is the
  network's own summary check, which runs at the vote, the approving tally
  and finalization, never at a claim.

## Versioning

The module's releases are `x/distro/v0.4.3-alpha.1`,
`x/distro/v0.4.3-alpha.2`, `x/distro/v0.4.3-alpha.3`,
`x/distro/v0.4.3-alpha.4`, `x/distro/v0.4.3-alpha.5`,
`x/distro/v0.4.3-alpha.6`, `x/distro/v0.4.3-alpha.7`,
`x/distro/v0.4.3-alpha.8`, `x/distro/v0.4.3-alpha.9`,
`x/distro/v0.4.3-alpha.10`, `x/distro/v0.4.3-alpha.11` and
`x/distro/v0.4.3-alpha.12`; this code is released as
`x/distro/v0.4.3-alpha.13`. All thirteen are pre-releases.
`v0.4.3-alpha.3` and `v0.4.3-alpha.4` are the same code; `v0.4.3-alpha.4`,
`v0.4.3-alpha.5`, `v0.4.3-alpha.6`, `v0.4.3-alpha.7`, `v0.4.3-alpha.8`,
`v0.4.3-alpha.9`, `v0.4.3-alpha.10`, `v0.4.3-alpha.11`,
`v0.4.3-alpha.12` and `v0.4.3-alpha.13` are tagged on `main`. Its
`ConsensusVersion` is 1 and it has no migrations. The version it reports is
`ConsensusVersion` plus the app's offset (see
[Consensus version offset](#consensus-version-offset)). Every Go module in
the repository is tagged at the same version with its own prefix, such as
`x/license/v0.4.3-alpha.13` and `feeexempt/v0.4.3-alpha.13`, and each module's
`go.mod` requires the others at that version.

State written by any earlier release is not readable by this code, and a
tree built for one does not verify. There is no migration, and
`ConsensusVersion` is unchanged. After `v0.4.3-alpha.2` the leaf bytes, the
distribution summary and the algorithm version record changed. After
`v0.4.3-alpha.4` the voter groups left the parameters for the config, the
tally's stored license weights became decimals, reward types lost their
claim rules and gained optional fields, the attributes hash changed (D-186),
and a claim's response changed. After `v0.4.3-alpha.5` algorithms left
state for code: the stored algorithm versions (genesis field 7, store
prefix 6) and their three messages are gone, types lost their description
and take their dates from the algorithms, the summary's field 5 is named `algorithm`, the
stored emission settings (genesis field 4, store prefix 23), their query
and the errors 1120, 1140, 1176 and 1177 are gone, and the vote's
fee-exempt gas figure changed. Leaf bytes did not change. After
`v0.4.3-alpha.6` the SDK's `limits` package is gone and each network writes
its own schedule and limit rules, `types.LimitRules` has three methods with
no context, every network supplies a summary check, `NewKeeper` takes its
arguments in a new order, the `Limits` response keeps only field 1 (now
`distribution_type_allocation`; 2 and 3 reserved), an algorithm entry keeps
only field 1 (2 to 6 reserved), the `Totals` response's field 5 is
`allocation_from_start_day`, field 9 is reserved and field 11
(`allocation_through_day`) is new, error 1119 is retired and 1208 is new,
and the limit events carry the type's allocation alone. Stored state and
leaf bytes did not change. After `v0.4.3-alpha.7` the wallet holds are gone
(store prefix 22, genesis fields 22 and 23, their messages, queries,
events, actions, reason and `limits.max_wallets_per_hold_msg`, errors 1178
to 1180, 1203 and 1204), the supply check is always on (`supply.check` and
`supply.base`, config fields 1 and 2, and the `Totals` response's
`supply_check`, field 6, are gone), the voter groups have no defaults, the
config gains `fee_exemptions` (field 8), the parameters gain
`finalization.min_challenge_window` (field 3), error 1176 is back for
zero-fee claims, `NewKeeper` takes a transient store service, and a
network's prefixes start at 100. Leaf bytes did not change.
After `v0.4.3-alpha.8` a revoke takes `all`, and `MsgClearAccess` and
`MsgRenounceAccess` are new. After `v0.4.3-alpha.9` the `DistributionType`
and `DistributionTypes` answers are flat (response field 2; field 1 is
reserved), a `Distributions` entry carries `paused` (field 19), and
`ClaimedRewards` replaces `ClaimStatus`. After `v0.4.3-alpha.10` the
modules record Prometheus metrics (see [Metrics](#metrics)); nothing a
client or a chain's code uses changed. Stored state and leaf bytes did not
change in any of the three.
After `v0.4.3-alpha.11` every message, query and event gives dates as
`YYYY-MM-DD` text in fields named `date` or ending in `_date` (the messages
keep their field numbers), queries answer with views of the stored records
and take the round in the path, `VotedRoots` is `CandidateRoots`
everywhere (genesis field 12 is `candidate_roots`), the queries `Limits`,
`AgentChanges`, `RewardType`, `RewardTypes`, `ActiveAlgorithm`,
`AlgorithmsInUse`, `TreeFormatVersion`, `TreeFormatVersionsInUse`,
`GrantsByScope` and `Can` are gone, `GrantsByGrantee` is `GranteeGrants`,
`Allocations`, `TreeFormats` and `DistributionRound` are new, and
`types.TreeFormats` is a list that `networktest.CheckNetwork` takes as an
argument.
The pause and resume messages are reshaped: a pause takes `from_date` (field
3, was `effective_day`) and always succeeds (error 1159 is retired); a
resume takes `through_date` (field 6) or `resume_all` (field 7) and the
optional `min_voting_period_remaining` and `min_challenge_period_remaining`
(fields 8 and 9), with fields 3 to 5 (`effective_day`, `extend`, `reason`)
reserved. No pause, resume or reset carries a reason: the stored pause's
`reason` (field 5) is reserved, as is the pause message's field 4, error
1185 is retired, and `limits.max_reason_bytes` is
`limits.max_resolution_summary_bytes` (field 3 of `limits`,
`types.LimitsConfig`'s `MaxResolutionSummaryBytes`). The `vote` event has
six fields (after `v0.4.3-alpha.12` it is `vote_recorded`, with the same
six: see below) and `snapshot_height_mismatch` is gone (the
`distro_vote_snapshot_mismatch` metric and the stored summary remain),
`distribution_reset` has no `root`, a summary check that cannot run at a
vote (an error, a panic or a reason it does not list) gives
`ErrSummaryCheckUnavailable` (1216), and only zero-fee agent changes count
against `voting.agents.max_changes_per_day`, whose default is 5 (was 10).
`MsgClaimResponse`'s `amount_paid` is `paid_total` (field 6, the same wire
format) and `RewardClaimResult` is `ClaimItemResult`; `reward_claimed` has
no `round` and no `denom`, its `amount` being a coin. The
`trusted_operators_changed` event is gone: each operator added or removed
emits its own `trusted_operator_added` or `trusted_operator_removed`, and a
repeated operator fails with `ErrInvalidRequest`, in the messages and in
genesis. `params_updated` has only `signer`, and `keeper.ParamChanges` is
gone. A revoke or renounce, in this module and in the License and Network
Modules, that names an action the module doesn't have and the account
doesn't hold fails with `ErrInvalidAction`. The metrics
`distro_closing_blocked` and `distro_claim_chunks_kept` are new, and
`distro_tally_run`'s `result` uses the tally's own names.

Also after `v0.4.3-alpha.11`, trusted members are trusted operators:
`MsgAddTrustedOperators` and `MsgRemoveTrustedOperators` (field 2 is
`operators`), the `TrustedOperators` query at
`/nodelabs/distro/trusted_operators`, genesis field 2 `trusted_operators`,
the voter group `voting.groups.trusted_operator` and the texts of errors
1106 and 1107; the action names and store prefix 3 are unchanged. The
module's actions take no scope: the message fields are unchanged, but a
grant, revoke or renounce that gives a scope fails with `access`'s
`ErrInvalidScope`, genesis refuses a grant with one, `NetworkAction` has
no `Scoped`, and `Keeper.HasAction` and `Keeper.RequireAction` take no
scope. The action `distribution.votes.raise_limit` is gone, with its record
and genesis field 16 (`vote_limit_raises`, reserved). A type's record is
`DistributionType`, with `id` (genesis field 6 `distribution_types`;
fields 4 to 6, `start_day`, `votes_pruned_day` and `closed_days_to_prune`,
reserved). A distribution holds its approved `root` (field 20), copied at
approval with `summary_root`, `rewards_root` and the now optional
`summary`, and cleared when the date goes stale or is reset;
`open_challenges` is `open_challenge_count`; `min_challenge_period_end_time`
(10), `leaves_claimed` (15) and `amount_claimed` (16) are reserved; and a
time not yet set is null. A round record has no `approved_tally`,
`reset_by` or `reset_reason` (9, 12 and 13 reserved), and
`MsgResetDistribution` has no `reason`. `TallyRecord` is `Tally` (genesis
field 14 `tallies`), with the voter groups' thresholds and eligible
weights, `approved`, `approved_root`, `blocked_root` and every reason in
`blocked_reasons`, and the new `Tally` query returns it; `RootTally` has
`vote_count`, `validator_weight`, `stakeholder_weight` and
`trusted_operator_weight` (field 9 reserved, 10 new), and `tally_run` gives
`blocked_root` and `blocked_reasons` where it gave `limit_root`. The
summary's field 9 is `tree_format` (was `tree_format_version`), in
`MsgVote` too, and `merkle.SummaryLeaf`'s `TreeFormatVersion` is
`TreeFormat`. A tally counts every vote of the current round with its
operator's weight at that tally, whatever has happened since to the agent
that sent it or to its node: the `Vote` query has no `counts` and
`tally_run` no `votes_skipped`. A vote for the root the operator's current
vote already holds always fails with `ErrDuplicateVote` (1134). In the
coded config, `LicenseVoterGroup`'s `max_weight_per_holder` is field 3 and
`weights` field 4.

Challenge bonds are held by a second module account, `distro_bonds`
(`types.BondAccountName`): `types.ModuleAccountPermissions(burn)` returns a
map of both accounts, `distro` with `Minter` and `distro_bonds` with
`Burner` only when `burn` is true, `NewKeeper` panics without either
entry, the account keeper needs `SetAccount`, and `InitGenesis`, and so
`ReplaceEarlierModule`, sets up the bond account. `MsgFileChallenge` states
its `bond` (field 6), which must equal `challenges.bond`
(`ErrWrongChallengeBond`, 1214), and carries the challenge's own
`summary` (field 4; `Challenge.summary`, field 20, at most
`limits.max_challenge_summary_bytes`, field 11 of `limits`) and optional
`evidence` (field 7, an `EvidenceInput`; field 5 reserved).
`MsgAddChallengeEvidence` carries `evidence` (field 7; fields 3 and 4
reserved) and answers `evidence_index`. The other challenge messages name
`distribution_type` and `date`, which must be the challenge's
(`ErrChallengeDistributionMismatch`, 1215). `limits.max_evidence_entries`
(field 10) counts every entry, `limits.max_evidence_additions` (field 2)
is reserved, and 1150 is `ErrTooManyEvidenceEntries`. A review has no
`reason`. A ruling may give `resolution_summary` and `resolution_uri`
(`ErrInvalidResolution`, 1209), which the challenge stores with
`slashed_amount` (field 19) in place of `ruling_reason`, `resolved_by` and
`slash_fraction` (15 and 17 reserved); a challenge's `challenge_id` is
`id`, and `EvidenceEntry` is `ChallengeEvidence`, with `uri`. A rejection
must give `slash_fraction` (`ErrInvalidSlashFraction`); a close has none
(field 3 reserved) and never slashes; `min_remaining` is
`min_challenge_period_remaining`; and an extension has no `reason`, works
only on an `APPROVED` distribution (`ErrChallengePeriodNotExtendable`,
1206) and must move the end later (`ErrInvalidDuration`).
`extensions.challenge.min` is at most 24 hours. `types.ValidateReason`,
`ValidateSlashFraction` and `ValidateMinRemaining` are gone, for
`RequireSlashFraction`, `ValidateRulingRemaining` and `ValidateExtension`.
Support has no weights: `ChallengeSupport` is `ChallengeSupporter`, with
`address`, `supported_height` and `supported_time` (genesis field 20
`challenge_supporters`), `MsgWithdrawChallengeSupport` is new
(`ErrNotSupporter`, 1210), the `ChallengeSupports` query is
`ChallengeSupporters`, `Challenge` and `Challenges` give no totals, and
error 1155 (`ErrNoVotingWeight`) is retired. `challenge_upheld`,
`challenge_rejected` and `challenge_closed` replace `challenge_resolved`,
one `distribution_marked_stale` per date replaces
`distributions_marked_stale`, `challenge_support_withdrawn` is new,
`challenge_filed` and `challenge_evidence_added` carry no summary or link
(after `v0.4.3-alpha.12` they carry them again: see below), and
`challenge_supported` carries no weights.

Each finalized distribution has a claims record, `DistributionClaims`
(`claimed_reward_count` and `claimed_reward_total`; genesis field 25
`distribution_claims`), which a claim writes in place of the distribution.
The claim that pays the last reward no longer closes the distribution: the
module's new `EndBlock` does, after its checks, and emits
`distribution_closed` or, if one fails, `closing_blocked`;
`Keeper.CloseDistribution` runs that step for one date. A chain's app
lists the module in its `EndBlock` order after the Governance Module and
checks the order with `types.ValidateEndBlockerOrder`. Pruning is the
config's `pruning` (field 9: `votes`, `vote_counters`, `claim_chunks`,
`interval`, `max_records_per_block`), every kind off by default;
`performance.max_prune_per_block` and `performance.prune_claim_chunks`
(fields 2 and 3) are reserved, and `ClosedDaysToPrune` is
`ClaimChunksToPrune`. A pruning record, `DistributionPruning` (genesis
field 26 `distribution_pruning`), makes `Vote`, `Votes` and `VoteSummary`
fail with `ErrRecordsPruned` (1211, `NotFound`) once a date's votes are
being pruned. `Keeper.Audit` checks the stored state, `UpgradeAudit` turns
what it finds into `ErrRecordMismatch`, and `ReplaceEarlierModule` runs it
last. A paged query returns 100 entries unless asked for fewer or more,
fails with `ErrPageTooLarge` (1213) above the node's largest page (1,000
unless changed), and counts its list only with `count_total`;
`VotingAgents` and `TrustedOperators` have no pages. `VoteSummary`,
`TallyPreview`, `ChallengeSupport` and `Audit` are new, the last three off
unless a node's operator turns them on in `app.toml`
(`distro.queries.tally-preview`, `distro.queries.challenge-support`,
`distro.queries.audit`; `distro.queries.max-page-size` sets the largest
page), failing otherwise with `ErrQueryDisabled` (1212). A chain's app
reads these with `types.ReadQueryOptions`, gives them to
`Keeper.SetQueryOptions`, and adds `types.QueryOptionsTemplate` and
`types.AppConfig` to its app configuration. The `Totals` response's field
5 is `mint_limit` and field 11 is reserved. The published fee-exempt
figures changed: a vote 320,000 gas (was 318,000), a self-claim 620,000
gas and 18,240 bytes (was 577,000 and 15,232). Leaf bytes did not change:
the test vectors differ only in the summary key's name. Stored state
written by `v0.4.3-alpha.11` is not readable by this code; there is no
migration, and `ConsensusVersion` is still 1.

After `v0.4.3-alpha.12`, six errors have new names and keep their codes:
`ErrUnsupportedTreeFormat` (1118, was `ErrUnsupportedFormatVersion`, and
`merkle.ErrUnsupportedFormatVersion` is `merkle.ErrUnsupportedTreeFormat`),
`ErrVotingAgentAlreadyAuthorized` (1128, was `ErrAgentAlreadyAuthorized`),
`ErrVotingAgentChangeLimitReached` (1132, was `ErrVotingAgentChangeLimit`),
`ErrWrongRewardDenom` (1142, was `ErrRewardDenomMismatch`),
`ErrWrongTreeFormat` (1196, was `ErrWrongFormatVersion`) and
`ErrWrongChallengeBond` (1214, was `ErrChallengeBondMismatch`). Four codes
are retired: `ErrInvalidTypeConfig` (1109) is `ErrInvalidConfig` (1105);
`ErrClaimsPaid` (1165) is gone, a reset of a `STALE` date with a claim
chunk failing with `ErrRecordMismatch` (1183); and
`ErrInvalidSeededSnapshot` (1182) and `ErrInvalidSnapshotCorrection` (1190)
are the new `ErrInvalidSnapshot` (1217), which a genesis whose snapshots
have a gap or a height below 0 gives too. A claim whose network claim check
returns an error, or gives a reason it does not list, fails with the new
`ErrClaimCheckUnavailable` (1218) whatever `skip` names (the error was the
check's own, and the unlisted reason `ErrInvalidConfig`), and every claim
error about one item starts with its position, `item i: `. A tally's
`blocked_reasons`, in the stored `Tally`, the `Tally` and `TallyPreview`
queries and `tally_run`, use new names, each listed once in the order of
the checks: `invalid_voter_groups` (was `voter_groups_invalid`),
`wrong_snapshot_height` (`snapshot_mismatch`), `wrong_tree_format`
(`tree_format_mismatch`), `wrong_algorithm` (`algorithm_mismatch`),
`allocation_exceeded` (`over_allocation`) and `limit_unavailable`, and in
place of `summary_check` the reasons the network's summary check gave, or
`summary_check_unavailable` when it failed (`limits_unavailable` covered
both failures); a genesis accepts only these names. The
`limit_unavailable` event is gone: a failure of the limit rules or the
summary check at a tally is in the node's log. Finalization's
reasons are `record_mismatch` (which now covers `round_record`,
`open_challenge_mismatch` and `claims_already_recorded`),
`approved_root_mismatch`, `wrong_algorithm` (was `algorithm_mismatch`),
`allocation_exceeded`, `summary_check`, `limit_unavailable` (which now
covers `schedule_unavailable`), `summary_check_unavailable`,
`daily_allocation_exceeded` (was `scheduled_emission_exceeded`) and
`finalized_total_overflow`; closing's are `record_mismatch` (for
`not_finalized`, `claims_record_missing`, `claimed_count_mismatch` and
`claim_chunks_mismatch`), `approved_root_mismatch` and
`claimed_total_mismatch`. The metrics keep their names and label values:
`keeper.TallyResult*`, `keeper.FinalizationCheck*` and
`keeper.ClosingCheck*` give them. In Go, `types.TallyVoterGroupsInvalid`,
`TallySnapshotMismatch`, `TallyTreeFormatMismatch`, `TallyAlgorithmMismatch`
and `TallyOverAllocation` are `TallyInvalidVoterGroups`,
`TallyWrongSnapshotHeight`, `TallyWrongTreeFormat`, `TallyWrongAlgorithm`
and `TallyAllocationExceeded`; `TallySummaryCheck`,
`TallyLimitsUnavailable` and `FirstTallyBlockedReason` are gone for
`TallyLimitUnavailable`, `TallySummaryCheckUnavailable`,
`IsTallyBlockedReason` and `IsSummaryCheckReasonName`;
`BlockedAlgorithmMismatch` and `BlockedScheduledEmissionExceeded` are
`BlockedWrongAlgorithm` and `BlockedDailyAllocationExceeded`;
`BlockedRoundRecord`, `BlockedScheduleUnavailable`,
`BlockedOpenChallengeMismatch`, `BlockedClaimsAlreadyRecorded`,
`ClosingNotFinalized`, `ClosingClaimsRecordMissing`,
`ClosingClaimedCountMismatch`, `ClosingClaimChunksMismatch`,
`EventTypeLimitUnavailable`, `AttributeKeySource` and `AttributeKeyDetail`
are gone, `BlockedSummaryCheckUnavailable` and `ClosingRecordMismatch` are
new, and the audit's `AuditVoterGroupsInvalid` is `AuditInvalidVoterGroups`,
with the code `invalid_voter_groups`. An attribute field's name must match
`[a-z0-9_]{1,64}` (`ErrInvalidConfig` at start-up). An approval no longer
moves the next date's `next_tally_time`: the spacing is applied when that
date's tally comes due, so a chain must upgrade all its nodes together.
The published fee-exempt figures are unchanged.

Also after `v0.4.3-alpha.12`, the `record_mismatch` and `claim_chunks_kept`
events are gone (`types.EventTypeRecordMismatch` and
`types.EventTypeClaimChunksKept` with them): a step skipped because of a
stored record, a vote a tally skips, and claim chunks kept at pruning each
write a `record mismatch` line to the node's log instead, and a tally,
finalization or closing that is blocked writes one `distribution blocked`
line with every reason and what explains it (see
[The node's log](#the-nodes-log)); the metrics keep their names, and
`distro_claim_chunks_kept` is counted where the chunks are kept. The log's
`fields` and the texts of `ErrRecordMismatch` from a reset or an uphold say
`already_exists` where `exists` was said; the `finalization_blocked`
event's attributes do not change. The tally's own line for a failure of the limit rules
or the summary check is folded into its `distribution blocked` line. The
`Audit` query is `ModuleAudit` (`QueryModuleAuditRequest`,
`QueryModuleAuditResponse`, CLI `module-audit`), with the same REST path,
`/nodelabs/distro/audit`; its option `distro.queries.audit` is
`distro.queries.module-audit` (`types.QueryOptionAudit` and
`QueryOptions.Audit` are `QueryOptionModuleAudit` and `ModuleAudit`), and a
node whose `app.toml` still has `distro.queries.audit = true` does not
start, the error naming the new option, while `false` is ignored. Two
queries are new: `FinalizationPreview`, always on, which gives what would
stop an `APPROVED` distribution from being finalized now, with the new
`ErrDistributionNotApproved` (1219) for one that is not; and
`DistributionAudit`, off unless `distro.queries.distribution-audit` is on,
which runs the module audit's checks of one distribution, now written once
for both (`Keeper.AuditDistribution`), and counts its records. The module
audit counts a date's open challenges through `ChallengesByDistribution`,
and, under a date with no distribution, checks the keys of the rounds,
candidate roots, votes, vote counters, root tallies, tallies, claims records
and pruning records and an approved round's tally, as it did, through the
same per-record checks. The published fee-exempt figures are unchanged.

Also after `v0.4.3-alpha.12`, the summary's per-type total message
`distro.v2.RewardTypeAmount` is `distro.v2.RewardTypeTotal`, and the Go
type `types.RewardTypeAmount` is `types.RewardTypeTotal`. Its fields and
their numbers are unchanged, so its bytes and its JSON are the same; only
code that names the type changes. It is not `merkle.RewardTypeTotal`, the
same total as the summary hash reads it (`RewardTypeID` and a `big.Int`).

Also after `v0.4.3-alpha.12`, the events follow the Event reference's 32
(see [Events](#events)), each with every one of its attributes, always, in
one order. `tally_run` is `distribution_tallied` and its `root`
`approved_root`; `vote` is `vote_recorded`. The tally event keeps only
`approved`, `approved_root`, `blocked_root`, `blocked_reasons` and
`next_tally_time`, and `distribution_approved` only `root`,
`summary_root`, `rewards_root`, `reward_count`, `reward_total` and
`challenge_period_end_time`: the groups, eligible weights, root lists and
totals and trusted voters are gone (read the round's `tally` and
`root-tallies`), and `distribution_type_allocation` is gone from the
approval and finalization events. `distribution_created`,
`distribution_opened`, `distribution_approved`, `distribution_finalized`,
`distribution_closed`, `distribution_marked_stale` and `distribution_reset`
carry `status`, the stored status under its full name, right after
`round`. Every `reward_total` and `claimed_reward_total` is a coin, the
amount followed by the summary's `reward_denom`. `finalization_blocked`'s
`reason` is `reasons`, which lists the network's own reasons where it gave
`summary_check`, exactly as `FinalizationPreview` gives them. The same
change is in `FinalizationPreview` and the node's `distribution blocked`
line: a refused summary check is one problem, and one reason in the line's
`reasons`, for each reason the network's check gave, each with the detail
`the network's summary check refused the summary: ` and the reason, where
it was one `summary_check` problem and reason. An alert on `summary_check`
in the log or the preview must look for the network's own reasons instead;
the metric `distro_finalization_blocked` still counts the check once, under
`summary_check`. Its fields are `reasons`,
`root`, `summary_root`, `rewards_root`, `reward_count` and `reward_total`,
every detail field (`summary_check_reasons`, the limit, schedule,
allocation and finalized-total fields, and `record`, `key` and `fields`)
being in the node's `distribution blocked` line and the preview's `detail`.
`distribution_closed` gives `reward_count`, `reward_total`,
`claimed_reward_count` and `claimed_reward_total`, and `closing_blocked`'s
`reason` is `reasons`, with the same four after it, empty when they could
not be read. `reward_claimed` gives the reward's `attributes` after
`amount`. `challenge_filed` gives the challenge's `summary`,
`challenge_evidence_added` the entry's `evidence_summary` and
`evidence_uri`, and `challenge_upheld`, `challenge_rejected` and
`challenge_closed` the ruling's `resolution_summary` and `resolution_uri`.
`distribution_type_added`, `distribution_type_start_moved`,
`snapshot_seeded` and `snapshot_corrected` are gone: genesis and upgrades
emit no event, and the queries to read after them are listed under
[Events](#events). The metrics keep their names and labels. In Go,
`types.EventTypeTallyRun` and `EventTypeVote` are
`EventTypeDistributionTallied` and `EventTypeVoteRecorded`,
`AttributeKeyReason` is `AttributeKeyReasons`, and
`types.BlockedSummaryCheck`, the `LimitCheck*` constants,
`GroupSetting`, `LicenseWeightsSetting`, `TopRoots`, `RootTotalsString`,
`MaxEventRoots` and the attribute keys no event uses are gone;
`types.AttributeText` is new. The published fee-exempt figures are
unchanged.

Rules that are consensus and change only with a coordinated upgrade: the
config, the algorithms, the limit rules, the fee-exempt figures, the tree format
and the address rule. A network that replaces an earlier distribution module
does so in its own upgrade handler with `ReplaceEarlierModule`, setting the
module's version itself.

## Testing

`x/distro` is its own Go module:

```bash
(cd x/distro && go test ./...)
```

The keeper tests cover every handler and query, the block step, tallies,
challenges, pausing, staleness, resets, finalization, claims, zero-fee
claim admission, pruning, genesis round trips, the invariants, the upgrade helpers, and the
algorithms: the algorithm for a date, each type's first and last dates, and
the algorithm checks at vote, tally, finalization, claim and start-up. The
`merkle` tests check the golden vectors, and `merkle/testdata/crosscheck.py`
checks them again with Python's `hashlib` alone; `TestCrosscheck` runs it,
and skips when `python3` is not on the PATH.

The app tests run the module in the full app with real transactions: voting,
tallies, challenge bonds, claims, a network's own claim check and action
wired through `NewKeeper` (`TestDistroNetworkClaimCheck`), zero-fee claims
of one's own rewards (`TestDistroSelfClaims`), the
begin-block order, the example schedule and summary check against amounts
written out as literals, the network check (`networktest.CheckNetwork`, with
the written-out copy of the algorithms and of the schedule), the start-up
refusal without a fee-exempt vote, and the measurements behind the fee-exempt
figures:

```bash
go test ./app -run 'Distro'
```

On a local chain, `make sh-testnet` builds for today's date and starts a chain
whose types begin on the genesis date. `DISTRO_VOTING_PERIOD_HOURS` and
`DISTRO_TALLY_INTERVAL_MINUTES` shorten the voting period and tally interval.
