# Distro Module (`x/distro`) — implementation plan

*Status: draft for review, revision 20, 2026-12-07. Revision 11 rewrote the plan against the current design. Revision 12 brings in the fee-exemption work, which is merged into `main`, and the rebase of this branch onto it. Revision 13 records stage 2a as built. Revision 14 adds the License Module work (section 7.1). Revision 15 records its first part as built. Revision 16 records stage 3 as built. Revision 17 records its audit and the License Module merge. Revision 18 records the tally cost measurement, which stopped stage 4 before it started. Revision 19 records stage 4 as built. Revision 20 records its audit. Nothing here is decided unless section 3 says so.*

*The design this plan follows was rewritten in AppStudio on 2026-12-07 (decisions to D-147, a larger Technical reference and a new Tree format document). This plan and the code through stage 4 follow the design as it stood on 2026-12-03 and have not been brought into line with the rewrite.*

This is the build plan for the `distro` module in this repository: what is built, what has to change in it, the order the rest gets built in, what the other modules must provide, and the questions that need an answer before each stage.

Revisions 1 to 10 were written against a design that has since been archived. This revision starts again from the design that replaced it. Stages 1 and 2 were built against the archived design; section 4 lists what changes in them.

## 1. Summary

- The design is now three documents on the Distro Module feature in AppStudio, with the decisions and questions behind them (section 2). They are drafts for team review.
- About two thirds of what is built carries over unchanged: the tree and leaf format with its test vectors, the emission arithmetic, the registries, snapshot recording, owner and grants, and the module scaffold.
- The rest changes in one stage, called 2a here, before any new feature is built. The changes are concentrated in the distribution record, the type record, the settings and the block step.
- Nothing is released and no chain holds this module's state. Stage 2a can therefore renumber proto fields and remove stores freely, with no migration.
- After 2a the stages are as before: voting, the tally, challenges and pauses, claims, then genesis and release.
- Fee exemption is on `main` as a shared package, `feeexempt`, with its limits written in code, and this branch is rebased onto it (section 6). Stage 3 publishes the vote message through it. Both ship in the same release (D-133).
- Three points where this plan keeps an earlier review decision that the design documents do not yet reflect are listed in section 3. They need confirming with the design's authors.

## 2. The design this plan follows

The design is in AppStudio: Blockchain Platform workspace, product *Node Labs SDK*, feature F-33 *Distro Module*. This plan does not restate it.

| Source | Used for |
|---|---|
| *Distro Module — Plan* | How the module works and why, by area |
| *Distro Module — Technical reference* | Exact state, messages, settings, block processing, events, errors, interfaces. Every name in it is a proposal until the design's Q-15 is settled |
| *Distro Module — Scenarios* | Worked examples, which become the integration tests (section 8) |
| Decisions D-1 to D-133 and questions Q-1 to Q-47 | The record behind the documents. All decisions are "accepted"; none has been confirmed by a person yet. D-128 to D-133 are the fee-exemption decisions (feature F-43), recorded on 2026-12-03; they answer Q-29 and Q-45. |
| *Fee-Exemption — Plan* on feature F-43, and `feeexempt/README.md` in this repository | How a module publishes fee-exempt messages (section 3) |

In this document **D-n and Q-n always mean that product's decisions and questions.** This plan's own questions are **P-n** (section 9). References from earlier revisions (`DV2.R…`, `O-…`, `S-…`, and decision numbers from D-167 up) point into the archived design and are no longer used; 377 of them remain in code comments and are removed in stage 2a.

Where the three documents differ from each other, the Technical reference says the Plan and the decision records win.

## 3. Decisions

### From reviews of this plan

| Decision | Date | Against the current design |
|---|---|---|
| The module is built in this repository as `x/distro`, with its own `go.mod` | 2026-11-23 | Matches (D-1) |
| Planning stays in this document, not in AppStudio | 2026-11-16 | — |
| **Proto package is `distro.v2`** | 2026-11-16 | **Differs.** The Technical reference proposes `nodelabs.distro.v1`. All names are open (Q-15). The other modules here are `network.v1` and `license.v1`, with no `nodelabs.` prefix. |
| **No shadow voting on mainnet, and no `finalization_enabled` setting.** Rehearsal happens on a testnet. A paused type already stops approval, finalization and claims. | 2026-11-16 | **Differs.** The design keeps `finalization_enabled` as its proposal for switching over (Q-7, open). |
| **A network switches over in one upgrade.** Each type's first date is the first full UTC day after the upgrade. A pause in payouts while a fault is fixed is an accepted consequence. | 2026-11-19, confirmed 2026-11-23 | Compatible. The design leaves each network's switch-over to that network (Q-7, Q-24). |
| **The license vote weights and the per-holder cap are settings in `x/license`, which also keeps the capped total.** Distro has no settings for them. A working decision until the design answers Q-6. | 2026-12-02 | **Differs.** This is option 2 of Q-6, the option that question recommends. The documents still list `license_weights` and `max_license_units_per_holder` as Distro settings, while taking the capped total from the License Module. |
| The stakeholder voter group is in the first release, tallied the way governance tallies a proposal | 2026-12-02 | Matches (D-23, D-122, D-123) |
| Voting weights are read from current state at each tally. `x/license` gets no changes for reading licenses at a past height. | 2026-11-23 | Matches (D-6). Whether the License Module records issue and revoke heights for the Distributor App is Q-36. |
| License holds are in the first release | 2026-11-23 | Open in the design (Q-34, Q-37) |
| Lockstep is deferred. The setting stays and must be false. | 2026-11-23 | Compatible. Open in the design (Q-4); its default is false. |
| The module detects midnight itself. The SDK's `x/epochs` is not used. | 2026-11-23 | Matches (D-125) |
| **One vote per transaction binds zero-fee transactions only.** A transaction that pays a fee may carry several votes. | 2026-12-04 | Compatible. The limit is the fee-exempt list's `MaxPerTx` (D-131), which the gate applies only to zero-fee transactions. |
| **The tally checks validity at the time of the tally, for everything it reads.** A vote counts only if the agent that cast it still holds an active grant from the operator and its node is still active. A vote left standing by a revoked agent can be replaced by another of the operator's agents, for the same root too. | 2026-12-04 | Extends D-6 and D-120, which read weights, groups and thresholds at each tally. The Technical reference does not say whether the tally checks the grant again. |
| **The tally is built as designed, in one block.** Each voter's weights are read once per block and shared between the types tallied in it. | 2026-12-04 | Answers Q-2 for this plan. Measured at up to two seconds for 50,000 voters; the client chain's block time is 15 seconds. |
| **This repository's app ships no upgrade handlers.** `nodelabsd` is a test chain. What a chain's own handler needs is exported from the module (section 10). | 2026-12-03 | — |
| **Governance sets the owner with its own message, `MsgSetOwner`.** `MsgUpdateParams` never changes the owner. | 2026-12-02 | Ahead of the design. It sets the owner through the full settings update and asks whether to add this message (Q-47, which recommends it). |
| **An unconfigured module is valid and inert.** `challenge_bond` and `reward_denom` may be unset; no distribution type can exist until both are set. | 2026-12-02 | Differs in detail. The design marks both "required". The default genesis has to pass its own validation. |
| **Disabling a distribution type is one-way and has its own message.** | 2026-12-02 | Differs in detail. The design's `MsgUpdateDistributionType` carries an `enabled` field. A type that skips dates and resumes could never approve the first date after the gap. |
| Reward-type totals are sorted by the 32-byte hash of the reward type, as unsigned bytes, strictly ascending. A working decision. | 2026-11-23 | The design says "sorted by reward type ID" and encodes the ID as a hash. Still to agree with the Distributor App SDK team (P-1). |
| Smaller rules kept from the code reviews: `base_decimals` is 0 to 36 and no algorithm version's precision may exceed it; a leaf accepts only 20- or 32-byte addresses; list bounds (100 trusted members, 32 reward types per limit); a proof's length is checked before the tree library sees it; an `ErrInvalidAddress` error. | 2026-12-02 | The design is silent or agrees (addresses are "20 or 32" bytes). |

