# Distro V2 (`x/distro`) — implementation plan

*Status: draft for review, revision 8, 2026-12-02. Nothing here is decided unless section 2 says so.*

This is the build plan for the new `distro` module in this repository. It covers how the module is laid out here, the order it gets built in, what has to change in the other modules, and the questions that need an answer before each stage starts.

It does not restate the design. The design lives in AppStudio (Blockchain Platform workspace, Node Labs SDK, feature F-3 *Distro Module (V2)*). The **Plan** and **Plan Requirements** documents are the source, and they supersede the older Specification reference, Needs and Scenarios documents where those differ. IDs such as `DV2.F9`, `DV2.R82`, `O-38`, `D-234` and `S-10` point into those documents.

Revision 2 was checked against every design document (section 13 says how). The main changes from revision 1: the stages were reshaped because lifecycle state and app wiring are needed earlier than first planned; the suggestion to move the capped license total into distro was withdrawn; and the open-questions list roughly doubled. Revision 3 removes shadow voting on mainnet: rehearsal happens on a testnet instead. Revision 4 removes the phased rollout: a network switches over in one upgrade (section 10). Revision 5 confirms the repository and the rollout's failure mode, and drops the `x/license` changes that existed for reading licenses at a past height. Revision 6 settles the two `x/license` items that remain: the capped license total is taken from the code already written for it, and license holds are in the first release. It also records the six stage 1 answers; the sort order for reward-type totals (Q-1) is a working decision until the SDK team agrees. Revision 7 records stage 1 as built and the decisions that came out of its code review. Revision 8 records stage 2 as built and the decisions from its audit.

## 1. Summary

- Distro V2 is a new module, not a revision of TSC's `x/distro`. The two share only the module name and store key `distro`.
- It is built here as `x/distro`, with its own `go.mod`, alongside `x/license` and `x/network`. A network adopts it in one chain upgrade, with no phases on mainnet; TSC's upgrade also removes its old module.
- The first release is the base design: voting weights are read at a scheduled tally (D-234). Snapshot-height weights, the stakeholder group, delegates, late-vote filtering and liveness overrides are out.
- The build is seven stages. The state model is defined in full in stage 1, and the module is wired into `nodelabsd` from stage 2, so every stage runs on a local testnet.
- `x/network` needs two small read methods before stage 3. `x/license` needs two things: a stored capped license total before stage 4, copied from code already written for it, and license holds before stage 6. It gets no changes for past-height reads (section 2).
- The design is an unapproved draft with about 40 open points that affect what gets built. Section 9 lists them by the stage they block.

## 2. Decisions so far

| Decision | Source |
|---|---|
| Proto package is **`distro.v2`** | This review, 2026-11-16. Avoids colliding with TSC's existing `distro.v1` types. Settles the package part of O-33. |
| Planning stays in this document for now, not in AppStudio | This review, 2026-11-16. |
| **No shadow voting on mainnet.** The on-chain process is rehearsed only on a testnet built to mirror mainnet. The `finalization_enabled` setting is dropped; a paused distribution type already stops tallies, finalization and claims. | This review, 2026-11-16. Departs from the design: DV2.R183 and the shadow-voting half of DV2.R236 are not built. The AppStudio documents still describe shadow voting until they are updated. |
| **No phased rollout on mainnet.** A network switches over in one chain upgrade. Each type's `start_day` is the first full UTC day after the upgrade, set in the upgrade handler. There is no separate switch-date proposal, no notice period and no pre-mint. All testing is done on a testnet beforehand. | This review, 2026-11-19. The module's requirements are unchanged (`start_day` works as DV2.R22 and DV2.R236 describe it). It departs from TSC's rollout: the three phases, their exit criteria, the seven days' notice for the switch date and the pre-mint (T-D-50, T-D-55, the *Rollout* document). **Accepted consequence (confirmed 2026-11-23):** the old mechanism is gone after the upgrade, so if roots do not agree, payouts wait until the cause is fixed. Rewards keep accruing and are not lost (section 10). |
| The module is built in this repository as `x/distro`, with its own `go.mod` | This review, 2026-11-23. |
| **Voting weights are read from current state at the tally. No copy of weights is ever taken, and `x/license` gets no changes for reading licenses at a past height:** `issue_height`, `revoke_height`, `tracking_start_height`, `CountAt`, `TotalAt` and `LicensesActiveAt` are not built. | This review, 2026-11-23. The first half was already the base design (D-234). The second half departs from the design's needs on `x/license`; DV2.R21 (a type cannot start before license tracking began) is not built. The Distributor App reads licenses as of a day's height by querying a node at that height. The daily record of each day's last block height and time stays (confirmed 2026-11-23): it copies no state and only tells every app which block to calculate from. |
| **The capped license total is copied from the code already written for it in `x/license`** (on the branch `feature/license-governance-threshold` as of 2026-11-23, not yet merged; written for license voting on governance). `x/license` keeps one stored total, maintained on every issue and revoke. The counted license types, their weights and the per-holder cap are fixed in each chain's app, not in distro's settings. Distro's work carries the same code in case it lands first (section 7). | This review, 2026-11-23. Answers O-38 and removes O-41. Departs from the design, where the weights and cap are governance settings in distro (D-173, D-174, D-224): changing them now takes a chain upgrade, and governance voting and distro share one set of values. TSC's values are the same in both (full 20, nano 1, cap 4,000 units is the design's 100, 5 and 20,000). |
| **License holds are in the first release.** `x/license` gains a hold chosen at issue, an explicit release, and `HoldReleased`. | This review, 2026-11-23. As the design has it. |
| **Lockstep is deferred.** The first release runs every distribution type independently. The `WAITING` status and the `lockstep` setting stay in the proto so it can be added without a breaking change; the setting must be false. | This review, 2026-11-23. Answers O-47. Lockstep remains an active design decision (D-54, D-210); DV2.R64 and DV2.R65 are not built yet. |
| Stage 1 defaults: thresholds, group enablement and challenge bond are each network's to set, starting from the design's neutral defaults; the tally interval defaults to 60 minutes with a range of 1 to 1,440; `base_decimals` is set in genesis or the deploying upgrade only. There is no `mempool_recheck_enabled` setting. | This review, 2026-11-23. Answers O-8, O-35, O-49 and Q-2. |
| **Reward-type totals are sorted by the 32-byte hash of the reward type**, compared as unsigned bytes, in strictly ascending order, when the totals hash in the summary leaf is built. A working decision: it holds for the build, and becomes final when the Distributor App SDK team agrees to the same rule. | This review, 2026-11-23. Answers Q-1 for now. The design says only "sorted by reward type ID" (DV2.R250, Specification 13.4), which does not say whether that means the type's name or the hash of the name that a leaf carries. Section 4.1 gives the rule and the reasons. |
| **The module detects midnight itself, as the design has it. The SDK's `x/epochs` is not used.** | This review, 2026-11-23. Checked against `x/epochs` in SDK v0.53.8: it ignores a failed hook and moves on, advances one epoch per block after a halt, treats a block at exactly 00:00:00 as the old day, and runs in BeginBlock. It would replace only the midnight check, because tallies and finalization are not daily. |
| **`MsgUpdateParams` never changes the owner.** Governance sets or clears it with a dedicated authority-signed `MsgSetOwner`; the owner hands it over with `MsgTransferOwnership`. The owner still lives in params. | Stage 1 code review, 2026-12-02. Departs from DV2.R8 and DV2.R10, where governance sets the owner through `MsgUpdateParams`. Reason: a full-replace params message drafted before an ownership transfer would undo the transfer when it executed, and one that omitted the field would clear the owner. The one-proposal takeover (DV2.R8) still works with `MsgSetOwner` first. `x/network` has the old behaviour today and `x/license` probably does; not changed here. |
| **An unconfigured module is a valid, inert state.** `challenge_bond` and `reward_denom` have no default and may be left unset. No distribution type can exist until both are set, and neither can be unset once one exists. | Stage 1 code review, 2026-12-02. Departs from the design's settings table, which marks both "required". Reason: the default genesis must pass its own validation, or `init`, `genesis validate` and an upgrade that runs the module's default genesis all fail. |
| Smaller rules from the stage 1 code review: `base_decimals` is 0 to 36 and no algorithm version's precision may exceed it; at least one of the license, validator and trusted groups must be enabled; genesis rejected a limit that names an unregistered reward type (reversed by the stage 2 audit, below); an `ErrInvalidAddress` error is added to the catalogue (code 1179); the `GrantsByScope` REST route takes `scope` as a query parameter. | Stage 1 code review, 2026-12-02. The design gives no range for `base_decimals` and names no error for a bad address. |
| From the second stage 1 check (2026-12-02): a leaf accepts only 20- or 32-byte addresses, as the Specification says, because other lengths can pad to the same bytes as a different address; genesis requires one state record per distribution type; lists are bounded at 100 limit rules per type, 8 shares per rule, 32 reward-type limits per rule, 32 reward types per limit and 100 trusted validators; a proof's length is checked by the module before the tree library sees it. | The maximums are this plan's choice. The design asks for every list to be bounded (DV2.F21) without giving these numbers. |
| **Disabling a distribution type is one-way and has its own message.** `MsgDisableDistributionType` retires a type: no new distributions, existing ones continue. Nothing enables a type again; to distribute again, register a new type. `MsgUpdateDistributionType` changes only the description. | Stage 2 audit, 2026-12-02. Departs from DV2.R23, where one message replaces the description and the enabled flag. Reasons: a type that skips days and resumes has holes in its dates, and a distribution is approved only after the previous day's, so the first after a hole could never be approved; and a message replacing both fields would disable a type when the flag was left out. |
| **Genesis is as lenient as the messages about reward types in limits.** A limit may name a reward type that is not registered. A reward type registered under another distribution type is still refused. | Stage 2 audit, 2026-12-02. Reverses a stage 1 review rule. A reward type can only be registered after its distribution type, so a running chain can hold a limit naming an unregistered one, and its export has to pass genesis validation. The cost is that a misspelt reward type in a limit is not caught. |
| Module name and store key are `distro`; it replaces an existing `distro` module in one upgrade, and nothing runs side by side | D-199, DV2.R18 |
| Base design reads weights at the tally; `x/license` keeps a count per (holder, type) and a maintained capped total | D-234 |
| Owner is empty by default and set by each network; governance can take over in one proposal | D-225, DV2.R1–R8 |
| Block work runs in a PreBlocker placed immediately after `x/upgrade`'s, and the app refuses to start if the order is wrong | D-183, DV2.R52, DV2.R281 |
| Semantic versions with a compatibility table against the Distributor App SDK; each network pins its versions | D-25 |
| TSC is one adopter and an example, not the priority the shared module is planned around | D-159 |

## 3. What it replaces

| | TSC `x/distro` today | Distro V2 |
|---|---|---|
| Who decides the amounts | An off-chain service | Licensed operators' apps, by voting on a Merkle root per distribution |
| Minting | `MsgMint` from one minting address to one receiving address | Minted per leaf when a claim is made. Any account can send the claim; the reward always goes to the leaf's recipient. |
| Limit | Halving schedule in calendar months, checked against total bank supply | Limit rules per distribution type, in exact days, checked against each distribution's allocation and an optional supply cap |
| State | One `Params` item | Registries, snapshots, distributions, votes, tallies, challenges, power caps, wallet holds, claim bitmaps |
| Permissions | One hard-coded minter; governance for params | Owner plus 15 separately granted actions from the `access` library |
| Messages | 2 | 33, plus 3 proposed |

Nothing from the old module carries over as code.

## 4. Module shape in this repository

### 4.1 Layout

```
proto/distro/v2/          params, registry, distribution, vote, challenge, claim, genesis, query, tx
proto/distro/module/v2/   depinject module config
api/distro/               generated pulsar code (existing api module)
x/distro/
  go.mod                  own module, like x/license and x/network
  module.go  depinject.go  autocli.go
  keeper/                 one file group per stage (see section 6)
  types/                  keys, errors, events, params, codec, expected_keepers
  merkle/                 leaf encoding, tree join, proof checks; no keeper or store imports
  ante/                   transaction-level decorators and the gasless admission adapter
  testutil/               mock keepers, golden-vector loader, state builders
```

**Sort order for the reward-type totals hash** (working decision, section 2). The summary leaf's eighth field is SHA-256 over (reward type ID ‖ amount) pairs, or all zeros when there are none. The pairs are sorted by the 32-byte reward type ID, which is the hash of the type's name, compared as unsigned bytes, most significant byte first. The order must be strictly ascending, so a type listed twice is invalid. A vote may list its totals in any order; the module hashes each name, sorts, and rejects duplicates. The reasons:

- The sort key is the same bytes that go into the hash, so the order can be checked without knowing the names.
- The `merkle` package stays free of strings, which keeps one set of golden vectors valid for it and for the SDK.
- Byte comparison gives the same result in every language. String sorting does not once names go beyond lowercase ASCII.
- One valid encoding per set of totals, with no duplicates.
- An on-chain verifier can check it with one comparison per pair.

One thing to confirm before golden vectors are cut: that the SDK team adopts the same rule. That the ID inside a leaf is SHA-256 of the UTF-8 registry ID string was re-checked against the Specification on 2026-11-23 (section 13, decision D-213).

Notes on two packages:

- **`merkle`** uses CometBFT's `crypto/merkle` for subtrees and proofs, as the design requires, and takes 32-byte words. Decoding typed metadata (bech32 addresses, dates) belongs in the keeper. The same golden vectors run against it and against the Distributor App SDK (DV2.R252).
- **`ante`** needs transaction-level decorators, not only the per-message admission hook that `x/network` offers. "One `MsgVote` per transaction" (DV2.R83) and the memo rules (DV2.R239) cannot be checked one message at a time. The memo decorator has to know whether the transaction is gasless: a paid claim may carry a memo, a gasless self-claim may not.

### 4.2 Naming

| Item | Value | Note |
|---|---|---|
| Proto package | `distro.v2` | Type URLs become `/distro.v2.MsgVote` and so on. |
| Module config proto | `distro.module.v2` | TSC's old API package registers `distro.module.v1.Module`. |
| Go import path | `github.com/nodelabs-sdk/nodelabs/x/distro` | The "v2" is in the proto package only. If the module's own tag ever reaches v2.x, Go requires a `/v2` path suffix; tags start at v0.x like the other modules. |
| REST prefix | `/nodelabs/distro/...` | Matches the other modules. TSC's old routes were `/tsc/distro/v1/...`. |
| Amino names | `nodelabs/x/distro/Msg...` | Matches `x/network`. |
| Events | snake_case attribute events without the `Event` prefix | DV2.R224 |
| Signer fields | `authority`, `owner`, `signer`, or the sender's own field (`agent`, `operator`, `challenger`, `supporter`, `claimer`) | DV2.R19 |

Many message, error, event, query and field names are still marked Proposed in the design (19 of the 30 events in the catalogue, for example). They are confirmed in the proto review at the start of the stage that introduces them.

### 4.3 Dependencies on other keepers

`x/distro` declares narrow interfaces in `types/expected_keepers.go` that return plain values, so its `go.mod` does not have to import `x/license` or `x/network`.

| Keeper | Used for |
|---|---|
| License | A holder's capped weight in units (`CappedUnits`); the capped total over all holders (`GetCappedVotingTotal`); whether a weight configuration exists; per-type active count; `HasLicenseType`; `HoldReleased` |
| Network | `GetNodeOperator` (operator, node type, active, found) and `IsActiveNodeOf(node, operator)` |
| Staking | A validator's current bonded power; total bonded power |
| Bank | Mint on claim; escrow, return and burn challenge bonds |
| Distribution | Community pool, when slashed bonds go there |
| Account | Module account with Minter and Burner; account and validator address codecs |

### 4.4 Block processing

One PreBlocker, in the order DV2.R60 gives: record due snapshots and create distributions; open waiting distributions (lockstep only); tallies and approval per type; finalization per type; pruning; recompute `NextDueTime`; write `LastBlock`. The lockstep step is not built in the first release (section 2).

Whether the module has no end-of-block work at all is still marked "proposed, not yet decided" (DV2.R58). The plan assumes it.

### 4.5 Reserved for the optional update

The snapshot-weights update (D-235) is out of the first release, and nothing needs building for it now. To add it later without a breaking change, the first-release proto reserves:

- a field number for `weight_mode` on the shared voter-group settings message, whose zero value means "read at the tally";
- field numbers on `Snapshot`, `Vote` and `ChallengeSupports` for the weights that update stores;
- store prefixes for the five collections it adds.

`stake` in the tally totals and `max_stake` on power caps are already in the first-release design and stay.

## 5. Rules that apply to every stage

1. **State is defined once, in stage 1.** Every record gets all its fields and flags up front, including ones whose behaviour arrives later. This matters because the design's features lean on each other: creating a distribution sets `approve_after` from the scheduling rules and may mark it stale; the tally must respect pause, stale and resume flags that only a later stage can set.
2. **Each rule is tested when it is written, on hand-built state.** A stage does not wait for a later stage to make a situation reachable. End-to-end scenarios are added in the stage that first makes them runnable (section 8).
3. **App wiring grows with each stage**, starting in stage 2. Each stage ends with the module running on the local testnet.
4. **Invariants and errors land with the feature that owns the state.** Stage 7 completes genesis validation and audits the catalogues; it does not write them from scratch.
5. **Do not repeat known gaps in the existing modules.** Dependency injection must honour a configured authority (`x/license` hard-codes the governance address), every error is registered, and every validity check runs in the handler as well as at admission (DV2.R243).
6. **Each stage starts with a proto review** that confirms the Proposed names it introduces and answers that stage's open questions.

## 6. Build stages

### Stage 1 — State model and foundations

| | |
|---|---|
| Scope | Module scaffold, proto generation, `Makefile` module list. The complete proto state model with reserved fields. Params: all 34 settings with ranges and validation (the design's 38, less `finalization_enabled`, `mempool_recheck_enabled`, the license weights and the per-holder cap). Owner and grants through the `access` library, with the 15 actions (11 scoped to a distribution type, 4 unscoped). Emission arithmetic as pure functions: base amount, shares, truncation, cross-type check. The `merkle` package. Error registration. |
| Design | DV2.F1, F22, the arithmetic of F5, the state of every feature |
| Needs | `HasLicenseType` (exists). Validator address codec, for validating the trusted set. |
| Done when | Golden vectors pass for reward leaves, summary leaves, the join and proofs at several tree sizes, including an empty tree. The summary-leaf vectors include totals given out of order, which must produce the same hash, and a duplicated reward type, which must be rejected. Forged proofs built from an inner node or a summary leaf are rejected at the `merkle` level (S-17, cases D and E). Allocation figures reproduce exactly for two example networks; TSC's are one (7,186.85831622 daily; 5,749.48665297 and 1,437.37166324; 718.68583162 each). Every setting has a range test. |

Status: built, reviewed and pushed on `feature/distro-v2` (2026-12-02).

### Stage 2 — Days, registries, lifecycle and first wiring

Carried over from the stage 1 review: registering a distribution type calls `Params.RequireConfigured`; registering an algorithm version calls `ValidatePrecisionFits`; the testnet genesis sets `challenge_bond`, `reward_denom` and `base_decimals`.

| | |
|---|---|
| Scope | PreBlocker and step ordering. `LastBlock`, `LastSnapshotDay`, `NextDueTime` with all its terms. The first-block rule (no backfill). Snapshot records. `RecordDueSnapshots`. The registries, which all check `LastSnapshotDay`: distribution types with limit rules, reward types with claim rules, algorithm versions, emission settings. Distribution creation with copied thresholds, allocation, `approve_after` (DV2.R130) and the stale flag (DV2.R62). `IsFinalized`. The (type, status, day) index. Queries for all of these. First wiring into `nodelabsd`: store key, module account with Minter and Burner, PreBlocker order with the startup check, and a `RecordDueSnapshots` call in `app/upgrades.go`. |
| Design | DV2.F2, F3, F4, F5, F6, F7, and DV2.R130 from F11 |
| Needs | Nothing from other modules. DV2.R21 is not built (section 2). |
| Done when | A normal midnight records the previous block's height and time. A block timed exactly 00:00:00 belongs to the new day. A halt across two midnights creates both dates with one height, and each still gets the minimum voting time (S-2). An upgrade whose block is the first after midnight records the pre-migration state. The app fails to start with the PreBlocker in the wrong place. The local testnet creates distributions each day. |

Status: built and audited on `feature/distro-v2` (2026-12-02). Not yet built from this stage's scope: nothing. Left for later stages by design: the tally, finalization and pruning steps of block processing, and their terms in `NextDueTime`.

### Stage 3 — Voting agents and voting

| | |
|---|---|
| Scope | Authorise and revoke voting agents. `MsgVote` with summary and proof checks against the registries, the active algorithm version, the allocation and reward-type limits. Vote records, root summaries, per-round vote counters, daily quota counters, limit raises. Votes for an empty tree. Votes with a different snapshot height are recorded and flagged. Gasless admission for vote, authorise and revoke. The transaction-level decorators. Distro messages added to the app's gasless allowlist and router. |
| Design | DV2.F8, F9, and from F21: DV2.R239, R241, R243–R245 |
| Needs | `x/network`: `GetNodeOperator` and `IsActiveNodeOf`. |
| Done when | A vote costs the same gas for an operator with 1 license and with 10,000. A duplicate vote is rejected in `CheckTx` and is a successful no-op in a block, using no allowance. A vote that passes admission and then fails still uses allowance; duplicate, too-late and old-round votes use none. A paid vote that fails a validity check gets the same error as a gasless one. Two votes in one transaction are rejected. Too-late and wrong-round rejections pass on hand-built state. A validator's account can only authorise nodes activated under it (S-13, grant half). A new operator can vote on several open dates (S-4). |

After this stage the module accepts votes on a testnet. The shared Plan's proposed first release asks for the module to be "at least enough to accept votes", so this is the earliest point an alpha tag would be useful to the Distributor App team (section 9, Q-10).

### Before stage 4 — tally cost spike

The decision log already estimates a current-state tally at 0.35–1.4 billion gas-equivalent per block at 50,000–100,000 operators, repeated hourly while a date is unapproved (D-171's rejected alternative; that estimate was for stake, not licenses). Benchmark the license and validator reads at 10,000 and 50,000 voters before designing stage 4. If it is too slow, the tally has to be bounded or spread across blocks (O-40), which changes the stage.

### Stage 4 — Tally, approval and power caps

Carried over from the stage 1 review: a tally whose distribution has no enabled voter group never approves, as a second check behind settings validation.

| | |
|---|---|
| Scope | Voter groups: licenses, validators, trusted validators. The tally walk, eligible totals, exact decimal threshold comparison. A root whose snapshot height differs from the recorded one is tallied but cannot be approved. Scheduling: date order per type, catch-up spacing, retry interval, and respect for pause, stale and resume flags. Power caps, including a capped operator who did not vote. Approval, including the challenge window end. `RootTallies`, `DistributionRounds`, the tally and approval events, the "tally due at time t" query. |
| Design | DV2.F10, F11, F17 |
| Needs | The capped license total in `x/license` (section 7). Staking power reads (O-46). Test fixtures need validators that are licensed operators with an active node and a voting agent, because every bonded validator counts in the validator total. |
| Done when | One group short of its threshold leaves the distribution voting and the tally retries on schedule (S-7). A power cap lowers both the root total and the eligible total, for voters and non-voters (S-8). A backlog clears one date per catch-up interval (S-3). A vote after approval is rejected as too late (S-5). A root with the wrong snapshot height is not approved even when it meets every threshold. Held licenses count toward voting weight. The benchmark is recorded. |

### Stage 5 — Challenges, pausing, reset, finalization and pruning

| | |
|---|---|
| Scope | File, add evidence, support, review, uphold, dismiss, close, extend. Bond escrow and slashing. The minimum remaining window after a dismissal, close or resume. Pause and resume for a distribution or a type. Staleness from an upheld challenge, and reset to a new round. Finalization in date order with spacing, the per-block limit and the over-allocation block. A distribution with no leaves closes when it is finalized. Pruning of old-round and finalized vote records, in bounded batches. |
| Design | DV2.F12, F13, F14, F18 |
| Needs | The stage 4 weight reads: supporting a challenge records the supporter's current license weight and validator power. Bank and distribution keepers. |
| Done when | An upheld challenge marks that date and every later unfinalized date stale; reset, a new round of votes and finalization then proceed in order (S-10). A dismissal or close always leaves at least the minimum window (DV2.R164–R165; S-9's main path predates this rule and is rewritten). Pause blocks tallies and finalization; resume with a delay holds them further (S-12). A paused type neither finalizes nor pays. An empty-tree date is voted, approved, finalized and closed. |

### Stage 6 — Claims and wallet holds

| | |
|---|---|
| Scope | `MsgClaim` with per-item checks, the 256-bit claim bitmap, mint on claim, close when the last leaf is paid. Gasless self-claims with a daily quota. The license-hold check at claim time. Wallet holds and release, with history. Supply cap check. Claim bitmap pruning. `MsgClaim` added to the gasless lists. |
| Design | DV2.F15, F16 |
| Needs | `x/license` license holds and `HoldReleased`; everything except the held-leaf case can be built before they exist. Recipient accounts must exist before a gasless self-claim (O-32). |
| Done when | A double claim is rejected by the bitmap (S-16). A multi-leaf claim with one bad item pays nothing. A claim and a reset in the same block resolve correctly, and a reset is refused once any claim is paid (S-11). A leaf under a license hold is rejected before release and paid after (S-15). A wallet on hold keeps its distribution finalized, not closed. A resume delay does not block claims. Forged claims using chain-built leaf fields are rejected (S-17, cases A to C). A normal day runs end to end on the testnet (S-1). |

### Stage 7 — Genesis, catalogues, documentation and release

| | |
|---|---|
| Scope | Complete genesis export, import and validation, including the collections the Specification's list omits. Invariant registration and the genesis check that every invariant holds. Audit of the event, query and error catalogues. Past-height queries. A keeper entry point for upgrade migrations that correct a wrong snapshot record (S-18). The `access` library additions, if decided. README with the consumer guide (DV2.R228). The compatibility table. Release tooling warning for upgrades near midnight UTC (DV2.R285). Release tags. The testnet rehearsal (section 10). |
| Design | DV2.F19, F20, rest of F21 |
| Needs | All earlier stages. |
| Done when | Export then import gives identical state. Each of the 14 invariants has a test that breaks it. The full scenario suite passes, including license inflation and recovery (S-19). The local testnet runs several days unattended. The rehearsal checklist in section 10 has been run on a testnet. |

## 7. Changes needed in other modules

Checked against `v0.4.0-alpha.2`. The design documents were written against v0.2.0, where `access` was not yet its own Go module, so their dependency notes need re-reading against the current code. "Stage" is the first distro stage that cannot finish without the item.

| Module | Item | Today | Stage |
|---|---|---|---|
| `x/license` | Stored count per (holder, type) | **Exists** (`ActiveLicenseCounts`, `CountActiveLicenses`) | — |
| `x/license` | Per-type `active_count`, `HasLicenseType` | **Exists** | — |
| `x/license` | Holder accounts created on issuance | **Exists**; partly answers O-32 | — |
| `x/license` | Maintained capped total across all holders | Missing in `v0.4.0-alpha.2`. Written on the branch `feature/license-governance-threshold`, not yet merged. Copied from there (see below). | 4 |
| `x/license` | `tracking_start_height` and `TrackingStartHeight` | **Dropped** (section 2) | — |
| `x/license` | License holds chosen at issue, explicit release, `HoldReleased`. Held licenses must keep counting in the stored counts and the capped total. | Missing. In the first release (section 2). A hold never touches the stored counts, so held licenses keep counting in the capped total without extra work. | 6 |
| `x/license` | `issue_height`, `revoke_height`, `CountAt`, `TotalAt`, `LicensesActiveAt` | **Dropped** (section 2). Never used by distro. The Distributor App queries a node at the day's height instead, so its operators need nodes that keep that height: a few days back normally, longer during a backlog or after a reset. | — |
| `x/license` | License IDs and holders in issue and revoke events | Missing; proposed | Not blocking |
| `x/network` | `last_status_time` | **Exists** | — |
| `x/network` | Gasless router that accepts another module's messages | **Exists** (`AdmissionRouter.Merge`) | — |
| `x/network` | `GetNodeOperator` and `IsActiveNodeOf` | `GetNode` and `IsActiveNode` exist; these are thin additions | 3 |
| `x/network` | Gasless caps large enough for a claim | `max_gasless_gas` 300,000 by default, `max_gasless_tx_bytes` 50,000. A 50-item gasless claim with proofs may exceed both; unmeasured. | 6 |
| `x/network` | Node-key signature on `MsgActivateNode` | Missing | Not a code dependency, but voting agents are only trustworthy once it exists. Required before any network enables voting. |
| `x/network` | Activation keeps requiring an active license | **Exists**; must not regress (DV2.R268) | — |
| `x/network` | `NodesActiveOn(date)` query | Missing | Not used by distro. Needed by the Distributor App. |
| `access` | `ClearAll`, `RevokeAllFrom`, a grant limit per module; optional renounce | Missing; open (O-30) | 7 at the earliest |

The Node Labs SDK Plan proposes shipping the `x/license` and `x/network` changes in one release and Distro V2 in the next, and leaves "whether they ship together" to the team. With the height changes dropped, little is left on the `x/license` side, and what remains fits either answer.

**The capped total: what is copied**

The code is in `x/license/keeper/voting_total.go` and `x/license/types/voting_config.go`, with hooks in `keeper.go`, `invariants.go`, `migrator.go` and `keys.go`. It was read on 2026-11-23 before it was committed to `feature/license-governance-threshold`, and that branch is not merged, so it may still change; the copy is taken when distro's `x/license` work starts, not before. If the branch has merged by then, nothing is copied and distro reads what is there.

| Copied | Not copied (governance only) |
|---|---|
| `VotingConfig`: counted types with a weight each, and a per-holder cap; given to the keeper by the app through `WithVotingConfig` | `VotingParams` (quorum and thresholds) and its update message |
| `CappedVotingTotal`, one stored number, adjusted in `AddActiveLicense` and `removeActiveLicense`, the only writers of the per-holder counts | `LicenseTallies`, the per-proposal tally records |
| `CappedUnits(holder)` and `GetCappedVotingTotal`, the two reads distro's tally needs | The `govtally` package and the gov keeper wiring |
| The stored fingerprint of the configuration, and the check that fails when the binary's configuration differs from the one the total was built under | The check that governance can start (`CheckGovernanceStartup`) |
| `RebuildCappedVotingTotal`, the migration that backfills it, and the invariant that recomputes it | |

What this changes in distro:

- No `license_weights` or per-holder cap setting, and no message to change them. Changing either takes a chain upgrade that runs the rebuild.
- A vote's cost is unchanged: a voter's weight is one read per counted type.
- The license group's eligible total is one read. Power caps are still subtracted by distro, as the design has it.
- The names say "voting" and the comments say "governance". They are accurate enough for distro's use and are left alone, so both pieces of work stay identical.

Either piece of work may land first. Both would add the same store prefixes (6 and 7), the same error code (1121), consensus version 3 and the same 2-to-3 migration, so two independent copies conflict on merge. Q-15 covers how to avoid that. License holds need store prefixes of their own, clear of 6 to 9, which the governance work uses.

## 8. Scenario tests

The design's scenarios S-1 to S-19 become integration tests. The module Plan lists six that still describe the superseded snapshot design. The check for this revision found more: ten need substantive rewriting and five need light edits.

| # | Tests | First runnable | Rewrite |
|---|---|---|---|
| S-1 | A normal day, end to end | Stage 6 | Yes |
| S-2 | Halt across midnight | Stage 2 | Minor |
| S-3 | Backlog clears at the catch-up pace | Stage 4; finalizations at 5 | Yes |
| S-4 | Several distributions voting at once | Stage 3 | Partly |
| S-5 | Late vote rejected | Stage 4 | Yes; the filtering half is out of scope (O-34) |
| S-6 | Changing a vote, duplicates, the per-round limit | Stage 3; old-round case at 5 | Light |
| S-7 | One group meets its threshold, another does not | Stage 4 | Yes |
| S-8 | Power cap | Stage 4 | Yes |
| S-9 | Challenge filed, then dismissed | Stage 5 | Yes, for the minimum-window rule (D-228) |
| S-10 | Upheld challenge, stale dates, reset | Stage 5 | Light |
| S-11 | Claims and resets in the same block | Stage 6 | No |
| S-12 | Pause and resume with a delay | Stage 5; claim case at 6 | Light |
| S-13 | A validator's voting account needs a license | Stage 3 and 4 | Yes |
| S-14 | License revoked and re-issued the same day | `x/license` track; hold part at 6 | Yes |
| S-15 | Leaf under a license hold, before and after release | Stage 6 | No |
| S-16 | Double claim rejected | Stage 6 | No |
| S-17 | Forged proofs | Stage 1 for the tree; stage 6 for claims | No |
| S-18 | Wrong snapshot height fixed by an upgrade | Stage 7 | Timing only |
| S-19 | License inflation attack and recovery | Stage 7 | Yes; revocation is now the recovery |

## 9. Open questions

"Lean" is a suggestion for discussion. Items with an O-number are the design's own; Q-numbers are new in this plan.

### Blocking stage 1

| # | Question | Lean |
|---|---|---|
| O-8 | Default thresholds, group enablement and challenge bond | **Decided 2026-11-23.** Each network sets its own; stage 1 uses the neutral defaults the design's settings table gives. |
| O-35 | Default and range of `tally_interval_minutes` | **Decided 2026-11-23.** 60, range 1–1440. |
| O-47 | Does lockstep ship in the first release? Lockstep is an active decision (D-54, D-210); leaving it out is a deferral to record. | **Decided 2026-11-23: deferred.** The `WAITING` status and the `lockstep` setting stay in the proto. The setting must be false in the first release; setting it to true is rejected. |
| O-49 | `base_decimals` has no message | **Decided 2026-11-23.** Set in genesis or the deploying upgrade only. |
| Q-1 | The reward-type totals hash sorts pairs "by reward type ID", but the ID in a leaf is a hash of the string. Sort by string or by hash? | **Working decision 2026-11-23: sort by the 32-byte hash**, as unsigned bytes in strictly ascending order (section 2 and section 4.1). Still to agree with the SDK team before golden vectors are cut. |
| Q-2 | Should `mempool_recheck_enabled` exist as a setting when the feature is out? | **Decided 2026-11-23: left out.** The feature has no current design (O-34), so there is no fixed shape to reserve. Adding a setting later is not a breaking change. |

### Blocking stage 2

| # | Question | Lean |
|---|---|---|
| O-26 | The startup check on PreBlocker order "if the SDK exposes the order" | **Adopted when stage 2 started, 2026-12-02.** Check in the app constructor, where the order is set. |
| Q-3 | Pruning is skipped in blocks where nothing is due, because the idle-block shortcut jumps past it and `NextDueTime` has no pruning term. | **Adopted when stage 2 started, 2026-12-02.** Add "pruning backlog exists" to the due check. This gives up the "two reads, one write" cost only while a backlog remains. Pruning itself is stage 5; stage 2 leaves room for the term. |
| Q-4 | What happens when a distribution is created for a day no algorithm version covers? | **Adopted when stage 2 started, 2026-12-02.** Reject registration of a distribution type until a version covers its start day. |
| — | DV2.R58 (no end-of-block work) and DV2.R71 (the status index) are "proposed, not yet decided" | **Adopted when stage 2 started, 2026-12-02.** Both. |

### Blocking stage 3

| # | Question | Lean |
|---|---|---|
| O-31 | Do vote and grant quotas bind paid transactions? | Gasless only, as DV2.R245 states for now. |
| O-34 | Late-vote filtering under scheduled tallies | Out of the first release, as proposed. |
| O-43 | Three rejections have no named error: an over-long `reason`, an empty ruling reason, extending a waiting distribution. The first is needed in stage 3. | Name them in the stage 3 and stage 5 proto reviews. |
| Q-5 | Daily quota counters (votes per node, grants per operator, self-claims per claimer) have no store, genesis entry or pruning rule in the design. | Own collections keyed by UTC day, pruned with the other records, exported in genesis. |
| Q-6 | Do the memo and one-vote rules apply to messages nested in authz or group executions? | Yes; the decorators should unwrap nested messages. Needs confirming. |
| — | Undecided in the requirements: votes survive agent revocation (R79); the whole vote-limit raise message and how limits combine (R99, R100); rejecting a vote over a reward-type limit (R106); storing each root's summary at its first vote (R107) | Adopt as written. |

### Blocking stage 4

| # | Question | Lean |
|---|---|---|
| Q-14 | The capped total exists only on a chain whose app gives `x/license` a weight configuration. What does distro do on a chain without one? | The license voter group cannot be enabled there, and the app refuses to start if distro has it enabled with no configuration. |
| Q-15 | The same capped-total code is planned in two pieces of work, and either may land first (section 7). How is a double landing avoided? | Land it once, as its own small change that both build on. If that is not possible, the second to land must match the first exactly: store prefixes, fingerprint format, error code and migration. |
| O-38 | How does `x/license` learn distro's weights and per-holder cap? | **Answered by the section 2 decision.** None of the design's three options: the weights and cap are fixed in each chain's app and given to `x/license` at start-up. Distro has no settings for them and only reads the results. |
| O-40 | Does a tally need a bound, or to be spread across blocks? | Decide from the spike. |
| O-46 | Which staking value is "current bonded power"? | The power stored at the last validator-set update (`GetLastValidatorPower`, `GetLastTotalPower`), as proposed. |
| O-45 | A group with zero eligible weight, or one that simply does not vote, blocks approval, and disabling the group does not reach open distributions. | No lean. Needs a recovery path. |
| O-39 | At each tally, are roots that lost every vote deleted from `RootTallies`? The proposal to delete sits against "kept permanently" (DV2.R218). | Replace the current round's set at each tally; keep earlier rounds. |
| O-36, O-37 | Audit hash encoding; writing tally weights onto vote records | Hash chain as proposed, stored at approval only. Skip per-vote weights. If they are added later, do not reuse the field numbers reserved in section 4.5. |
| O-41 | A governance change to weights or the per-holder cap reaches every unapproved distribution at its next tally. Intended? | **No longer applies.** Governance cannot change them; only a chain upgrade can, and it rebuilds the total. An upgrade that does so still reaches every unapproved distribution. |
| O-48 | Store the trusted set size in `eligible`? | Yes. |

**On hooks.** Revision 1 suggested `x/license` emit issue and revoke hooks so distro could keep the capped total itself. That is withdrawn as a lean. D-234 places the capped total in `x/license`, so adopting hooks means amending that decision, not answering O-38. Hooks were also rejected twice under the earlier snapshot design (D-129, D-180), for avoiding new state and coupling between modules. Neither rejection weighed a tally-time total, so the option is not ruled out on merit, but it is a design change to raise deliberately, not an implementation choice.

### Blocking stage 5

| # | Question | Lean |
|---|---|---|
| O-44 | `max_challenges_per_challenger` allows 1–10, but the index holds one challenge per challenger. Both limits are governance settings by decision (D-109). | Index by challenge ID as well, so the setting works as decided. |
| Q-7 | `EventFinalizationBlocked` is emitted "once", which needs a stored marker the distribution record does not have. | Add a flag to the record. |
| — | Undecided in the requirements: ruling straight from open (R159); the per-block finalization limit (R182) | Adopt as written. |

### Blocking stage 6

| # | Question | Lean |
|---|---|---|
| O-32 | Accounts for recipients who never held tokens | License holders already get an account at issuance. Remaining cases: delegators and validators, who have accounts by definition. Confirm no recipient class is left over. |
| Q-8 | Can a gasless self-claim of `max_claims_per_msg` items fit within `x/network`'s gasless gas and byte caps? | Measure in stage 6. If not, give gasless claims their own lower item limit. |
| Q-9 | A leaf whose recipient the bank module refuses can never be paid, so its distribution never closes and its bitmap is never pruned. | Accept and document; claim services skip such leaves, as the Needs document proposes. |
| — | Undecided in the requirements: the per-claimer daily quota counter (R195) | Adopt as written. |

### Open from the stage 2 audit

| # | Question | Lean |
|---|---|---|
| Q-16 | The app now has two upgrade handlers with placeholder names: the older license and network migration, and the one that adds distro. This binary cannot run the older one, because it mounts the distro store and the SDK refuses to load a chain without it unless the pending upgrade adds it. The governance branch adds a third handler and edits the older one. Which handlers does the release ship? | Decide when the placeholder names are replaced, across both branches: one handler per release that does everything pending. Until then both stay as they are. When the governance branch merges, its handler must also record due snapshots first. |
| Q-17 | Query requests take `YYYY-MM-DD`, but responses return the stored records, which hold Unix day numbers. The design asks for dates in queries (DV2.R59). | No lean. Returning dates needs a response type per record, or a date stored beside each day as `Snapshot` already does. Settle in the proto review before a release fixes the query shapes. |
| Q-18 | `MsgUpdateRewardType` replaces the description, claim rule and enabled flag together, so a message that leaves `enabled` out disables the reward type. | Split it the same way as the distribution type message, in stage 6 when reward types gain behaviour. |

### Blocking stage 7

| # | Question | Lean |
|---|---|---|
| O-30 | Grant clearing in the `access` library. Renounce is optional; clear-all and revoke-all are simply undecided. | Build after the core. |
| O-17 | Switch-over, per network. With one upgrade and no phases (section 2), what remains is small: how the old mechanism's payment for the upgrade day is minted, and the exact figure for `emitted_before` (section 10). | The network's decision; nothing left for the module to add. |
| Q-10 | Cut an alpha tag after stage 3, so the Distributor App can vote against a testnet? | Yes, if the SDK team wants it. |
| Q-11 | How does an upgrade migration correct a wrong snapshot record (S-18) or a wrong stored allocation? The design says it "is for the upgrade to define". | Export keeper methods that delete and re-record one day's snapshot and distributions. |
| — | Undecided in the requirements: past-height queries (R230); the genesis contents and validation list (R232, R233) | Adopt as written, with the additions in stage 7's scope. |

## 10. Deploying on a chain, and replacing TSC's module

The shared module carries no TSC-specific code (D-199).

**Standing rules for any chain**

- Every upgrade handler calls `RecordDueSnapshots` before running migrations (DV2.R284). This applies to every later upgrade on every chain, including this repository's `app/upgrades.go`, not only the upgrade that deploys the module.
- The app wires the PreBlocker directly after `x/upgrade`'s and adds the distro decorators to its ante chain.

**The deploying upgrade**

The Specification suggests dropping `distro` from the version map so the module's genesis runs. Some settings have no default (`challenge_bond` and `reward_denom`, for example), so a default genesis is not a working configuration. This plan therefore proposes a different mechanism: a keeper entry point that takes a full genesis state, called by the handler, which then sets the version map entry itself. This is a deviation from the design's example and needs agreeing.

On a chain with an old `distro` module, the handler's order is: clear every key under the old store; initialise Distro V2; set the version map. The module's first block then sets `LastSnapshotDay` and backfills nothing. A suggestion beyond the design: initialisation refuses to run if the store holds any key, so leftover state fails loudly.

**Switching over from an existing reward mechanism**

A network switches over in one chain upgrade (section 2). There are no phases on mainnet: no shadow voting, no separate switch-date proposal and no period where two systems are deployed. Call the UTC day the upgrade lands on U.

| | |
|---|---|
| Dates up to and including U | Paid by the old mechanism. Its last mint happens before the upgrade block. |
| Dates from U+1 | Paid only by Distro V2. Each type's `start_day` is U+1, set in the genesis state the upgrade handler passes in. No earlier distribution is ever created, so each date is paid by exactly one system. |
| `emitted_before` | Set once, in the same genesis state: everything minted before the upgrade. There is no pre-mint and no leftover to account for. |
| First payouts | When enough voters have authorised voting agents for a root to be approved, plus the voting and challenge periods. At TSC's settings (24 and 48 hours) that is about 3 days after U+1 ends at the earliest. |

`start_day` is U+1 and not U because U+1 is the first day that runs entirely under the new modules. The module could take U itself, since U's snapshot is recorded after the upgrade. But activity evidence for the hours of U before the upgrade may be incomplete, for example where the same upgrade introduces a field the Distributor App reads.

**Voting agents.** An operator can only authorise a voting agent once the module exists, so there is always a gap between the upgrade and the first approvable root. Nothing covers that gap and nothing needs to. The U+1 distribution opens when U+1 ends and cannot be tallied until the voting period has passed, so at TSC's settings operators have about two days after the upgrade before the first tally. If they are not ready, tallies retry on schedule, there is no deadline, and claims never expire. The first payouts are late.

**If something goes wrong after the upgrade.** The old mechanism is removed in the same upgrade, so there is nothing to fall back to without another upgrade. If roots do not agree, or a fault is found, the affected distribution type is paused or simply stays unapproved. Distributions keep being created each day, rewards accrue, and they are paid once the cause is fixed. This is the cost of a single step, and it is why the testnet rehearsal below has to run against mainnet-shaped state. The consequence is accepted (section 2).

What is left for the network to decide (O-17):

- **The old mechanism's payment for day U.** Day U ends after the old module is gone, so its amount has to be minted before the upgrade block, or by the upgrade handler. It is at most one day's allocation, known exactly from the schedule. For TSC, check that the old module's schedule check allows it on day U.
- **The figure for `emitted_before`.** For TSC, whose cap is checked against total supply, this is the denom's total supply at the upgrade block after that last mint. Confirm how tokens burned since genesis should count.

**Rehearsal on a testnet**

Everything the phases were meant to prove is proved on a testnet that mirrors mainnet, where finalization and claims can run too.

| Rehearse | Covers |
|---|---|
| A full day: snapshot, votes, approval, challenge window, finalization, claims, close | The normal path, including the claim path mainnet shadow voting could never exercise |
| An upheld challenge, the reset, and a second round of votes | Recovery from a wrong root |
| A pause and a resume with a delay | The emergency brake |
| A chain halt across midnight | Missed dates |
| The deploying upgrade itself, run against mainnet-shaped state | Clearing the old store, initialisation, `start_day`, `emitted_before` |
| Several apps calculating roots from mainnet-shaped data, compared with what the old mechanism paid for the same dates | Whether real data produces agreeing roots |
| Operators authorising voting agents after the upgrade, starting from none | The gap before the first approvable root |

One thing a testnet does not show: **whether mainnet's real voters are set up.** Grants cannot exist before the upgrade, so readiness beforehand is a matter of operators having the Distributor App installed and having done the same steps on the testnet. After the upgrade, grants are on chain, and a network can watch for validators holding comfortably more than the validator threshold, and every trusted validator, to have an active grant on a licensed node. A shortfall delays the first payouts and loses nothing.

Running the Distributor App read-only against mainnet before the upgrade (the design's "calculate-only") is still possible, because it needs nothing from this module. It is an optional extra check for the network, not a rollout phase.

This repository's part is the local testnet script: from stage 2 it starts a chain with the distro module configured, and by stage 4 its genesis includes license types, licensed validators, active nodes and voting agents. Building a testnet from a network's own mainnet state is that network's work. One known obstacle for TSC: its `x/lockup` module currently loses every lock on genesis export and import (logged there as T-3), so a testnet built from a mainnet export has no locks until that is fixed.

With the package at `distro.v2`, TSC can keep the old `distro.v1` message types registered purely for decoding historical transactions. That is TSC's choice and does not mean running the modules side by side.

## 11. Risks

- **Tally cost.** See the spike before stage 4. The existing estimate suggests this is a real constraint, not a formality.
- **Design still in draft.** Every requirement is unapproved; 14 carry "proposed, not yet decided" notes beyond the numbered open items, and 5 of the 14 invariants are still Proposed. Building ahead of approval risks rework, most of all in stages 4 and 5.
- **Stale source documents.** The Specification, Needs, Scenarios and Glossary predate D-234 and D-225 in places. Acceptance criteria in the requirements forbid some things the Specification still describes (`candidate_root`, `CapApplications`, per-version totals). When they differ, the Plan Requirements win.
- **Byte-level drift from the SDK.** Mitigated by shared golden vectors from stage 1, run in both CIs. The sort rule for reward-type totals (section 4.1) is a working decision on this side only until the SDK team agrees to it.
- **Weight can move after roots are visible.** An accepted trade-off of the tally design (redelegation is instant; licenses issued late still count). Stated so nobody treats it as a bug in review.
- **Adoption requirement.** Every bonded validator counts in the validator total, so validators without a licensed voting agent count against every root. Mainnet readiness is not rehearsed on mainnet, and grants can only be made after the upgrade, so a shortfall delays the first payouts without losing them (section 10).
- **No fallback to the old mechanism.** The single upgrade removes it. A fault found on mainnet pauses payouts until it is fixed, where the phased rollout would have left the old service paying. The testnet rehearsal against mainnet-shaped state is what keeps this risk small.
- **The capped total lands twice.** The same `x/license` code is planned in two pieces of work (section 7, Q-15). If they diverge before either lands, the stored total or its fingerprint could differ between them.
- **Scope.** 33 messages, 34 settings, 14 invariants, 253 requirements for the module and 33 more placed on other modules.

## 12. Not in this plan

- Shadow voting on mainnet, and the `finalization_enabled` setting (section 2)
- A phased rollout on mainnet: a separate switch-date proposal, a notice period, a pre-mint (section 2)
- License heights and past-height license queries in `x/license` (section 2)
- Snapshot-height voting weights (D-235), beyond the reservations in section 4.5
- F-25 stakeholder group, F-26 mempool re-check, F-27 proposal filter, F-28 delegates, F-29 liveness overrides
- Lockstep (deferred, section 2)
- Limit hooks; challenges checkable on chain; excluding fraudulent licenses from rewards
- The Distributor App SDK, the Node Software and the claim UI
- TSC's upgrade handler and upgrade date, beyond section 10

## 13. Sources and how they were checked

Read directly by the author: the F-3 Plan; the Scope and roadmap; the License Module and Network Module needs documents; the Node Labs SDK Plan and Current state; Plan Requirements for DV2.F1–F6 and F20–F23; all six documents on the TSC Distributor App product; the current TSC `x/distro` source; the relevant keepers, protos and app wiring in this repository at `v0.4.0-alpha.2`.

Read in full by four delegated reviewers, each asked to find contradictions and omissions in revision 1, with their key citations then checked against the source text: the Specification reference; the Needs document; the Scenarios; the shared Decision log, Plan, Glossary, Architecture and Overview; Plan Requirements for DV2.F7–F19 including acceptance criteria; sections 1, 2, 3 and 5 of the snapshot-weights update.

Not read: sections 4 and 6 of the snapshot-weights update (its own requirements); the Node Software documents; the Requirements authoring guide.

All twenty documents in the workspace were downloaded again on 2026-11-23. None had changed since 2026-11-03, so they are the versions this plan was written against. The F-3 Plan (*Distro V2 module — Plan*) was re-read in full that day against revision 6 of this plan. Nothing in it conflicts with this plan beyond the departures section 2 already records.

Two reviewer findings are estimates, not facts, and are marked as such above: the gasless claim exceeding `x/network`'s caps (Q-8), and the order of operations in the deploying upgrade (section 10).