### From the fee-exemption work

Fee exemption was built first, merged into `main` on 2026-12-04 (pull request #10) and recorded as D-128 to D-133. What this module has to follow:

| Rule | Decision |
|---|---|
| The mechanism is a shared package, `feeexempt`, not part of `x/network`. It is called fee-exempt; a transaction that uses it is zero-fee. "Gasless" is dropped from names and comments. | D-128, D-129 |
| Nothing about it is stored. A module publishes its fee-exempt messages as a list in code, and the chain's app passes that list and the module's admission check to one gate. There are no fee-exemption settings, no governance message and no off switch. | D-130, D-132 |
| Each list entry gives the message type, `MaxGas`, `MaxBytes` and `MaxPerTx`. `MaxGas` and `MaxBytes` are a measurement of the costliest valid message plus 25% headroom, and a test fails if the message comes to cost more. | D-131 |
| A zero-fee transaction's gas limit is the chain's base figure plus the sum of its messages' `MaxGas`, under the chain's ceiling. One that declares more gas is rejected, so a client has to declare gas at or under its limit. Each message is also held to its own `MaxBytes`, measured as sent, and each type to its `MaxPerTx`. | D-131 |
| The figures are consensus rules. Changing one after release takes a coordinated chain upgrade. | D-130 |
| Admission runs only for zero-fee transactions, after signature verification, and what it writes is kept even when the message later fails. | Unchanged from before |
| Fee exemption ships in the same release as this module. | D-133 |

### Taken from the current design, replacing earlier decisions of this plan

| Now | Was | Decision |
|---|---|---|
| Scheduled work runs in `BeginBlock`, in any position. No startup check of block order. Upgrade handlers call nothing first. | A PreBlocker placed directly after `x/upgrade`'s, a startup check, and a call in every upgrade handler | D-8 |
| Due work is found by walking each type's dates from its last finalized date | A stored next-due time and a status index | D-125 |
| Emission limits are supplied by each network's code | Limit rules stored per type and changed by governance | D-61, D-62, D-63 |
| Approvals and finalizations each have their own catch-up spacing | One spacing | D-13 |
| Votes are limited per agent per distribution and round. No daily limit. | A daily backstop as well | D-20 |
| The trusted group is a set of operators (accounts) | Trusted validators | D-25 |
| No operator power caps | Power caps with history | D-124 |
| Thresholds and enabled groups are read at each tally | Copied onto each distribution when it is created | D-120 |
| Stale is a status | A flag | D-116 |
| A pause covers a type from an effective date onward, recorded once on the type | Separate pauses on a distribution and on a type | D-127 |
| A new distribution is created waiting at round 0 and opens in a separate step | Created voting at round 1 | D-117, D-118, D-119 |
| A ruling must give a reason. Memos are rejected on Distro transactions other than claims. | Memo rules that depended on whether the transaction paid a fee | D-126 |

## 4. What changes in the code already built

Stages 1 and 2 are on `feature/distro-v2`: about 4,800 lines of hand-written Go, 3,900 lines of tests and 2,000 lines of proto.

**Carried over unchanged**

| Part | Why it stands |
|---|---|
| `merkle` package, its test vectors and the cross-check script | The tree and leaf format is the same: SHA-256 in the RFC 6962 layout, a 288-byte reward leaf, a 352-byte summary leaf, the `0x02` join (D-71 to D-76) |
| Emission arithmetic: base amount from a halving schedule, shares, truncation to a version's precision | The same rules. It moves from stored rules to a helper a network's code calls (below). TSC's figures still reproduce exactly. |
| Reward types and algorithm versions, with their messages and queries | Unchanged (D-82, D-83) |
| Snapshot recording, the no-backfill first block, a halt across midnight | Unchanged (D-5) |
| Owner, grants, `MsgSetOwner`, `MsgTransferOwnership` | Unchanged (D-39 to D-41) |
| Module scaffold, dependency injection, CLI, date and address helpers, test utilities | Unchanged |

**Changed in stage 2a**

| Part | Built | Changes to |
|---|---|---|
| Block step | `PreBlocker`, an app startup check on its position, and a `RecordDueSnapshots` method that a chain's upgrade handler must call first | `BeginBlock`. The startup check and the method are removed. |
| Upgrade handler | The app registered a handler that added the module | Already removed, in the rebase onto `main` (section 6): `main` has no `app/upgrades.go`. The two app tests that used it register a handler of their own. The local testnet starts the module from genesis. |
| Names | "Gasless" in one error name and in settings comments | "Fee-exempt" and "zero-fee" (D-129) |
| Finding due work | `NextDueTime` store and a (type, status, date) index | Both removed. Each type keeps `last_finalized_day`, and the block step walks from the day after it. Queries that list by status scan a type's dates instead of the index. |
| Distribution status | `WAITING`, `VOTING`, `APPROVED`, `FINALIZED`, `CLOSED`, with a `stale` flag | `STALE` becomes a status. The flag goes. The distribution lists the upheld challenges that made it stale. |
| Creating a distribution | Created `VOTING` at round 1 with its earliest approval time | Created `WAITING` at round 0. Opening is its own step in the walk: round plus one, `VOTING`, earliest approval time set from three terms. A new date opens in the block that creates it unless an earlier date of its type is stale. |
| Pause fields | `paused`, `paused_at`, `pause_reason`, `resume_not_before` on the distribution and on the type | Nothing on the distribution. The type holds `paused`, `paused_from_day`, and who, when and why. No stored resume time. |
| Type record | `stale_count` | Removed. `last_finalized_day` added. |
| Thresholds and eligible totals | Copied onto the distribution at creation | Removed from the distribution. A record of each tally is added in stage 4. |
| Limit rules | Stored on the distribution type, added with `MsgAddLimitRule`, checked across types at registration | A `LimitRules` interface the chain app supplies when it builds the module. `MsgAddLimitRule` and the stored rules are removed. Registering a type checks that the network's rules cover it. The arithmetic becomes a helper package, and `nodelabsd` supplies an example for the local testnet. |
| Emission settings | A stored record (`base_decimals`, `supply_cap`, `emitted_before`) with a governance message | The governance message is removed: a limit must not change by a vote (D-61). What remains stored waits on Q-7 and Q-21 (P-2). |
| Power caps | `PowerCaps` and `CapHistory` stores and types | Removed |
| Settings | `catchup_interval_hours`, `vote_daily_backstop`, `self_claim_daily_quota`, a trusted *validator* group | `finalization_catchup_hours` added. `vote_daily_backstop` removed. `self_claim_daily_quota` removed until Q-33 is answered. The trusted group holds account addresses. |
| Voter-group rule | At least one of the license, validator and trusted groups is enabled | At least one group is enabled, and at least one enabled group's threshold is above 50% (D-121). Enabling the stakeholder group stays rejected until its tally exists (stage 4). |
| Reserved fields | Field numbers and store prefixes held for a snapshot-weights update | Removed. The current design has no such update. |
| Comments | 377 references to archived requirement IDs | Replaced with the decision they follow, or with a plain description |

Because nothing is deployed, the proto messages touched here are renumbered cleanly, with no reserved gaps.

## 5. Module shape

### 5.1 Layout

```
proto/distro/v2/          params, registry, distribution, vote, challenge, claim, genesis, query, tx
proto/distro/module/v2/   depinject module config
x/distro/
  go.mod                  own module, like x/license and x/network
  module.go  depinject.go  autocli.go
  keeper/                 one file group per stage
  types/                  keys, errors, events, params, codec, expected_keepers
  merkle/                 leaf encoding, tree join, proof checks; no keeper or store imports
  limits/                 schedule arithmetic for a network's LimitRules (new in 2a)
  ante/                   the memo decorator (stage 3)
  testutil/               mock keepers, golden-vector loader, state builders
```

### 5.2 Naming

| Item | Value |
|---|---|
| Proto package | `distro.v2` (section 3) |
| Go import path | `github.com/nodelabs-sdk/nodelabs/x/distro` |
| REST prefix | `/nodelabs/distro/...` |
| Amino names | `nodelabs/x/distro/Msg...` |
| Signer fields | `authority`, `owner`, `signer`, or the sender's own field (`agent`, `operator`, `challenger`, `supporter`, `claimer`), as the Technical reference proposes |

Message, field, error and event names follow the Technical reference's proposals, and are confirmed in the proto review at the start of the stage that introduces them (Q-15).

### 5.3 What it reads from other keepers

`x/distro` declares narrow interfaces that return plain values, so its `go.mod` imports neither `x/license` nor `x/network`.

| Keeper | Used for |
|---|---|
| License | A holder's capped weight; the capped total over all holders; `HasLicenseType`; `HoldReleased` |
| Network | `GetNodeOperator` (operator, node type, active, found) and `IsActiveNodeOf(node, operator)` |
| Staking | A validator's current bonded power and the total. For the stakeholder group: a voter's delegations, each bonded validator's tokens and shares, and total bonded tokens |
| Bank | Mint on claim; hold, return and burn challenge bonds |
| Distribution | The community pool, when slashed bonds go there |
| Account | The module account with mint and burn permission; address codecs |
| The chain app | `LimitRules`: each distribution's maximum, and optional limits on groups of reward types |

### 5.4 The block step

One `BeginBlock`, in the order the Technical reference gives:

1. If midnight has passed since the previous block, record each ended date's snapshot and create its distributions, waiting.
2. For each type, walk its dates from the day after `last_finalized_day`: finalize the first if it is approved and due; tally the first unapproved one if it is voting and due; open any that are waiting; stop at the first stale date.
3. Prune, in a bounded batch.
4. Write the previous-block record.

Stage 2a builds steps 1 and 4 and the opening part of step 2. Tallies arrive in stage 4, finalization and pruning in stage 5.

### 5.5 Sort order for the reward-type totals hash

A working decision (section 3, P-1). The summary leaf's eighth field is SHA-256 over (reward type ID ‖ amount) pairs, or all zeros when there are none. The pairs are sorted by the 32-byte reward type ID, which is the hash of the type's name, compared as unsigned bytes. The order must be strictly ascending, so a type listed twice is invalid. A vote may list its totals in any order; the module hashes each name, sorts, and rejects duplicates. The sort key is the same bytes that go into the hash, so the order can be checked without knowing the names, and byte comparison gives the same result in every language.

## 6. Build stages

Rules that apply to every stage:

1. Each rule is tested when it is written, on hand-built state. End-to-end scenarios are added in the stage that first makes them runnable (section 8).
2. Each stage ends with the module running on the local testnet.
3. Invariants and errors land with the feature that owns the state.
4. Every validity check runs in the handler as well as at admission, so a transaction that pays a fee cannot skip one.
5. Each stage starts with a proto review that confirms the names it introduces and answers that stage's open questions.

### Stage 1 — State model and foundations

Built, reviewed and pushed (2026-12-02), against the archived design.

### Stage 2 — Days, registries, lifecycle and first wiring

Built, audited and pushed (2026-12-02), against the archived design.

### Before stage 2a — rebase onto fee exemption

Done on 2026-12-04. Fee exemption was merged into `main`, and `feature/distro-v2` was rebased onto it. The rebase rewrote the branch's five commits, so the pushed branch is replaced by a force-push.

What the rebase changed in this branch's code:

- The module lists in the `Makefile` and the CI workflow, `go.mod` and `app/app.go` carry both `feeexempt` and `x/distro`.
- `app/upgrades.go` is gone, because `main` deleted it. The app no longer registers the handler that added this module, the store loader, or the wrapper that called `RecordDueSnapshots` before a handler.
- Two app tests that used those now register a handler in the test: one that calls `RecordDueSnapshots` first, as a chain's own handler must until stage 2a removes the need, and one that runs the module migrations.

Nothing else in `x/distro` changed. The module does not use fee exemption yet.

### Stage 2a — Alignment with the current design

| | |
|---|---|
| Scope | Everything in the "Changed in stage 2a" table of section 4. No new feature. |
| Needs | Nothing from other modules. An answer, or a working decision, on what stays in the stored emission settings (P-2). |
| Done when | A new date is created waiting at round 0 and opens in the same block at round 1. A date created while an earlier one is stale stays waiting. The halt-across-midnight scenario passes with both dates opening after the restart, each with a full voting period. An upgrade block that is the first after midnight records the snapshot with no call from the handler. The app starts with the module's `BeginBlock` in any position. TSC's allocation figures reproduce through a `LimitRules` implementation. Settings with no enabled group, or with no enabled threshold above 50%, are rejected. No comment cites an archived requirement. Export then import gives identical state. |

Built and audited on 2026-12-04; the audit's findings are fixed (listed after these points). What was settled while building, beyond the table in section 4:

- **Working decisions used.** P-2: the three emission values stay stored and are set at genesis only. P-3: a distribution stores its reward-type limit amounts beside its allocation.
- **Limit rules are asked once per distribution,** when it is created. Registering a type, and importing genesis, ask for the type's start date, so a type the rules do not cover cannot enter state. An error from the rules on a later date stops the chain at that block, so a network's rules must cover every date of a type they cover at all. The interface says so.
- **A type's first date is day 1 or later,** so `last_finalized_day` (first date minus one) cannot underflow.
- **The walk includes disabled types,** whose existing dates carry on, and it goes past a paused date, so a paused date still opens. Until finalization exists (stage 5) the walk reads every date of a type in each block.
- **Queries report `paused`** on a distribution, worked out from its type, because the distribution itself no longer holds it.
- **The voter-group rule is checked before each group's own ranges,** so its error is the one returned when both fail.
- **Registering a reward type does not check it against the limit rules.** The check runs the other way, when a distribution type is registered: every reward type a limit names must belong to that distribution type or be unregistered. Genesis import does not repeat it (audit finding 2).
- **Genesis accepts only what this stage can produce:** a waiting date at round 0 with nothing set from opening, or a voting date at round 1, with every field of a later stage unset, and each type's dates in an unbroken run from its first date.
- `grant_daily_quota` is still in the settings. Stage 3 removes it unless Q-25 is answered the other way.
- The app's chain tests each run in a child process, because cosmos/evm allows one chain start per process.

What the audit found and what changed (a read-only audit of the whole stage, 2026-12-04):

| # | Finding | Fix |
|---|---|---|
| 1 | Nothing compared the decimals the app's limit rules are written for with the stored `base_decimals`. A mismatch could size every allocation wrongly, or stop the chain at a later midnight. | `LimitRules` gains `Decimals()`. The module requires it to equal `base_decimals` at genesis import, when a type is registered and each time a distribution is created. |
| 2 | A reward type registered under one distribution type while another type's limit names it gave an export that would not import. | Genesis import no longer runs the ownership check. A limit that names another type's reward type never applies. |
| 3 | Genesis accepted a type with missing dates, which the block step never creates and never fills. | Genesis requires an unbroken run from the type's first date, reaching the last recorded day when the type is enabled. Pruning (stage 5) will move the lower bound. A pause reason is bounded by a fixed 4,096 bytes, not by the current setting. |
| 4 | After a restart from an export at a lower height, the next export failed validation, because stored heights were compared with the last block's height. | Heights only need to be 1 or more, and need not rise from one day's snapshot to the next. The time checks stay. After a height reset, stored heights refer to the earlier chain. |
| 5 | An invalid rule for a later date was found only when that date arrived. | The app validates its limit rules when it is built and refuses to start on an error. |
| 6 | Some tests passed for the wrong reason, and some rules had no test. | Each genesis-validation case asserts its own message. Tests added for misbehaving limit rules, both catch-up cases and a round trip with pause fields and sequences set. Each new or repaired test was seen to fail with its rule broken. |
| 7 | Genesis did not refuse every later-stage field. | It does now, and stored limits get the same id and name checks as limits from the rules. |
| 8 | The test that bans archived citations also banned D-130 to D-166. | It bans D-167 and up, and also reads the app's distro files. |
| 9 | Stale or false comments. | Corrected. |
| 10 | List queries read more than they need. | Left for stage 5, which changes those queries. |

Noted and left: genesis accepts a waiting date ahead of a voting date of the same type with no stale date between them. The next block opens it.

### Stage 3 — Voting agents and voting

| | |
|---|---|
| Scope | Authorise and revoke voting agents, up to a limit per operator. `MsgVote`: the grant, node and round checks; the summary leaf and proof; totals against the allocation and reward-type limits; the active algorithm version. Vote records, root summaries and the allowance per agent per distribution and round. A vote that states a different snapshot height is recorded and flagged. `MsgVote` published in the module's `FeeExemptMessages()` list, with `MaxGas` and `MaxBytes` measured at the largest valid vote and `MaxPerTx` of 1, and the keeper's `AdmitFeeExempt` as its admission check. The app adds that registration to its gate. The memo check. |
| Needs | `x/network`: `GetNodeOperator` and `IsActiveNodeOf`. The `feeexempt` package, which is on `main`. |
| Done when | A vote costs the same gas for an operator with 1 license and with 10,000. A duplicate vote is rejected before the mempool and is a no-op in a block, using no allowance. A vote that passes admission and then fails still uses allowance. A paid vote that fails a validity check gets the same error as a zero-fee one. Two votes in one zero-fee transaction are rejected by the gate, and two votes in one paid transaction are accepted. A test fails if the largest valid vote costs more gas or bytes than its figures. A vote fits under this app's ceilings of 700,000 gas and 50,000 bytes. A vote for a waiting or stale distribution, or naming the wrong round, is rejected. A validator's account can only authorise nodes activated under it. A memo on a vote transaction is rejected. The scenarios "Several dates voting at once" and "Changing a vote, duplicates and the vote allowance" pass, except their reset steps. |

What fee exemption settles for this stage:

- **One vote per transaction** is the list entry's `MaxPerTx` of 1. It needs no check of this module's own. It does not bind a transaction that pays a fee, which may carry several votes (P-15, answered).
- **The vote allowance** is per agent, per distribution and round (D-20), so it is counted in this module's own state. The shared daily counter helper is not used.
- **The vote's figures have to be right at release.** They are consensus rules, and a vote is the largest message so far: its proof and reward-type totals vary in size. The measurement takes the longest proof and the most totals a vote may carry.
- **Whoever sends votes must declare gas at or under the limit:** the chain's base figure plus the vote's `MaxGas`. That is a requirement on the Distributor App and the Node Software, to pass on to their teams with the test vectors.

After this stage the module accepts votes on a testnet, which is the earliest point an alpha tag is useful to the Distributor App team (P-9).

Built and audited on 2026-12-04; the audit's findings are fixed (listed after these points). As built:

- **Voting agents.** `MsgAuthorizeVotingAgent` and `MsgRevokeVotingAgent` pay a fee. A node can be authorised only by the operator it is activated under, while it is active. A revoked node can be authorised again as a new grant. `grant_daily_quota` is removed.
- **A vote's checks** run in the Technical reference's order, and the message's own checks and the state checks run both at admission and in the handler. A vote for the root the operator already backs in this round is a duplicate whichever of its agents sent it.
- **Bounds on a vote,** which the published figures depend on: at most 32 reward-type totals, a summary proof of at most 32 hashes, amounts up to 2^256 − 1, and at most 32 reward types per distribution type.
- **The vote's figures.** Measured at the largest valid vote: 388,224 gas and 6,221 bytes over the transaction's base. Published with headroom: `MaxGas` 486,000 and `MaxBytes` 7,808. A one-vote zero-fee transaction may therefore declare up to 566,000 gas and be up to 8,064 bytes, under this app's ceilings of 700,000 and 50,000. A typical vote uses 92,000 to 114,000 gas.
- **The figures must be measured again** in any later stage that makes the records a vote reads larger: the distribution record (stage 5 adds to it) and the algorithm-version record, which a vote reads twice.
- **A vote that states another snapshot height** is recorded and emits an event. Nothing is stored to mark it.
- **The memo check** also looks inside authz, group and governance-proposal messages, up to 8 levels deep. A governance proposal that carries a Distro message therefore cannot have a transaction memo (P-18).
- **Genesis and the invariants accept votes only on a voting distribution in its current round.** Stages 4 and 5 relax this when approval and resets exist.
- **The scenario "Several dates voting at once"** needs an approved date, which only a tally produces. Its test writes that record directly until stage 4.
- **On the local testnet** an unfunded voting agent sent a zero-fee vote, a duplicate was refused before the mempool, a vote with a memo was refused, and a changed vote was accepted.

What the audit found and what changed (a read-only audit of the whole stage, 2026-12-04). It found no way for an unfunded account to make the chain store anything, no way round the allowance, and no valid vote that costs more than the published figures.

| # | Finding | Fix |
|---|---|---|
| 1 | The memo check's exemption for claims named a message type that will never exist, so a claim with a memo would have been refused in stage 6. | The exemption is built from the module's real proto package, with a test. |
| 2 | Authorising an agent cost more with every grant the operator had ever had: 1.6 million gas after 1,000. | An index of each operator's active grants, and one of the nodes it has granted. The cost is the same after 200 earlier grants as after none. |
| 3 | About 16 rules had no test that failed when they were removed. | A test for each of the vote's own checks, each genesis case asserts its own message, and a test for the memo check's depth limit. |
| 4 | The vote query said "distribution not found" when the operator had not voted. | It returns its own not-found message. |
| 5 | Genesis accepted states the messages cannot produce. | A stored vote needs a grant from its operator to its agent, made no later than the vote and not revoked before it. Times are compared and heights are not, because of restarts at a lower height. |
| 6 | Two consensus rules each existed in two copies. | One function each, called by the vote handler and by genesis validation. A vote's gas did not change. |
| 7 | A comment said the memo check's position protects the allowance. | Corrected: a failed transaction's writes are discarded whatever the order. |

Known limits, left as they are:

- **Rotating agents multiplies the allowance.** The allowance is per agent (D-20), so an operator with many active nodes can rotate grants and use a full allowance for each, at two paid transactions per rotation.
- **Some failing zero-fee votes cost nothing.** A transaction check cannot see an earlier transaction in the same block, so an agent can queue votes that then fail in the block without using allowance: about ten per distribution and round at the default limit, each at most 8,064 bytes. Any funded account can do the same with ordinary transactions.
- **Group executions.** On a chain with the group module, executing a stored proposal names only its id, so the memo check cannot see a Distro message inside. This app has no group module.

For the Distributor App and Node Software teams: declare at most 566,000 gas with a zero fee and one vote per transaction; send no memo; a resent identical root is refused and uses no allowance; a vote that fails in a block still uses allowance.

### Before stage 4 — tally cost spike

The tally runs at the start of a block with no gas limit, and repeats every interval while a date is unapproved (Q-2). Benchmark the license, validator and stakeholder reads at 10,000 and 50,000 voters before designing stage 4. The stakeholder group adds one read for each delegation a voter holds. If it is too slow, the tally has to be bounded or spread across blocks, which changes the stage.

**Measured on 2026-12-04.** A prototype of the tally's reads, on the real staking and license keepers over a disk-backed store, reopened first so caches start cold. 150 bonded validators, three weighted license types per voter, 100 trusted members.

| Voters × delegations each | Licenses, validators and trusted only | All four groups, warm | All four groups, cold |
|---|---|---|---|
| 10,000 × 5 | about 50 ms | 0.20 to 0.23 s | 0.32 s |
| 50,000 × 1 | | 0.67 to 0.70 s | 1.1 s |
| 50,000 × 5 | 0.25 to 0.28 s | 1.0 to 1.2 s | 2.0 s |
| 50,000 × 20 | | 2.4 to 2.7 s | 3.3 s |

- Growth is linear in voters, and for the stakeholder group in the total number of the voters' delegations.
- The stakeholder group is most of the cost: one delegation walk per voter, the same way governance tallies a proposal. Opening that walk is over half of the time.
- Two types whose dates fall due together are tallied in the same block, which doubles the cost unless the voters' weights are read once and shared.
- A date that stays short of a threshold is tallied again at every interval.
- The license settings rebuild on disk (P-5): about 50 to 115 ms at 10,000 holders and 250 to 620 ms at 50,000, plus a commit of about 200 ms.

The first attempt at the stage stopped here: at 50,000 voters with five delegations each, one tally takes over a second. The decision (P-19, 2026-12-04) is to build the tally as designed and share one read of the voters' weights between the types tallied in a block. The client chain's block time is 15 seconds.

### Stage 4 — The tally and approval

| | |
|---|---|
| Scope | The four voter groups read from current state. The stakeholder tally: a voter's own delegations to bonded validators count for its root and are deducted from those validators; each validator that voted carries what remains. Eligible totals. Exact decimal comparison with each enabled threshold. A group with no eligible weight is never met. A root whose snapshot height differs from the record never qualifies. No approval while the voter-group settings are invalid. The tally part of the walk: date order, approval spacing, the retry interval, and no tally while the date is paused. Approval and the challenge window's end. Root tallies, the tally record, the round record, and the tally and approval events. The rule that rejects enabling the stakeholder group is removed. |
| Needs | In `x/license`: the capped total with its two settings (section 7). Staking reads (Q-19). Test fixtures need validators that are licensed operators with an active node and a voting agent, because every bonded validator counts in the validator total. |
| Done when | These scenarios pass: "One voter group meets its threshold, another doesn't"; "A backlog clears at the catch-up pace", for approvals; "A late vote is rejected"; "Weights change while a date is voting"; "Stakeholders vote their own stake"; "A validator's voting account needs a license". A change to a threshold or an enabled group applies at the next tally of a date already voting. The benchmark is recorded. |

Built on 2026-12-04 and audited; the audit's findings are fixed (listed after the cost figures). As built:

- **One pass per block (P-19).** The first tally in a block reads the settings and the four eligible totals once, and each voter's weights once, only for the groups that are enabled. Every type tallied in that block uses those figures. A test shows that a type tallied beside another gets the same records as it does tallied alone.
- **A vote counts only while it is still valid (P-20).** Each vote now records the grant it was cast under. At a tally the vote counts only if that grant still exists, is active and is for that operator and agent, and the agent is still an active node of that operator. Authorising the same node again makes a new grant, so an old vote does not come back. A skipped vote adds nothing to any group, and each tally records how many votes it counted and how many it skipped.
- **The duplicate rule changed with it.** Stage 3 refused a vote for the root the operator already backs. Now that vote is a duplicate only while the standing vote would still count. If the standing vote's agent was revoked or its node deactivated, another agent of the operator can vote the same root again. Admission and the handler apply the same rule.
- **License group.** The sum of each counted voter's capped weight, against the License Module's stored capped total. The cap is read once per block, through a read method added to `x/license` (`CappedVoteWeightReader`), and not at all while the group is disabled.
- **Validator group.** The power stored at the last validator-set update (Q-19) for the validator whose operator account voted, against the stored total power.
- **Trusted group.** The number of counted voters on the current member list, against the number of members.
- **Stakeholder group.** Computed as governance tallies a proposal. Each counted voter's delegations to bonded validators count for its root, truncated to whole tokens per delegation (P-4), and are deducted from those validators. A validator whose own vote counts carries what remains. The eligible total is the bonded tokens. A voter whose vote is skipped is treated as not having voted: its delegations stay with their validators.
- **Thresholds are compared exactly,** in whole numbers: total × 10^18 against threshold × eligible. A group with no eligible weight, or no threshold, is never met.
- **Approval.** While the voter-group settings are invalid nothing is approved, and the tally is still recorded and marked as such. Otherwise the first root in byte order that meets every enabled group, and whose summary states the recorded snapshot height, is approved. Approval copies the root, its subtree roots and its summary onto the distribution, sets the end of the challenge window to the later of now plus the challenge period and the date's minimum challenge end, and writes the round record.
- **The walk.** Only the first unapproved date of a type is tallied, and only if it is voting, due and not paused. With no approval, the next tally is one tally interval later. After an approval, the next date cannot be approved before now plus the catch-up interval. A type has at most one approval per block: with a catch-up interval of 0 the next date is tallied in the next block.
- **Records.** The current round's root tallies are rewritten at each tally and earlier rounds are kept (Q-16). Only a root with at least one counted vote has one. One tally record per round holds the latest tally: the eligible totals, the groups and thresholds in force, and the counts (Q-12, Q-20). A disabled group shows 0 in the root tallies; all four eligible totals are still recorded.
- **Events.** One for each tally and one for each approval. Each lists the ten roots with the most votes and sums the rest.
- **Queries.** Root tallies with the round's tally record, and a distribution's round records. The vote query's `counts` says whether the vote would count at a tally now: current round and still valid. The second is named `DistributionRounds`; the Technical reference calls it `RoundHistory`, to settle in stage 7.
- **Genesis** accepts approved dates, which must come before every unapproved date of their type, and the root tallies, tally records and round records, each checked against the others. An export imports to the same state.
- **Other modules.** The app passes its staking and license keepers directly. `x/distro` imports neither module. `x/license` gains one read method and nothing else.
- **The vote's figures were measured again.** The grant id adds 60 gas: 388,284 gas and 6,221 bytes at the largest valid vote. The published figures, 486,000 gas and 7,808 bytes, do not change.
- **On the local testnet** a tally approved a date from one licensed validator's vote, and a vote sent after approval was refused before the mempool. The testnet script sets the license vote weights. It cannot issue licenses on its own, because the license owner's key is not in its keyring.

Cost of the finished code, measured as the spike was: real staking, license and distro keepers over a disk-backed store, 150 bonded validators, five delegations per voter, every vote valid, the date approved.

| One tally | 10,000 voters | 50,000 voters |
|---|---|---|
| All four groups, cold | 0.39 s | 2.2 s |
| All four groups, warm | 0.24 to 0.26 s | 1.3 to 1.4 s |
| Licenses, validators and trusted only | 0.11 s | 0.51 s |
| Stakeholder group only | 0.22 s | 1.3 s |
| Every vote skipped (the validity check alone) | 0.06 s | 0.31 s |
| Two types in one block, warm | 0.33 to 0.34 s | 1.6 to 2.1 s |
| Two types in one block, cold | 0.61 s | 2.9 s |

- The validity check (P-20) is one grant read and one node read per vote: about 0.3 s at 50,000 voters. That is the difference from the spike.
- A second type in the same block adds its own votes and writes only: 0.3 to 0.7 s at 50,000.
- A permanent benchmark on the in-memory store is in the module's tests (`BenchmarkTally`): about 14 microseconds per voter for one type.

What the audit found and what changed (a read-only audit of the whole stage, 2026-12-05). It found no error in any voter group's arithmetic, nothing that could make nodes disagree, no error path in the block step an outsider can reach, and no state the chain produces that fails import.

| # | Finding | Fix |
|---|---|---|
| 1 | The vote query's `counts` looked only at the round, so it said a vote counted while every tally skipped it. | `counts` uses the tally's validity check. |
| 2 | 48 of 67 rules could be removed with every unit test of the module still passing, the stakeholder threshold among them. Six genesis cases passed for a different rule than the one they named. | A test for each rule, each genesis case asserting its own rule's message. Of 90 rules removed one at a time afterwards, the tests catch 86; the other four are a cache, a shortcut equal to the full check, a check genesis also makes, and a field nothing sets until stage 5. |
| 3 | With a catch-up interval of 0, one block tallied and approved a whole backlog. | At most one approval per type per block. The setting keeps its range. |
| 4 | The license cap was read and decoded again for every voter: about a third of the license group's read time. | Read once per block, through a new read method in `x/license` that keeps the cap rule there. |
| 5 | A node's activation key can deactivate it, which drops the operator's vote at the next tally. | None: a known limit, below. |
| 6 | Three comments still said a vote stands after its agent is revoked. | Corrected, in the public proto file too. |
| 7 | The approved root's summary was read twice at approval. | Read once. |

Three genesis conditions that could never fail were removed, each with a comment saying which other rule covers it.

Known limits, left as they are:

- **A provider can drop an operator's vote.** `x/network` lets a node be deactivated by its operator, by the node itself, or by the activation key that activated it. Deactivation is permanent, and under the validity rule (P-20) the operator's vote stops counting at the next tally. It can delay an approval and cannot cause one. The operator authorises another node and votes again.
- **A voter's delegations are not bounded.** The stakeholder group reads every delegation a voter holds, as governance does. Each one costs the voter a real delegation.
- **The vote's gas figure has little room.** The measured 388,284 gas comes to 485,355 with its headroom, 645 below the point where the published limit would become 487,000. Any stage that adds to a vote's cost must measure again.

### Stage 5 — Challenges, pausing, staleness, reset, finalization and pruning

| | |
|---|---|
| Scope | File, add evidence, support, review, uphold, dismiss, close, extend. Bond escrow and slashing. The minimum window left after a dismissal, close or resume. Pause from an effective date, moving it earlier, and resume in full or to a later date, with a delay that is applied and not stored. Staleness from an upheld challenge, covering the date and every later voting or approved date of the type. Reset to waiting. Finalization in date order with its own spacing, the per-block limit and the over-allocation block. A date with nothing to pay closes when it is finalized. Pruning in bounded batches. |
| Needs | The stage 4 weight reads, because supporting a challenge records the supporter's current weights. Bank and distribution keepers. |
| Done when | These scenarios pass: "A challenge is filed, then dismissed"; "An upheld challenge makes Nov 1–11 stale"; "Stale dates reset out of order"; "Pausing and resuming", parts (a), (b) and (d). A ruling with an empty reason is rejected. |

### Stage 6 — Claims and wallet holds

| | |
|---|---|
| Scope | `MsgClaim` with its per-item checks, the 256-bit claim bitmap, mint on claim, close when the last leaf is paid. Claims rejected on a paused finalized date. The license-hold claim rule. Wallet holds and release, with history. |
| Needs | `x/license` license holds and `HoldReleased`; everything except the held-leaf case can be built before they exist. |
| Done when | These scenarios pass: "A normal day, end to end"; "Claims and a reset in the same block"; "Pausing and resuming", part (c); "A held reward, before and after the hold is released"; "A double claim is rejected"; "A forged proof using an inner node is rejected". A claim with one bad item pays nothing. A wallet on hold keeps its distribution finalized, not closed. |

### Stage 7 — Genesis, catalogues, documentation and release

| | |
|---|---|
| Scope | Complete genesis export, import and validation. Every invariant registered, and the genesis check that each holds. Audit of the event, query and error catalogues against the Technical reference. The round-history query. A keeper entry point for an upgrade that corrects a wrong snapshot record (P-10). The README with the guide for wallets and indexers. Release tags. The testnet rehearsal (section 10). |
| Done when | Export then import gives identical state. Each invariant has a test that breaks it. The scenarios "A wrong snapshot height, fixed by an upgrade" and "A license inflation attack, and recovery" pass. The local testnet runs several days unattended. |

## 7. Changes needed in other modules

"Stage" is the first distro stage that cannot finish without the item.

| Module | Item | Today | Stage |
|---|---|---|---|
| `x/license` | A count per holder and license type; `HasLicenseType`; holder accounts created at issuance | Exists | — |
| `x/license` | Settings for each license type's vote weight and for the per-holder cap, changed by governance | Missing. A working decision (section 3, Q-6). Part L1 below. | 4 |
| `x/license` | The capped total over all holders, adjusted on every issue and revoke and rebuilt when a weight or the cap changes | Missing. Part L1 below. | 4 |
| `x/license` | License holds chosen at issue, an explicit release, `HoldReleased` | Missing (Q-37). Part L2 below; waits on P-17. | 6 |
| `x/license` | License IDs and holders in issue and revoke events | Missing. Part L1 below. | Not blocking |
| `x/network` | `GetNodeOperator` and `IsActiveNodeOf` | `GetNode` and `IsActiveNode` exist; these are thin additions | 3 |
| `x/network` | Activation keeps requiring an active license, so a validator's voting account is licensed | Exists; must not regress (D-17) | — |
| `feeexempt` | The shared package for zero-fee messages: the list entry type, the gate and the admission interface | On `main` since 2026-12-04 | 3 |
| The app | The module's registration added to the `NewGate` call. The start-up check that every listed message has a handler already exists. | One line to add | 3 |
| `access` | Clearing a replaced owner's grants | Open (Q-8) | 7 at the earliest |

**The capped total: what `x/license` needs.** One stored number: the sum over all holders of each holder's capped weight. It is adjusted wherever the per-holder counts are written. When a weight or the cap changes it is recomputed from the stored counts, in the block that executes the change, which walks every holder (P-5). Distro reads a holder's capped weight and the total, one read each. An invariant recomputes the total and compares it with the stored one.

### 7.1 The License Module work

This work is on its own branch, `feature/distro-v2-license`, cut from `feature/distro-v2` and merged back into it. It is part of the same feature and is never merged into `main` on its own. No distro stage before stage 4 needs it, so it is built alongside stages 2a and 3.

**Part L1: vote weights, the capped total and events.** Built now.

| | |
|---|---|
| Vote settings | A vote weight for each license type (a whole number, 1 or more; a type with no entry weighs 0) and a per-holder cap in the same units (0 means no cap) (D-26, D-27). Stored in `x/license`, separate from the module's `owner` setting. |
| Changing them | One message signed by governance replaces both the weights and the cap (P-16). It does not touch the owner. Every type it names must exist. |
| A holder's weight | Stored per holder: the sum over license types of the holder's active count times that type's weight, before the cap. It is adjusted wherever the per-holder counts are written, so on every issue and revoke. The capped weight is that figure, or the cap if it is lower. |
| The capped total | One stored number: the sum of every holder's capped weight. Adjusted with the holder's weight. |
| Rebuild | When the settings change, both are recomputed from the stored counts in the block that executes the change. This walks every holder with no gas limit (P-5), so it is benchmarked at 10,000 and 50,000 holders as part of this work. |
| What distro reads | A holder's capped weight, and the capped total: one read each. With no weights set both are zero, and the license group has no eligible weight (P-6). |
| Genesis | The settings are exported and imported. The per-holder weights and the total are rebuilt on import, as the per-holder counts already are. |
| Invariant | Recompute every holder's weight and the total from the counts and compare with what is stored. |
| Queries | The vote settings, one holder's weight before and after the cap, and the capped total. |
| Events | Issue and revoke events carry the license IDs and the holder, so the Distributor App can follow licenses from events. |
| Upgrade | The module's consensus version rises by one. An existing chain has no weights, so the migration has nothing to compute. |
| Not in L1 | The EVM precompile gets no new methods. License counts at past heights are not recorded (Q-36). |

Done when: issuing and revoking move a holder's weight and the total by exactly the license's weight, with and without a cap in force; a holder at the cap gains no weight from another license and loses none until it drops below the cap; changing a weight or the cap gives the same stored figures as a rebuild from nothing; the invariant fails on a tampered total; export then import gives identical figures; the benchmark's numbers are recorded here.

As built (2026-12-04). Audited, the findings fixed, and merged into `feature/distro-v2` the same day:

- **Names.** Settings `VoteSettings{weights, max_weight_per_holder}`, changed by `MsgUpdateVoteSettings`. Keeper reads `GetHolderCappedVoteWeight(holder)` and `GetTotalCappedVoteWeight()`, which are what distro's `LicenseKeeper` takes in stage 4, and `GetHolderVoteWeight(holder)` for the figure before the cap. Queries `VoteSettings`, `HolderVoteWeight` and `TotalCappedVoteWeight`.
- **Numbers.** All whole numbers. A weight is 1 to 1,000,000; the cap is any whole number. Arithmetic is checked, and an overflow fails the transaction.
- **Events.** An issue event carries the first and last license ID of its run, which are consecutive, so its size does not grow with the count. A revoke event carries each license ID followed by its holder, at most 100. A settings change emits the cap and the new capped total.
- **Holders are canonical.** A license holder must be in canonical address form, in the issue handler and in genesis, so one account cannot be counted as two holders with two caps (audit finding). Holder queries convert their input.
- **The settings message replaces everything.** Leaving the cap out removes it, and a type left out drops to weight 0.
- **Upgrade.** Consensus version 2 to 3. The migration rebuilds, which with no weights set reads nothing and stores a total of zero.
- **Cost of a rebuild (P-5),** measured in memory with three weighted license types per holder: 10,000 holders about 30 ms; 50,000 holders about 200 ms and 50,002 writes. It runs only when governance changes the settings, and at genesis. A proposal's execution is not metered; an authority that signs ordinary transactions would pay about 213 million gas at 50,000 holders, which a block would likely refuse.
- **Cost on an issue.** The settings are read once per message. With weights in force and the holder under the cap, each license adds two reads and two writes, about 8,000 gas. A holder already over the cap skips the total's write.

**Part L2: license holds.** Not started. A hold keeps a license's rewards from being claimed until the hold is released. Distro's claim rule asks `x/license` whether the hold for (recipient, license type, hold date) is released, and at what height (stage 6). The design leaves three points open (Q-37), listed as P-17.


## 8. Scenario tests

The design's scenarios become integration tests, named as the Scenarios document names them.

| Scenario | First runnable |
|---|---|
| A normal day, end to end | Stage 6 |
| The chain halts across midnight | Stage 2a |
| A backlog clears at the catch-up pace | Stage 4; finalizations at 5 |
| Several dates voting at once | Stage 3 |
| A late vote is rejected | Stage 4 |
| Changing a vote, duplicates and the vote allowance | Stage 3; the reset steps at 5 |
| One voter group meets its threshold, another doesn't | Stage 4 |
| A validator's voting account needs a license | Stage 3 for the grant; stage 4 for the tally |
| Weights change while a date is voting | Stage 4 |
| Stakeholders vote their own stake | Stage 4 |
| A challenge is filed, then dismissed | Stage 5 |
| An upheld challenge makes Nov 1–11 stale | Stage 5 |
| Stale dates reset out of order | Stage 5 |
| Claims and a reset in the same block | Stage 6 |
| Pausing and resuming | Stage 5; the claims part at 6 |
| A license revoked and re-issued on the same day | Stage 4 for vote weight. Reward validity is the Distributor App's. |
| A held reward, before and after the hold is released | Stage 6 |
| A double claim is rejected | Stage 6 |
| A forged proof using an inner node is rejected | Built in stage 1 for the tree; stage 6 for claims |
| A wrong snapshot height, fixed by an upgrade | Stage 7 |
| A license inflation attack, and recovery | Stage 7 |

## 9. Open questions

### The design's questions, by the stage they block

"Lean" is what this plan builds unless the design answers otherwise.

| Stage | Question | Lean |
|---|---|---|
| 2a | Q-31: how much of a network's emission is fixed in code | The limits come from code now (D-61). Distribution types and reward types stay registered by governance, as the Technical reference has it "for now". |
| 2a | Q-21: how base precision is set | Set in genesis or the deploying upgrade only, as built |
| 2a | Q-7: what the module provides for switching over | A first date per type and an amount minted before, as built. No `finalization_enabled` (section 3). |
| 2a | Q-15: proposed names | Follow the Technical reference, except the proto package (section 3) |
| 2a | Q-4: lockstep | Deferred; the setting must be false |
| 3 | Q-1: late votes | No filtering in the first release, as proposed |
| 3 | Q-9: do quotas bind transactions that pay a fee | Zero-fee only. Quota is counted at admission, which paid transactions skip. |
| 3 | Q-25: are voting-agent grants zero-fee | They pay a fee, like authorising an activation key in `x/network`. `grant_daily_quota` is not built. |
| 3 | Q-26: raising one distribution's vote allowance | Not built until answered |
| 3 | Q-27: recording the app's implementation and version on a vote | Record it. The field is already in the vote. |
| 3 | Q-29, Q-45: where fee exemption lives, and its timing | **Answered** by D-128 to D-133: a shared package with limits in code, on `main`, shipping with this module |
| 4 | Q-2: keeping the tally within one block | Build as designed, with weights read once per block and shared between types (P-19, answered) |
| 4 | Q-3: license-weight changes for dates already voting | They apply at the next tally. One stored total leaves no other choice. |
| 4 | Q-6: how the License Module keeps the capped total | Option 2 (section 3) |
| 4 | Q-12, Q-20: what a tally records; storing the trusted set's size | Record eligible totals, the groups and thresholds in force, and the trusted set's size |
| 4 | Q-13: the tally interval | 60 minutes, range 1 to 1,440, as built |
| 4 | Q-16: a root that has lost every vote | Rewrite the current round's set at each tally; keep earlier rounds |
| 4 | Q-19: which staking value is current bonded power | The power stored at the last validator-set update |
| 5 | Q-18: several open challenges per challenger | One per challenger per distribution and round, with the index keyed so the setting can rise |
| 5 | Q-46: what to keep after a reset | Keep everything in the first release |
| 5 | Q-47: a governance message that sets only the owner | Built (`MsgSetOwner`) |
| 6 | Q-33, Q-10: zero-fee self-claims, and recipients with no account | Claims pay a fee in the first release |
| 6 | Q-34, Q-37: claim rules and license holds | The fixed set of two rules; license holds in `x/license` (section 3) |
| 6 | Q-5, Q-35: fraudulent licenses in past rewards; replacing a held wallet | Not built; wallet holds are the tool |
| 7 | Q-17: which errors | Audit against the Technical reference's catalogue |

### This plan's own questions

| # | Question | Lean |
|---|---|---|
| P-1 | Does the Distributor App SDK team adopt the sort rule for reward-type totals (section 5.5)? | Confirm before test vectors are shared |
| P-2 | With limits in code, what stays in the stored emission settings? `base_decimals` waits on Q-21, and `supply_cap` and `emitted_before` on Q-7. | Keep the three values, set at genesis or by an upgrade only, and remove the governance message |
| P-3 | Should a distribution store its reward-type limit amounts beside its allocation? The Technical reference stores only the allocation and asks the network's code for the limits. | Store both when the distribution is created, so an upgrade that changes the rules cannot change the limits of a date already voting. The same reason the allocation is stored (D-63). |
| P-4 | The Technical reference says stake converts to tokens "by truncating per delegation", and the Plan says the rounding "follows governance". Governance does not truncate: it keeps exact decimals through the tally. | Follow the Technical reference, so stored stake totals are whole numbers. Raise the mismatch with the design's authors. |
| P-5 | Rebuilding the capped total walks every holder in one block with no gas limit. Is that acceptable at 10,000 to 50,000 holders? | **Measured 2026-12-04** (section 7.1): about 30 ms at 10,000 holders and 200 ms at 50,000, in memory. Lean: acceptable, since it runs only on a governance change. A disk-backed measurement goes with the tally spike. |
| P-6 | What does distro do on a chain where `x/license` has no vote weights set? | The license group has no eligible weight and blocks approval like any empty group (D-7). The network's genesis or deploying upgrade must set the weights before it enables the group. |
| P-7 | Do the memo rule and the one-vote rule apply to messages nested in authz or group executions? | Yes for the memo rule. A nested vote is never zero-fee, because the gate looks only at top-level messages, so the one-vote rule only needs the top level. |
| P-8 | Query requests take `YYYY-MM-DD`, but responses return stored records, which hold day numbers. | Settle in the stage 2a proto review |
| P-9 | Cut an alpha tag after stage 3, so the Distributor App can vote against a testnet? | Yes, if the SDK team wants it |
| P-10 | How does an upgrade correct a wrong snapshot record? The Scenarios document has the upgrade's migration do it. | Export a keeper method that rewrites one date's snapshot record, for stale dates only |
| P-11 | `MsgUpdateRewardType` replaces the description, claim rule and enabled flag together, so a message that omits `enabled` disables the reward type. | Split it as the distribution type message was split, in stage 6 |
| P-12 | Which upgrade handlers does the app ship? | **Answered 2026-12-03: none** (section 3). The fee-exemption work removed the app's two, and the rebase onto `main` removed the one that added this module. |
| P-13 | `EventFinalizationBlocked` is emitted "once", which needs a stored marker. | Add a flag to the distribution in stage 5 |
| P-14 | A leaf whose recipient the bank module refuses can never be paid, so its distribution never closes. | Accept and document |
| P-15 | Does "one vote per transaction" also bind a transaction that pays a fee? | **Answered 2026-12-04: no.** The limit applies to zero-fee transactions only, through the list entry's `MaxPerTx`. A paid transaction may carry several votes, and no check of this module's own is built. |
| P-16 | Are the license vote weights and cap changed through the License Module's existing settings message, which also carries the owner, or through a message of their own? | A message of their own, so a weight change can never replace the owner and the rebuild has one trigger. The same reasoning as `MsgSetOwner` in distro (section 3). |
| P-17 | License holds (Q-37): does the issuer choose a hold when issuing, or is every license of a type held? Does a hold end only when released, or expire? Who can release one? | The issuer chooses at issue. A hold ends only when released. Releasing is an action the module's owner grants, like issuing and revoking. Not built until confirmed. |
| P-18 | The memo check looks inside governance proposals as well as authz and group executions, so a proposal carrying a Distro message cannot have a transaction memo. Wanted? | Keep it. A proposal has its own metadata field, and one rule for every wrapper is simpler than an exception. |
| P-19 | The tally cost at 50,000 voters is over a second with the stakeholder group and about a quarter of a second without it (section 6, before stage 4). Build the tally as designed, change how the stakeholder group reads stake, spread the tally across blocks, or leave the stakeholder group out of the first release? | **Answered 2026-12-04: build as designed,** reading each voter's weights once per block and sharing them between types. The client chain's block time is 15 seconds, so a tally of one to two seconds is acceptable. Spreading the tally across blocks is not built. |
| P-20 | Does a vote still count at a tally after its agent's grant was revoked or its node deactivated? | **Answered 2026-12-04: no.** Validity is checked at the time of the tally, like everything else the tally reads. A vote counts only if the agent that cast it still holds an active grant from the operator and its node is still active under that operator. |

## 10. Deploying on a chain, and replacing TSC's module

**For any chain.** The app adds the module's `BeginBlock` in any position, adds the memo check to its transaction checks, adds the module's fee-exempt list and admission check to its `feeexempt` gate, and supplies its `LimitRules`.

**The deploying upgrade.** Some settings have no usable default, so a default genesis is not a working configuration. The handler calls a keeper entry point that takes a full genesis state, then sets the version map entry itself. On a chain with an older `distro` module the handler first clears every key under the old store, and initialisation refuses to run if the store holds any key. The module's first block sets the last snapshot day and backfills nothing.

**Switching over.** A network switches in one upgrade (section 3). Call the UTC day the upgrade lands on U.

| | |
|---|---|
| Dates up to and including U | Paid by the old mechanism. Its last mint happens before the upgrade block. |
| Dates from U+1 | Paid only by this module. Each type's first date is U+1, so each date is paid by exactly one system. |
| Amount minted before | Set once, in the genesis state the handler passes in |
| First payouts | Once enough voters have authorised voting agents for a root to be approved, plus the voting period and the challenge window |

If roots do not agree after the upgrade, or a fault is found, the affected type is paused or simply stays unapproved. Dates keep being created, rewards accrue, and they are paid once the cause is fixed. The old mechanism is gone, so there is no fallback without another upgrade.

**Rehearsal.** Everything a phased rollout would prove is proved on a testnet that mirrors mainnet: a full day through to claims; an upheld challenge, reset and second round; a pause and a resume with a delay; a halt across midnight; the deploying upgrade against mainnet-shaped state; several apps calculating from mainnet-shaped data; operators authorising voting agents starting from none. A testnet does not show whether mainnet's real voters are set up. Grants cannot exist before the upgrade, and a shortfall delays the first payouts without losing them.

**TSC.** The shared module carries no TSC-specific code. TSC's schedule is the Technical reference's worked example and is this repository's test case for the arithmetic. With the package at `distro.v2`, TSC can keep its old `distro.v1` message types registered for decoding historical transactions.

## 11. Risks

- **Tally cost.** A real constraint, not a formality (Q-2). The stakeholder group makes it larger.
- **The design is a draft.** No decision has been confirmed by a person, and most of the 42 questions are open. Stage 2a follows decisions that could still change. Stages 4 and 5 carry the most risk of rework.
- **Three points where this plan and the design documents disagree** (section 3): where the license weights live, shadow voting, and the proto package name. Each changes protos or settings, so they are cheapest to settle before stage 2a's proto review.
- **Byte-level drift from the Distributor App SDK.** Mitigated by shared test vectors. The sort rule is agreed on this side only (P-1).
- **Weight can move after roots are visible.** An accepted trade-off of the design. Stated so nobody treats it as a bug in review.
- **Adoption.** Every bonded validator counts in the validator total, so validators without a licensed voting agent count against every root.
- **No fallback to the old mechanism** after a network's upgrade (section 10).
- **Rebuilding the capped total** in one block is measured in memory only: about 200 ms at 50,000 holders (P-5, section 7.1). A disk-backed measurement goes with the tally spike.
- **The vote's gas and size figures are fixed in code.** If they are set too low, valid votes cannot be sent with no fee until a coordinated upgrade. If the largest vote does not fit under a chain's ceilings, the chain has to raise them in the same upgrade.

## 12. Not in this plan

- Shadow voting on mainnet and a phased rollout (section 3)
- Lockstep (deferred)
- Operator power caps (D-124)
- Challenges with evidence the chain can check (Q-22) and governance overrides for stuck challenges (Q-23), both deferred in the design
- A vote for stake holders without a voting agent
- Zero-fee grants and zero-fee self-claims, until Q-25 and Q-33 are answered
- The Distributor App SDK, the Node Software and the claim screen
- TSC's upgrade handler and upgrade date, beyond section 10

## 13. Sources

Read in full on 2026-12-03: the three Distro Module documents (Plan, Technical reference, Scenarios), all 102 decisions and all 42 questions of the Node Labs SDK product, and the fee-exemption plan on feature F-43. For revision 12, on 2026-12-04: decisions D-128 to D-133, the rewritten F-43 plan, and `docs/fee-exemption-implementation-plan.md` (revision 11) and `feeexempt/README.md` on `main`. The stakeholder tally was checked against the SDK's governance tally at the pinned version, v0.53.8. The built code was compared with the Technical reference's state, settings and block-processing sections; section 4 is the result.

Not read for this revision: the Distributor App product's documents, and the License Module, Network Module and Module Access features, which have no documents yet.
