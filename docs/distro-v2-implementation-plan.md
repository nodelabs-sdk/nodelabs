# Distro Module (`x/distro`) — implementation plan

*Status: draft for review, revision 59, 2026-12-30. Revision 11 rewrote the plan against the design of 2026-12-03. Revision 12 brings in the fee-exemption work, which is merged into `main`, and the rebase of this branch onto it. Revision 13 records stage 2a as built. Revision 14 adds the License Module work (section 7.1). Revision 15 records its first part as built. Revision 16 records stage 3 as built. Revision 17 records its audit and the License Module merge. Revision 18 records the tally cost measurement, which stopped stage 4 before it started. Revision 19 records stage 4 as built. Revision 20 records its audit. Revision 21 brings the plan into line with the design as it was rewritten on 2026-12-07: section 4.2 lists what changes in the code already built, and stage 4a makes those changes. Revision 22 records stage 4a part 1 as built and audited. Revision 23 records stage 4a part 2 and License part L2 as built and audited, and the fee-exemption additions as merged. Revision 24 records stage 4a part 3 as built and audited, which completes stage 4a. Revision 25 splits stage 5 into three parts and records the first, finalization, as built and audited. Revision 26 records the second, challenges. Revision 27 records the third, pausing, staleness, reset and pruning, which completes stage 5. Revision 28 splits stage 6 into two parts and records the first, claims, as built and audited. Revision 29 records the second, wallet holds, which completes stage 6. Revision 30 splits stage 7 into two parts and records the first, the remaining code, as built and audited. Revision 31 records the second, the README and the audit of the whole module, which completes the stage's code. Revision 32 brings the plan into line with the design as it was saved again late on 2026-12-07 (section 4.3 and stage 8), and records stage 8 part 1 as built and audited. Revision 33 records part 2, which completes stage 8. Revision 34 records the decision that the checks on limit rules refuse only at genesis (section 3, P-29). Nothing here is decided unless section 3 says so. Revision 35 records the decisions of 2026-12-08 for TSC's deployment (section 10) and closes the open half of P-29. Revision 36 records the License Module's entry point for holding licenses that already exist (section 7.1) and four more TSC decisions of the same day (section 10). Revision 37 records that the first date is fixed in code and need not be the day after the upgrade (section 10). Revision 38 records that TSC's first date may also be the upgrade day itself (section 10). Revision 39 records the deploying upgrade with a first date in the past, tested, and the check it was missing (section 10). Revision 40 records the fixes from the funds-safety audit of 2026-12-09 (sections 7.1 and 10) and the owner's launch values for TSC (section 10). Revision 41 records TSC's voter groups at launch (section 10). Revision 42 records the two actions that let a grant holder change the trusted members, which departs from D-25 (section 4), and brings TSC's launch values up to date, with the results of its size tests (section 10). Revision 43 records stage 9, which brings the module into line with the design as it stood on 2026-12-11 (sections 3, 4.4 and 6): the voter-group threshold rules, two changed defaults, halving cycles counted in calendar years and a consensus version a network can raise; and TSC's values of the same day (section 10). Revision 44 records stage 10, which brings the module into line with the design as it stood on 2026-12-14 (sections 3, 4.5 and 6): claims that skip leaves already paid, checks of what is minted against the schedule at each claim and at finalization, votes kept per round, pruning only after finalization, precision out of the chain's records and two new queries; and a hold period on the license type (section 7.1). Revision 45 records stage 11, which brings the module into line with the design as it stood on 2026-12-15 (sections 3, 4.6 and 6): leaves that start with the leaf type alone, the tree format version stated once in the summary leaf and set for each date by the network's code, algorithm versions that name no format, and no source data hash. Revision 46 records stage 12, built the same day from two more feedback items (sections 3, 4.7 and 6): type IDs written into leaves as text, and reward types defined per algorithm version in each network's code. Revision 47 opens stage 13, which brings the module and the License Module into line with the design as it stood on 2026-12-16 (sections 3, 4.8 and 6): voter groups and license weights in coded configuration, a network's own claim check and actions, claims that fail unless the sender chooses to skip, optional attributes and a new attributes hash. Revision 48 records stage 14 as built and reviewed, which brings the module into line with the design as it stood on 2026-12-17 (sections 3, 4.9 and 6): algorithms defined only in each network's code, with their distribution types and reward types; a claim that names the reasons it skips; a maximum supply; claim chunks kept unless a network turns pruning on. Revision 49 records stage 15 as built and reviewed, which closes the differences between the code and what the design's tasks T-10, T-18 and T-19 ask (section 4.10): no stored emission settings, three unused errors removed, and the wording of error texts. Revision 50 adds stage 16, the fixes from the code audit of 2026-12-17 (section 4.11), and notes three decisions recorded in the design after stage 15 that are not built. Revision 51 records stage 17 as built and reviewed, which brings the module into line with the design as it stood on 2026-12-18 (section 4.12): each network writes its own emission schedule and limit rules, the module limits only each distribution type's allocation and the date's schedule, and every network supplies a check of each summary. Revision 52 records stage 18 as built and reviewed: an exception, off unless a chain turns it on, that keeps nodes on older software working after the upgrade (section 6, and section 15 of the fee-exemption plan). Revision 53 records stage 19 as built and reviewed, which brings the module into line with the design as it stood on 2026-12-21 (sections 4.13 and 6): a minimum challenge window, voter groups that every network must define, wallet holds out of the module, a supply check that is always on, and fee-exempt claims for the sender's own rewards where a network turns them on. Revision 54 records stage 20 as built and reviewed, from three decisions accepted later the same day (sections 4.14 and 6): the owner can remove everything one account holds or every grant in a module, and a holder can give up its own actions, in the shared access library and the three modules that use it. Revision 55 records stage 21 as built and reviewed, from task T-35 of 2026-12-22 (sections 4.15 and 6): the distribution type and distribution queries return flat entries, a date range is read from its first date, and one query, `ClaimedRewards`, gives every claimed reward of a date in place of `ClaimStatus`. Revision 56 records stage 22 as built and reviewed, at the owner's word of 2026-12-22 and not from the design (sections 4.16 and 6): the Distro, License and Network Modules and the fee-exemption gate record Prometheus metrics through the Cosmos SDK's telemetry package, with no change to what a block computes. Revision 57 plans stages 23 to 26 from the design read on 2026-12-28 (section 4.17): the 52 Distro Module tasks T-39 to T-91 of the project *Decentralized Distro Phase 2*, which change the stored records, add an end-of-block step, pruning settings and an audit, and bring the queries in line with the new Query reference. The owner said to build them as code changes only, with no release. Stages 23 and 24 are built and reviewed (section 6). Revision 58 brings in the design read on 2026-12-29 (section 4.18): 47 more tasks for this module, which give every date outside storage one name and form and change most of the challenge, pause, resume, claim and trusted operator messages and their events. The query stage is split in two and four stages are added, 26 to 31. The owner said to build them all, still as code changes only. Stages 25 to 31 are built and reviewed (section 6), which completes the tasks of both design reads; they were released as `v0.4.3-alpha.12`. Revision 59 brings in the design read on 2026-12-30 (section 4.19): 33 more tasks for this module, T-154 to T-187, from a review of every event and error, with edits to 21 of the tasks already built. They rename and trim events, replace some with lines in the node's log, rename reasons and errors, and add two queries. Three stages are added, 32 to 34. The owner said to build them all, as code changes only. Stages 32 to 34 are built and reviewed, the gaps found when their tasks and the earlier ones were checked are closed, and the `Actions` queries of the License and Network modules are changed as T-104 and T-105 have them (section 6); they were released as `v0.4.3-alpha.13`.*

This is the build plan for the `distro` module in this repository: what is built, what has to change in it, the order the rest gets built in, what the other modules must provide, and the questions that need an answer before each stage.

Revisions 1 to 10 were written against a design that has since been archived. Revision 11 started again from the design that replaced it, and stage 2a brought stages 1 and 2 into line with it. That design was rewritten on 2026-12-07, after stages 2a, 3 and 4 were built. The stage records in section 6 describe each stage as it was built, so stages 2a to 4 use the names and rules of the 2026-12-03 design. Section 4.2 and stage 4a say what changes.

## 1. Summary

- The design is four documents on the Distro Module feature in AppStudio, with the decisions and questions behind them (section 2). They are drafts for team review, and they were rewritten on 2026-12-07.
- Stages 1 to 4 are built and pushed: state and registries, snapshots and the block step, voting agents and voting, the tally and approval. They follow the design as it stood on 2026-12-03.
- The rewrite changes a good part of that code (section 4.2). The largest changes: distribution types and reward types move from governance messages into each network's code; the settings split into governance parameters and a coded configuration; voting agents are stored differently and limited per day; the summary leaf gains a field; the block step makes three passes.
- What carries over unchanged: the tree layout and the reward leaf, the emission arithmetic, the tally's arithmetic for all four voter groups, the vote's checks, the memo check, owner and grants, and the License Module work.
- The changes are made in one alignment stage, 4a, in three parts, before any new feature is built. Part 1 is built and audited (2026-12-07). Nothing is released and no chain holds this module's state, so 4a renumbers proto fields and removes stores freely, with no migration.
- After 4a the stages are as before: challenges and pauses, claims, then genesis and release. Their scope is updated for the rewrite.
- Fee exemption, on `main` since 2026-12-04, needs two additions for stage 4a and a third that waits on a design question (section 7).
- The design was saved again late on 2026-12-07, after stage 4a had started from that morning's copy. Stages 5 to 7 were built on the earlier copy, and the difference was found on 2026-12-08. Stage 8 closes it in two parts (section 4.3). Both are built and audited (2026-12-08): part 1 is the summary leaf's layout, the vote message and the voting-agent names; part 2 is the emission limits, which the module no longer stores and reads from the network's code at each check.
- The design changed again on 2026-12-10 and 2026-12-11 (D-153 to D-156, two defaults), and TSC's own design for its `v4.3` upgrade was read for the first time on 2026-12-11. Stage 9 closes both differences (section 4.4). It is built and reviewed (2026-12-11).
- The design changed again by 2026-12-14 (D-162, D-164 to D-166, D-168 to D-170). Stage 10 closes the difference (section 4.5) and gives the license type a hold period, which TSC's Nano rewards need (section 7.1). It is built and reviewed (2026-12-14). It changes stored records and messages, so state written by `v0.4.3-alpha.1` cannot be read by this code.
- Shadow voting stays out of this plan (section 3). Five other points where the plan keeps a decision of its own are listed there: the license vote weights stay in `x/license`, a vote does not count once its agent's grant is revoked, governance sets the owner with its own message, a tally records four figures the design does not, and two parameter minimums stay low for local testing.

## 2. The design this plan follows

The design is in AppStudio: Blockchain Platform workspace, product *Node Labs SDK*, feature F-33 *Distro Module*. This plan does not restate it.

| Source | Used for |
|---|---|
| *Distro Module — Plan* | How the module works and why, by area |
| *Distro Module — Technical reference* | Exact state, messages, parameters, coded configuration, block processing, events, errors, interfaces. Its names are proposals until the requirements are approved; the proto package is decided (D-134) |
| *Distro Module — Tree format* | The byte format of the reward tree: hashing, the root, each leaf. New on 2026-12-07 |
| *Distro Module — Scenarios* | Worked examples, which become the integration tests (section 8) |
| Decisions D-1 to D-170 and questions Q-1 to Q-63 | The record behind the documents. D-162, D-164 to D-166 and D-168 to D-170 were recorded from 2026-12-11 to 2026-12-14 and are this product's; D-157 to D-161, D-163 and D-167 belong to other products in the workspace. D-162 replaces D-69. D-164 to D-166 answer Q-32, D-169 answers Q-46, and Q-21 is no longer asked. D-153 to D-156 and Q-54 to Q-56 were recorded on 2026-12-10 and 2026-12-11 (D-152 belongs to another product in the workspace); D-154 replaces D-25's rule on who changes the trusted members. D-148 to D-151 were recorded late on 2026-12-07 with the documents' last save (21:55 UTC), and D-63 is superseded by D-148. The documents are now titled *Plan*, *Technical Reference*, *Tree Format* and *Scenarios*. On 2026-12-08 about thirty decisions were reworded, with no rule changed. No decision has been confirmed by a person yet; three of the fee-exemption decisions (D-131 to D-133) are still "proposed". D-128 to D-133 are the fee-exemption decisions (feature F-43). D-134 to D-147 were recorded from 2026-12-04 to 2026-12-07. 32 questions are open. |
| *Fee-Exemption — Plan* on feature F-43, and `feeexempt/README.md` in this repository | How a module publishes fee-exempt messages (section 3) |
| TSC's own design: TSC Blockchain workspace, product *TSC Chain*, feature F-3 *Distro Module* (Plan and Technical Reference), with decisions D-1 to D-15 of that product | The values TSC sets and the shape of its schedule (section 10). First read on 2026-12-11. Where this plan cites it, it says "TSC's design"; a bare D-n never means that product |

In this document **D-n and Q-n always mean that product's decisions and questions.** This plan's own questions are **P-n** (section 9). References from earlier revisions (`DV2.R…`, `O-…`, `S-…`, and decision numbers from D-167 up) point into the archived design and are no longer used. Stage 2a removed them from the code.

Where the documents differ from each other, the Technical reference says the decision records win, then the Plan. The Technical reference marks each item as decided (with its D-n), open (with its Q-n) or proposed. This plan follows all three kinds, except where section 3 says otherwise.

## 3. Decisions

### From reviews of this plan

| Decision | Date | Against the current design |
|---|---|---|
| The module is built in this repository as `x/distro`, with its own `go.mod` | 2026-11-23 | Matches (D-1) |
| Planning stays in this document, not in AppStudio | 2026-11-16 | — |
| Proto package is `distro.v2` | 2026-11-16 | Matches (D-134, recorded 2026-12-04) |
| **No shadow voting.** Nothing is built for approving dates without paying them. Rehearsal happens on a testnet. A paused type already stops approval, finalization and claims. | 2026-11-16; left out again when the plan was aligned, 2026-12-07 | **Differs.** The design plans shadow voting (Q-7) and asks how a type moves from it to paying (Q-51). Both are open. Its `finalization_enabled` setting is gone. |
| **A network switches over in one upgrade.** Each type's first date is the first full UTC day after the upgrade. A pause in payouts while a fault is fixed is an accepted consequence. | 2026-11-19, confirmed 2026-11-23 | Compatible. Each type's first date is in the network's code (D-137), and the design leaves each network's switch-over to that network (Q-7, Q-24). |
| **The license vote weights and the per-holder cap are settings in `x/license`, which also keeps the capped total.** Distro has no settings for them. A working decision until the design answers Q-6. | 2026-12-02; built and merged 2026-12-04 | **Differs.** This is option 2 of Q-6, the option that question recommends; Q-6 is still open. The documents list the weights and the cap as Distro parameters (`voting.groups.license`), while taking the capped total from the License Module. They also make a weight a decimal; here it is a whole number (P-23). **Superseded 2026-12-16 (stage 13):** the design made the license weights and the cap coded Distro configuration (D-176, D-178), and `x/license` keeps no vote settings, no holder weights and no capped total. |
| The stakeholder voter group is in the first release, tallied the way governance tallies a proposal | 2026-12-02 | Matches (D-23, D-122, D-123) |
| Voting weights are read from current state at each tally. `x/license` gets no changes for reading licenses at a past height. | 2026-11-23 | Matches (D-6). Whether the License Module records issue and revoke heights for the Distributor App is Q-36. |
| License holds are in the first release. The issuer chooses a hold when issuing, it ends only when released, and releasing is an action the owner grants. | 2026-11-23; the three rules 2026-12-07 | Open in the design (Q-34, Q-37) **Superseded 2026-12-16 (stage 13):** `x/license` keeps no license holds; a network holds rewards with its own claim check (D-181). |
| Lockstep is deferred. The setting stays and must be false. | 2026-11-23 | Compatible. Open in the design (Q-4); its default is false. |
| The module detects midnight itself. The SDK's `x/epochs` is not used. | 2026-11-23 | Matches (D-125) |
| **One vote per transaction binds zero-fee transactions only.** A transaction that pays a fee may carry several votes. | 2026-12-04 | Compatible. The limit is the fee-exempt list's `MaxPerTx` (D-131), which the gate applies only to zero-fee transactions. The vote allowance is a different limit, and it does bind paid transactions (D-142, below). |
| **The tally checks validity at the time of the tally, for everything it reads.** A vote counts only if the agent that cast it still holds an active grant from the operator and its node is still active. A vote left standing by a revoked agent can be replaced by another of the operator's agents, for the same root too. | 2026-12-04 | **Differs from a proposal.** Extends D-6 and D-120, which read weights, groups and thresholds at each tally. No decision record covers a revoked agent's vote. The Technical reference proposes that votes already cast stand after a revoke. To raise with the design's authors (P-20). |
| **The tally is built as designed, in one block.** Each voter's weights are read once per block and shared between the types tallied in it. | 2026-12-04 | Answers Q-2 for this plan. Measured at up to two seconds for 50,000 voters; the client chain's block time is 15 seconds. |
| **The checks on the network's limit rules refuse only at genesis.** At a later start a failure is logged and the node carries on: votes for that type fail, and its tallies and finalizations wait, until the rules are fixed. The limit rules must not be able to halt a node or the chain. | 2026-12-08 | **Differs.** The design refuses to start when "the limit rules don't cover a type", at genesis and at every start. Answers P-29. |
| **This repository's app ships no upgrade handlers.** `nodelabsd` is a test chain. What a chain's own handler needs is exported from the module (section 10). | 2026-12-03 | — |
| **Governance sets the owner with its own message, `MsgSetOwner`.** `MsgUpdateParams` never changes the owner. | 2026-12-02 | Ahead of the design. It sets the owner through the full settings update and asks whether to add this message (Q-47, which recommends it). |
| **The default genesis passes its own validation.** The challenge bond may be unset, and a challenge cannot be filed until it is set. | 2026-12-02, restated 2026-12-07 | Differs in detail. The design marks the bond "required" with an empty default. The reward denomination is no longer a setting: it is a config value, required when the app is built. |
| Reward-type totals are sorted by the bytes of the reward type ID strings, ascending, as the Tree Format now states. A type listed twice is invalid. | 2026-12-08 | Agrees. Until stage 8 part 1 the pairs were sorted by the hash of the ID, a working decision of 2026-11-23 made while the design only said "sorted by reward type ID" (P-1, now closed). |
| Smaller rules kept from the code reviews: `base_decimals` is 0 to 36 and no algorithm version's precision may exceed it; the network's limit rules state their decimals and must match it; a leaf accepts only 20- or 32-byte addresses; at most 32 reward types per limit and per distribution type; a proof's length is checked before the tree library sees it; an `ErrInvalidAddress` error. | 2026-12-02 | The design is silent or agrees (addresses are "20 or 32" bytes). The bound of 100 trusted members is dropped: the design sets no limit. |
| **The challenge period's minimum stays 0, and the tally interval's stays 1 minute.** A local test chain needs to reach approval, finalization and claims quickly. A network sets longer values in its own parameters: 24 hours or more for the challenge period. | 2026-12-07 | **Differs in two ranges.** The design allows a challenge period of 24 hours to 30 days and a tally interval of 10 minutes to 24 hours. The defaults, 72 hours and 60 minutes, are the same. The design's own question on the tally interval (Q-13) recommends 1 minute. |
| **While the trusted group is disabled, a tally does not read the trusted members and an approval records none.** | 2026-12-07 | Differs in detail. The design records the trusted set at every approval and sets no limit on its size. Enabled, the set is recorded as the design has it. |
| **`nodelabsd`'s first date can be set when it is built.** It is a fixed date in code, and `make sh-testnet` builds for the day the local chain starts. | 2026-12-07 | Compatible. The design fixes each network's first dates in its code (D-137); this is the test chain's own code. |
| **A tally records how many votes it counted and skipped, whether the groups were valid, and how many roots it saw.** | 2026-12-04 | Additions to the design's tally record, which has none of the four (P-24). |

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

### Taken from the 2026-12-03 design, replacing earlier decisions of this plan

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

### Taken from the 2026-12-07 design, replacing what stages 1 to 4 built

Section 4.2 gives the detail of each change. Stage 4a makes them.

| Now | Was | Decision |
|---|---|---|
| Distribution types and reward types are defined in each network's code and change only in an upgrade. A type has a first date and may have a last date. | Registered, updated and disabled by governance messages, and stored | D-136, D-137 |
| A snapshot is a height. Snapshots run from the earliest type's first date, every day. Nothing is written on an ordinary block. | A height and a time, and the last block's height and time written every block | D-135, D-8, D-125 |
| Values that change only in an upgrade are a coded configuration the app passes in. Governance parameters are grouped, and every length of time is a duration. | One flat set of settings in hours and minutes | Proposed in the Technical reference; Q-48 |
| The trusted members are kept in their own store and changed by add and remove messages | A list inside the settings, at most 100 | D-25 |
| A voting agent's grant is stored under the agent and deleted on revoke. An operator has a daily limit on grant changes. | Grant records with an id and a status, kept after revoke. No daily limit. | D-16, D-142 |
| The vote allowance and the daily grant limit bind paid transactions too, counted in the handler | Counted at admission only, so zero-fee transactions only | D-142 |
| Votes must be fee-exempt, or the module refuses to start. Grant and revoke messages may be fee-exempt, as each network chooses. | No check at start. Grant and revoke always pay. | D-143 |
| The main summary leaf has 12 fields and 384 bytes: the reward denomination is added | 11 fields, 352 bytes | D-146 |
| An algorithm version is a number, an effective date, a precision and a tree format version. It can be changed or removed before it takes effect. | A description, a link, three hashes and test-vector roots; register only | D-83, D-147 |
| The block step makes three passes over a type's dates: finalize, approve, open. A distribution moves at most one step per block. | One pass | D-125 |
| A challenge is rejected, not dismissed. The time after approval is the challenge period. Settings are parameters. A message fails; it is not "rejected". | The earlier words | The Plan's glossary |

### Taken from the design as saved again on 2026-12-07, replacing what stages 1 to 7 built

Section 4.3 gives the detail. Stage 8 makes the changes.

| Now | Was | Decision | Part |
|---|---|---|---|
| The distribution summary leaf keeps 12 fields and 384 bytes in a new order: the reward denomination at offset 160, the reward total at 192, the source data hash at 320, and last the summary leaf count, which includes the leaf itself and is at least 1 | The extra-leaf count at 160, which left the leaf itself out, and the denomination last | Tree Format, D-76, D-146 | 1 |
| The reward-type totals hash orders its pairs by the reward type ID strings | By the hash of each ID | Tree Format | 1 |
| A vote's `summary` is the stored `DistributionSummary`, which carries the algorithm version. `VoteSummary` and the vote's own `algorithm_version` are gone, on the message and on the stored vote | A separate `VoteSummary` and a version field | Technical Reference, `MsgVote` | 1 |
| A vote's implementation is optional. If sent, its ID is 1 to `limits.max_implementation_id_bytes` characters (default 32, range 16 to 64) | Required; `limits.max_text_bytes`, default 256, range 32 to 4096 | Technical Reference | 1 |
| Voting agents are "authorized", not "granted": `AgentChangeCounters`, `authorized_height` and `authorized_time`, `ErrVotingAgentNotFound`, `ErrNotVotingAgentOperator`, `ErrVotingAgentChangeLimit` | `GrantChangeCounters`, `granted_height` and `granted_time`, `ErrGrantNotFound`, `ErrNotGrantOwner`, `ErrGrantQuotaExceeded` | D-16, D-143 as reworded | 1 |
| No limit is stored on a distribution. The module reads the limits from the network's code when a vote is cast, at the approving tally and at finalization. After finalization the approved total is the only limit on claims | `allocation` and the reward-type limit amounts stored when a distribution is created | D-148, superseding D-63 | 2 |
| The limit rules receive the algorithm version in effect for the date, and read no state | They received a precision | D-149 | 2 |
| A limit rule that fails, panics or does not support the date's algorithm version never halts the chain: a vote fails, and a tally or finalization waits and tries again | An error stopped the chain | D-150 | 2 |
| An algorithm version may name a tree format version the running code does not support yet. Votes and claims for its dates fail until an upgrade adds it | Registration refused it and the node refused to start | D-151 | 2 |
| Query `Limits`, and a new query `SupportedAlgorithmVersions` | Query `Allocation` | Technical Reference | 2 |

### Taken from the design of 2026-12-10 and 2026-12-11, replacing what stages 1 to 8 built

Section 4.4 gives the detail. Stage 9 makes the changes.

| Now | Was | Decision |
|---|---|---|
| An enabled voter group's threshold is above 50% and at most 100%. A disabled group's threshold is 0, so enabling a group sets its threshold and disabling it clears it. Parameters and genesis that break either rule are refused with `ErrInvalidVoterGroups` | A disabled group could keep any threshold in range; a bad threshold failed with `ErrInvalidParams` | D-156 |
| At a tally, an enabled group whose stored threshold is outside that range is never met, so nothing is approved | The tally compared against whatever threshold was stored | D-155 |
| Default parameters: license on at 66.7%, validator on at 66.7%, stakeholder off at 0, trusted off at 0 | Stakeholder off at 66.7%, trusted off at 100% | D-156 |
| Default `limits.max_proof_depth` 32 | 40 | Technical Reference |
| Default `performance.max_finalizations_per_block` 10 | 100 | Technical Reference |
| The trusted members are changed by a holder of `trusted.add` or `trusted.remove`. The code already did this (revision 42); it now cites D-154 | Cited as a departure from D-25 | D-154 |
| A halving schedule may count its cycles in calendar years, each cycle's amount divided by that cycle's own number of days | Cycles of a fixed number of days only | TSC's design (section 10) |
| A network may raise the consensus version this module reports. The module's own version stays 1 | Always 1 | The owner, 2026-12-11 |

D-153 (a type's start date alone decides which dates have distributions) describes what was already built.

**Kept, where the design differs or leaves it open:**

- **Governance can still send the two trusted-member messages directly.** D-154 gives them to grant holders, and whether governance may also send protected messages is the design's open question Q-56. The owner's word of 2026-12-09 was that governance keeps the ability.
- **The voter-group settings stay parameters.** Moving them into each network's code is open (Q-55).
- **Pruning is as built in stage 5.** How the module should prune is open again (Q-54).
- **The license vote weights stay in `x/license`,** as whole numbers with a cap per holder. TSC's design lists them as Distro parameters. Which module should hold them is a question raised in TSC's product on 2026-12-11 and not answered.

### Taken from the design of 2026-12-14, replacing what stages 1 to 9 built

Section 4.5 gives the detail. Stage 10 makes the changes.

| Now | Was | Decision |
|---|---|---|
| A claim skips a leaf that is already paid: it is checked like any other, proof and claim rule included, and then not paid, not counted and given no event. Any other failing leaf still fails the whole message. The response lists the leaves paid, the leaves skipped and the amount paid | A leaf already paid failed the whole message with `ErrAlreadyClaimed`; the response held only the amount | D-162, replacing D-69 |
| The module keeps a finalized total beside its minted total. A claim that pays fails if the minted total would pass the finalized total, or the schedule's emission from the earliest type's first date through the day before the block's date | A minted total only, checked against the fixed supply cap | D-166 |
| Where a network turns it on (`supply.check`, with `supply.base`), a claim that pays fails if the reward coin's total supply would pass `supply.base` plus the schedule's total through the day before | Not there | D-164 |
| A date is finalized only if, across every type with a distribution on that date, the allocations together and the approved, finalized and closed totals together are each within that date's scheduled emission | Each type checked on its own | D-165 |
| The network's limit rules give the schedule: the emission for one date, and the total from its first date through a date | Allocations and reward-type limits only | D-164 to D-166 |
| An algorithm version is a number, an effective date and a tree format version. The precision is part of the network's limit rules, as steps by date, and the module never truncates to it or checks it | Each version carried a precision, checked against `base_decimals`, and an allocation had to be truncated to it | D-170 |
| Votes are stored by type, date, round and operator. A new round writes new records and leaves earlier rounds' votes in place | By type, date and operator: a vote in a new round overwrote the last round's | D-168 |
| The votes and the vote counters of every round are pruned once the date is finalized, and not before. Nothing is pruned at staleness, reset or reopening | Votes pruned at finalization; vote counters never | D-169, answering Q-46 |
| Query `UnfinalizedDistributions` gives, for each type, its last finalized date, its pause and every later distribution. Query `Totals` gives the two totals and the schedule figures a claim is checked against. `Vote` takes a round | `VotingDistributions`; no totals query; `Vote` answered for the current round only | Technical Reference |

The tree format now states the order of reward leaves and proposes a commitment leaf. Neither changes this module: it never reads the order, and it only counts summary leaves, of which it already accepts more than one.

**Kept, where the design differs or leaves it open:**

- **The fixed supply cap stays as well.** The design has no `supply_cap` or `emitted_before`; D-164 to D-166 answer the question they stood in for. The owner's word of 2026-12-14 was to keep them beside the new checks, as a limit that does not depend on the schedule's code. `base_decimals` and the check of the rules' decimals stay too.
- **A resend to a date that has closed still fails.** D-162 says a claim sent again succeeds and pays nothing. The Technical Reference also says a closed date refuses claims, and a date closes when its last leaf is paid, after which its claim records are pruned. The code follows the second rule, so the last resend to a fully paid date fails with `ErrDistributionClosed`. The difference is owed to the design.
- **A reward-type group's cap is the allocation times its share, rounded down to a whole base unit.** With the precision out of the module, it cannot truncate the group's amount further. A network whose algorithm truncates group pools to its precision has a cap up to one precision unit above its own pool, and never below it.
- **A vote for the root an operator already holds is still accepted when the standing vote no longer counts** (P-20), as before.
- **How pruning is tracked and batched is as built in stage 5,** with vote counters added. That part of Q-54 is still open.

### Taken from the design of 2026-12-15, replacing what stages 1 to 10 built

Section 4.6 gives the detail. Stage 11 makes the changes. They come from two feedback items on the design: FB-2, accepted on 2026-12-15 as D-172 and D-173, and FB-5, which the owner said that day to build although it was not yet accepted.

| Now | Was | Decision |
|---|---|---|
| Every leaf's first field holds the leaf type alone: 1 for a reward, 2 for the distribution summary, 3 for a commitment. The other 31 bytes of the field are reserved and zero | The first field held the leaf type and the format version together | D-172, replacing D-74 |
| The distribution summary leaf states the tree's format version once, as its second field. Its 12 fields are in a new order: leaf type, format version, chain ID, distribution type, date, algorithm version, snapshot height, denomination, reward count, reward total, reward-type totals hash, summary leaf count | No field for the version; the fields in another order | D-172 |
| The summary holds no source data hash, in the leaf or in `DistributionSummary` | A 32-byte source data hash that nothing defined and the chain never checked | FB-5 |
| Each network's code says which tree format version applies to each date, through `TreeFormats`, given to the keeper when the app is built. It changes only in a software upgrade | Each algorithm version named its format | D-173, replacing D-147 |
| An algorithm version is a number and an effective date. The two governance messages and their events carry no format | It also carried a tree format version | D-173, D-170 |
| A vote's summary must state the date's version under the running code (`ErrWrongFormatVersion`), and the code must support it (`ErrUnsupportedFormatVersion`). At the tally, a root that states another version never qualifies | The format was that of the date's algorithm version | D-173, D-151 |
| A claim builds its leaves in the version stored with the approved summary, and never asks the network's code | It looked up the format of the summary's algorithm version | D-173 |
| Queries `TreeFormatVersion` (a date's version, and whether the code supports it) and `TreeFormatVersionsInUse` (the versions of distributions that are not closed). `SupportedAlgorithmVersions` reports the limit rules only | Format support reported with each algorithm version | Technical Reference |

**Kept, where the design differs or leaves it open:**

- **The summary leaf has 12 fields.** The Tree Format document of 2026-12-15 still lists the source data hash as "to be decided", which would make 13. FB-5 removes it and FB-2's own table has 12.
- **A network's answer of 0, or a panic in its code, means the date has no usable version.** The design gives `TreeFormatVersionForDate` no error. Votes for such a date fail with `ErrUnsupportedFormatVersion`, the tally approves nothing for it, and the queries report version 0, not supported. Nothing halts.
- **The tally approves nothing for a date whose version the running code does not support.** The design says only that a root stating another version never qualifies. A root in an unsupported version could never be claimed, so it is not approved either.
- **Not built:** the Technical Reference's proposed start-up rule that records a reward type's attribute fields when it is first seen. It has no store or genesis entry in the design, and FB-6 replaces it.

### Taken from feedback items FB-4 and FB-6 of 2026-12-15, replacing what stages 1 to 11 built

Section 4.7 gives the detail. Stage 12 makes the changes. Both items were in review, with no decision recorded and no document changed, when they were built on the owner's word.

| Now | Was | Item |
|---|---|---|
| A distribution type ID or reward type ID of up to 32 bytes goes into a leaf as its text, padded with zeros to 32 bytes. A longer one goes in as its SHA-256. The pairs in the reward-type totals hash use the same encoding. The chain ID is still hashed | Every ID went in as its SHA-256 | FB-4 |
| A coded value, `limits.allow_long_reward_type_ids`, says whether a network's reward type IDs may be longer than 32 bytes. It is off by default, so every ID can be read from the leaf | Reward type IDs up to 64 bytes, always | FB-4 |
| Each algorithm version lists, in the network's code, the reward types of each distribution type, with their attribute fields and claim rules. A distribution type carries no reward types | One list of reward types per distribution type, for every date | FB-6 |
| A vote's reward types are checked against the list of the version active for its date. A claim takes its reward type, its fields and its claim rule from the version stored with the approved summary | Both read the one list | FB-6 |
| A reward type applies on the dates whose version lists it. It has no last date of its own | `RewardType.end_day`, and a start-up rule on it | FB-6 |
| Registering an algorithm version fails if the running code does not define it | Any unused number could be registered | FB-6 |
| Nothing about reward types is checked against state at start-up. A version the code does not define fails the votes and claims under it and stops nothing | A node refused to start if a stored summary named a reward type that was not usable on its date | FB-6 |
| Queries `RewardType` and `RewardTypes` take an algorithm version and return its fingerprint. `AlgorithmVersionsInUse` lists the versions of distributions that are not closed. `SupportedAlgorithmVersions` says whether the code defines each version | Reward types listed with their distribution type | FB-6 |

**Chosen here, where the items are silent:**

- **The owner's word of 2026-12-15: nothing is recorded in state.** A mistake in the code's definitions must only make claims fail. FB-6 was rewritten to say the same.
- **Errors.** A version the code does not define is `ErrUnsupportedAlgorithmVersion`, at registration, at a vote and at a claim. A reward type that is not in a defined version's list is `ErrUnknownRewardType`.
- **One check at genesis.** For each type, the version active on its first date not yet finalized must be defined in code. A failure refuses a genesis import, and at a restart it is logged once and nothing else, as the limit rules' coverage check is treated.
- **The fingerprint's encoding is this module's.** It is SHA-256 over the version number and, in ascending ID order, each distribution type and each of its reward types, with the fields in their declared order and the claim rule, every variable part preceded by its length. Descriptions are left out. The README gives it byte by byte.
- **The fingerprint lives in the module.** FB-6 lists the test helper under the Distributor App SDK. Claims read the chain's definitions, so the chain's own repository has to be able to pin them.
- **A changed claim rule is not a failed claim.** FB-6 says no funds are at risk when definitions change. That holds for fields. A claim rule that is loosened for an old version lets a held reward be claimed early, to the right wallet and in the right amount. The pinned fingerprint covers claim rules, and is the guard.
- **`AlgorithmVersionsInUse` is its own query,** not one with `TreeFormatVersionsInUse`.

### Taken from the design of 2026-12-16, replacing what stages 1 to 12 built

Section 4.8 gives the detail. Stage 13 makes the changes. The design's decisions D-176 to D-186 are accepted and none is confirmed; the owner said on 2026-12-16 to build them before the next release.

| Now | Was | Decision |
|---|---|---|
| The enabled voter groups and their thresholds are coded configuration, `voting.groups`. `MsgUpdateParams` cannot change them, and a change takes a software upgrade | Parameters, changed by governance | D-178 |
| The voter-group rule is checked when the keeper is built, and a node does not start with a configuration that breaks it. The tally keeps the rule as a guard | Checked on every parameters change, at genesis and in an upgrade's migration | D-121, D-155, D-178 |
| Each license type's vote weight and the per-holder cap are coded configuration, under `voting.groups.license`. Weights and the cap are decimals | Settings in `x/license`, whole numbers, changed by governance | D-176 |
| Each tally works out the license group's total from every holder's active licenses, with the cap applied, at most once per block. Nothing is stored | A capped total kept by `x/license` and adjusted on every issue and revoke | D-177 |
| Reward types have no claim rules. A network's code can pass the keeper its own claim check, which can only refuse a reward, with its reasons | A claim rule on each reward type: none, or a license hold read from `x/license` | D-179 |
| A claim pays every reward or fails. The sender can choose to skip rewards already paid (`skip_already_paid`) and ineligible rewards (`skip_ineligible`). An invalid item always fails the message | A claim skipped what was already claimed and failed on a held wallet, a paused date or an unmet claim rule | D-180, replacing D-162 |
| A reward is ineligible if its wallet is on hold, its date is paused, or the network's check refuses it. All three are checked and every reason is reported | Each was its own error, and the first one found failed the message | D-78, D-180, D-181 |
| A closed distribution's rewards are already paid | A claim on a closed distribution failed on its status | D-67 |
| The response gives every item's result: paid, already paid or ineligible, with the reasons. A failed claim's error text gives how many rewards stopped it and the first 10 | Two lists, claimed and skipped | D-181 |
| A network can pass the keeper its own actions, each scoped to a distribution type or not. They are granted, revoked and checked like the module's own | Only the module's own actions | D-182 |
| Action names are one or more categories and then the action, separated by dots. `trusted.add` and `trusted.remove` are now `trusted.operators.add` and `trusted.operators.remove` | Two-part names | D-183 |
| A claim sends each attribute value as text in one exact form for its kind. `""` means an optional field has no value | Looser forms were read | D-184 |
| An attribute field can be optional, set per algorithm version. No value is different from zero | Every field had a value | D-185 |
| The attributes hash is SHA-256 over each value's own SHA-256, in field order, with 32 zero bytes for a field with no value. If no field has a value it is 32 zero bytes | SHA-256 over the encoded values joined together | D-186 |
| A version's fingerprint covers each field's name, kind and whether it is optional, and no claim rule | Name, kind and the claim rule | D-174, D-185 |
| Store prefixes from 128 up are left to a network's own collections | Not stated | Technical reference section 2 |
| `x/license` keeps no vote settings, no holder weights, no capped total and no license holds | Parts L1 and L2 of section 7.1 | D-176, D-177, Q-37 |

**Chosen here, where the design is silent or only proposes:**

- **License weights are required only while the license group is enabled.** The design lists them as required. A network that leaves the group off may leave them out; any it does list are still checked (each type once, each weight above 0, a cap of 0 or more).
- **Thresholds are compared exactly.** A root's license weight is a decimal now. The tally compares it with the threshold by whole-number arithmetic on both sides, with no rounding, as it does for the other groups.
- **The license total is worked out when the first tally of a block needs it,** and kept only for that block's tallies, in memory. A block with no tally, or with the license group off, never walks the holders.
- **Holders are read as bech32 text** from `x/license`, not as addresses, so walking them decodes nothing. The design's interface is proposed.
- **A license type named in the weights that `x/license` does not have** counts 0, and is logged once at the start-up check. It never stops a node.
- **A tally's record stores the license weights and the cap** with the groups and thresholds it used, since they are part of the same configuration value.
- **The claim check runs on a copy of state that is thrown away,** so nothing it writes is kept, and no event it emits is kept either. The gas it uses counts. An error from it fails the message, and a panic is not caught.
- **The claim check's reasons are reported as given.** The module does not check their names.
- **A network's actions are checked when the keeper is built:** at least two parts, the design's characters, none repeated, and a first part that is not `distribution`, `challenge`, `wallet`, `trusted` or `claim`. A bad one stops the node with `ErrInvalidTypeConfig`.
- **`approval.lockstep` stays** as a value that must be false. The note on Q-4 says to remove it, and the Technical reference still lists it.
- **Message fields keep their numbers where their meaning is unchanged, and a removed field's number is reserved.** The claim response's new fields take new numbers.
- **`x/license` goes back to consensus version 2,** the version mainnet runs. With the vote settings and holds gone, what it stores is what version 2 stores, so there is nothing to migrate. Versions 3 and 4 existed only on test networks, which are rebuilt, and their two migration steps are removed. The store prefixes and field numbers the removed parts used are not reused.
- **The tree format is still version 1.** The attributes hash changes in place, as the Tree format allows until the first mainnet release. Every root with an attribute changes.

### Taken from the design of 2026-12-17, replacing what stages 1 to 13 built

Section 4.9 gives the detail. Stage 14 makes the changes. The design's decisions D-187 to D-195 are accepted and none is confirmed; the owner said on 2026-12-17 to build them and hold the release.

| Now | Was | Decision |
|---|---|---|
| An algorithm is a number, an effective date and a list of distribution types, each with its reward types, all in the network's code. Nothing about it is stored. No message registers, changes or removes one | Algorithm versions stored on chain, set in genesis and by three governance messages; reward types per version in code | D-190, D-191, D-192, replacing D-82, D-83, D-174 |
| A distribution type's first date is the effective date of the first algorithm that lists it. Its last date is the day before the first later algorithm that leaves it out | A start date and an optional end date on each type in code | D-192, replacing D-153 and D-136 |
| A type that an algorithm leaves out cannot be listed again by a later one. The node does not start with code that breaks this | Not stated | D-193 |
| A distribution type and a reward type are only an ID | Each had a description | D-195 |
| The algorithm a summary names must be the one the code gives for the date. Checked at each vote, at the tally, at finalization and at each claim. The node does not start if an approved date, or a finalized date that is not closed, names another algorithm or one the code no longer defines | A claim used the version stored with the summary; a version the code no longer defined only failed votes and claims | D-194 |
| No fingerprint. The test helper compares each algorithm in a network's code with a copy written out in its test. The `Algorithm(s)` query returns the definitions | A fingerprint per version, pinned in tests and returned by a query | D-192 |
| A claim names the reasons for which a reward is skipped, in `skip`. A reward is skipped only if every one of its reasons is named. Already paid is a reason, `claim.already_paid` | Two yes/no fields | D-180, reworded |
| A paused date always fails the claim. So do a recipient the chain cannot pay and an amount below 1 | A paused date was a reason, and could be skipped | D-180 |
| A network's claim check lists every reason it can give | Reasons were reported as given | D-179, D-180 |
| A claim never takes the number of rewards paid above the number in the distribution, and fails if the status does not match what has been paid | The claim chunks and the amount limit only | D-187 |
| Claim chunks are kept after a distribution closes, unless the network turns on `performance.prune_claim_chunks` | Pruned once the distribution closed | D-188 |
| A network can set `supply.max_supply`. A claim fails if it would take the reward coin's total supply above it | A stored supply cap, counted against what the module minted plus an amount emitted before | D-189; D-2 reworded |
| A stale date's challenge period cannot be extended | Any date not yet finalized | D-50, reworded |
| The errors are the Technical reference's catalogue, with new ones for an empty claim or hold, a repeated wallet, a bond that is not set, a challenge period that cannot be extended, an unknown skip reason and the maximum supply | Q-17 open | Q-17, answered |
| The Tree format has no commitment leaf. Leaf types from 3 up are reserved | Proposed | Tree format |

**Chosen here, where the design is silent or only proposes:**

- **The stored supply cap and the amount emitted before are removed.** The owner said on 2026-12-14 to keep a fixed cap when the design had none. The design now has one, `supply.max_supply`, and rejects the stored amount, so the design's replaces this plan's. `base_decimals` stays in the stored emission settings, as built.
- **An algorithm's effective date may differ by network.** The algorithms are a value the app passes the keeper when it is built, so an app that serves several chains can work the effective date out from the chain ID, as it does today for the types' first date.
- **A renamed error keeps its code,** where its meaning is unchanged. `ErrDistributionPaused` returns with the code it had, 1162. A new error takes a new code, and a retired code is not reused.
- **A renamed field keeps its number.** A removed field's number and name are reserved.
- **A network's reasons are checked when the keeper is built:** at least two parts, the same characters as an action name, none repeated, and a first part that is not `claim`. A claim fails with `ErrInvalidTypeConfig` if the check gives a reason it did not list.
- **The start-up check of approved and finalized dates** reads every distribution that is approved, or finalized and not closed. It runs once each time a node starts, outside any transaction.
- **The list of every error code and its text** is a file in the module, `x/distro/ERRORS.md`, written by a test helper. A test fails when it is out of date.
- **There is no migration,** as in stage 13. The consensus version stays 1.

## 4. What changes in the code already built

### 4.1 Stage 2a: from the archived design to the design of 2026-12-03 (done)

Kept as the record of what stage 2a changed. Stages 1 and 2 were about 4,800 lines of hand-written Go, 3,900 lines of tests and 2,000 lines of proto.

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

### 4.2 Stage 4a: from the design of 2026-12-03 to the design of 2026-12-07

Stages 1 to 4 are on `feature/distro-v2` (`c67dd9a`). The built code was compared with the rewritten Technical reference and Tree format, section by section.

**Carried over unchanged**

| Part | Why it stands |
|---|---|
| The tree layout and the reward leaf, with their test vectors | Unchanged: SHA-256 in the RFC 6962 layout, a 288-byte reward leaf, the `0x02` join. Only the summary leaf changes (below). |
| The `limits` package and the `LimitRules` interface | Unchanged (D-61 to D-63). The design's interface has no `Decimals()`; this plan keeps it (section 3). |
| The tally's arithmetic for all four voter groups, the exact threshold comparison, the per-block shared read, and one approval per type per block | Unchanged (D-6, D-22 to D-25, D-120 to D-123). The Technical reference now says "at most one tally per type per block", which the stage 4 audit fix already built. |
| A vote's checks and their order, admission, the duplicate rule and the snapshot-height flag | Unchanged, apart from the new denomination check and where the allowance is counted (below) |
| The memo check | Unchanged (D-126) |
| Owner, action grants, `MsgSetOwner`, `MsgTransferOwnership` | Unchanged (D-39 to D-41). `MsgSetOwner` is still ahead of the design (Q-47). |
| `x/license` vote weights and the capped total; the `x/network` reads | Unchanged. Where the weights live is still Q-6 (section 3). |
| Catch-up spacing for approvals and finalizations; the pause on a type from an effective date; statuses | Unchanged, under new names |

**Changed in stage 4a**

| Part | Built | Changes to | Basis |
|---|---|---|---|
| Distribution types and reward types | Stored registries, written by five governance messages: register, update and disable a distribution type; register and update a reward type. An index of each type's reward types. | Defined in the network's code and passed to the keeper when the app is built, beside the limit rules. A distribution type has an ID, a description, a first date, an optional last date and its reward types. A reward type has an ID that starts with its type's ID and a dot, a description, ordered attribute fields, a claim rule and an optional last date. The five messages, the two stores and the index are removed. `nodelabsd` defines the `network` and `staking` types in its app code, beside its example limit rules. | D-136, D-137 |
| What is stored per type | The type's whole record | Only what changes while the chain runs: its last finalized date and its pause. The record is written when the module first sees the type. | D-125, D-127 |
| Ending a type | A one-way disable message | An optional last date in code. No distribution is created after it. | D-136 |
| Checks at start | The limit rules are validated when the app is built | The coded types are also checked against state after genesis and at the first block after each start. The node refuses to start if an ID is malformed or repeated; the limit rules do not cover a type; a type with distributions has a different first date, a last date before its newest distribution, or is missing from code; a first date is in the past and a date from it to yesterday has no snapshot; a registered algorithm version names a tree format the code does not support; or the vote message is not fee-exempt. | D-135, D-137, D-143, D-147 |
| Settings | One flat set, in hours and minutes, holding everything | Two things. **Parameters**, changed by governance: `owner`, and the groups `approval` (voting period, minimum interval, tally interval), `finalization` (challenge period, minimum interval), `challenges` (bond, slashing destination and recipient) and `voting` (agent limits and the four voter groups). Every length of time is a duration in whole minutes. **Coded configuration**, passed to the keeper and validated when the app is built: reward denomination, voting-period tolerance, lockstep, the least and most for challenge and resume extensions, size limits on text, links, proofs and batches, and the per-block limits. A `Config` query returns it. It is never in state or genesis. | Technical reference sections 4 and 5; Q-48 |
| Ranges and defaults that change | Tally interval 1 to 1,440 minutes. Challenge period 0 to 720 hours. Three voting agents per operator. One limit on extensions and one minimum after a ruling or resume. | Both ranges keep their minimums, where the design raises them (section 3): the tally interval is 1 minute to 24 hours, and the challenge period 0 to 30 days. Five voting agents per operator. Separate least and most for challenge extensions and for resume extensions (D-52). The limits on open challenges are removed (D-138, D-144). | Technical reference 4.2 and 5.2 |
| Trusted members | A list inside the settings | A store of their own. `MsgAddTrustedMembers` and `MsgRemoveTrustedMembers`, and a query. No upper limit. Each message is signed by governance or by a holder of its action, `trusted.add` or `trusted.remove`. Both actions are module-wide and granted by the owner. One does not allow the other, the owner has no bypass and must grant itself the action, and a revoked grant stops working at once. Neither message is fee-exempt. The messages' first field is `signer`, where it was `authority`. This was the owner's decision of 2026-12-09, built as a departure from D-25, which kept the trusted members governance-only. The design took the same rule on 2026-12-10 as D-154. Governance's own route is kept and is open in the design (Q-56). The vocabulary is now 13 actions. | D-154 |
| Snapshot record | A height and a time | A height. The block's time is in its header. | D-5, D-135 |
| Detecting midnight | The last block's height and time are written every block, and compared | Nothing is written on an ordinary block. If yesterday has no snapshot, every date from the day after the newest snapshot to yesterday is recorded at the previous block's height. The last-block record is removed, with the genesis rules that used it. | D-8, D-125, D-135 |
| First snapshot | The module's first block records nothing for the past | Snapshots start at the earliest first date of any type and are recorded every day after, whether or not a type needs the date. A keeper method seeds past snapshots for an upgrade handler. | D-135 |
| The walk | One pass per type: open, then tally the first unapproved date | Three passes per type from the day after its last finalized date: finalize (stage 5), approve, open. A date created in a block opens in that block and is tallied in a later one. | D-125 |
| Before a tally | The earliest approval time stored at opening is compared with the block time | The minimum voting period and the approval spacing are also checked again with the parameters in force. If either has not passed, the next tally time moves to it and nothing is tallied. A longer value set by governance holds back dates already voting; a shorter one does not bring them forward. | Technical reference 8.4 |
| Distribution record | The root, the approval height and time, `approve_after`, `challenge_ends_at`, `min_challenge_end` | `next_tally_time`, `challenge_period_end_time`, `min_challenge_period_end_time`. The approved root and when the round opened and was approved are kept only in the round record. The two subtree roots and the summary stay on the distribution. | Technical reference 3 |
| Round record | Written at approval | Written when the round opens, with the opening height and time. Completed at approval with the approved root and the approving tally, and at a reset. | D-80 |
| Record names | `RootSummaries`; root tally and tally record fields as built | `VotedRoots`; the Technical reference's field names (`trusted_votes`, `trusted_member_count`, `eligible_*`). The four fields this plan adds to the tally record stay (section 3). | Technical reference 2.5 and 3 |
| Records that do not match their key | Not checked | A tally does not count a vote whose stored type, date or operator differ from its key, and does not approve a root whose stored summary does not join to it. Each case emits an event and is reported by an invariant. | Technical reference 8.4 |
| Voting-agent grants | Records with an id and a status, kept after revoke. Four indexes. The messages name the `node`. | One record per agent: the operator, and when it was granted. Revoking deletes it. One index, of each operator's agents. The messages name the `agent`. A grant whose node is deactivated stays, and counts toward the operator's limit, until it is revoked. | D-16 |
| Whether a vote still counts (P-20) | The vote records its grant's id, and counts while that grant is active | The rule is kept (section 3). With no grant ids, a vote counts if its agent holds a grant now from the vote's operator, that grant was made no later than the vote, and the node is active under the operator. So revoking and authorising again in a later block does not bring an old vote back. Within the vote's own block it does, which is a recorded limit (stage 4a part 3). The grant id leaves the vote record. | This plan |
| Daily limit on grant changes | None | Each operator's authorise and revoke messages are counted together per UTC day against `voting.agents.max_changes_per_day`. | D-142 |
| Limits on paid transactions | The vote allowance is checked and counted at admission, which only zero-fee transactions pass through | For a paid transaction, the handler checks and counts the allowance and the daily grant limit. For a zero-fee one, admission already did. The handler tells them apart by a mark the fee-exemption gate sets (section 7). | D-142 |
| Fee-exempt grants | Authorise and revoke always pay a fee | The module publishes a required list, the vote, and an optional list, authorise and revoke, each with measured figures and an admission check. `nodelabsd` passes only the required list: on it, authorise and revoke pay a fee (P-22). The optional list is tested against a gate built in the tests. | D-143 |
| Main summary leaf | 11 fields, 352 bytes | 12 fields, 384 bytes. The last is the reward denomination, as text of at most 32 bytes padded with zeros. The vote's summary carries it, and it must equal the configured denomination. The test vectors are regenerated and the vote's gas and size figures measured again. | D-146 |
| Algorithm versions | A version, an activation date, a precision, a description, a link, a change hash, a release hash and test-vector roots. Register only. | A version, an effective date, a precision and a tree format version. Update and remove messages for a version that has not taken effect. The format version must be one the code supports. A vote's summary leaf is built in the format of its version. | D-82, D-83, D-147 |
| Reward leaf fields | "Metadata" | "Attributes", with the four kinds the Tree format lists | Tree format section 6 |
| Events, errors and queries | As built | New: errors for an unknown type, an invalid type definition, an invalid configuration, a denomination mismatch and a record mismatch; a type-added event and a snapshot-seeded event; queries for the configuration, the trusted members and the types as defined in code. Removed with their messages: the type and reward-type registration events and errors. | Technical reference 9 to 11 |
| Genesis | Types, reward types and the last-block record are exported | Type states, trusted members, grants and the daily counters are. Types come from code. Snapshot dates must run without a gap from the earliest first date. | Technical reference 12 |
| Store prefixes | As built | Renumbered from 1. Prefix 0 is never used, because the module this replaces on TSC kept its settings there. | Technical reference 2 |

Not changed by the rewrite, and still open: the stored emission settings (`base_decimals`, and the supply limit and amount minted before, P-2); whether messages carry a date as a day number or as text (P-8); the reward-type limit amounts stored on a distribution (P-3).

### 4.3 Stage 8: from the design of the morning of 2026-12-07 to the one saved that evening

Stage 4a was planned from a copy of the design taken on 2026-12-07 at 17:26 UTC. The four documents were saved again at 21:55 UTC the same day, with decisions D-148 to D-151. Stages 4a part 3, 5, 6 and 7 were built without a fresh copy, so `469ec84` followed the morning's design. The difference was found on 2026-12-08, when the design was read again before any release. From stage 8 on, the documents' save times are compared with the copy at the start of each stage and again before each commit.

The table in section 3 lists every change. They are made in two parts, each built, audited and committed on its own. Part 1 changes what is signed and hashed: the summary leaf, the totals hash, the vote message and the voting-agent names. Part 2 changes how the emission limits are read and what happens when they cannot be.

**Carried over unchanged:** the reward leaf, the tree and its proofs, the tally, challenges, pausing, staleness and reset, claims and wallet holds, and every point where section 3 keeps a decision of this plan. The design still says "votes already cast stand" after a revoke, still lists the license weights as Distro parameters and still carries shadow voting; this plan's three decisions on those stand. The two corrections owed to the design (P-27, P-28) are not in it yet.

**Not followed:** nothing in part 1. In part 2 the plan adds to the design in four places, each recorded with the part in section 6: an out-of-gas panic inside the rules is passed on when a transaction is being run; the tally reads the limits only for a root that has met every threshold; the check on limit rules reads a type's first date not yet finalized, and refuses only at genesis (section 3, P-29); and the text of a failure is cut to 256 bytes before it goes into an event.

### 4.4 Stage 9: from the design of 2026-12-07 to the design of 2026-12-11

The design's documents were read again on 2026-12-08, with no rule changed, and on 2026-12-10 and 2026-12-11, when D-153 to D-156 and two defaults had changed. They were compared once more before this stage's commit and had not been saved again. On 2026-12-11 TSC's own design for its `v4.3` upgrade was read for the first time. It is a separate product, and it sets TSC's thresholds, first date and schedule. The owner's word that day: the thresholds follow TSC's design, because the business chose them; the rest is aligned; and a network must be able to set the consensus version this module reports.

The table in section 3 lists the changes to this module. They are one part, built, reviewed and committed together. Nothing here changes what is signed or hashed, and no store changes. No chain holds this module's state, so there is no migration.

**Carried over unchanged:** the tree, the vote, the tally's arithmetic, challenges, pausing, staleness and reset, claims and holds, the emission rule for fixed-length cycles, and every point where section 3 keeps a decision of this plan.

**Added beyond the design:** the consensus-version offset, which is this module's answer to the owner's request and is not in either design; and the refusal of an origin date of February 29 for cycles counted in years, since that date has no anniversary in most years.

### 4.5 Stage 10: from the design of 2026-12-11 to the design of 2026-12-14

The design's documents were read again on 2026-12-14. Seven decisions of this product were new, the Technical Reference, Plan, Tree Format and Scenarios had changed with them, and TSC's own design had new values (section 10). The owner's word that day: build the alignment; keep the fixed supply cap as well; and, for TSC's Nano rewards, give the license type a hold period (section 7.1).

The table in section 3 lists the changes to this module. They are one part, built, reviewed and committed together with the License Module change.

**What this stage changes in stored state and in messages.** The key of a vote gains the round. An algorithm version loses its precision, in the stored record, in the two governance messages and in genesis. The module totals gain the finalized total. The claim response changes shape. A query is replaced. None of this has a migration: no chain in production holds this module's state, and this repository's app ships no upgrade handler. State written by `v0.4.3-alpha.1` cannot be read by this code, the consensus version stays 1, and the README says so.

**Carried over unchanged:** the tree and its leaves, the vote's checks other than the key, the tally's arithmetic, challenges, pausing, staleness and reset, wallet holds and claim rules, the per-date limits, the voter-group rules of stage 9, and every point where section 3 keeps a decision of this plan.

**Added beyond the design:** an overflow guard on the finalized total and on the sums at finalization, so amounts that do not fit in 256 bits block a date and never stop a block; and the precision written as steps by date, which is what lets the schedule's total be worked out without counting days.

### 4.6 Stage 11: from the design of 2026-12-14 to the design of 2026-12-15

The design's documents and its feedback items were read on 2026-12-15. FB-2 had been accepted that day, with two new decisions (D-172, D-173), two reworded (D-151, D-170) and two superseded (D-74, D-147); the Tree Format, the Plan and the Technical Reference had been rewritten for it. FB-5 was still new. The owner's word that day: build FB-2 and FB-5.

The table in section 3 lists the changes. They are one part.

**What this stage changes in stored state, in messages and in trees.** Every leaf's bytes change, so every root does. `DistributionSummary`, which is stored with each vote, voted root and distribution, gains the tree format version and loses the source data hash. An algorithm version loses its format, in the stored record, the two governance messages and genesis. `NewKeeper` takes one more argument. None of this has a migration: no chain in production holds this module's state, and this repository's app ships no upgrade handler. State written by `v0.4.3-alpha.2` cannot be read by this code, a tree built for it does not verify, and the consensus version stays 1.

**Carried over unchanged:** the hashing and the two subtrees, the reward leaf's layout after its first field, the attribute kinds, the address rule, how type IDs are encoded, the vote's other checks, the tally's arithmetic, claims other than how the format is chosen, and everything stage 10 built.

### 4.7 Stage 12: feedback items FB-4 and FB-6

FB-4 and FB-6 were rewritten by their author on 2026-12-15 while stage 11 was being built, and the owner said the same day to build both. They were read again before the build started; their text had not changed.

The table in section 3 lists the changes. They are one part.

**What this stage changes in trees, in the app's wiring and in queries.** The type ID fields of every leaf change, so every root changes again. Nothing in stored state changes shape. `NewKeeper` takes the algorithm version definitions after the distribution types, and a distribution type no longer carries reward types. Two query routes change. There is no migration, as in stage 11, and the consensus version stays 1.

**Carried over unchanged:** everything else in the tree format, the attribute kinds and how a value is encoded, the claim rules themselves, the checks of a claim other than where its definitions come from, and everything stage 11 built.

### 4.8 Stage 13: from the design of 2026-12-15 to the design of 2026-12-16

The design was changed on 2026-12-15 and 2026-12-16 by decisions D-176 to D-186, after `v0.4.3-alpha.4` was released. The owner said on 2026-12-16 to build it before the next release. It was read in full at about 18:10 UTC that day, when its documents had last been saved at 17:37 UTC.

The table in section 3 lists the changes. They are built in two parts.

**Part 1: the License Module.** Vote settings, holder weights, the capped total and license holds leave `x/license`, with their messages, queries, genesis fields, events and the action `hold.release`. It gains two reads for the tally, a holder's active count for one license type and a walk over every holder's active counts grouped by holder, and a walk over one holder's active licenses of one type for a network's own code. Its consensus version goes back to 2, mainnet's, with no migration.

**Part 2: the Distro Module.** In the order the work depends on:

1. **Coded configuration.** `voting.groups` moves from the parameters to the configuration, with the license weights and the cap. `Config.Validate()` checks the voter-group rule. The parameters keep the voting-agent limits. Genesis and `MsgUpdateParams` no longer carry or check voter groups.
2. **The license group in the tally.** The tally reads counts from `x/license` and applies the weights and the cap itself. The stored totals for license weight become decimals.
3. **Reward types.** The claim rule goes. An attribute field can be optional. The fingerprint changes with both.
4. **Attributes.** One exact text form per kind in a claim, `""` for no value, and the new attributes hash, with the Tree format's three examples as test vectors.
5. **Claims.** The two skip options, the new order of checks (validity, already paid, eligibility, the sender's choice, totals, writes), the result of every item in the response, the two new errors, and the claim check.
6. **Actions.** The two trusted-operator actions are renamed, and the keeper takes a network's own actions.
7. **Queries, events, the command line, the README and the app's wiring.**

**What this stage changes in state, in trees and in the app's wiring.** The parameters lose a field. Tally records gain the license weights and the cap and hold license weight as a decimal. Every root with an attribute changes, and every version's fingerprint changes. `NewKeeper` takes an optional claim check and a list of the network's own actions. The stored grants of the two renamed actions are not carried over: there is no migration, since no chain that keeps its state runs this module yet, and the consensus version stays 1.

**Carried over unchanged:** votes, voting agents, challenges, pausing, staleness and reset, finalization, the emission and supply checks, snapshots, pruning, the rest of the tree format, and message `day` fields, which the code already takes as `YYYY-MM-DD` text.

**Not built:** FB-3, which is new and not adopted, and FB-1, which is deferred.

### 4.9 Stage 14: from the design of 2026-12-16 to the design of 2026-12-17

The design was changed on 2026-12-17 by decisions D-187 to D-195, after `v0.4.3-alpha.5` was released. The owner said the same day to build it and hold the release. It was read at about 18:15 UTC, when its documents had last been saved at 16:58 UTC.

The table in section 3 lists the changes. They are built in two parts.

**Part 1: algorithms.** In the order the work depends on:

1. **Algorithms in code.** `NewKeeper` takes the network's algorithms in place of its distribution types and its algorithm versions' reward types. The stored algorithm versions go, with their genesis field, their three messages, their events and their errors.
2. **Type dates from algorithms.** The first and last date of each type are worked out once, when the keeper is built, and used wherever the code read a type's start or end date.
3. **The start-up checks:** the algorithms' numbers and dates, a type with no reward types, a type that returns, and a summary under another algorithm.
4. **The algorithm check** at each vote, at the tally, at finalization and at each claim.
5. **No descriptions and no fingerprint.** The test helper compares algorithms with a written-out copy.
6. **Names.** "Algorithm version" becomes "algorithm" in the summary, messages, queries, events and errors.

**Part 2: claims, supply and the rest.**

1. **Claims.** The `skip` list, `claim.already_paid`, a paused date as a failure, the recipient and amount checks, the second-payment checks, and the claim check's list of reasons.
2. **Supply.** `supply.max_supply` replaces the stored cap and the amount emitted before.
3. **Claim chunks.** Kept unless `performance.prune_claim_chunks` is on, with the checks before pruning.
4. **Challenges and wallet holds.** A stale date's challenge period, a bond that is not set, a challenger the chain cannot pay, the minimum remaining time's one error, and the wallet-hold errors.
5. **Queries.** Not found as a gRPC status. `Totals` shows the maximum supply.
6. **The error catalogue,** the README, the command line, the scripts and the app's wiring.

**What this stage changes in state, in messages and in the app's wiring.** The stored algorithm versions and the stored supply cap go. The summary's field is renamed, with the same number and the same bytes in a leaf, so no root changes. `MsgClaim` loses two fields and gains one. `NewKeeper` takes the algorithms, and the claim check gains a method. There is no migration, since no chain that keeps its state runs this module yet.

**Carried over unchanged:** the tree format's bytes, votes and voting agents, the tally's arithmetic, the voter groups, pausing, staleness and reset, snapshots, the schedule checks at a claim, and the fee-exempt figures unless the measurements move.

**Not built:** the supply halt proposal (FB-8 and its document), which says to build nothing from it; FB-3; FB-1; FB-7, by the owner's word.

### 4.10 Stage 15: what the design's tasks ask beyond its documents

The design's tasks T-10, T-18 and T-19 (Node Labs SDK product, read 2026-12-17) spell out three things its documents imply and stage 14 did not build. The owner said on 2026-12-17 to build them before the release. The documents were read again the same day and had not changed.

| Change | From | What it replaces here |
|---|---|---|
| **Nothing about emission settings is stored.** The stored record, its genesis field, its query and `ErrInvalidEmissionSettings` go. The Technical reference's `LimitRules` has no method for decimals, so `Decimals()` goes from the interface, with the module's checks of it | T-18, D-170, D-189; Technical reference 14 | `base_decimals`, which this plan had kept as its own choice since 2026-12-14 (P-2) |
| **The test helper checks that the rules use the reward coin's decimals** | Technical reference 12 | The comparison with the stored `base_decimals` |
| **`ErrFeeExemptClaimForOthers`, `ErrClaimQuotaExceeded` and `ErrInvalidVoteLimit` are removed.** No code returned them | T-10, T-19; Technical reference 11 | Three registered errors kept for questions that are still open |
| **Error texts** say "proof hashes" and not "aunts", name no decision or question number, and `ErrApprovedRootMismatch` reads "the distribution's roots don't match its approved root" | T-19 | The wording as built |

Chosen here, where the tasks and the documents are silent:

- **The network states the reward coin's decimals in its test.** `limits.CheckNetwork` takes them as an argument and compares them with the rules' own. Nothing on chain holds or checks them: an amount written for other decimals is a network's mistake to catch in that test.
- **Retired and not reused:** store prefix 23, genesis field `emission_settings`, and error codes 1120, 1140, 1176 and 1177.
- **"Error texts" means every text the module returns in an error or a start-up refusal,** not comments, the README's own prose or Go names. `merkle`'s names keep "aunt".
- **No migration,** as in stage 14.

### 4.11 Stage 16: fixes from the code audit of 2026-12-17

A read-only audit of the module at `aea1eb6` looked for wasted work, the same rule written twice, code with no reader and code more complicated than it needs to be. It found no funds or liveness problem and sixteen things to change. The owner said on 2026-12-17 which to fix.

| Finding | Fix | Changes |
|---|---|---|
| F1. `limits.Versioned.Validate` compares no schedules when its lowest-numbered entry is not a `limits.Rules` | Compare every entry of another kind with the `limits.Rules` entry | Start-up validation only: a set-up with two schedules is refused |
| F2. A date already flagged as blocked repeats every finalization check in every block | Stop at the first reason found when the flag is already set | Nothing stored or emitted |
| F3. `MsgSupportChallenge` reads the params and never uses them | Drop the read | That message's gas, which is not pinned |
| F4. The schedule's total is asked for twice in one paying claim and in the `Totals` query, and the schedule is validated twice in one call | Ask once and pass it on | Nothing |
| F5. An idle block reads each type state twice, and reads params and builds the tally's weights before it knows it needs them | Read once; build on first use | The pinned read count of an idle block |
| F7. A network claim reason longer than 128 bytes passes start-up and can never be named in `skip` | `NewKeeper` refuses it | A new start-up refusal (`ErrInvalidTypeConfig`) |
| F8. The README says a failed weight read fails the tally; it stops the block | Correct the README | Nothing in code |
| F9, F10, F15. One rule written in several places; hand-written versions of the standard library | One copy of each | Nothing |
| F12. Names, fields and parameters with no reader | Remove them | The Go API of names no chain uses |
| F13. Comments, help text and README lines that are no longer true | Correct them | Nothing in code |
| F14. A claim item's recipient is decoded twice and its words worked out twice | Decode once | Nothing |
| F16. Test set-up copied a dozen times with differences | One helper | Tests only |
| The ceiling on the limit rules' decimals is 36, and the design's D-196 now says 18 | `limits.MaxBaseDecimals` is 18 | Rules written for 19 to 36 decimals are refused. No network has such rules |

Left as they are, by the owner's word:

- **F6, pruning that decodes each record it deletes.** Deleting by key alone would also delete a record that cannot be decoded, which stops the block step today.
- **F11, `NewKeeper` validating the limit rules itself.** It sits beside the choice of 2026-12-08 that limit rules must not be able to stop a node.

Not touched in this stage, because the design is changing under it. Three decisions were recorded in the design after stage 15 and are not built: D-197 (the SDK limits only each type's allocation, so reward-type limits leave the SDK), D-198 (the network's code checks each summary at the vote, the tally and finalization) and the new wording of D-170 (the SDK uses no precision). D-196 was also changed from 36 decimals to 18, and the owner said the same day to follow it, which this stage does. Their documents were not yet updated when this stage started. So the audit's points about reward-type limits and the rules' own validation of them (parts of F4, F9 and F12) wait for that work, and building these decisions waits on the owner's word.

### 4.12 Stage 17: from the design of 2026-12-17 to the design of 2026-12-18

The design was read again on 2026-12-18 (twice; the second read, before the build, found no change). Decisions D-197, D-198 and D-199 are accepted, D-196 is superseded, D-149 is deprecated, D-150 and D-170 are reworded, and there is a new document, the Network Implementation Guide. The owner said on 2026-12-18 to build it and hold the release. Stage 16's note that D-197, D-198 and the new D-170 wording were not built ends here.

| Change | From | What it replaces here |
|---|---|---|
| **The SDK provides no schedule and no limit rules of its own.** The package `x/distro/limits` goes: the halving schedule, the precision steps, the shares, `Rules`, `Versioned` and the 18-decimals cap | D-199; D-196 superseded | The limits engine a network built its rules from (stages 2a to 16) |
| **`LimitRules` has three methods and takes no context:** `AllocationForDay(day)`, `AllocationThroughDay(day)`, `DistributionTypeAllocationForDay(distributionType, day)`. The rules are not passed the algorithm. A network that ties its limits to an algorithm looks it up with the SDK's `AlgorithmForDay` | Technical reference 14; D-149 deprecated | `Allocation`, `RewardTypeLimits`, `ScheduledEmission`, `ScheduledEmissionThrough`, each with a context and an algorithm number; the cached context |
| **The module limits only two things:** a distribution's `reward_total` to its type's allocation, and a date's types together to the date's schedule. Limits on groups of reward types go, with their list bounds, their share arithmetic, their validation and `ErrInvalidLimitRule` | D-197, D-170 | Reward-type limits as shares of the allocation |
| **Every network supplies a summary check:** `Reasons()` and `CheckSummary(distributionType, day, summary)`. The module calls it after the allocation check at each vote, for the root that meets every group at the approving tally, and at finalization; never at a claim. A network with no rules passes `types.NoSummaryCheck{}` | D-198; Technical reference 14 | Nothing |
| **A reason from the summary check:** a vote fails with the new `ErrSummaryCheckFailed`, naming the reasons; the root does not qualify at the tally; the date is not finalized, with `EventFinalizationBlocked`, reason `summary_check` and the network's reasons | D-198; Technical reference 7.1, 8.4, 8.5 | Nothing |
| **A failure of the limit rules or of the summary check** (an error, a panic, an answer the module cannot use) gives `ErrLimitUnavailable` and never stops a block. The only reasons are `error` and `panic`: there is no `unsupported_algorithm` from the rules. `ErrUnsupportedAlgorithm` means only that the code does not define the algorithm. `EventLimitUnavailable` says which of the two failed | D-150; Technical reference 11, 14 | Three limit reasons; `ErrUnsupportedAlgorithm` for rules that did not cover an algorithm |
| **`NewKeeper` takes the network's parts in the design's order:** config, algorithms, limit rules, summary check, claim check, network actions, tree formats. A missing algorithm list, limit rules, summary check or tree formats stops the node | Technical reference 5; Network Implementation Guide 2 | The order as built |
| **Events and queries show only the allocation:** `distribution_type_allocation` on approval and finalization, with `allocation_for_day` on a blocked finalization; the `Limits` query returns `distribution_type_allocation` alone; the algorithm queries no longer say whether the limit rules support an algorithm; `Totals` gives `allocation_through_day` and the part of it from the earliest type's first date, and fails with `ErrLimitUnavailable` when the schedule cannot be read | D-197; Technical reference 9, 10 | The reward-type groups in events and in `Limits`; `limits_supported` and its fields; `scheduled_emission` and `schedule_error` |
| **Start-up:** the rules are asked for each type's allocation on its first date not yet finalized. A failure refuses, with `ErrInvalidTypeConfig`, only when the module's state is first set up (genesis, or the upgrade that adds or replaces the module); at any later start it is logged and the node goes on. Rules that do not cover a type no longer refuse the start | Technical reference 12.2 | The same split, decided here on 2026-12-08, under `ErrInvalidLimitRule` |
| **The test helper** checks a network's algorithms and limit rules against the start-up rules, that a date's types together stay within its schedule, each algorithm against a written copy, and the schedule against amounts written out in the test. It no longer checks decimals | Technical reference 12.5; D-199 | `limits.CheckNetwork` with the reward coin's decimals |

Chosen here, where the design is silent or marks a name Proposed:

- **The test helper's package is `x/distro/networktest`.** It also checks, on each written date, that the total through the date less the total through the day before is the date's amount.
- **Summary check reasons follow the claim check's rules:** read once when the keeper is built; a reason that breaks the naming rule, is too long or is listed twice stops the node with `ErrInvalidTypeConfig`. A reason the check gives that it did not list, or gives twice, is a failure of the check.
- **The check is given a copy of the summary,** so it cannot change the one the module goes on to use, and it is called under the same guard as the limit rules.
- **The summary check is not run at start-up:** there is no summary to give it.
- **Names:** `EventLimitUnavailable` carries `source`, `limit_rules` or `summary_check`; a blocked finalization carries `summary_check_reasons`; the `Totals` part from the earliest first date is `allocation_from_start_day`.
- **Removed fields, messages and codes are retired and not reused,** as before.
- **This repository's app** writes its own schedule, as the guide's example does (four-year calendar cycles from 2025-03-29, 10,500,000 in the first, halving each cycle, 8 decimal places), with an example summary check that limits each half of its staking type, so the app's tests run the whole path.

### 4.13 Stage 19: from the design of 2026-12-18 to the design of 2026-12-21

The design was read again on 2026-12-21. Decisions D-201 to D-204 are accepted, D-78 is superseded, D-164, D-70, D-143, D-180, D-127, D-67 and D-24 are reworded, nine questions are answered, and tasks T-29 to T-33 are new, with T-12 and T-18 changed. The owner said on 2026-12-21 to build all of it and release it.

| Change | From | What it replaces here |
|---|---|---|
| **A minimum challenge window.** A new parameter, `finalization.min_challenge_window`, default 0 (off). When a distribution is approved, `challenge_period_end_time` is the latest of the block time plus `finalization.challenge_period`, the end of the distribution date plus the window, and `min_challenge_period_end_time`. Valid values: 0, or from `approval.voting_period` + `finalization.challenge_period` up to 60 days | D-201; Technical reference 4, 8.4; T-29 | The challenge period alone |
| **Every network defines all four voter groups.** Each group in the configuration is a pointer, so one left out can be told from one that is disabled. `DefaultVoterGroups()` and the default thresholds go, and `DefaultConfig()` leaves the groups undefined. The node does not start if a group is not defined, or if a disabled license group has weights or a cap | D-202; Technical reference 5.2; T-30 | Defaults that enabled the license and validator groups at 66.7% |
| **Wallet holds leave the module.** `MsgHoldWallets`, `MsgReleaseWallets`, the actions `wallet.hold` and `wallet.release`, the stored holds and their genesis field, the two queries, the two events, the five errors, `limits.max_wallets_per_hold_msg` and the reason `claim.wallet_hold` are removed. Only the network's claim check can make a reward ineligible. `wallet` is no longer a category the module keeps for itself | D-204, D-78 superseded; T-33 | Stage 6 part 2 |
| **The supply check is always on, with nothing added.** `supply.check` and `supply.base` go. Every claim that pays checks that the reward coin's total supply stays within the schedule's total through the previous day. `Totals` always gives the supply and its limit | D-164 as reworded; Technical reference 7.7, 9; T-18 | A check each network turned on, with a base |
| **Fee-exempt claims for the sender's own rewards, where a network turns them on.** Two new configuration values, `fee_exemptions.self_claims` and `fee_exemptions.voting_agent_messages`, both off by default. Each must match what the app wires into the fee-exemption package, or the node does not start. A zero-fee claim is admitted only if every reward is the sender's own, every check of a claim passes, and at least one reward would be paid; the rewards it will pay are kept until the end of the block, and another zero-fee claim treats them as paid. One `MsgClaim` per zero-fee transaction | D-203, D-143, D-70; Technical reference 2.8, 5, 7.7, 12.2; T-32 | Claims that always pay the fee; a wiring helper with one optional list |
| **A network's own data lives in a store of its own,** with collection prefixes from 100 to 255. The module uses only prefixes under 100 | Technical reference 2; Network Implementation Guide 8.1; T-12 | Prefixes from 128 up in the module's store |

Already as the design now says, so nothing changes: the validator group's weights are the voting power x/staking stored at its last validator-set update (D-24 as reworded, Q-19); a vote may name the app that cast it (Q-27); a tally records what it records (Q-12); one set of defaults (Q-48); nothing new against repeated challenges (Q-50) or for raising the vote allowance (Q-26).

Chosen here, where the design is silent or marks a name Proposed:

- **The window does not restart at a reset.** It is counted from the end of the distribution date, so a later approval of the same date uses the same end. The full challenge period still runs from each approval.
- **`ErrFeeExemptClaimForOthers` comes back under the code it had** before stage 15 removed it as unused. It is the same error with the same meaning.
- **The rewards of admitted zero-fee claims are read and written only by the admission check.** The claim handler does not touch them, and they are never exported.
- **Removed store prefixes, fields, messages, error codes, action names and the reason are retired and not reused,** as before.
- **This repository's app** defines all four groups and leaves both fee exemptions off. Its tests turn self-claims on in a test app.

### 4.14 Stage 20: revoke all, clear and renounce in Module Access

The design was read again late on 2026-12-21, after `v0.4.3-alpha.8` was released. Decisions D-205, D-206 and D-207 are accepted, D-41's consequence is reworded, question Q-8 is answered by them, and task T-34 is new. The owner said the same day to build them. They change the shared `access` library and the three modules that embed it (`x/distro`, `x/license`, `x/network`), the same way in each.

| Change | From | What it replaces here |
|---|---|---|
| **The owner can remove everything one account holds.** `MsgRevokeAccess` gains `all`. A revoke lists pairs or sets `all`, never both and never neither; with `all`, every grant the account holds goes, in every scope | D-205; Technical reference 7.9; T-34 | A revoke that could only list pairs |
| **The owner can clear every grant in a module** with a message of its own, `MsgClearAccess` | D-206; T-34 | Revoking each account in turn |
| **A holder can give up its own actions** with `MsgRenounceAccess`, listing pairs or setting `all`. No owner is needed | D-207; T-34 | Nothing: only the owner could remove a grant |
| **Each removal emits `revoke_access` with the account and the pairs removed;** clearing emits one for each account | Technical reference 7.9; T-34 | An event that listed the pairs named, held or not |

Not built, because they are proposals and not decisions: feedback FB-10 (only the owner or a software upgrade changes a module's owner). Decision D-208 and the new wording of D-104 concern the Distributor App, not this repository.

Chosen here, where the design is silent:

- **The event lists what was removed, in every form.** A revoke by list used to name every pair in the message, held or not. It now names only the pairs it removed, and a message that removes nothing succeeds with no event. A reader that took the event to mean "a revoke was sent" sees nothing for a revoke that changed nothing.
- **An empty list never means everything.** `all` must be set, so a message whose list was lost fails.
- **Removing all and clearing also remove grants of actions the vocabulary no longer has,** and in `x/distro` grants of the network's own actions.
- **The signer of a renounce is the field `grantee`,** the name grants and events already use. It must be the account's canonical address, as a revoke's grantee must.
- **Only the owner clears.** In `x/distro` the authority has no route to a clear but making itself the owner first.
- **None of the three is fee-exempt.**
- **The length limit of 100 applies to a named list only.** Removing all and clearing are held by gas: each read and delete is charged to the sender.
- **A bad selection is `ErrInvalidRequest` in all three modules.** In `x/license` and `x/network` a bad revoke list used to reach clients as an unregistered error (code 1); it now has the same registered error as in `x/distro`.
- **No stored record changes shape,** so there is no migration and no consensus version changes.

### 4.15 Stage 21: simpler distribution queries, and `ClaimedRewards` in place of `ClaimStatus`

The design was read again on 2026-12-22, after `v0.4.3-alpha.9` was released. Task T-35 is new, the Technical reference's section 9 changed three rows, and a new document, the Distribution Reporting Service's Refresh guide, shows how a service will call two of the queries. No decision number stands behind the task, and the reference marks the name `ClaimedRewards` as proposed. The owner said the same day to build it. Only `x/distro`'s queries change: nothing stored, no message.

| Change | From | What it replaces here |
|---|---|---|
| **`DistributionType` and `DistributionTypes` return one flat entry per type:** `id`, `last_finalized_day` and `pause`. The list is named `distribution_types`. A type that is not started gives the day before its first date | T-35; Technical reference 9 | An entry holding the type's definition (with its first and last dates) and its whole state record, in a list named `entries` |
| **`Distributions` returns one flat entry per distribution:** the record's fields and `paused` | T-35; Technical reference 9 | The bare record, with no `paused` |
| **`Distributions` starts its read at `from_day` and stops after `to_day`,** for one type or for every type | T-35; Technical reference 9 | A read of every record of the type, or of every type, filtered by date |
| **`ClaimedRewards` (type, date) gives every claimed reward of the date as bits,** with its `status`, `reward_count` and `leaves_claimed`. It is not paginated. `ClaimStatus` is removed | T-35; Technical reference 9 and 2.8; Refresh guide 2.2 | `ClaimStatus`, which answered up to 100 indexes |
| **The commands follow,** with one that lists the paid indexes | T-35 | `claim-status` |

Not built, because they concern other software: decisions D-209 to D-215 (the Distributor App's test vectors and whole trees, and the Distribution Reporting Service).

Chosen here, where the design is silent:

- **The entry messages are new and query-only:** `DistributionTypeInfo` and `DistributionInfo`. The stored records keep their shape. `DistributionInfo` keeps the record's field numbers and names and adds `paused` as field 19, so a reader of the old answer finds every old field where it was.
- **The two type answers moved to field 2,** `distribution_type` and `distribution_types`, and field 1 with its old name is reserved, so an old client never reads the new entry as the old one.
- **`Distributions` pages over what the query selects.** `next_key` is always the store key (type, day) of the next selected distribution, `offset` skips selected distributions and `count_total` counts them. Before, with a status or a date filter, the SDK's paging counted and keyed raw records. A key from a node of the older code is refused when a type is named.
- **`Distributions` takes its types from their state records,** one read per type, which also gives each type's pause.
- **`ClaimedRewards` reads chunks only for a `FINALIZED` date,** with one range over the date's chunk keys. An approved date that is not finalized gives its reward count and all zeros; a `CLOSED` date gives all ones without a read.
- **The bits past `reward_count` in the last byte are cleared,** though no path can set one.
- **`claimed-rewards` is a hand-written command** that prints `status`, `reward_count`, `leaves_claimed` and `claimed_indexes`.
- **No cap on the answer of `ClaimedRewards`,** as the design gives none (known limits below).
- **No stored record changes shape,** so there is no migration and no consensus version changes.

### 4.16 Stage 22: Prometheus metrics

This stage does not come from the design. The design was read again on the evening of 2026-12-22 and has nothing on metrics recorded by the chain; the Distributor App plan has a metrics setting of its own, for the app. The owner asked that day whether the modules make anything available to Prometheus. None of them recorded a metric. He asked for a plan and then said to build it.

The Cosmos SDK already carries what is needed: its `telemetry` package, which the SDK's own modules use, and the node's `/metrics?format=prometheus` endpoint, which `app.toml` turns on. So the stage adds calls to that package and no new dependency. `github.com/hashicorp/go-metrics` was already required indirectly and is now named directly in the modules that use it.

Five rules hold for every metric:

- **A metric never changes what the chain does.** It is recorded after the result is known, from values the code already holds. Recording never reads or writes a store, uses gas, returns an error or panics.
- **Only a block's execution is counted** (`FinalizeBlock`), so a transaction is counted once and `CheckTx`, simulation and queries count nothing. The fee-exemption gate is the one exception, below.
- **Labels take values only from fixed sets in code:** message names, results, error codespaces and codes, type IDs, statuses, reasons. Never an address, a date, a height, a root, an ID, an amount or free text.
- **Amounts are approximate:** base units as 32-bit floats, for trends and alerts. The queries stay the exact record.
- **No new dependency.**

| Where | What is recorded |
|---|---|
| **Distro Module, messages** | Each message handled, by name, result (`ok`, `error`, `panic`) and error code, and how long it took. Votes accepted, and those with another snapshot height. Rewards and amount paid by claims, rewards skipped by reason. Challenges filed, rulings by outcome, bond slashed. Dates reset |
| **Distro Module, block step** | How long the step took. For each distribution type in every block: its last finalized day, the days it is behind, whether it is paused, and the status, round and blocked flag of its first open date. Counts of snapshots, dates created, opened, finalized, closed and made stale, tallies by result, records pruned |
| **Distro Module, failures it carries on from** | A date blocked at finalization by reason, a reason from the network's summary check by stage, limit rules or a summary check that failed, a record that does not match its key, and the two start-up checks |
| **License Module** | Each message and its duration, licenses issued and revoked by license type |
| **Network Module** | Each message and its duration, nodes activated, deactivated and changed by node type, activation keys authorized and deauthorized |
| **Fee-exemption gate** | Messages of zero-fee transactions it admitted by type, and zero-fee transactions it refused by reason, message type and error code |

Each module's README has the full list with every label and value.

Chosen here:

- **The gate counts at mempool admission too.** Most refusals happen at `CheckTx` and never reach a block, so the gate counts at `CheckTx`, `ReCheckTx` and in block execution, with a `mode` label to tell them apart. It never counts simulation or the ante runs of `PrepareProposal` and `ProcessProposal`.
- **A handler that panics is counted as `panic`,** with no codespace and code 0. The usual cause is running out of gas. The panic is not caught: it reaches the SDK as before.
- **A date blocked at finalization is counted once,** as its event is emitted once. A gauge shows it for as long as it stays blocked.
- **Left out because they would need a store read:** which voter groups a vote counted in, and the type on a recorded snapshot.
- **The start-up checks at genesis are not counted,** because `InitChain` is not block execution. The same checks in the first block after a restart are.
- **Module Access has no metrics of its own.** Its messages are counted by the module they are sent to.
- **No stored record, message, query, event or error changes,** so there is no migration and no consensus version changes. A node with metrics on and a node with them off compute the same blocks.

### 4.17 Stages 23 to 26: the stored records, closing, pruning, the audit and the Query reference

The design was read again on 2026-12-28. It had moved a long way from the released `v0.4.3-alpha.11` code: a new document, *Distro Module — Query reference*; a much longer Technical reference; decisions D-221 to D-225; and 52 new draft tasks for this module, T-39 to T-91, in the AppStudio project *Decentralized Distro Phase 2*. That project is the name for all of this module's chain work, not a later phase. The tasks in the same project for the Distributor App SDK (T-37, T-38, T-92 to T-94 and others) are not chain work and are not in this plan. T-35, which stage 21 built, is cancelled there and replaced by the query tasks below; T-64 is cancelled.

The owner first said not to build these, then on the same day said to build them, as code changes only: nothing is merged into `main`, tagged or released, and TSC's chain and the test networks do not change, until he says.

Each task's text is the specification, with the Technical reference and the Query reference. This plan does not restate them. The work is built in four stages, in this order, because later tasks read the records earlier ones change:

| Stage | Tasks | What it changes |
|---|---|---|
| 23 — Names, removals, challenges and the vote rule | T-42, T-45, T-65, T-79, T-80, T-81, T-82, T-84, T-88, T-90, T-91 | Renames of stored records and fields (distribution type, summary's tree format, challenge and its evidence, trusted operators); fields removed from the round; unset times stored as nothing; the vote limit raise and scoped grants removed; a ruling's explanation optional and the slashed amount recorded; challenge support without weights, recorded for the challenger, and withdrawable; a vote keeps counting when its agent is revoked or its node deactivated |
| 24 — The distribution's records, the tally record and the checks between records | T-39, T-40, T-41, T-43, T-72, T-73 | The approved root and summary copied onto the distribution only at approval and cleared when stale; one check of the approved root at approval, finalization and each claim; the stored tally with every blocked reason; times cleared at approval; a check that the records agree with the status before every step |
| 25 — Claims, closing, pruning and the audit | T-44, T-60, T-69, T-70, T-71, T-74 | A separate claims record per distribution; a pruning record per distribution and pruning settings; an end-of-block step that checks a distribution before it is closed; the audit an upgrade runs as its last step |
| 26 — Queries | T-46 to T-59, T-61 to T-63, T-66 to T-68, T-75 to T-78, T-83, T-85 to T-87, T-89 | Every query as the Query reference gives it: new paths with the round in them, entries without repeated fields, removed queries, page limits, and four new queries, three of which a node's operator turns on in `app.toml` |

What was chosen:

- **No migration and no change to the module's state version.** Several tasks say a chain already running this version needs a migration. No production chain runs this module, and every earlier stage changed stored records without one. A test network that has state from an earlier pre-release is rebuilt, as before. The module's `ConsensusVersion` stays 1.
- **T-65 is built as the design has it (D-221).** It reverses the rule the owner set on 2026-12-04, that the tally checks whether each vote's agent is still valid. He was told this twice before saying to build.
- **Genesis files from earlier pre-releases are not read.** The renamed fields use the new names only.
- **TSC's code follows afterwards,** in its own repository: the trusted operator names, the end-of-block step after the Governance Module, the pruning settings, actions without scopes, `tree_format`, and the audit at the end of its upgrade. Section 10 will record it when it is done.
- **The other modules and the shared Module Access package do not change,** except where a task says so.

### 4.18 Stages 26 to 31: the design of 2026-12-29

The design was read again on 2026-12-29, while stage 25 was being built. The same project had 49 new draft tasks for this module, T-100 to T-151; a new document, *Distro Module — Message reference*, which is now the authority for every message; decisions D-226 (challenge bonds are held in their own module account) and D-227 (a challenge does not name its round); and a Query reference changed to match. T-144 is cancelled, and T-143 is a review of the design's own metrics list with no code, which leaves 47 to build. The text of the tasks in stages 23 to 25 changed only in its cross-references.

The owner said to build all of it, under the same word as section 4.17: code changes only, with nothing merged into `main`, tagged or released until he says.

Stage 26 as section 4.17 lists it is split in two, and four stages follow it:

| Stage | Tasks | What it changes |
|---|---|---|
| 26 — Query shapes, candidate roots, and dates as text | T-46 to T-59, T-61 to T-63, T-66 to T-68, T-85 to T-87, T-89, T-100, T-101 | The existing queries as the Query reference gives them, with the removed ones gone; `VotedRoots` renamed `CandidateRoots` everywhere; `date` as `YYYY-MM-DD` text in every message, query and event, with `day` kept as the number in storage; a response model for each stored record that has a date |
| 27 — Page limits, the new queries and node options | T-75, T-76, T-77, T-78, T-83 | A largest page size on every paged query and counting only when asked; `Audit`, `TallyPreview`, `VoteSummary` and `ChallengeSupport`; the four node options under `distro.queries` in `app.toml`; the OpenAPI file regenerated once |
| 28 — Filing a challenge, its bond, evidence and support | T-110 to T-116, T-145, T-146 | The bond stated in the message and held in the module account `distro_bonds`; a challenge filed with a summary and optional evidence; a limit on evidence entries; the distribution type and date required in the seven challenge messages; the events of filing, evidence and support |
| 29 — Rulings, stale distributions and extensions | T-117 to T-130 | One event per ruling; every later distribution read and checked when a challenge is upheld; a slash fraction required on a rejection; a close that always returns the whole bond; extensions only on an approved distribution, and failing when they would not move the end; no minimum challenge period end before approval |
| 30 — Votes, voting agents, pause, resume and reset | T-106 to T-109, T-131 to T-140 | An error of its own when a network's summary check can't run; two vote events trimmed or removed; a daily limit only on free agent changes; a pause that always succeeds; pause and resume without reasons, with `from_date` and `through_date`; a resume that says whether it resumes everything, with one minimum time for voting and one for challenges |
| 31 — Claims, trusted operators, params, access and metrics | T-103, T-141, T-142, T-147 to T-151, T-153 | A revoke or renounce that names an action the module doesn't have and the account doesn't hold fails, in the shared access code and so in the License and Network Modules too (T-153, added to the design on 2026-12-29 after the stages were laid out); the claim's response and event names; one event for each trusted operator added or removed, and a repeated one refused as an invalid request; a params event with only the signer; the metrics the design lists for closing and the end of the block |

What was chosen:

- **Everything chosen in section 4.17 still holds:** no migration, the module's `ConsensusVersion` stays 1, genesis uses the new names only, and TSC's code follows afterwards.
- **T-126 undoes part of stage 24.** Stage 24 built T-72 as it then read, which kept `min_challenge_period_end_time` before approval. T-126 removes the field, and T-72 is retitled to match. Stage 29 removes it.
- **T-135 stays with the other pause and resume tasks.** T-101 gives its two message fields their new names in its table, but T-135 also changes what the resume's date means. Until stage 30 those two fields keep `effective_day`, and stage 26's test of field names lists them as the only exceptions.
- **The Query reference shows a few shapes that later tasks change** (`min_challenge_period_end_time`, a pause's `reason`, two `Config` limits, `max_changes_per_day`). Stages 26 and 27 leave them as the code has them. The stage that builds the task changes the query with it.
- **Between stages 26 and 27, `Challenges` and `Challenge` have no support totals and `ChallengeSupport` does not exist yet.** Nothing is released in between.
- **The fee-exempt figures are measured again in every stage that changes a message.** The published vote figure is also in TSC's design. The owner is told if it moves.
- **T-103 is built although it says to wait for T-143,** a review of every metric that has not happened. It is built as the design gives it now, and its names can change after the review.
- **TSC's code follows afterwards** with, as well as section 4.17's list: `date` in the messages its scripts and tests send, `CandidateRoots`, the `TreeFormats` list, the `distro_bonds` module account, its own value for free agent changes a day, and the new limits.

### 4.19 Stages 32 to 34: the design of 2026-12-30

The design was read again on 2026-12-30, after stages 23 to 31 were released as `v0.4.3-alpha.12`. The same project had 34 new tasks for this module, T-154 to T-187, of which T-157 is cancelled; two new documents, the *Error reference* and the *Metrics reference*; an Event reference that now covers every event; decision D-228 (a distribution's claims never pay more than its approved total), which the code already keeps; D-79 reworded, so that pruning, usage counters and changes made by a software upgrade emit no event; and D-148 reworded, with no change to what the code does. The text of 21 tasks already built changed to the new names, and T-118 is cancelled, so a ruling's explanation is in its event after all. T-143, the review of every metric, is still a list of points to settle and has no code.

The owner said to build all of it apart from T-143: code changes only, with nothing merged into `main`, tagged or released until he says.

| Stage | Tasks | What it changes |
|---|---|---|
| 32 — Reasons, errors and two rules | T-155, T-159, T-163, T-164, T-169, T-179 to T-187, with the edits to T-39, T-41, T-66, T-69, T-71, T-73, T-79, T-106, T-107, T-109, T-110 | One name for a reason and the error for the same problem; `record_mismatch` for every reason that means the chain's records disagree; the network's own reasons listed in a tally's `blocked_reasons`; a reason each for broken limit rules and a broken summary check, with the `limit_unavailable` event gone; error renames and merges, and `ErrClaimCheckUnavailable`; the item named in every claim error; attribute names limited to lowercase letters, digits and `_`; an approval that no longer moves the next date's tally time |
| 33 — Log lines and the audit queries | T-172, T-173, T-174, T-176, T-177, with the edits to T-73, T-74, T-75, T-100, T-103 | A line in the node's log when a tally, a finalization or a closing is blocked, when a step is skipped for a wrong record, and when claim chunks are kept, with the `record_mismatch` and `claim_chunks_kept` events gone; `FinalizationPreview`; `DistributionAudit`; `Audit` renamed `ModuleAudit`, with the node options `distro.queries.module-audit` and `distro.queries.distribution-audit`; one more check in the audit |
| 34 — Events | T-154, T-156, T-158, T-160, T-161, T-162, T-165 to T-168, T-170, T-171, T-175, T-178, with the edits to T-43, T-71, T-81, T-101, T-108, T-112, T-120 | `tally_run` renamed `distribution_tallied` and `vote` renamed `vote_recorded`; the tally's numbers out of the tally and approval events; `status` in every event that changes a distribution's status; reward totals with their coin; one `reasons` list and a fixed set of fields in `finalization_blocked` and `closing_blocked`; the reward's attributes in `reward_claimed`; a ruling's explanation in its event; an evidence entry's own summary and link in its event; the four events that only a software upgrade causes removed |

What was chosen:

- **Everything chosen in section 4.17 still holds:** no migration, the module's `ConsensusVersion` stays 1, genesis uses the new names only, and TSC's code follows afterwards. A network running `v0.4.3-alpha.12` is rebuilt.
- **Names first, then logs and queries, then events.** T-170 takes the details out of `finalization_blocked` and says to do so with or after the log line and the query that keep them findable, so the events come last.
- **Error codes are kept.** A renamed error keeps its code. A removed error's code is not used again, and a new error gets a new code.
- **The metrics keep their names.** T-160, T-164 and T-168 say so, and T-143 has not happened. A metric that was counted where an event was emitted is counted where the log line is written.
- **The fee-exempt figures are measured again** in each stage, because votes and claims emit different events. The owner is told if a published figure moves.
- **TSC's code follows afterwards** with the renamed errors and events its code, tests and scripts name, the renamed node option, and its own task T-27 (mainnet's first distribution date).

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
  types/config.go         the coded configuration and the type definitions a network passes in (new in 4a)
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

Message, field, error and event names follow the Technical reference's proposals, and are confirmed in the proto review at the start of the stage that introduces them. The design approves names with its requirements, which do not exist yet.

### 5.3 What it reads from other keepers

`x/distro` declares narrow interfaces that return plain values, so its `go.mod` imports neither `x/license` nor `x/network`.

| Keeper | Used for |
|---|---|
| License | A holder's current active count for one license type (`CurrentCount`); every holder's active counts, grouped by holder (`IterateActiveCounts`); `HasLicenseType`. The weights and the cap are applied here (stage 13) |
| Network | `GetNodeOperator` (operator, node type, active, found) and `IsActiveNodeOf(node, operator)` |
| Staking | A validator's current bonded power and the total. For the stakeholder group: a voter's delegations, each bonded validator's tokens and shares, and total bonded tokens |
| Bank | Mint on claim; hold, return and burn challenge bonds |
| Community pool | Optional: `x/distribution`'s keeper or `x/protocolpool`'s. Needed only when slashed bonds go to the community pool (D-139) |
| Account | The module account, always with mint permission and with burn permission only if slashed bonds are burned; address codecs |
| Fee exemption | Whether the vote message is fee-exempt, asked at start (D-143); whether the current transaction was admitted with no fee, asked in the vote and grant handlers (D-142) |
| The chain app | The distribution types and reward types; `LimitRules`: each distribution's maximum, and optional limits on groups of reward types; the coded configuration |

### 5.4 The block step

One `BeginBlock`, in any position, in the order the Technical reference gives:

1. If yesterday has no snapshot, record every missing date's snapshot at the previous block's height. Then create each type's missing distributions, waiting at round 0, up to yesterday or the type's last date.
2. For each type, three passes over its dates from the day after its last finalized date:
   - finalize each approved date that is due, up to the per-block limit, stopping at the first that is not;
   - tally the first date that is not approved, if it is voting and due;
   - open each waiting date, stopping at the first stale one.
3. Prune, in a bounded batch.

The passes run in reverse order of a distribution's life, so a distribution moves at most one step per block. Nothing is written on a block where no work is due.

Built so far (stage 4a part 2): step 1 as written, and the three passes with the finalize pass empty. Finalization and pruning arrive in stage 5.

### 5.5 Sort order for the reward-type totals hash

The summary leaf's field at offset 224 is SHA-256 over one 64-byte pair per reward type, SHA-256(reward type ID) ‖ amount, or all zeros when there are none. The pairs are in ascending byte order of the reward type ID strings, as the Tree Format states. An ID is lowercase letters, digits, dots and underscores, so the order is the same in every language that compares bytes: a dot sorts before a digit, a digit before an underscore, an underscore before a letter, and a shorter ID before a longer one that starts with it. A type listed twice is invalid. A vote may list its totals in any order; the module sorts them.

Until stage 8 part 1 the pairs were sorted by the hash of each ID, a working decision made while the design only said "sorted by reward type ID". The shared vectors now include cases that tell byte order from a sort by hash, and from a sort that ignores punctuation.

## 6. Build stages

Rules that apply to every stage:

1. Each rule is tested when it is written, on hand-built state. End-to-end scenarios are added in the stage that first makes them runnable (section 8).
2. Each stage ends with the module running on the local testnet.
3. Invariants and errors land with the feature that owns the state.
4. Every validity check runs in the handler as well as at admission, so a transaction that pays a fee cannot skip one.
5. Each stage starts with a proto review that confirms the names it introduces and answers that stage's open questions.
6. Important preconditions are checked even where the design means they cannot fail, and nothing is stored that a short walk or a balance read can work out. Both are principles the design's Plan added on 2026-12-07.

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

### Stage 2a — Alignment with the design of 2026-12-03

| | |
|---|---|
| Scope | Everything in the "Changed in stage 2a" table of section 4.1. No new feature. |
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

For the Distributor App and Node Software teams (the gas figure is stage 3's; stage 4a part 3 measured the vote again, and the figure became 453,000, with at most 8,128 bytes; since stage 8 part 2 it is 403,000 gas and 8,128 bytes): declare at most 566,000 gas with a zero fee and one vote per transaction; send no memo; a resent identical root is refused and uses no allowance; a vote that fails in a block still uses allowance.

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

### Stage 4a — Alignment with the design of 2026-12-07

Section 4.2 lists every change. They are built in three parts, each built, audited and committed on its own, in this order. Each part leaves the module running on the local testnet with every earlier scenario passing. No part adds a feature.

**Part 1: types in code, configuration and parameters**

| | |
|---|---|
| Scope | Distribution types and reward types defined in code and passed to the keeper; the five registration messages, their stores and their index removed. The type-state record. A type's last date. The checks at start, except the fee-exemption one. The coded configuration with its validation and query. The regrouped parameters as durations, with the new ranges and defaults. Trusted members in their own store, with their two messages and query. The `network` and `staking` types and a configuration in `nodelabsd`. Genesis without types. Store prefixes renumbered from 1. |
| Needs | Nothing outside this module |
| Done when | A node refuses to start for each start-up rule, with a test for each. A type's last date stops new dates and nothing else. A parameter change that would break the voter-group rule fails. Adding a member who is one, or removing one who is not, fails. The configuration query returns what the app passed in, and an invalid configuration stops the app being built. Export then import gives identical state. No message or query for registering a type remains. |

As built (2026-12-07), then audited and fixed the same day:

- **Types.** The app passes its distribution types and reward types to the keeper with its limit rules and configuration. The keeper refuses to be built on a malformed or repeated ID, a reward type that belongs to another type, a type with no first date, or types the limit rules do not cover. The five registration messages, the two stores, the index and their events and errors are gone. The type and reward-type queries answer from code.
- **Type state.** A record per type holds its last finalized date and its pause. It is written, with a `distribution_type_added` event, in the first block that sees the type. That step runs in every block and does not depend on anything kept in memory (audit finding 1).
- **Checks at start** run after genesis and at the first block after each start. A node stops with an error that names the rule when: a stored type or its distributions are not in code; a type's first distribution is not on its coded first date; a type's last date, or one of its reward types' last dates, is before its newest distribution (stage 7 part 2 replaced the rule on reward types: it stopped every restart once a reward type had ended); the limit rules do not cover a type on its first date, or name a reward type that is not the type's own. At genesis, a type's first date must be after the day before the first block.
- **Until part 2, a new type whose first date has already passed is refused** (audit finding 2). Part 2 replaces this with the snapshot rule: such a type starts once every date from its first has a snapshot.
- **Deferred to their parts:** the snapshot check for a past first date (part 2); the tree-format check on algorithm versions and the check that votes are fee-exempt (part 3).
- **Parameters,** as durations in whole minutes: `approval.voting_period` 72 hours (1 hour to 30 days), `approval.min_interval` 12 hours (0 to 7 days), `approval.tally_interval` 60 minutes (1 minute to 24 hours), `finalization.challenge_period` 72 hours (0 to 30 days), `finalization.min_interval` 12 hours (0 to 7 days), `challenges.bond` (may be unset), `challenges.slashing.destination` (community pool), `voting.agents.max_per_operator` 5, `max_changes_per_day` 10, `max_votes_per_round` 5, and the four voter groups. The license group has no weights or cap (section 3). At least one group must be enabled, and at least one enabled group must have a threshold above one half. The default validator threshold is now 0.667, as the design has it.
- **Configuration.** `reward_denom` (required, at most 32 bytes), `approval.voting_period_tolerance` 10 minutes, `approval.lockstep` (must be false), `extensions.challenge` and `extensions.resume` (each at least 6 hours and at most 30 days by default), the size limits and the per-block limits. An invalid configuration stops the app being built. The `Config` query returns it. It is not in state or genesis.
- **Not read by anything yet:** `voting.agents.max_changes_per_day`, the `finalization` and `challenges` parameters, and the configuration's extensions, most size limits and per-block limits. Parts 2 and 3 and stage 5 use them.
- **Trusted members** have their own store, `MsgAddTrustedMembers` and `MsgRemoveTrustedMembers` signed by governance, and a query with the standard page total. Adding a member twice or removing one who is not a member fails, and nothing is applied.
- **While the trusted group is disabled, a tally does not read the members and an approval records none** (audit finding 5, section 3).
- **Genesis** has no types. It carries the type states and the trusted members. Validation takes the coded types, and the voting-records invariant uses the same validation.
- **Store prefixes** follow the Technical reference from 1, with prefix 0 unused. Eight stores that parts 2 and 3 remove or reshape sit at 25 to 32 until then. The emission settings and module totals, which the reference does not list, are at 23 and 24.
- **`nodelabsd`** defines `network` (two reward types) and `staking` (three) and its configuration in `app/distro_types.go`. `nodelabsd init` writes a distro genesis the binary accepts: base precision 18 and algorithm version 1 from the first date. The first date is a fixed date in code, and a build can set it (`DISTRO_START_DATE`). `make sh-testnet` builds for the day the chain starts and gives the same moment to the genesis (section 3).
- **The vote's figures fell.** A vote no longer reads type records from the store: 335,212 gas and 6,221 bytes, published as 420,000 and 7,808 (they were 486,000 and 7,808). Part 3 measures them again.
- **On the local testnet** the chain produced blocks, both types showed a first date equal to the genesis date, and the configuration, type and trusted-member queries answered. `init` followed by `validate-genesis` passes.

What the audit found and what changed (a read-only audit of the whole part, 2026-12-07). It found nothing that breaks `nodelabsd` as wired, and no leftover from the removed messages in the codec, the CLI, the events or the attribute keys.

| # | Finding | Fix |
|---|---|---|
| 1 | A type's state record was written only in the first block a process ran. Where that block's execution is discarded and run again, as with optimistic execution, the record was never written and nodes would disagree. Latent for `nodelabsd`, which does not use it. | The write runs in every block: one read per type once the records exist. |
| 2 | A new type whose first date had passed was accepted at an upgrade. At the next midnight it got a wrong first distribution, after which no node could restart and an export would not import. | Refused until part 2, at genesis and in the block step. |
| 3 | `nodelabsd init` wrote the module's default genesis, which the binary refuses now that types are in code. The first date was a fixed calendar date, so each later day a fresh local chain had more past days to work through. | `init` writes the app's distro genesis. The first date can be set at build time, and `make sh-testnet` sets it. |
| 4 | `scripts/testnet.sh` shortened governance's voting period with a text replacement over the whole genesis, which also rewrote distro's voting period when it was 48 hours. | The script sets governance's own parameters. |
| 5 | With no limit on trusted members, each approval copied the member list into its round record and event, even with the group disabled: 470 KB per approval at 10,000 members. The query walked the store twice. | Nothing is read or recorded while the group is disabled. The query uses the standard page total. Enabled, the list is recorded, as the design requires, and still has no ceiling. |
| 6 | A reward type's last date was not checked against existing distributions. The design requires it and this plan's list had left it out. | Checked at start and in genesis validation, so a state that starts also exports and imports. Replaced in stage 7 part 2, whose audit showed the design's rule stops a chain restarting. |
| 7 | The voting-records invariant validated without the coded types. | It uses them. |
| 8 | Comments that named removed parameters and a removed index; two unused errors under old names; one test whose cases were not named. | Corrected. The errors are `ErrInvalidDuration` and `ErrBelowMinExtend`. |

Each fix has a test that fails when the fix is undone.

Known limits, accepted for now:

- **An enabled trusted group has no ceiling on what an approval records.** The cost grows with the member list, which only governance can lengthen.
- **`scripts/testnet.sh` run directly needs a binary built for the genesis date.** It refuses, with instructions, a binary built for another day. `make sh-testnet` does both.

**Part 2: snapshots, the three passes and the records**

| | |
|---|---|
| Scope | Snapshots as a height, from the earliest first date, with nothing written on an ordinary block and the last-block record removed. Seeding past snapshots. The three passes. The checks made again before a tally. The renamed fields on the distribution, and the approved root and approval moved to the round record. The round record written at opening. `VotedRoots` and the renamed tally fields. The record-mismatch checks with their event and invariant. Genesis rules that used the last-block record rewritten against the snapshots and round records. |
| Needs | Part 1 |
| Done when | A test counts the writes of a block with no work due and finds none. The scenario "The chain halts across midnight" passes on the new detection, and so does an upgrade block that crosses midnight. A type whose first date is in the past starts only when every date has a snapshot, and its backlog opens in order. A date created in a block opens in it and is not tallied in it. Raising the voting period holds back a date already voting, and lowering it does not bring one forward. A vote stored under the wrong key is not counted and is reported. Every stage 4 scenario passes with unchanged figures. The tally benchmark is run again. |

As built (2026-12-07), then audited and fixed the same day:

- **Snapshots.** A snapshot is a date and a height. The record of the last block is gone, and so is the stored last snapshot date. A block looks for yesterday's snapshot. If there is none, it records every date from the day after the newest snapshot, or from the earliest first date in code when there are none, up to yesterday, each at the previous block's height. A halt of several days and an upgrade block that crosses midnight are the same case.
- **An ordinary block writes nothing.** A test counts the writes of a block with no work due. It still reads: each type's state record, yesterday's snapshot, the parameters, and each type's dates that are not finalized.
- **The block step,** in order: the checks at start (first block of a process only, and read-only), the type-state step, the snapshots, the missing distributions, then for each type the finalize pass (empty until stage 5), the approve pass and the open pass. A date created in a block opens in it and is not tallied in it.
- **Before a tally,** the approve pass works out when the date is due: the round's opening time plus the voting period, less the tolerance, and no earlier than the previous date's approval plus the minimum interval. If a parameter change made that later than the stored next tally time, it stores the later time and does not tally. It never moves the time earlier, so raising the voting period holds back a date already voting and lowering it does not bring one forward.
- **Records.** A distribution's opening fields are `opened_height` and `opened_time`. The approved root, its height and time and the tally that approved it are on the round record, which is written when the round opens. `RootSummary` is `VotedRoot`.
- **Record mismatch.** A stored record whose own fields disagree with its key is not used: a vote is not counted, a date is not tallied or opened, and the block emits `record_mismatch` with the record, the key and the fields. An invariant checks every record against its key. A missing or mismatched round record is treated the same way and does not stop the chain (audit finding 5); a date whose previous date's round record is unusable is not opened in that block.
- **Seeding.** `SeedSnapshots` writes past snapshots for an upgrade handler and emits `snapshot_seeded` for each. A seed that follows the newest snapshot, or goes into an empty store, must end at yesterday, so the block step never fills a gap after seeded dates at a height that is wrong for them (audit finding 2). A seed that only adds dates before the oldest snapshot is unchanged. A date that has a snapshot cannot be seeded again (P-10).
- **A first date in the past.** A type new in code whose first date has ended starts only if every date from it to yesterday is covered. With snapshots, that means the first date is not before the oldest snapshot; the dates after the newest are recorded by that block. With no snapshots, it means the first date is not before the earliest first date the stored type records already hold. The design words this as "every date has a snapshot", which taken literally would refuse every type at the first block after any midnight.
- **A first date can move until its type has a distribution.** When an upgrade changes the first date of a type that has a state record and no distributions, the block step checks the new date as it would a new type's, rewrites the record and emits `distribution_type_start_moved` with the old and new dates (audit finding 1). A type with distributions still cannot move.
- **Genesis** carries the snapshots and the round records. A genesis with type states, a past first date and no snapshots is accepted: it is what a chain exports before its first midnight, and the first block's height less one is then the right snapshot for those dates. The same genesis without type states is refused (audit finding 3).
- **Store prefixes** 1 to 24 follow the Technical reference. 25 and 26 are unused. 27 to 32 held what part 3 reshaped, and are gone after it.
- **The vote's figures:** 334,768 gas and 6,221 bytes at the largest valid vote, published as 419,000 and 7,808.
- **Tally cost,** measured as in stage 4. One tally, all four groups: 0.37 s cold and 0.20 to 0.22 s warm at 10,000 voters; 1.9 s cold and 1.1 s warm at 50,000. Two types in one block: 0.41 s cold and 0.23 to 0.26 s warm at 10,000; 1.2 to 1.3 s warm at 50,000. All are at or under stage 4's figures except two types, cold, at 50,000 voters, where two runs of the same code gave 5.6 s and 3.5 s against 2.9 s, so that figure varies with the disk. It is still under the client chain's 15-second block time.
- **On a local testnet** whose first block was dated the day before, the second block recorded that day's snapshot at height 1 and opened the day's distribution in round 1, with its round record. The snapshot, distribution, round and voted-root queries answered.

What the audit found and what changed (a read-only audit of the whole part, 2026-12-07). None of it can happen on `nodelabsd` as wired, which has no upgrade handlers.

| # | Finding | Fix |
|---|---|---|
| 1 | A type the chain had seen, with no distributions yet, could have its first date changed in code while its stored record kept the old one. Moved earlier, the added dates never opened and later dates could be approved ahead of them. Moved into the past, snapshots were also filled in at wrong heights. Moved later, the export and the invariants failed. | The record follows the code, after the same check a new type gets. The first dates already seen are taken from the stored records. |
| 2 | A seed that stopped short of yesterday was accepted, and the block filled the gap at the previous block's height. Those snapshots could not be corrected. An empty store accepted any ended range. | A seed that follows the newest snapshot, or starts an empty store, must end at yesterday. |
| 3 | A genesis with type states, a past first date and no snapshots is accepted, and the same genesis without type states is refused. | Kept and documented. It is the export of a chain that has not reached its first midnight, and refusing it would stop that chain restarting. A hand-built genesis of this shape for a chain where blocks ran on those days gets wrong heights; such a genesis must carry its snapshots. |
| 4 | Every block decodes every date of every type that is not finalized: 0.9 ms at 365 dates per type and 4.4 ms at 1,825, in memory. | None now. Stage 5 bounds it. The comment that said an ordinary block reads nothing is corrected. |
| 5 | A missing round record stopped the chain, while every other record fault skipped the date and emitted an event. | Skipped and reported like the others. The round record is also checked against its key. |
| 6 | Two attribute keys had the same value. | One is kept. |
| 7 | Comments and names left over from the removed records. | Corrected. |
| 8 | If snapshots were ever pruned, four genesis rules would refuse a chain's own export. | None: the design does not prune snapshots. Noted for stage 5. |

Findings 1, 2 and 5 each have a test that fails when the fix is undone, and finding 3 has a test that fails if the genesis is refused.

For stage 5, from this part:

- The approve and open passes should stop reading at the first date they cannot act on, not load every unfinalized date.
- The type-state step compares each record's last finalized date with the coded first date. Once dates finalize the two differ for every type, which costs one more seek per type per block unless the comparison changes.
- The genesis rule that a type's last finalized date is the day before its first date goes when finalization lands.
- Pruning must leave the snapshots alone, or the four genesis rules of finding 8 change with it.

**Part 3: voting agents, limits, the summary leaf and algorithm versions**

| | |
|---|---|
| Scope | Grants stored per agent and deleted on revoke, with the one index. The validity rule on the new grant record (section 4.2). The daily limit on grant changes. The allowance and the daily limit counted in the handler for a paid transaction. The check at start that votes are fee-exempt. The optional fee-exempt list for authorise and revoke, with measured figures and admission checks, tested against a gate built in the tests; `nodelabsd` does not use it (P-22). The 12-field summary leaf, the denomination check on a vote, and new test vectors. Algorithm versions in their new shape, with update and remove. The vote's gas and size figures measured again. |
| Needs | In `feeexempt`: the mark on an admitted transaction, and the question whether a message type is fee-exempt (section 7). Part 1, for the configured denomination. |
| Done when | A paid vote past the allowance fails in the handler, and a zero-fee vote is counted once, not twice. An operator past the daily limit cannot authorise or revoke, paid or not, and the count starts again at the next UTC day. A vote cast under a revoked grant does not count after the node is authorised again. A grant whose node was deactivated still counts toward the operator's limit. The node refuses to start when the vote message is left out of the fee-exempt gate. A vote whose denomination is not the configured one fails. A version cannot be changed or removed once it has taken effect. The scenario "Changing a vote, duplicates and the vote allowance" passes with five agents. A test fails if the largest vote, authorise or revoke message costs more than its published figures. The new summary-leaf vectors are shared with the Distributor App SDK team (P-1). |

As built (2026-12-07), then audited and fixed the same day. This completes stage 4a.

- **Voting agents.** One record per agent: the agent, its operator, and the height and time of the grant. Revoking deletes it. One index lists an operator's agents. An agent can be authorised by one operator at a time, whoever that is. The grant id and the kept-after-revoke records are gone, from state, genesis, the vote record and the events.
- **Whether a vote counts (P-20).** At each tally, from current state: the agent holds a grant from the vote's operator, the grant was made no later than the vote, and the node is active under that operator. A vote cast under a grant that was revoked does not count after the agent is authorised again in a later block. A deactivated node's grant still counts toward the operator's limit of agents.
- **The daily limit on grant changes.** A counter per operator holds the day's count of authorises and revokes. Past `voting.agents.max_changes_per_day` both fail, paid or not, until the next UTC day; 00:00:00 belongs to the new day. A new query, `GrantChanges`, returns the count used and the limit. The Technical reference does not list that query.
- **Counting, once.** A zero-fee message is counted when the gate admits it. A paid one is counted in its handler, which reads the admitted mark so it does not count a zero-fee message again. A paid message that fails takes its count back with it. A paid transaction may carry several votes, each counted (P-15).
- **The check at start.** The module refuses to start unless the fee-exempt gate the app gave it lists the vote message (D-143), and unless every algorithm version's tree format is one this build supports (D-147). The gate reaches the keeper through a small interface set after both are built, because the gate is built from the keeper's own admission checks.
- **The fee-exempt lists.** The vote is the required list. Authorise and revoke are the optional list. Each entry is one message per transaction. `nodelabsd` registers only the vote (P-22); the optional list is tested against a gate built in the tests.
- **Figures,** measured beyond the transaction's base at the largest valid message and published with 25% headroom, rounded up to 1,000 gas and 64 bytes:

  | Message | Measured | Published |
  |---|---|---|
  | Vote | 298,310 gas, 6,254 bytes (stage 8 part 1 measured 298,130 gas for the new message shape, with the published figures unchanged; stage 8 part 2 measured 258,237 gas and published 323,000; measured again in stage 7 part 2; 298,350 and 6,255 before it) | 373,000 gas, 7,872 bytes |
  | Authorise | 65,588 gas, 161 bytes | 82,000 gas, 256 bytes |
  | Revoke | 11,967 gas, 158 bytes | 15,000 gas, 256 bytes |

  The vote fell from 419,000 gas because the algorithm version record is smaller. Authorise and revoke were measured with 49 agents under a limit of 50. A test fails if any of the three costs more than its published figure, or if the measured figure drifts from the constant in code. The app accepts two single-key signer types, secp256k1 and eth_secp256k1, and both are measured; a test fails if it ever accepts another.
- **The summary leaf** has 12 fields and 384 bytes. The twelfth is the reward denomination, at most 32 bytes. A vote whose denomination is not the configured `reward_denom` fails with `ErrRewardDenomMismatch`. New vectors are in `x/distro/merkle/testdata`, and the independent cross-check passes. They are not yet shared with the Distributor App SDK team (P-1).
- **Algorithm versions** are a number, an effective date, a precision and a tree format version. `MsgUpdateAlgorithmVersion` and `MsgRemoveAlgorithmVersion` work until the version is in effect, meaning its effective date has ended; a new version's effective date is today or later. Only the latest version can be changed or removed, and no change may leave a type's first date without a version. The effective date is `YYYY-MM-DD` in the messages (P-8), where the Technical reference shows a number.
- **Genesis** carries the voting agents and the grant-change counters. An unapproved distribution carries no denomination, and an approved one carries its voted root's (audit finding 2). Genesis does not compare a record's denomination with the configured one: an upgrade that changes the denomination leaves earlier records in the old one, and a claim on them fails (D-146, stage 6). An operator's agent count is not checked against the limit, because lowering the parameter removes no grants.
- **Store prefixes** 1 to 24 are final and follow the Technical reference: voting agents at 15, their index at 16, the grant-change counters at 17. Nothing sits above 24.
- **On a local chain,** through the CLI: a paid authorise, a zero-fee vote that counted and used one of five allowance slots, a paid vote in the wrong denomination that failed and used none, a revoke after which the vote stopped counting, and a new authorise after which it still did not count. A zero-fee authorise was refused for its fee, as P-22 intends.

What the audit found and what changed (a read-only audit of the whole part, 2026-12-07). It found the counting of votes and grant changes right on every path it traced, and nothing that blocks.

| # | Finding | Outcome |
|---|---|---|
| 1 | A revoke and a new authorise of the same agent in the vote's own block bring that vote back, because the grant's time equals the vote's. | Kept as a recorded limit, pinned by a test. Only the operator who owns the agent can do it, and it gains nothing over not revoking. Closing it means making a new agent wait a block before it votes. |
| 2 | Genesis accepted an unapproved distribution with a denomination, and an approved one whose denomination differed from its voted root's. | Both refused. A check against the configured denomination was tried and removed, because D-146 expects records in an old denomination to exist. |
| 3 | The check at start proves only that the gate the app handed over lists the vote. It cannot prove that gate is in the ante chain or that the vote is registered with this module's admission checks. | Comment corrected. The three things an app must do are on `FeeExemptMessages`: install the same gate; register the messages with this keeper's admission; never make fee-exempt a message that carries other messages. Enforcing the second needs a change in `feeexempt`. |
| 4 | The grant-change counters appeared to have no invariant. | They had one, through the invariant that validates an export. Tests now show it. |
| 5 | Counter changes emit no event. | None added: the Technical reference's event list has none for them. They are read by query. This sits against "every state change emits an event" (D-79) and is to raise with the design's authors. |
| 6 | The comment on the vote's figures named a signer that was not measured. | Corrected, with the test on accepted signer types above. |

Known limits, accepted for now:

- **A zero-fee message that passes admission and then fails in its handler uses its slot.** For a vote, that is a wrong denomination, a wrong algorithm version or a root mismatch. The design fixes which checks admission makes.
- **An operator at the daily limit cannot revoke until the next UTC day,** including an agent it no longer trusts. The design requires the limit to bind revokes.
- **A message from a multisig signer may exceed the published size** and must then pay a fee.
- **`make sh-testnet` alone could not exercise voting:** the script's owner key was not in its keyring. Fixed with stage 5 part 1.

What the rewrite does not settle for this stage is in section 9: Q-48, Q-52, Q-53, and P-20 to P-24.

### Stage 5 — Challenges, pausing, staleness, reset, finalization and pruning

| | |
|---|---|
| Scope | File with a summary and an optional evidence link, and nothing else (D-141). Add evidence, support, review. Uphold, reject and close, each only once the challenge is under review (D-145). Extend. No limit on challenges, per distribution or per challenger (D-138, D-144). Bond escrow, and slashing to the destination the parameters name: burn, the community pool or a recipient, each refused where the chain cannot provide it (D-139). The least time left after a rejection or close, and separately after a resume (D-52). Pause from an effective date, moving it earlier, and resume in full or to a later date, with an extension that is applied and not stored. Staleness from an upheld challenge, covering the date and every later voting or approved date of the type. Reset to waiting, refused while a challenge on the date is open or under review, or if any claim has been paid (D-140). The finalize pass: date order, its own spacing, the per-block limit, the check that the stored roots join to the approved root, and the over-allocation block. A date with nothing to pay closes when it is finalized. Pruning in bounded batches. |
| Needs | The stage 4 weight reads, because supporting a challenge records the supporter's current weights. The bank keeper, and a community pool keeper where one exists. |
| Done when | These scenarios pass: "A challenge is filed, then rejected", with finalization six hours after the rejection; "An upheld challenge makes Nov 1–11 stale"; "Stale dates reset out of order"; "Pausing and resuming", parts (a), (b) and (d). A ruling with an empty reason fails. A ruling on a challenge that is not under review fails, and a review and a ruling in one transaction succeed. A reset with a challenge still open fails. A slash to a destination the chain lacks fails with its own error. |

How a well-funded challenger is stopped from refiling after each rejection is open (Q-50). Nothing is built for it until it is answered.

The stage is built in three parts, each built, audited and committed on its own, in this order. Each part leaves the module running on the local testnet with every earlier scenario passing.

| Part | Scope | Done when |
|---|---|---|
| 1: finalization | The finalize pass: date order, the challenge period, its own spacing, the per-block limit, the check that the stored roots join to the approved root, and the over-allocation block with its event emitted once (P-13). The type's last finalized date moves. A date with nothing to pay closes when it is finalized. The notes from stage 4a part 2: the approve and open passes stop reading at the first date they cannot act on, the type-state step no longer costs a seek per finalized type, and the genesis rule on the last finalized date is rewritten. | An approved date finalizes only after its challenge period and the spacing, never ahead of an earlier date, and no more per block than the limit. An over-allocated date does not finalize and reports once. A block with no work due still writes nothing. Export then import gives identical state with finalized dates. |
| 2: challenges | File, add evidence, support, review, uphold, reject, close and extend. Bond escrow, and slashing to the destination the parameters name. The least time left after a rejection or a close. An open or reviewed challenge holds back finalization. | The scenario "A challenge is filed, then rejected" passes, with finalization six hours after the rejection. A ruling with an empty reason fails. A ruling on a challenge that is not under review fails, and a review and a ruling in one transaction succeed. A slash to a destination the chain lacks fails with its own error. |
| 3: pausing, staleness, reset and pruning | Pause from an effective date, moving it earlier, and resume in full or to a later date, with its extension. Staleness from an upheld challenge. Reset to waiting. Pruning in bounded batches. | The scenarios "An upheld challenge makes Nov 1–11 stale", "Stale dates reset out of order" and "Pausing and resuming", parts (a), (b) and (d), pass. A reset with a challenge still open fails. Pruning never removes a record a later rule reads. |

**Part 1: finalization.** As built (2026-12-07), then audited and fixed the same day:

- **The finalize pass** runs first of the three, so a date moves at most one step per block. For each type it walks the dates from the day after the last finalized date, in order, and finalizes at most `performance.max_finalizations_per_block` of them (100, per type). It stops at the first date that is missing, not approved, or not due.
- **A date is due** when, checked in this order: the block's time is at or after the date's stored challenge-period end; the type is not paused for the date; no challenge holds it (part 2 fills this in); the date before it was finalized at least `finalization.min_interval` ago; and the checks at finalization pass. A type's first date, taken from code, has no date before it. With a challenge period of 0 a date finalizes in the block after the one that approved it.
- **The challenge period ends at the stored end.** Approval stores it from the parameter in force then, and a later change to the parameter applies to dates approved after it, as the Technical reference has it (audit finding 2). The spacing is not stored: it is worked out each block from the current `finalization.min_interval`, so a change applies at once.
- **The checks at finalization:** the round record is usable, the stored subtree roots join to the approved root, and the total is set and not over the allocation; a total equal to the allocation passes. A date that fails does not finalize and holds back the dates after it. It emits `finalization_blocked` once, with the reasons, when it first comes due; a flag on the distribution, `finalization_blocked`, remembers that (P-13).
- **What finalizing writes:** the status, the finalized height and time, and the type's last finalized date, with `distribution_finalized`. A date with no rewards is closed in the same step, with `distribution_closed`.
- **Reads.** The three passes share one read of each date. Finalized dates cost nothing. An idle block with two types reads 9 keys with one unfinalized date per type, 67 with 30 and 737 with 365, while those dates are voting; with a stale first date it reads 7 whatever follows. The open pass still looks past voting dates to find waiting ones, which the design accepts. An idle block writes nothing.
- **A record under the wrong key.** A distribution whose own type or date differs from its key ends the type's walk for the block and is reported once with `record_mismatch` (audit finding 4).
- **The type state** stores the type's first date, `start_day`. The type-state step compares it with the coded first date, so an unchanged type costs one read and no seek, and a moved first date is still found. The Technical reference does not have the field. A local chain built from an earlier commit of this branch has no value there and must be reset.
- **Genesis.** A type's `start_day` equals the coded one. Every date up to the last finalized date exists and is finalized or closed, and no later date is. A finalized date has rewards and a closed one has none, until claims exist (stage 6). A finalized or closed date needs the same approving records an approved one does. Finalized times never go down from one date to the next.
- **The `VotingDistributions` query** reads only unfinalized dates and pages exactly as it did.
- **The scenario** "A backlog clears at the catch-up pace" now runs through finalization: each date 72 hours after its approval, in order, at least 12 hours apart.

What the audit found and what changed (a read-only audit of the whole part, 2026-12-07). It found no fault a healthy chain can reach.

| # | Finding | Outcome |
|---|---|---|
| 1 | The finalize pass took a type's first date from the stored `start_day`. A record written before that field existed reads as 0, and its type would never finalize. | The first date comes from code. No repair for an old record: nothing is released, and a local chain is reset. |
| 2 | As first built, raising the challenge period moved the end of dates already approved, lazily and one way. A raise for one block held a type for the whole raised period. | Removed. The stored end is the end. |
| 3 | A chain with a blocked date exports, and the export does not import. | Kept and documented: genesis accepts only states that pass the invariants, and voting and approval never write a blocked date. Until part 3 nothing clears one but an upgrade. |
| 4 | A distribution stored under another date's key was finalized out of order with no report. | Checked against its key in the walk. |
| 5 | Seven gaps in the tests, found by changing 44 lines and seeing which tests failed. | Tests added, each shown to fail when its line is changed. |
| 6 | A test restored a swapped hook by a direct call. | It uses the test's cleanup. |
| 7 | Four stale comments. | Corrected. |
| 8 | The `VotingDistributions` query scanned every date of a type. | It starts after the last finalized date. |

For parts 2 and 3, from this part:

- Part 2 replaces the hook `challengesHoldFinalization` with a read of the date's open and reviewed challenges. `challenge_period_extended` is defined and nothing emits it yet.
- Part 3 clears `finalization_blocked` when a date leaves the approved state, because genesis allows the flag only there.
- The round record could be read after the spacing check, which saves one read per block while a date waits only on spacing.
- Reading the previous date's record for spacing and for the catch-up term does not check that record against its key.

**Part 2: challenges.** As built (2026-12-07), then audited and fixed the same day:

- **States.** A challenge is open, then under review, then upheld, rejected or closed.

  | Message | Who may send it | Needs |
  |---|---|---|
  | File | Anyone | A voting, approved or stale date. A summary, and optionally an evidence link. |
  | Add evidence | The challenger | The challenge open, and fewer additions than the limit |
  | Support | Anyone with voting weight | The challenge open; once per account |
  | Review | A holder of `challenge.review` for the type | The challenge open |
  | Uphold, reject, close | A holder of `challenge.uphold`, `challenge.reject` or `challenge.close` for the type | The challenge under review, and a reason (D-145, D-126) |
  | Extend | A holder of `challenge.extend` for the type | A voting, approved or stale date |

  A review and a ruling may share a transaction. The action once named `challenge.dismiss` is `challenge.reject`.
- **No limits** on challenges, per date or per challenger (D-138, D-144). Nothing is built against refiling after each rejection (Q-50).
- **The bond.** Filing moves `challenges.bond` from the challenger to the module account, and fails while the parameter is unset. An uphold returns all of it. A rejection or a close sends the slashed fraction, rounded down, to the destination in force at the ruling and returns the rest. Every check is made before any coin moves.
- **Slash destinations** (D-139): burn, the community pool, or a recipient. Each is checked when the parameters change, at genesis, and at a ruling that slashes, and fails with `ErrSlashDestinationUnavailable`: burn needs the burner permission on the module account as stored, the pool needs a pool keeper, a recipient must be an address the bank module will pay. `nodelabsd` supports all three. An app that does not declare the `distro` module account cannot be built.
- **Holding back finalization.** Each date carries `open_challenges`, the count of its challenges that are open or under review. Filing adds one and a ruling removes one. The finalize pass reads it from the record it already holds, so a challenge costs it no read.
- **The least time left** (D-52). A rejection or a close leaves the date at least `min_remaining` before it can finalize: 6 hours by default, between the configuration's `extensions.challenge` minimum and maximum. On an approved date that moves the challenge period's end later if less remains. On a date not yet approved it is stored as a minimum end, which approval applies. Repeated rulings do not add up. `MsgExtendChallengePeriod` does the same on its own, for any time up to the maximum. Each emits `challenge_period_extended` with its cause when something moved.
- **Supporting** records the supporter's weight in each enabled voter group at that block. An account with no weight fails. Totals are summed when queried (D-29).
- **Free text.** A summary or reason is valid UTF-8, holds no control character but line feed and no bidirectional override, and is empty (where optional) or has at least one visible character. Lengths are counted in bytes. Neither the design nor this plan had a rule; this one is this plan's.
- **Queries:** a challenge, a date's challenges with a status filter, and a challenge's supports, all paged. **Events:** `challenge_filed`, `challenge_evidence_added`, `challenge_supported`, `challenge_under_review`, `challenge_resolved`, `challenge_period_extended`.
- **Genesis** carries the challenges, their supports and the sequence, and rebuilds the index by date. Each date's `open_challenges` must equal its unresolved challenges, and the module account must hold at least the bonds of the unresolved ones. An invariant checks the same.
- **Not fee-exempt.** Every challenge message pays a fee. The published figures for vote, authorise and revoke are unchanged.
- **On a local chain,** through the CLI: a challenge filed, supported, reviewed and rejected with a 20% slash returned 800 of a 1,000 bond and sent 200 to the community pool; one was closed and one upheld; the module account ended empty.

What the audit found and what changed (a read-only audit of the whole part, 2026-12-07). It found nothing that loses or strands funds, breaks the count of open challenges, or lets an account act without its grant.

| # | Finding | Outcome |
|---|---|---|
| 1 | The burn destination was checked against the app's permission list, but the bank module checks the module account as stored. Where an earlier `distro` module account is stored without the burner permission, a slashing ruling panicked. Not reachable on `nodelabsd`. | The stored account is checked. A missing declaration stops the app being built. Section 10 says what a deploying upgrade must do. |
| 2 | No test ran a challenge against the real bank, account and community-pool keepers. | An app test covers filing, the three destinations, a blocked recipient, an uphold, and finding 1. |
| 3 | A genesis error named a different date on each call. | It walks the dates in order. |
| 4 | A ruling moved coins before one of its checks. | Every check comes first. |
| 5 | Free text accepted control and invisible characters; one zero-width space passed as a reason. | The text rule above. |
| 6, 7 | Unused code; a test bank that did not behave like the real one where it mattered. | Removed; corrected. |
| 8 | A support read every bonded validator. A filtered query read each match twice. | Each reads what it needs. |
| 9 | Genesis accepted a challenge whose first evidence was not its filing, or filed before its round opened. | Both refused. |
| 10 | The CLI accepted a negative time left. | Refused before it is sent. |

Known limits, accepted for now:

- **No separation of duties.** A challenger or supporter who holds the grant can rule on its own challenge, and the reviewer may also rule. The design does not forbid it. To raise with its authors.
- **A challenge's supports have no ceiling,** and their totals are summed when queried, with no cap on the page size. With the stakeholder group enabled a query can be made expensive. It does not affect consensus.
- **A challenge imported at genesis whose challenger the bank module will not pay** can only be settled by a ruling that slashes the whole bond.

**Part 3: pausing, staleness, reset and pruning.** As built (2026-12-07), then audited and fixed the same day. It completes stage 5.

- **Pause** (`MsgPauseDistributions`, action `distribution.pause` for the type). A type is paused from a date, or from every date when none is given. A paused date is not tallied and not finalized. Voting, challenges and opening go on, as the Technical reference and D-127 have it. On a paused type the date can only move earlier; the same date changes nothing and emits nothing; a later date fails with `ErrAlreadyPaused`. A date that is not paused carries on: with a type paused from Nov 3, Nov 1 and Nov 2 still finalize.
- **Resume** (`MsgResumeDistributions`, action `distribution.resume`). With no date it lifts the pause. With a later date it moves the pause there and releases the dates before it. Each released date that is not finalized is held until now plus the larger of `extend` and `extensions.resume.min` (6 hours): a voting date's next tally and an approved date's challenge-period end move to that time if they were sooner. The extension is applied once and not stored. `extend` above `extensions.resume.max` fails. Each approved date whose end moved also emits `challenge_period_extended` with the cause `resume`.
- **Staleness.** An uphold makes the challenged date stale if it is voting or approved, and every later voting or approved date of the type. Waiting dates stay waiting. Nothing else changes on a stale date: its round, approval, challenge period and next tally time stay until a reset. Other challenges on those dates stay as they are and still count as open. The flag `finalization_blocked` is cleared. The uphold emits `distributions_marked_stale`, and both it and `challenge_resolved` list each date made stale as type, date and round.
- **A stale date** refuses votes, is not tallied, approved or finalized, and holds back every later date of its type: none is approved, finalized or opened behind it. It can still be challenged and its challenge period extended. A minimum end stored on it by a rejection, a close or an extension has no effect: the reset clears it.
- **Reset** (`MsgResetDistribution`, action `distribution.reset`). Only a stale date can be reset. It fails if the date is finalized (`ErrDistributionFinalized`), not stale (`ErrNotStale`), has a claim paid (`ErrClaimsPaid`), or has a challenge open or under review (`ErrChallengesOpen`, 1187, new). The reset is written on the round's record with who sent it and why. The date returns to waiting in the same round, with its approval, challenge-period end, minimum end and next tally time cleared. Its allocation and limits never change. Challenges are untouched.
- **Reopening.** The open pass reopens a reset date in the next round, with a full voting period, once no earlier date of its type is stale. Resets can therefore be sent in any order and give the same end state. Approvals then follow in date order at the usual spacing.
- **What a reset keeps** (Q-46). Every record of the ended round stays: its round record, voted roots, tally record, root tallies and vote counters. Votes are stored one per operator per date, so an operator's vote in the new round replaces its vote from the ended one; a vote left from an ended round does not count at a tally. The Technical reference prunes an ended round's votes and counters; this plan keeps them for now.
- **Pruning** runs last in the block step. It deletes the vote records of finalized dates, at most `performance.max_prune_per_block` (500) in a block across all types, in type and date order. A new field on the type state, `votes_pruned_day`, records how far it has got, so a block with nothing to prune reads and writes nothing for it. It emits no event, as the Technical reference has it. A value of 0 turns pruning off.
- **Why nothing reads a pruned vote.** A finalized date refuses votes before reading any, is never tallied again, and never leaves the finalized state. Voted roots, root tallies, tally records, vote counters, round records, distributions, snapshots and challenges are all kept: they are the evidence of each approval, and queries and genesis validation read them. The vote query says a finalized date's votes are pruned.
- **Genesis** now carries stale dates and reset dates, and every earlier round's records. A date in round r has exactly one round record for each round from 1 to r. An ended round carries its reset, and either a whole approval or none. No voting or approved date follows a stale one. An upheld challenge in a date's current round means the date is stale or waiting. An unresolved challenge is in its date's current round. No vote is left on a date at or before `votes_pruned_day`. The pause reason and each reset reason pass the text rule. A stale date with no upheld challenge behind it is accepted: the cause may be on an earlier date since reset.
- **Cost of an uphold.** It reads and writes each date it makes stale: 207,212 gas for 30 dates and 2,258,082 for 365, about 6,200 a date.
- **Reads.** An idle block's reads are as part 1 measured them. Pruning adds none.
- **The scenarios** "An upheld challenge makes Nov 1–11 stale" (with Ivan's second challenge), "Stale dates reset out of order" and "Pausing and resuming" parts (a), (b) and (d) pass on real tallies, at the scenarios' own times.
- **On a local chain,** through the CLI: a type was paused and resumed; a challenge was upheld and its date went stale; a reset was refused with 1187 while another challenge was open, then succeeded once that one was rejected; the date was waiting in round 1 at that height and voting in round 2 in the next block.

What the audit found and what changed (a read-only audit of the whole part, 2026-12-07):

| # | Finding | Outcome |
|---|---|---|
| 1 | A date made stale after approval keeps its challenge-period end. A later rejection, close or extension on it stored a minimum end past that end, and the state then failed the invariants and did not import. | The rule that compares the two times applies to approved and finalized dates only. A stale date keeps both until a reset clears them. |
| 2 | Moving a pause to a date at or before the last finalized date failed with a raw store error. Stage 6 needs this to release claims on some finalized dates. | It moves the pause and moves no times. |
| 3 | A resume that moved an approved date's challenge-period end did not emit `challenge_period_extended`, which the Technical reference lists for every such move. | Emitted for each, with the cause `resume`. |
| 4 | The first vote in a new round reported the ended round's root as `previous_root`. | Reported only for a vote of the same round. The vote's cost is unchanged. |
| 5 | The vote query answered "has not voted" on a finalized date whose votes were partly pruned. | It says the votes are pruned for any finalized date. |
| 6 | A redundant parameter in the staleness walk. | Removed. |
| 7 | Gaps in the tests, found by changing 123 lines one at a time: 33 changes went unnoticed. | Tests added; 12 remain, each left for a stated reason (eight change only how much is read, with the same result; the rest are unreachable or text). |

Known limits, accepted for now:

- **An uphold has no cap** on the dates it makes stale. Whoever sends one during a long backlog needs a gas limit to match: 2.3 million at a year of dates.
- **A blocked date that is made stale** still does not import at genesis until it is reset, because it keeps its approval.
- **A pause from 1970-01-01** is stored as a pause of every date. The effect is the same.
- **A local chain** built from an earlier commit of this branch has no `votes_pruned_day` and must be reset.

Differences from the Technical reference, beyond Q-46: the type state's `votes_pruned_day`; the attribute `held_until` on `distributions_resumed`; the cause `resume`; and vote counters of finalized dates are kept, which its pruning list does not mention either way.

**`scripts/testnet.sh`: the module owner.** The script set the owner of the license, network and distro modules to a fixed address whose key it did not hold or fund, so nothing in its keyring could create a node type, issue a license or change a grant. The owner is now the script's `validator` key, and `LICENSES_OWNER` in the environment names another account. Checked on a local chain: the validator key created a node type, issued a license and made an owner-only grant. With part 2 the script also grants the owner every distro action at genesis, for both types; checked the same way by filing, reviewing, rejecting and extending a challenge with no grant made first.

### Stage 6 — Claims and wallet holds

| | |
|---|---|
| Scope | `MsgClaim` with its per-item checks. Claimed leaves stored as one bit each in chunks of 256, in the layout the Technical reference fixes. The work of one message grouped by distribution, chunk and recipient, in a fixed order, with the same result as item by item. A claim fails if the distribution's recorded denomination is not the configured one (D-146), if its stored roots do not join to the approved root, or if a record does not match its key. Mint on claim, close when the last leaf is paid. Claims fail on a paused finalized date. The license-hold claim rule. Wallet holds and release. |
| Needs | `x/license` license holds and `HoldReleased`; everything except the held-leaf case can be built before they exist. |
| Done when | These scenarios pass: "A normal day, end to end"; "Claims and a reset in the same block"; "Pausing and resuming", part (c); "A held reward, before and after the hold is released"; "A double claim fails"; "A forged proof using an inner node fails". A claim with one bad item pays nothing. A wallet on hold keeps its distribution finalized, not closed. A batch of 50 items over three distributions reads and writes each distribution once. |

The stage is built in two parts, each built, audited and committed on its own, as stage 5 was.

| Part | Scope | Done when |
|---|---|---|
| 1: claims | `MsgClaim` and its checks, the claim chunks, the grouped work, mint on claim, closing, the claim rules, pruning of closed dates' chunks, the claim status query, genesis and invariants for all of it. | Every scenario in the stage's list passes. A claim with one bad item pays nothing. A batch of 50 items over three distributions reads and writes each distribution once. |
| 2: wallet holds | `MsgHoldWallets` and `MsgReleaseWallets`, the stored holds, their queries, events and genesis, and the hold check in the claim. | A held wallet's claim fails in every distribution of every type until the hold is released. A wallet on hold keeps its distribution finalized, not closed. |

**Part 1 as built** (2026-12-07):

- **The message.** `MsgClaim` carries a claimer and 1 to `limits.max_claims_per_msg` (50) items. An item names one leaf: the type, the date, the index, the recipient, the reward type, the amount, the attribute values as text, and the proof. The chain builds the leaf from those fields and checks it against the date's rewards root. Anyone may send it; each reward goes to its leaf's recipient (D-68). All items are paid or none (D-69). A claim pays a normal fee and may carry a memo (D-70, D-126).
- **One spelling per value.** An attribute is accepted only in its canonical text: a date as `YYYY-MM-DD`, a number in decimal with no sign or leading zero, an address in canonical bech32, 32 bytes as 64 lowercase hex digits. A leaf therefore has one set of fields that verifies.
- **One recipient per leaf.** A 20-byte address and the 32-byte address made of twelve zero bytes and the same 20 bytes pad to the same leaf field. The chain refuses a 32-byte address that starts with twelve zero bytes, as a recipient and as an address attribute, so no two accepted addresses share a field (audit finding 1).
- **The checks,** all before any write: each item on its own, reading nothing; then once per distribution (it exists, is finalized, is not paused, its records match their keys, it pays in the chain's denomination (D-146), its roots join to the approved root, its tree format is supported, every index is below the reward count); once per recipient (not on a wallet hold, and one the bank sends to); once per chunk (the leaf is not already claimed); each proof; each distribution's claimed amount within its summary's total and its allocation; each item's claim rule; and once per message the supply cap and the module account's right to mint.
- **Grouped work.** Items are sorted by type, date and index, and recipients by address, never in map order. Each distribution, its round record, its type's state, each algorithm version and each chunk is read once; each chunk and distribution is written once; the mint happens once and each recipient is sent its sum once. Measured: 50 items over three distributions make 3 distribution reads and writes, 5 chunk reads and writes, 1 mint and 4 sends, and leave the same state and the same payments as the 50 sent one a message.
- **The chunks** follow the Technical reference's layout: leaf i is in chunk i / 256, at bit (i mod 256) mod 8, counted from the lowest bit, of byte (i mod 256) / 8. A chunk is 32 bytes and is stored with its first claim.
- **Minting.** The module mints what a message pays, to its own account, and sends from there. A running total, `minted_total`, is kept; with a supply cap set, `emitted_before` plus `minted_total` may reach the cap and not pass it. Leaves that pay 0 are claimed without a mint or a send.
- **The module account must be able to mint.** The node refuses to start if the app's module account permissions give `distro` no minter permission. A claim also reads the account the chain has stored, which an earlier module may have written without it, and fails with `ErrMinterUnavailable` (1189) instead of reaching the bank module's panic (section 10).
- **Closing.** The claim that pays a date's last leaf closes it (D-67) and emits `distribution_closed` with the leaves and amount claimed. Each claimed leaf emits `reward_claimed`, in message order.
- **Claim rules.** A reward type with no rule is always claimable. Under the license-hold rule a leaf without attributes is claimable, and any other is claimable once the License Module reports the hold for the recipient, the rule's license type and the leaf's date as released. The release height is never compared with anything (section 7.1, L2). On a chain with no License Module such a leaf is not claimable. A hold is read once per message however many items name it.
- **Wallet holds.** The claim asks once per recipient whether the wallet is on hold. Part 2 supplies the answer.
- **A paused date** refuses claims with `ErrDistributionPaused`; a resume that moves the pause past it releases them (stage 5 part 3, finding 2).
- **Pruning.** The block step, after pruning votes and with what is left of `performance.max_prune_per_block`, deletes the chunks of closed dates, in type, date and chunk order. A queue of closed dates that still have chunks (store prefix 33, not exported, rebuilt at genesis) and a count on the type state, `closed_days_to_prune`, mean a block with nothing to prune reads and writes nothing for it. It emits no event.
- **Why nothing reads a pruned chunk.** Only a closed date is queued, and a closed date never changes status. A claim on it fails on its status before any chunk is read. The claim status query answers every leaf of a closed date as claimed without reading chunks. Genesis accepts any subset of a closed date's chunks. A finalized date's chunks are never pruned: they are what stops a double claim.
- **The reset's third check** is in: a date with a claim chunk is not reset (`ErrClaimsPaid`).
- **Query and CLI.** `ClaimStatus` answers for up to 100 indexes of a date. `nodelabsd tx distro claim [file.json]` reads the items and proofs from a file.
- **Genesis** carries the claim chunks. A chunk belongs to a finalized or closed date, has a bit set, and none at or beyond the reward count. A finalized date's chunks hold exactly `leaves_claimed` bits. Every chunk left of a closed date is full. `minted_total` is the sum of every date's `amount_claimed`. Each type's `closed_days_to_prune` is its number of closed dates with a chunk left. An invariant checks the chunk keys and the queue.
- **Errors.** `ErrDuplicateClaim` has the code 1188 and `ErrMinterUnavailable` 1189. Code 1170 is renamed `ErrInvalidAttributes`, and the tree code says attributes where it said metadata; the encoded bytes are unchanged.
- **Cost.** In the keeper, one item costs 26,458 gas, 50 grouped items 77,226, and the same 50 sent singly 1,402,374 in all. Through the app, on a tree of 120 leaves, a claim of one item used 148,535 gas and one of 50 used 343,767.
- **The scenarios** "A normal day, end to end", "Claims and a reset in the same block", "Pausing and resuming" part (c), "A held reward, before and after the hold is released", "A double claim fails" (on a tree of 48,213 leaves) and "A forged proof using an inner node fails" pass, at the scenarios' own times and amounts.
- **Through the app,** with real transactions: a tree of 120 leaves is voted, approved, finalized, claimed in batches and closed, with the supply and every balance checked; and a held license is issued through the License Module, its reward refused, the hold released, and the reward paid.
- **On a local chain,** through the CLI, a claim on a date still voting was refused with code 1166. A paid claim was not run there; the app tests above cover it.

What the audit found and what changed (a read-only audit of the whole part, 2026-12-07):

| # | Finding | Outcome |
|---|---|---|
| 1 | Anyone could send another wallet's reward to an address nobody controls. A claim naming the 32-byte address of twelve zero bytes and a recipient's 20 bytes verified against that recipient's leaf and paid the 32-byte address; the recipient's own claim then failed as already claimed. Shown by a test. | The chain refuses a 32-byte address that starts with twelve zero bytes, for recipients and address attributes. Two encodings added to the shared test vectors; the one forged-proof vector that used such an address now passes it as a raw field in both checkers. |
| 2 | The license-hold rule was tested only against a stand-in for the License Module. | An app test runs it against the real module, from issuing the held license to the paid claim. |
| 3 | The prune queue reused store prefix 25, which the code says is left unused. | It is at 33. Prefixes 25 to 32 stay unused. |
| 4 | No test pruned a closed date's chunks over several blocks with exports in between, or claimed leaves that pay 0. | Both added; both passed as written. |
| 5 | Gaps in the tests, found by changing 170 lines one at a time: 51 changes went unnoticed. | Tests added; 18 remain, each left for a stated reason (nine give the same result because a later check refuses the same input or any fixed order does; eight guard states the module never writes; one changes only a read of an empty range). |

Known limits, accepted for now:

- **The address rule narrows the Tree format.** A leaf or an address attribute naming a 32-byte address that starts with twelve zero bytes cannot be built or claimed. No real address has that form. The Tree format document does not state the rule yet (P-27).
- **A date whose leaves sum to more than its summary's total** never closes: the claim that would pass the total fails with `ErrClaimExceedsTotal`. The chain cannot check the sum when the root is voted.
- **A leaf whose recipient the bank module refuses** is never paid, and its date never closes (P-14). The claim fails with `ErrInvalidAddress`.
- **An amount out of range** reports `ErrInvalidAttributes`. The design's catalogue has no closer error.
- **Chunk pruning waits behind vote pruning** when a block's budget is spent on votes.
- **A local chain** built from an earlier commit of this branch has no `closed_days_to_prune` and must be reset.

Differences from the Technical reference: a date's status is checked before its records and denomination, so a date not finalized says so; the type state's `closed_days_to_prune` and the prune queue; `ErrMinterUnavailable`; the address rule above; and the node checks the minter permission in the app's declaration at start, and the stored account at each claim.

**Part 2 as built** (2026-12-07):

- **The messages.** `MsgHoldWallets` and `MsgReleaseWallets` each carry a signer, 1 to `limits.max_wallets_per_hold_msg` (100) wallets and an optional reason. The signer must hold `wallet.hold` or `wallet.release`; the two actions are unscoped and separate, so holding one does not allow the other message. Every wallet is held or released, or none. Neither message is fee-exempt, and neither may carry a memo.
- **What fails.** A hold of a wallet already on hold, or listed twice, fails with `ErrWalletOnHold`. A release of a wallet not on hold, or listed twice, fails with `ErrWalletHoldNotFound`. No wallet, or more than the limit, fails with `ErrTooManyWallets` (1180). The reason follows the text rule of the other reasons.
- **A wallet** is an address a claim could pay: canonical bech32 of 20 or 32 bytes, and not a 32-byte address that starts with twelve zero bytes (part 1, finding 1). No account needs to exist at it.
- **The store.** `WalletHolds` (prefix 22) keeps one record per held wallet, keyed by the address's bytes: the wallet, the reason, who held it, and the block and time. A release deletes the record.
- **No history is stored.** The hold and release events are the history, as the Technical reference's store list, genesis contents and query table have it. One sentence of its message section says a hold writes "the history"; this plan reads that as the events. The history record and genesis list left from the earlier design are removed.
- **The claim** reads the hold once per recipient, however many items name it, and fails the whole message with `ErrWalletOnHold`, naming who held the wallet, when and why. Only the recipient is checked: a held wallet may still send a claim for others.
- **No status changes.** A date with a leaf for a held wallet stays finalized while its other leaves are claimed, is not queued for chunk pruning, and closes when the hold is released and the leaf is paid (D-78).
- **Events.** `wallet_held` and `wallet_released`, one per wallet in message order, with the wallet, the reason and the signer.
- **Queries and CLI.** `WalletHold` answers for one wallet and fails with `ErrWalletHoldNotFound` for a wallet not on hold; `WalletHolds` lists the holds in pages. `nodelabsd tx distro hold-wallets` and `release-wallets` take the wallets and `--reason`.
- **Genesis** carries the holds. Each wallet passes the wallet rule and is listed once; the holder is a canonical address; the reason passes the text rule within the largest limit the configuration allows; the height is at least 1 and the time is set. An invariant checks that each hold is stored under its own wallet.
- **Cost.** In the keeper, a hold of one wallet costs 8,260 gas and of 100 costs 727,000; a release costs 3,000 and 201,000. Through the app the four used 70,078, 853,751, 51,181 and 297,701. The hold check raised the claim's cost by about 1,060 gas per recipient: one item 27,521 in the keeper, 50 grouped items 81,514.
- **Through the app,** with real transactions: a hold by an unauthorised signer and a hold with a memo are refused; a held wallet's claim is refused with the registered code and nothing is minted; after the release the claim pays.
- **On a local chain,** through the CLI: two wallets were held, queried both ways and in pages; a hold with a memo was refused (1141), a second hold of a held wallet refused (1178); one was released and the queries showed it gone; a release of a wallet not held was refused (1179), and a hold without the action refused (1100).

What the audit found and what changed (a read-only audit of the whole part, 2026-12-07). It found no defect. My own tests of a held wallet's zero-amount leaf, a release and a new hold in one block, and a hold placed after its date closed all passed.

| # | Finding | Outcome |
|---|---|---|
| 1 | Each wallet in a message was parsed twice in the handler. | Parsed once; the checks, their order and their errors are unchanged. |
| 2 | The claim's error ended with an empty quoted reason when the hold had none, and a comment miscounted the scoped actions. | Both corrected. |
| 3 | Gaps in the tests, found by changing 56 lines one at a time: 3 changes went unnoticed (the release checking the hold action, and two checks made before a transaction enters the mempool). | Tests added; none remain. |

Known limits, accepted for now:

- **Each wallet's event repeats the reason.** At the defaults a full message emits about 51 kB of events (100 wallets, 512 bytes). A network that raises both limits to their ceilings allows 4 MB from one message, sent only by an account granted the action.
- **Replacing a held wallet** is open in the design (Q-35). Nothing is built for it.
- **The vote-limit raise** left from the earlier design (a record type, a genesis list that must be empty, and the action `distribution.votes.raise_limit`) stays until Q-26 is answered.

Differences from the Technical reference: no stored history (above); `ErrTooManyWallets` has a code; the `WalletHold` query treats a wallet not on hold as an error; the wallet rule; holds are keyed by the address's bytes and not its text; and the claim's hold error carries the hold's details.

### Stage 7 — Genesis, catalogues, documentation and release

| | |
|---|---|
| Scope | Complete genesis export, import and validation. Every invariant registered, and the genesis check that each holds. Audit of the event, query and error catalogues against the Technical reference. The round-history query. The keeper entry point that replaces an earlier module of the same name: clear the store, then run genesis (section 10). The test helper a network calls to check its type definitions and limit rules, including that types sharing a schedule cannot exceed it. The exported list of module account permissions. A keeper entry point for an upgrade that corrects a wrong snapshot record (P-10). The README with the guide for wallets and indexers. Release tags. The testnet rehearsal (section 10). |
| Done when | Export then import gives identical state. Each invariant has a test that breaks it. The scenarios "A wrong snapshot height, fixed by an upgrade" and "A license inflation attack, and recovery" pass. The local testnet runs several days unattended. |

The stage is built in two parts. Release tags and the testnet rehearsal follow the second and are not started without a decision to cut a release.

| Part | Scope | Done when |
|---|---|---|
| 1: the remaining code | Genesis and the invariants checked against the Technical reference and tested as a whole. The catalogue audit. `ReplaceEarlierModule`. The network test helper. The exported module account permissions. The snapshot correction. The two remaining scenarios. The notes carried from earlier audits. | Export then import gives identical state for a chain with every kind of record. Each invariant has a test that breaks it. The two scenarios pass. |
| 2: documentation and the whole-module audit | The README with the guide for wallets and indexers. A read-only audit of the whole module. | The README covers every message, query, event and error. The audit's findings are fixed or recorded. |

**Part 1 as built** (2026-12-08):

- **What was already there.** Genesis exported, imported and validated every collection; all 14 invariants of the Technical reference had checks; every event, query and error it lists existed. The round-history query exists as `DistributionRounds`. Part 1 added the tests that prove these as a whole, and the pieces below.
- **Genesis as a whole.** One test builds a chain holding dates in all six statuses, a date reset and approved in round 2, challenges in all five statuses with a support, a closed date with one of its two chunks pruned, a finalized date with a chunk, a wallet hold, a paused type, trusted members, a second algorithm version, grants and their counters, and votes with their roots, tallies and counters. Its export imports to identical state, and every invariant holds on both sides.
- **Invariants.** Each of the 14 has a test that breaks it alone in stored state and shows the check reports exactly that. Eleven are also refused by genesis validation. Three cannot be written in a genesis file: the module account's balance against the bonds (import refuses it), the operator index (rebuilt on import) and a record under another key (genesis has no keys). Nothing is registered with the SDK: its invariant registry belongs to a deprecated module, and this repository's other modules also expose a plain check.
- **`ReplaceEarlierModule`** validates the genesis state it is given, then deletes every key in the `distro` store and runs genesis, on a copy that is written only if every step succeeds. On any error the old store is left as it was and nothing is emitted. A chain replaced by its own export keeps running: blocks, claims, a closed date. It lists every old key in memory before deleting, so a network replacing a module with a very large store needs that memory in the upgrade block, or clears most of the old state first.
- **The network test helper,** `limits.CheckNetwork`, takes a network's types, limit rules and optionally its genesis, and reports every problem at once: the types pass the module's own checks; the rules are valid and types sharing a schedule cannot exceed it; every type has a rule from its first date; no rule names a type that is not in code; each rule's limits name only that type's reward types; and with a genesis, that it is valid, uses the rules' decimals, has an algorithm version by each first date, and gives a valid allocation on each first date and each later change of rule or version. This repository's app calls it in its tests.
- **Module account permissions.** `types.ModuleAccountPermissions(burn)` returns the minter permission, and the burner permission when asked. The app uses it in place of a literal.
- **Correcting a snapshot** (P-10). `CorrectSnapshot` rewrites one date's recorded height for an upgrade handler. The date must already have a snapshot; the height must be below the current block, differ from the recorded one, and lie between its neighbours' heights; and every distribution of that date, of every type, must be waiting or stale. It emits `snapshot_corrected`. Anything else fails with `ErrInvalidSnapshotCorrection` (1190) and writes nothing. Records made at the old height are kept: genesis now compares an approved root's stated height with the recorded one only for an approval that still stands.
- **The three carried notes** are closed. The finalize pass reads a date's round record only after the spacing check, so a date waiting on spacing costs one read less. The finalize and approve passes check the previous date's record against its key, and report a mismatch with `record_mismatch`. The claim's unreachable branch is gone.
- **The scenario "A wrong snapshot height, fixed by an upgrade"** passes at its own heights and times: four votes at the true height are flagged and nothing is approved; both challenges are upheld; the correction runs in the upgrade block; the resets reopen the dates in round 2; both types' Nov 23 is approved at the corrected height, and the later dates 12 hours apart. One difference from the scenario's text: Nov 25 to 27 were created behind a stale date, so they are waiting and never opened, not stale. They need no reset, and open in round 1.
- **The scenario "A license inflation attack, and recovery"** passes for this module's side: the first tallies fail against the inflated total, both types are approved in the block after the revoke, later dates at their own times, and a hold on the attacker's wallet keeps its date finalized. The variants with a cap of 200 and with only the license group enabled pass. The License Module's issuing, revoking and cap are stood in for by its weights; keeping fraudulent licenses out of rewards already calculated is Q-5 and is not built.

What the audit found and what changed (a read-only audit of the whole part, 2026-12-08). It found no defect. My own test of a running chain replaced by its own export passed, and is now in the suite.

| # | Finding | Outcome |
|---|---|---|
| 1 | `ReplaceEarlierModule`'s memory use on a large old store was not stated. | Stated in its comment and above. |
| 2 | Gaps in the tests, found by changing 53 lines one at a time: 13 changes went unnoticed, and two more only failed to compile. | Tests added; 7 remain, all in the network test helper's allocation checks, which repeat what the rules' own validation guarantees and are kept as a second check. |

From the catalogue audit, left as they are and to raise with the design's authors:

- **Events.** `distributions_marked_stale` is not emitted when an uphold makes nothing stale. `challenge_period_extended` is emitted for a date not yet approved, with no end time. `distributions_paused` and `distributions_resumed` carry no date or round, being about a type. The Technical reference's event list and its finalization section disagree on `finalization_blocked`. Several events carry attributes beyond the list.
- **Queries.** `DistributionRounds` returns the round records without a worked-out outcome and without pages; the reference's three outcomes do not cover a round that was reset and is still current. `VotedRoots` is extra. `Votes` filters by implementation only.
- **Errors.** `ErrInvalidLimitRule`, `ErrInvalidText` and `ErrInvalidVote` are not in the reference's list. `ErrInvalidAddress` is used by its message section and missing from its list. Three registered errors are unused and wait on open questions: `ErrInvalidVoteLimit` (Q-26), `ErrFeeExemptClaimForOthers` and `ErrClaimQuotaExceeded` (Q-33).

Known limits, accepted for now:

- **Snapshot heights from before a restart** from an exported state may be above the new chain's heights, and can then block a correction of a neighbouring date.
- **`ReplaceEarlierModule` trusts the genesis it is given** for what was minted before. Replacing a module that has already paid claims with an older export would understate it.

Differences from the Technical reference: `ReplaceEarlierModule` validates before it deletes, where the reference deletes first; `ModuleAccountPermissions` is a function; `CorrectSnapshot`, its error and its event are additions; and the genesis rule on an approved root's snapshot height applies only to an approval that still stands.

**Part 2 as built** (2026-12-08). It completes the stage's code. Release tags and the testnet rehearsal remain, and wait for a decision to cut a release.

- **The README,** `x/distro/README.md`, is written from the code, for three readers: an engineer wiring the module into a chain, a developer of a wallet or claim service, and a developer of an indexer. It covers the wiring (every keeper argument, the coded configuration, types and limit rules, the block step, the memo check, fee exemption, the start-up checks and the upgrade entry points), the concepts, every message with its checks, errors, events and a command that parses, every query with its command and REST route, every event and attribute, all 91 errors with their codes, genesis, the store layout, the tree format, a guide for wallets and claim services, a guide for indexers, and the known limits. Its error codes, event names and attribute keys were checked against the code by script; its commands were parsed by the built binary.
- **The audit of the whole module** was two independent read-only audits of the code as committed, each on its own copy: one of the block step, the message handlers, the money paths and fee exemption; one of validation, genesis, the tree code, the limit arithmetic and the queries. Each proved its findings with tests it then deleted. The first also drove about 190,000 random steps (blocks with gaps, votes, challenges and rulings, pauses, resets, claims, holds, parameter changes, restarts, snapshot corrections, replacing the state with its own export) and checked the invariants, an export and import, and the money rules after every step, with no failure. The second changed a fully populated genesis one field at a time: 503 changes were accepted by validation, and none gave a state the block step or the invariants failed on.

What the audit found and what changed. Nothing it found can be reached by `nodelabsd` with the types and configuration it defines today, except finding 2.

| # | Finding | Outcome |
|---|---|---|
| 1 | Serious, and found by both audits. The start-up check refused a reward type whose last date was before its distribution type's newest date. But a type keeps getting dates after one of its reward types ends. So the day after a reward type ended on schedule, every node that restarted failed its first block, the invariants failed and the export did not validate. A restart of more than a third of the voting power, which an upgrade is, would have stopped the chain. The rule came from the design (stage 4a part 1, audit finding 6). | Replaced by the rule it stood for: every reward type a stored summary names must be usable on that summary's date under the code. A last date cannot be moved before a date whose summary names the reward type; a reward type that no summary names after its last date may end. Checked at the first block after each start by one walk of the voted roots, and by genesis validation as before. |
| 2 | Genesis validation required a closed date's closing height to be at or above its finalizing height. A chain restarted from an export counts heights from 1 again, so a date finalized before the restart and closed after it failed the invariant, and the chain's next export did not import. | Only the times are compared, as for every other pair of heights (stage 2a, audit finding 4). |
| 3 | Code that dropped a reward type a stored summary names passed the start-up checks. The node ran, but the invariant failed, the export did not import, and that reward type's unclaimed leaves could not be claimed. | Refused at start, by the rule of finding 1. |
| 4 | A vote's reward count was not checked against the proof-depth limit. With `limits.max_proof_depth` set below a tree's depth, the tree could be approved and its deeper leaves never claimed, so its date never closed. A count above 2^63 − 1 could not be claimed at all. | A vote is refused when a leaf of a tree that size could need more aunts than a claim may carry, or the tree is larger than proofs are checked for. The bound comes from the tree code's own aunt count. |
| 5 | A summary could state no reward leaves with a non-zero total. Approved, its date closed at finalization with a total nothing could claim. It needs a qualifying vote, so it gives an outsider nothing. | Refused: with no leaves, the total and every reward-type total are zero. |
| 6 | Unresolved challenge bonds that add up to more than 2^256 − 1 passed genesis validation and made the import panic. A hostile genesis file only. | Genesis validation refuses the sum. |
| 7 | The `Votes` query returned whatever pruning had left of a finalized date's votes, in the end an empty list, which reads as "nobody voted". | It answers as `Vote` does: not found, the votes are pruned once the date is finalized. |
| 8 | `limits.max_text_bytes` was validated and never applied. A network that set 32 still accepted an implementation ID of 64 bytes. | A vote with a longer ID than the limit is refused. |
| 9 | Small things: `ReplaceEarlierModule`'s comment listed its steps in another order than the code; the claim command's example fee was below a local chain's price; the grant and revoke commands had no help text; the test vectors still called attributes "metadata". | Corrected. The vectors' hashes are unchanged; only names changed. |
| 10 | Gaps in the tests, found by making 52 one-line changes to the new code, one at a time: 7 went unnoticed at first. | Four were in a hand-written decoder for the start-up walk, which was then removed in favour of the ordinary one. 3 remain: a store error in a query that the test fixtures cannot produce, and two changes that alter nothing because a stored record always equals its key. |

The vote was measured again, because its largest valid reward count is now 2^63 − 1 and no longer 2^64 − 1: 298,310 gas and 6,254 bytes, 40 gas and one byte less. The published figures do not change. The two new checks on a vote read only the coded configuration and use no gas.

Checked and left as they are:

- **The `Vote` query's `counts`** is true for a vote of the date's current round that is still valid, also on a date that is stale or waiting to reopen, where no tally will run. That is what its description says. The README states that whether a tally will run is the date's status.
- **The default genesis** sends slashed bonds to the community pool, and an app built without that keeper refuses it at import. Both halves were already decided. The README says such an app sets another destination.
- **The legacy JSON encoding** of a vote with no reward-type totals differs from the encoding transactions are signed with (`null` against an absent field). The chain signs and verifies with the second only. Not changed: it would alter what a vote signs.

Known limits, accepted for now:

- **The start-up walk reads every voted root,** and they are never pruned. Measured in memory: 2.3 ms for 2,000. It runs once per process start, outside any gas limit, and only reads. A store on disk is slower.
- **A reward type cannot leave the code once a stored summary names it.** It ends with a last date, as a distribution type does.
- **Lowering `limits.max_proof_depth` in code** below the depth of a tree already approved leaves that tree's deeper leaves unclaimable. The vote check guards new trees only.
- **The new rules apply to state already stored.** A chain holding a voted root with no leaves and a non-zero total, or one naming a reward type since removed, no longer starts or imports. No chain runs this module yet; a local chain from an earlier commit is reset, as before.

Differences from the Technical reference: the start-up rule on a reward type's last date (finding 1; the reference's rule cannot be kept, P-28); a vote is refused for a reward count beyond what claims can prove, for a non-zero total with no leaves, and for an implementation ID longer than `limits.max_text_bytes` even when it fits the ID's own pattern; and `Votes` answers "pruned" for a finalized date.

### Stage 8 — Alignment with the design as saved again on 2026-12-07

Sections 3 and 4.3 list the changes. Two parts, each built, audited and committed on its own. Neither adds a feature. No chain holds this module's state, so proto fields are renumbered and stores renamed with no migration; a local chain from an earlier commit is reset.

**Part 1: the summary leaf, the vote message and the voting-agent names**

| | |
|---|---|
| Scope | The distribution summary leaf's new field order, with the summary leaf count in place of the extra-leaf count. The totals hash ordered by ID strings. Vectors regenerated. `DistributionSummary` on the vote, with the algorithm version inside it. The implementation optional, held to `limits.max_implementation_id_bytes`. The voting-agent renames. The README and CLI in the design's current words. The vote measured again. |
| Needs | Nothing outside this module |
| Done when | The Go encoding, the Python cross-check and the Tree Format agree on every vector. A vote in the new shape is accepted on the local testnet, with and without an implementation. A summary leaf count of 0 fails. No old name is left in a message, query, route, store, genesis field or error. |

As built (2026-12-08), then audited and fixed the same day:

- **The summary leaf** is laid out as the Tree Format gives it: reward count at offset 128, reward denomination at 160, reward total at 192, totals hash at 224, algorithm version at 256, snapshot height at 288, source data hash at 320, summary leaf count at 352. The count includes the leaf itself. A count of 0 fails with `ErrInvalidSummaryProof` in the message's own check, where the summary root is computed, and in genesis. The summary proof is the aunts of leaf 0 in a subtree of that many leaves; the most a vote may carry is still 32.
- **The totals hash** follows section 5.5. It is computed in one place, `merkle.RewardTypeTotalsHash`, which now takes the ID strings.
- **Vectors.** `x/distro/merkle/testdata/vectors.json` was regenerated with every earlier case kept. New cases use reward types whose order differs by string and by hash, an ID that starts a longer one, and IDs that differ only in punctuation, digits and letters. The cross-check passes 275 checks. `TestCrosscheck` runs it with the Go tests and skips where `python3` is not installed. The file's key `extra_leaves` is now `further_summary_leaves`.
- **The vote.** `MsgVote` carries: agent, distribution type, day, round, root, rewards root, a `DistributionSummary`, the summary proof and an optional implementation. The summary's algorithm version must be the one active for the day. The stored vote has no version; it is in the voted root's summary. `VoteSummary` is gone.
- **The implementation** may be left out. A vote that sends none stores an empty one, and its event leaves out the implementation attributes. One that is sent needs an ID of lowercase letters, digits, `.`, `_` or `-`, at most 64 characters in the message's own check and at most `limits.max_implementation_id_bytes` against the configuration. Sending one with an empty ID fails.
- **Configuration.** `limits.max_implementation_id_bytes`, default 32, range 16 to 64, replaces `limits.max_text_bytes`.
- **Voting-agent names.** Store `AgentChangeCounters` and genesis field `agent_change_counters`; `authorized_height` and `authorized_time`; errors 1130 to 1132 renamed with their codes kept; this plan's own query `GrantChanges` is `AgentChanges`, at `/nodelabs/distro/operators/{operator}/agent_changes` and `agent-changes` on the command line. Owner and action grants keep their names.
- **Events.** The attribute `total_amount` is `reward_total` on the approved, finalized and finalization-blocked events. Indexers written against the earlier name change with it.
- **Spelling.** Comments and messages use "authorize" throughout, as the message names always did.
- **The vote's cost** was measured again: 298,130 gas and 6,254 bytes (298,310 and 6,254 before). The published figures are unchanged at 373,000 gas and 7,872 bytes, and so is the limit on a one-vote zero-fee transaction.
- **On the local testnet** a vote with no implementation and one with an implementation and three summary leaves were both accepted as zero-fee, with their totals listed out of order.
- One test was removed because its rule no longer exists: genesis refusing a vote whose own version differs from its root's. Two replaced it: a summary leaf count of 0, and an implementation with no ID.

The audit found no defect in the block step, the handlers or the encoding. It found four smaller things, all fixed:

| # | Finding | Fix |
|---|---|---|
| 1 | The shared vectors told a sort by string from a sort by hash and nothing more. A sort that ignores punctuation passed all of them | Three more vectors; a cross-check altered to ignore punctuation now fails |
| 2 | Nothing ran the Python cross-check, so regenerated vectors could follow a broken Go encoding unnoticed | `TestCrosscheck` |
| 3 | Test names, comments and the vector file's key still used the earlier words | Renamed |
| 4 | The longest implementation ID was written in a pattern and in a constant | The pattern is built from the constant |

A mutation pass made 34 one-line changes to the rules of this part: each leaf offset swapped with its neighbour, the sort reversed and by hash and by length, each refusal removed, each bound moved by one. The tests caught all 34.

Choices made in this part: the stored vote keeps a plain implementation that is empty when none was sent, where the message's is optional; the vote event keeps its `algorithm_version` attribute, now read from the summary; the cross-check runs from a Go test, not from a new step in the workflow.

**Part 2: emission limits read from code, and what happens when they cannot be read**

| | |
|---|---|
| Scope | No `allocation` and no reward-type limit amounts on a distribution. Limits read at the vote, at the approving tally and at finalization, with the limits used on the approval and finalization events. Claims held only to the approved total. The limit rules given the algorithm version. Limit rules called so that an error, an unsupported version or a panic never stops a block: `ErrUnsupportedAlgorithmVersion`, `ErrLimitUnavailable`, `limit_unavailable` events, and a retry. A tree format version the code does not support fails votes and claims, not registration or start-up. Queries `Limits` and `SupportedAlgorithmVersions`. |
| Needs | Nothing outside this module |
| Done when | A date whose limit is lowered in code after approval is not finalized until it is reset. A limit rule that fails, panics or does not know the version fails a vote and leaves a tally and a finalization waiting, with the chain running. A version registered with an unsupported tree format starts, and its votes and claims fail. Export then import gives identical state. |

As built (2026-12-08), then audited and fixed the same day:

- **Nothing is stored.** `allocation` and the reward-type limit amounts are gone from the distribution, genesis and export. Creating a distribution asks the rules nothing, and `distribution_created` no longer carries an allocation. A genesis file from before this part is refused as having an unknown field.
- **One read.** `readLimits` in `x/distro/keeper/limits.go` finds the algorithm version in effect for the date, asks the network's rules, checks the answer and works out each reward-type group's amount. The vote, the approving tally, finalization, the check at start and both queries read through it. A date that no algorithm version covers gives a failure with reason `error`.
- **The guard.** Every call into the rules, and every use of a value they return, including their error, runs inside one function that recovers a panic. The rules are given a cached context that is never written back, so anything they write or emit is dropped. Only copies of plain values leave the guard. Three failures are told apart: `unsupported_version` with the version number (`ErrUnsupportedAlgorithmVersion`, code 1191), `error` with the message cut to 256 bytes (`ErrLimitUnavailable`, code 1192), and `panic` with no message.
- **Out of gas.** An out-of-gas panic inside the rules is passed on when the gas meter has a limit, so the transaction ends as out of gas. At the start of a block the meter has no limit, and such a panic is recovered like any other.
- **The interface.** `Allocation` and `RewardTypeLimits` take the algorithm version in place of a precision. `Decimals` stays. `limits.Rules` supports every version. A new `limits.Versioned` holds rules by version number and answers `ErrUnsupportedAlgorithmVersion` for a number it does not hold; a network runs `limits.CheckNetwork` on each version's rules.
- **The vote** fails with `ErrAllocationExceeded` when its total or a group's total is over the limits read then, and with 1191 or 1192 when they cannot be read.
- **The approving tally** reads the limits only for a root that has met every enabled threshold and states the recorded snapshot height. Within them, the root is approved and the event carries the algorithm version, the allocation and each group's amount. Over them, or when they cannot be read, nothing is approved and the tally runs again after `approval.tally_interval`. `tally_run` gains `limit_check` (`within`, `over` or `unavailable`) and `limit_root`, and an unreadable limit also emits `limit_unavailable` with the reason and detail.
- **Finalization** reads the limits each time a date is due. Over them, or unreadable, the date stays approved and `finalization_blocked` is emitted once with the reason. The date is tried again in every later block, and later dates of its type wait behind it. A limit raised again, or rules that work again, let it finalize with no reset. A date over a lowered limit needs an upheld challenge and a reset; the over-limit root can then no longer be voted. `distribution_finalized` carries the limits used.
- **Claims** are held to the approved total only. No rule is called for a claim, so lowering a limit after finalization changes nothing. The invariant is `amount_claimed` ≤ `summary.reward_total`.
- **Tree format versions.** Registering or changing an algorithm version, genesis and the checks at start no longer ask whether the code supports its tree format version; 0 is still refused. A vote for a date whose version names an unsupported format fails with `ErrUnsupportedFormatVersion`, after the check that the version is the active one, and so does a claim.
- **The checks on limit rules** are two: the rules' decimals equal `base_decimals`, and the rules answer for each type's first date not yet finalized. A type that has ended with every date finalized is skipped. The second passes when no algorithm version covers that date or the rules do not support the version. **At genesis import a failure of either refuses,** with the errors they gave before. **At a later start a failure is logged once, at error level, and the node carries on** (decided 2026-12-08, section 3): that path writes no state and emits no event, since only the node that restarted runs it. A panic in either check is a failure like any other, not a crash.
- **Queries.** `Limits` (`/nodelabs/distro/limits/{distribution_type}/{day}`) answers for any date in the type's coded range with the limits the code gives now. `SupportedAlgorithmVersions` (`/nodelabs/distro/supported_algorithm_versions`) gives, per registered version, whether the tree format is supported and whether the limit rules support it, with the reason and the type and date of the first failure. Each type is asked about its first date under that version.
- **The vote's cost** fell, because a vote no longer reads stored limits: 258,237 gas and 6,254 bytes measured (298,130 and 6,254 before), against rules with 32 reward-type groups and the largest amounts. Published by the same rule: 323,000 gas and 7,872 bytes. A one-vote zero-fee transaction may declare at most 403,000 gas and be at most 8,128 bytes.
- **On the local testnet** a vote at exactly the allocation was accepted, one a single base unit over it was refused with `ErrAllocationExceeded`, and both queries answered. Approval and finalization were not reached there: the voting period is 72 hours. The tests cover both.
- Tests of the stored figures were removed with the fields, and replaced by tests of reading them.

The audit confirmed the cached context, the gas handling, the tally, finalization, claims and the format checks. It found one serious defect and four smaller things, all fixed:

| # | Finding | Fix |
|---|---|---|
| 1 | **The rules could still stop a block.** Their decimals, and the error they returned, were used after the guard had ended. An error whose own methods panic stopped the tally's block, shown by test | Everything the rules supply is used inside the guard, and only copies leave it. The check at start and the queries use the same guard. `Versioned` with an empty entry answers unsupported version |
| 2 | **The check at start read each type's start date,** which is usually long finalized. A network that drops past dates from its rules in an upgrade would have stopped at the upgrade block, shown by test | It reads the first date not yet finalized, and since the decision of the same day it no longer refuses after genesis (P-29) |
| 3 | The failure text in events had no length limit: a rule could put a megabyte in every tally's event | Cut to 256 bytes on a character boundary, inside the guard |
| 4 | A comment still said registration needs a supported tree format | Corrected |
| 5 | `limits.CheckNetwork` takes one set of rules, so a network using `Versioned` had no stated way to run it | The README says to run it on each version's rules, and that wrong version numbers show as `limits_supported: false` |

Three mutation passes made 67 one-line changes to this part's rules: each limit comparison, each place a limit is checked, the guard, the cached context, the retry, the once-only event, each format check, the claim bound, the date the check at start reads, the cut, and the rule that a restart logs where genesis refuses. The tests caught 66. The one left makes no difference a test can see: whether the allocation leaves the guard as a copy.

Choices made in this part, beyond the four in section 4.3: finalization reads the limits even when the round record is already faulty, so the event can name both; a root over the limits is reported only through `tally_run`; a tree format version of 0 stays invalid.

Known limits, accepted for now:

- **`ReplaceEarlierModule` imports genesis inside an upgrade block,** so it runs the two checks on limit rules as genesis does and refuses on a failure. Every node runs it in the same block. Whether an upgrade should refuse or log is the open half of P-29.
- **Rules that never return, or that exhaust memory, cannot be guarded.** The rules must be simple arithmetic that reads no state. The README says so.
- **Events record the limits used; state does not.** An audit of a past approval reads the approval and finalization events.
- **Approval and finalization on the local testnet** need its voting period shortened or a run of several days. The multi-day run before a release covers it.

### Stage 9 — Alignment with the design of 2026-12-11

Sections 3 and 4.4 list the changes. One part. It adds no feature a user sends a message for.

| | |
|---|---|
| Scope | The voter-group threshold rules (D-155, D-156) in validation, genesis and the tally. The two changed defaults. Cycles counted in calendar years in the limit rules. A consensus version a network can raise. D-154 in place of D-25 in comments, proto comments and the README. |
| Needs | Nothing outside this module. TSC's values change in TSC's repository (section 10) |
| Done when | Each new rule has a test that fails when the rule is removed. Every Go module builds, vets and passes its tests. TSC's upgrade rehearsals pass on real binaries against this code. |

As built (2026-12-11):

- **Thresholds.** `validateGroup` refuses an enabled group with a threshold of 0 or outside (0.5, 1], and a disabled group with any threshold but 0. Unset and zero mean the same, since a nil decimal is stored and read back as zero. Every failure is `ErrInvalidVoterGroups`. The Technical Reference names that error in 4.1 and `ErrInvalidParams` in 4.3 for the same failure; this follows 4.1, and the difference is owed to the design.
- **The tally.** `RootMeetsGroups` counts a disabled group as met, and an enabled group only when its threshold is in range and the votes reach it. Validation already keeps a bad threshold out of state, so this guards state that reached the store some other way, as rule 6 of this section asks.
- **Defaults.** The stakeholder and trusted groups are off with a threshold of 0. `DefaultStakeholderThreshold` and `DefaultTrustedThreshold` are removed. `limits.max_proof_depth` is 32 and `performance.max_finalizations_per_block` is 10.
- **Cycles in calendar years.** A `limits.Schedule` sets exactly one of `CycleDays` and `CycleYears`. With `CycleYears`, cycle *n* runs from the origin date plus *n* × years to the day before the next anniversary, worked out with whole-number date arithmetic and no time library. Each cycle's amount is divided by that cycle's own number of days, so a cycle with a leap day pays slightly less per day than one without, and each cycle pays its full amount. `CycleYears` is at most 1,000. An origin of February 29 is refused. `limits.Cycle` is exported so a network's tests can read a date's cycle.
- **The consensus version.** The module's own version is still 1. `WithConsensusVersionOffset` on the app module, or the optional `ConsensusVersionOffset` input under depinject, adds a fixed number to the version the module reports and to the version every migration is registered at. A network that already stores a higher version under the name `distro` sets the offset once and never changes it. A later migration from 1 to 2 in this module then runs as 3 to 4 on a network whose offset is 2. The default is 0. The README has a section on it.
- **Gas.** The recorded figures were measured again in this stage: a vote 258,258 (258,237 before), authorizing an agent 65,378 (65,588), revoking 11,862 (11,967). The published figures are unchanged: 323,000, 82,000 and 15,000.
- **Comments and documents.** D-154 replaces D-25 where the trusted members' messages are described, in four proto files (regenerated; comments only) and the keeper. The README's parameter table, voter-group section, limit formula, errors and invariants follow the new rules.
- **Tests added:** `keeper/threshold_rules_test.go`, `limits/calendar_test.go` and `module_version_test.go`, with about twelve existing test files updated for the new defaults.

Checked by removing each rule and running the tests: a disabled group must hold 0; the range for an enabled group; the range check at the tally; the invariant; the calendar arithmetic, broken two ways, and the per-cycle day count; the offset in the reported version and in registration. Each removal failed a test.

Review (2026-12-11) read every changed line outside the tests and found no defect. It reformatted two files the build had left unformatted. Build, vet and tests pass in each Go module of this repository.

Known limits, accepted for now:

- **The offset is trusted, not checked.** A network that changes it after launch shifts every registered migration. The README says to set it once.
- **A `Schedule` in calendar years assumes the proleptic Gregorian calendar and UTC dates,** as the rest of the module does.
- **Still open in the design:** Q-54 (pruning), Q-55 (voter groups in code) and Q-56 (governance's direct route). The code keeps what earlier stages built until they are answered.

### Stage 10 — Alignment with the design of 2026-12-14

Sections 3 and 4.5 list the changes. One part, with the License Module change of section 7.1.

| | |
|---|---|
| Scope | Claims that skip paid leaves, with the new response (D-162). The finalized total and the three checks at each claim that pays (D-164, D-166), with the supply settings in the coded configuration. The check across types at finalization (D-165). The schedule in the limit rules. Precision out of the algorithm version and into the limit rules (D-170). Votes keyed by round (D-168). Pruning of votes and vote counters only after finalization (D-169). The `UnfinalizedDistributions` and `Totals` queries and a round on `Vote`. The hold period on the license type |
| Needs | The License Module change (section 7.1). TSC's values change in TSC's repository (section 10) |
| Done when | Each new rule has a test that fails when the rule is removed. Every Go module builds, vets and passes its tests. TSC's upgrade rehearsals pass on real binaries against this code |

As built (2026-12-14):

- **Claims.** A leaf whose bit is set is marked skipped when its chunk is read, and then takes every later check: recipient, proof, total and claim rule. Only paid leaves are summed, written and given an event; a chunk is written only if one of its bits changed, and a distribution only if one of its leaves was paid. A message whose every leaf is skipped succeeds, mints nothing and makes none of the mint checks. Two items for the same leaf in one message still fail with `ErrDuplicateClaim`. `ErrAlreadyClaimed` is removed and its code is not used again.
- **The checks at a claim that pays,** in this order: the minted total stays within 256 bits; within the finalized total (`ErrMintExceedsFinalized`); within the schedule's emission from the earliest type's first date through the day before the block's date (`ErrMintExceedsSchedule`), worked out as the schedule's total through that day less its total through the day before the first date; with `supply.check` on, the supply plus the message's total within `supply.base` plus the schedule's total through the day before (`ErrSupplyExceedsSchedule`); then the fixed supply cap as before. A schedule that cannot be read fails the claim with `ErrLimitUnavailable`. The schedule is read as limits are: in a context that is thrown away, with a panic in the network's code caught.
- **Finalization.** The finalized total rises by the date's total when a date is finalized. Before that, the date is checked across types: one distribution record is read per defined type, the limits of each other type with a distribution on the date are read, and the two sums are compared with the date's scheduled emission. A failure, or a schedule or another type's limits that cannot be read, leaves the date `APPROVED` and blocked, with the reasons `scheduled_emission_exceeded` or `schedule_unavailable` in the one `finalization_blocked` event, which now always carries the schedule figures. The sums are made in whole numbers of any size: sums that do not fit in 256 bits count as over the schedule, and a finalized total that would not fit blocks the date with `finalized_total_overflow`.
- **The limit rules.** `LimitRules` gains `ScheduledEmission` and `ScheduledEmissionThrough`. In `limits`, a `Rules` value names the network's emission schedule and its precision steps. The total through a date is summed one run of days at a time, a run being the days of one cycle at one precision, so it takes at most one step per cycle and per precision step whatever the date. `PrecisionByCycles` builds the steps from a schedule's cycles and `FixedPrecision` gives one precision for every date. Validation requires the steps in date order, none above `base_decimals`, and the first on or before the earliest date the rules answer for. With `Versioned` rules the lowest-numbered entry answers for the schedule, and validation refuses entries whose schedule or precision differ.
- **Precision.** Removed from the algorithm version's record, the register and update messages, their events, the queries, genesis and the command line; the field number is reserved. `ErrInvalidPrecision` is removed and its code is not used again. An allocation is checked only for being set and not negative.
- **Votes.** The vote's key is type, date, round and operator. The tally reads the current round's votes as one range. A duplicate is the same root as the operator's vote in this round, and fails at admission and in a block alike, using no allowance, as before. A reset writes nothing to the votes.
- **Pruning.** For each type, the votes of finalized dates go first, then their vote counters, within the same budget per block. The type's cursor moves only when both are gone for a date, so genesis accepts a finalized date after the cursor with any part of its votes and counters left, and refuses any at or before it. The `VoteAllowance` query answers not found for a finalized date.
- **Queries.** `UnfinalizedDistributions` replaces `VotingDistributions`, with at most 1,000 distributions per page. `Vote` takes a round, 0 meaning the current one, and says whether that round is stale or was reset. `Totals` leaves the supply limit unset when it would not fit in 256 bits.
- **Gas.** A vote was measured again at 258,390 (258,258 before), since its key is longer. The published figure is unchanged at 323,000.
- **Tests added:** `keeper/rounds_test.go`, `keeper/schedule_test.go` and `limits/schedule_test.go`, with new cases in the claim, genesis and limit tests. The schedule's total is tested against a sum made day by day, across cycle ends, precision steps, a cycle with no leap day, before the first date and far past the last cycle.

Checked by removing each rule and running the tests: the three checks at a claim, each alone; the skip of a paid leaf; the check across types at finalization; the overflow guard on the finalized total; the pruning of counters. Each removal failed a test.

Review (2026-12-14) read every changed line of the claim handler, finalization, pruning, the schedule arithmetic, the vote and the tally. It sent three things back, all fixed: sums at finalization that could have stopped a block on amounts above 256 bits; a wrong decision number in four comments; and comments that still described the old truncation of group amounts. Build, vet and tests pass in each Go module of this repository.

Known limits, accepted for now:

- **The last resend to a fully paid date fails,** as section 3 says.
- **A reward-type group's cap can be one precision unit above the app's own pool,** as section 3 says.
- **`Versioned` rules are compared, not proven equal.** Entries that are `Rules` must name the same schedule and steps. An entry of another kind is compared on the days the schedule or the precision changes, and the day before each.
- **Not run on more than one node.** The stage was tested in the keeper and app tests of this repository. The run on real binaries is TSC's rehearsal (section 10).
- **Still open in the design:** the rest of Q-54 (how pruning is tracked and batched), Q-33 (fee-exempt self-claims, which D-162 says must be checked before execution if they come), Q-55 and Q-56.

### Stage 11 — Alignment with the design of 2026-12-15

Sections 3 and 4.6 list the changes. One part.

| | |
|---|---|
| Scope | The leaf type alone in each leaf's first field, and the new summary leaf (D-172). The tree format version in `DistributionSummary`, and the source data hash out of it (FB-5). `TreeFormats`, supplied by the network (D-173). The format out of the algorithm version, its messages and its events. The checks at the vote, the tally and the claim. The two queries. New test vectors |
| Needs | TSC's app supplies `TreeFormats` and drops the format from its genesis algorithm version, in TSC's repository (section 10). The Distributor App SDK builds the same bytes |
| Done when | Each new rule has a test that fails when the rule is removed. The vectors match an encoder written from the design alone. Every Go module builds, vets and passes its tests |

As built (2026-12-15):

- **Leaves.** `merkle.LeafTypeWord` writes the type in byte 31 and nothing else. The summary leaf's layout is in `SummaryLeaf.Encode`, which refuses a version the code does not support, so it can never write another version's number on this layout. A reward leaf carries no version; the caller checks support before it builds one. `merkle.SupportedFormatVersions` is the one list of supported versions: version 1.
- **The network's answer.** `types.TreeFormats` has one method, `TreeFormatVersionForDate`. `types.TreeFormatSchedule` is a ready-made list of steps, and `types.OneTreeFormat(1)` gives one version for every date. `NewKeeper` panics on a nil value and on a schedule that fails its own validation. The keeper calls the method through `treeFormatVersion`, which turns a panic into 0.
- **Votes.** After the algorithm version check: a date with no usable version fails with `ErrUnsupportedFormatVersion`; a summary that states another version than the date's fails with `ErrWrongFormatVersion` (code 1196); a date's version the code does not support fails with `ErrUnsupportedFormatVersion`. Admission makes none of these checks, as the design lists them for the handler.
- **The tally.** The date's version is asked once per tally. A root qualifies only if its summary states that version and the code supports it, beside the snapshot height rule. After an upgrade that changes a date's version, the old votes stay in the round and cannot be approved; votes in the new version replace them.
- **Claims.** The version stored with the approved summary is checked for support once per distribution (`ErrUnsupportedFormatVersion`), and the network's code is not asked. The claim no longer reads an algorithm version, so it makes one read fewer per distribution: at most 4 reads per item plus 4.
- **Algorithm versions.** The format is removed from the record, the register and update messages, their events, the queries, genesis and the command line; the field numbers are reserved. An update changes the effective date only.
- **Queries.** `TreeFormatVersion` and `TreeFormatVersionsInUse`. The second walks every distribution, skips closed ones, counts a distribution with a stored summary root under its stored version and any other under its date's version, and lists each version once in ascending order. It adds no state. `SupportedAlgorithmVersions` loses its format flag.
- **Start-up and genesis.** Nothing about the format is checked. A node starts with stored summaries in a version the code does not support, and genesis imports them.
- **Gas.** A vote is 32 bytes shorter. It was measured again at 257,098 gas and 6,222 bytes (258,390 and 6,254 before). By the headroom rule the published figures fall from 323,000 gas and 7,872 bytes to 322,000 and 7,808, and the limits for a zero-fee transaction with one vote from 403,000 gas and 8,128 bytes to 402,000 and 8,064. An app that declares the old gas on a zero-fee vote is refused.
- **Test vectors.** `merkle/testdata/vectors.json` was regenerated: 8 reward leaves, 11 summary leaves, the totals hashes, trees, whole distributions and forged proofs. `merkle/handwritten_test.go` pins one reward leaf and one summary leaf as bytes written out by hand, field by field. `testdata/crosscheck.py` checks the file with Python's `hashlib` alone.
- **Tests added:** `keeper/tree_format_test.go`, `types/tree_formats_test.go` and `merkle/handwritten_test.go`, with new cases in the genesis, start-up and query tests.

Checked by removing each rule and running the tests: the tally's version rule, in three ways; the claim's support check; the vote's wrong-version check; the order of two summary fields; the leaf type moved back to byte 30. Each removal failed a test.

Review (2026-12-15) read every changed line of the leaf code, the vote, the tally, the claim, the two queries and the protos. The vectors were also checked with a second encoder, written from the design's text before the code was read: all 53 leaves, leaf hashes and roots it covers matched. Nothing was sent back. Build, vet and tests pass in each Go module of this repository.

Known limits, accepted for now:

- **`golangci-lint` was not run.** The installed binary is too old to load its rules.
- **No commitment-leaf vectors and no vector for a first field with reserved bytes set.** The module never builds or reads a commitment leaf, and it never reads a leaf from outside. Both belong to the Distributor App SDK's vectors.
- **`TreeFormatVersionsInUse` reads every distribution.** It is meant for release checks, not for apps to poll.
- **Not run on more than one node.** The stage was tested in the keeper and app tests of this repository.
- **The design's documents still lag in one place:** the Tree Format lists the source data hash as "to be decided".

### Stage 12 — Feedback items FB-4 and FB-6

Sections 3 and 4.7 list the changes. One part.

| | |
|---|---|
| Scope | Type IDs as text in leaves and in the totals pairs, with the coded value for long reward type IDs (FB-4). Reward types, their fields and their claim rules defined per algorithm version in code; the checks at registration, the vote and the claim; the reward type's last date removed; the queries; the fingerprint and its pinned test (FB-6) |
| Needs | TSC's app moves its reward types under its algorithm version 2 and pins that version's fingerprint, in TSC's repository (section 10). The Distributor App SDK writes the same ID bytes |
| Done when | Each new rule has a test that fails when the rule is removed. The vectors match an encoder written from the items alone. Every Go module builds, vets and passes its tests |

As built (2026-12-15):

- **Type IDs.** `merkle.TypeIDWord` is the one function that puts a type ID into a leaf or a totals pair. The chain ID goes through `types.ChainIDHash`. The length rule is checked when the keeper is built: with the coded value off, a reward type ID over 32 bytes is `ErrInvalidTypeConfig`.
- **Definitions.** The network gives `NewKeeper` its distribution types and a list of `AlgorithmVersionDefinition`, each a version number and, per distribution type, its reward types. They are Go values, not stored and not in genesis. Validation at construction: version numbers at least 1 and not repeated; every type a version names exists; a reward type appears once in a version, under the type its ID starts with; its description is the same in every version that lists it; fields and claim rule are checked per version, so a hold rule's date field must be one of that version's date fields.
- **Registration.** `MsgRegisterAlgorithmVersion` makes its other checks first and then refuses a version the code does not define. Updating and removing are unchanged.
- **Votes.** After the check that the summary's version is the active one: the code must define it; then every reward type in the totals must be in that version's list for the distribution type. The limit rules' groups are checked against the same list.
- **Claims.** The stateless checks no longer look at the reward type. Once the distribution is read, the version stored with its approved summary must be defined in code, and each item is then checked against that version: its reward type in the list, its attributes one per field in that version's order, and later its claim rule. The reward type and attribute errors therefore come after the distribution's own errors.
- **Start-up and genesis.** The rule that every reward type named by a stored summary be usable on its date is removed, at start-up and in genesis validation; genesis still requires a reward type's ID to start with its distribution type's. The one check added is the coverage check of section 3.
- **Queries.** `RewardType` and `RewardTypes` require a version, at `/nodelabs/distro/reward_types/{algorithm_version}` and `/{algorithm_version}/{id}`, and return the version's fingerprint. `AlgorithmVersionsInUse` walks the distributions as `TreeFormatVersionsInUse` does: a distribution with a stored summary root counts under its stored version, any other that is not closed under the version active for its date.
- **The fingerprint.** `types.AlgorithmVersionFingerprint`. This repository's app pins version 1 in `app/distro_test.go`.
- **`limits.CheckNetwork`** takes the network's whole definitions, config included, and also reports a genesis version the code does not define and a limit that names a reward type the day's version does not list.
- **Test vectors.** Regenerated with IDs of 31, 32, 33 and 64 bytes. The hand-written leaves were worked out again by hand.
- **Tests added:** `keeper/algorithm_definitions_test.go` and `types/fingerprint_test.go`, with new cases in the registry, config and network tests.
- **Tests removed with the rule they covered:** `keeper/startup_reward_types_test.go`, `TestCheckStoredRewardType`, and the cases on a reward type's last date. Each was rewritten for the rule that replaces it: a reward type a later version leaves out can still be claimed on the earlier version's dates, and no longer stops a node.

Checked by removing each rule and running the tests: the claim's use of the stored version; the three checks that the code defines a version, at the claim, the vote and registration; the vote's check of reward types; the 32-byte boundary of the ID encoding; the claim rule; the rule's date field in the fingerprint; the refusal at genesis. Each removal failed a test.

Review (2026-12-15) read every changed line of the ID encoding, the fingerprint, the claim's leaf builder, the three handlers, the validation of the definitions and the coverage check. The vectors were checked with the second encoder of stage 11, extended to the new ID encoding from FB-4's text before the code was read: all 68 leaves, leaf hashes and roots it covers matched. Nothing was sent back. Build, vet and tests pass in each Go module of this repository.

Known limits, accepted for now:

- **The chain cannot see a definition that changes.** The pinned fingerprint is the only guard, and a network that leaves it out has none. A loosened claim rule on an old version would release held rewards early.
- **A proposal can no longer register a version before the upgrade that defines it.** The upgrade lands first.
- **The design's documents do not describe this stage yet.** The Tree Format still hashes type IDs, and the Technical Reference still has one list of reward types and a reward type's last date.
- **`golangci-lint` was not run,** as in stage 11.
- **Not run on more than one node.**

### Stage 13 — Alignment with the design of 2026-12-16

Sections 3 and 4.8 list the changes and the choices made where the design is silent. Two parts, built one after the other because both regenerate the protobuf code.

| | |
|---|---|
| Scope | Part 1, the License Module: vote settings, holder weights, the capped total and license holds removed; three reads added. Part 2, the Distro Module: voter groups, license weights and the cap in coded configuration; the license group worked out at the tally; no claim rules; optional attribute fields, exact text forms and the new attributes hash; the new claim, with its skip options, per-item results and the network's claim check; a network's own actions and the renamed trusted-operator actions; the fingerprint |
| Needs | TSC's app passes its own claim check and action, moves its voter groups and license weights into its configuration, drops its use of license holds, and pins its new fingerprint, in TSC's repository (section 10). The Distributor App SDK writes the new attributes hash and sends attributes in the exact text forms |
| Done when | Each new rule has a test that fails when the rule is removed. The Tree format's three attributes-hash examples reproduce. Every Go module builds, vets and passes its tests |

As built (2026-12-16):

- **The License Module.** `x/license` reports consensus version 2 and has one migration, 1 to 2. It keeps what mainnet's version 2 keeps. The tally's two reads are `CurrentCount(holder, license type)` and `IterateActiveCounts`, which passes every count of at least 1 in (holder, license type) byte order, so each holder's entries come in one unbroken run. A network's own code gets `IterateActiveLicenses(holder, license type)`. Holders are canonical bech32 text. The retired store prefixes, error codes and field numbers are listed in section 7.1.
- **Coded configuration.** `Config.Voting.Groups` holds the four groups, their thresholds, the license weights and the cap. `Config.Validate()` checks the voter-group rule, each threshold, and the weights: each license type once, each weight above 0 and at most 10^18, the cap from 0 to 10^18, and at least one weight while the license group is on. The 10^18 bound is this module's, so that sums stay far inside a decimal's range. `Params.voting` keeps the voting-agent limits; its field 2 is reserved.
- **The license group in the tally.** A voter's license weight is one `CurrentCount` per configured type, multiplied and summed on the decimals' whole-number forms, then capped. The group's total walks `IterateActiveCounts` and caps each holder once; a holder that comes back out of ascending order is an error, not a wrong total. The total is read when a block's first tally needs it and only while the group is on. A tally record stores the groups, weights and cap it used. License weight in a root's tally, a tally record and a challenge support is a decimal.
- **Reward types.** `ClaimRule` and its kinds are gone, and `RewardType` field 4 is reserved. `AttributeField.optional` is field 3. The fingerprint's field entry is now `str(name) ‖ u32(kind) ‖ u32(optional)`, with no rule after the fields, as the Technical reference's section 14 gives it. This repository's pin for version 1 changed with it.
- **Attributes.** `EncodeAttribute` accepts one text form per kind and refuses any other. `EncodeAttributes` takes one entry per field and accepts `""` only for an optional field. `merkle.AttributesHash` is the new hash. The Tree format's three examples are a test, and the vectors were regenerated.
- **Claims.** The handler's steps are in the design's order: every item's validity, then already paid, then eligibility, then the sender's choice, then the totals, then the writes. Every item of a closed distribution is already paid, and no chunk is read for it. The wallet hold, the paused date and the network's check are all run for every valid unpaid item, and every reason is kept. An ineligible item fails the message with `ErrRewardsIneligible` unless `skip_ineligible` is set, and an already paid one with `ErrRewardsAlreadyPaid` unless `skip_already_paid` is set; ineligible is reported first when both apply. Totals, the mint, the transfers and the events cover paid items only. A message that pays nothing mints nothing and still succeeds.
- **The claim check.** `types.ClaimCheck` has one method, `CheckClaim(ctx, ClaimReward)`, returning reasons. It is called on a `CacheContext`, so its writes and events are dropped. It is not called for an item already paid or an invalid one.
- **Actions.** `NewKeeper` takes the network's actions, checks them (`types.ValidateNetworkActions`) and adds them to the access spec. `Keeper.RequireAction` and `Keeper.HasAction` are what a network's code calls.
- **Store prefixes.** `types.FirstNetworkPrefix` is 128. A test checks every collection of the module is below it.
- **Errors.** New: 1197 `ErrRewardsIneligible`, 1198 `ErrRewardsAlreadyPaid`. Retired and not reused: 1102, 1162, 1167, 1172. `ErrWalletOnHold` (1178) stays, returned only by `MsgHoldWallets` for a wallet already held or listed twice; the Technical reference's table no longer lists it.
- **This repository's app.** It passes no claim check and no actions in production. It weighs its one license type, `nodelabs.node`, at 1 with no cap. A test wires a network check with a record of its own at prefix 128 and a release gated on a network action.
- **Gas.** A vote measures 256,792 gas and 6,222 bytes (257,098 before). Published: 321,000 gas and 7,808 bytes. A zero-fee transaction with one vote may declare 401,000 gas and be 8,064 bytes. Authorizing and revoking a voting agent measure 65,018 and 11,682 gas; their published figures do not change.
- **Tests added:** `x/license/keeper/active_reads_test.go`; in `x/distro`, `keeper/claim_matrix_test.go`, `keeper/network_test.go`, `merkle/attributes_hash_test.go`, `types/voting_test.go`, and `TestTallyLicenseTotalNeedsAscendingHolders`.
- **Tests removed with the rule they covered:** the tests of the license vote settings, the capped total, license holds and the `x/license` migrations 2 to 3 and 3 to 4; the claim-rule tests; the tests of voter groups as parameters.

Checked on 2026-12-16 by removing each rule and running the tests. Twenty removals: the wallet-hold reason; the paused-date reason; the use of the network check's reasons; the failure on an ineligible item; the failure on an already paid item; the thrown-away copy of state for the check; the failure on a check's error; not calling the check for an item already paid; a closed distribution's items being already paid; the per-holder cap; a license type with no weight counting 0; the all-zero attributes hash when no field has a value; the 32 zero bytes for one field with no value; the refusal of a network action that starts with one of the module's categories; the refusal of a required attribute with no value; the refusal of a number with leading zeros; the refusal of upper-case hex; the optional flag in the fingerprint; the ascending-order guard on license holders; and the license total being read only while the group is on. Nineteen failed a test. The ascending-order guard failed none, so its test was added, and the removal then failed it.

Review (2026-12-16) read the claim handler in full, the tally's license code, the validation of the voter groups and weights, the attribute forms and hash, the network actions, the fingerprint, the keeper's construction, the start-up check, the genesis checks of tally records and the app's wiring. Nothing else was sent back. Build, vet and tests pass in each Go module of this repository, and `x/distro`'s tests pass with the race detector.

Known limits, accepted for now:

- **There is no migration.** The parameters, the tally records and the stored grants of the two renamed actions changed shape or name, and the consensus versions did not move: Distro stays at 1 and `x/license` goes back to 2. A network that ran `v0.4.3-alpha.4` or earlier with these modules is rebuilt, not upgraded in place. No network that keeps its state runs them yet.
- **A network's own records at prefix 128 and up are the network's to look after.** The module's genesis export, import and invariants do not see them, and `ReplaceEarlierModule` deletes them with everything else in the store.
- **A claim check is trusted code.** A panic in it is not caught. An error it returns that is not a registered error reaches the sender without a module code.
- **The license total walks every holder,** in each block that tallies while the license group is on. Its cost grows with the number of holders.
- **A wrong order from the license keeper stops the block step** with an error. Only a keeper other than `x/license`'s could give one.
- **`golangci-lint` was not run,** as in stages 11 and 12.
- **Not run on more than one node.**

### Stage 14 — Alignment with the design of 2026-12-17

Sections 3 and 4.9 list the changes and the choices made where the design is silent. Two parts, built one after the other because both regenerate the protobuf code.

| | |
|---|---|
| Scope | Part 1: algorithms defined only in code, type dates worked out from them, the start-up checks, the algorithm check at each vote, tally, finalization and claim, no descriptions and no fingerprint. Part 2: the claim's `skip` list and its new checks, `supply.max_supply` in place of the stored cap, claim chunks kept unless a network turns pruning on, the challenge and wallet-hold errors, not-found queries, and the error list |
| Needs | TSC's app passes its algorithm in code with no algorithm in genesis, sets `supply.max_supply`, lists its claim check's reasons, checks its schedule at start-up (TSC's D-19), and pins the new vote figures, in TSC's repository (section 10). The Distributor App names `algorithm` in a summary's JSON, sends `skip` reasons, and never writes a leaf with amount 0 |
| Done when | Each new rule has a test that fails when the rule is removed. The tree vectors are unchanged. Every Go module builds, vets and passes its tests |

As built (2026-12-17):

- **Algorithms.** `NewKeeper` takes `[]types.Algorithm` in place of the distribution types and the algorithm versions' reward types. An algorithm has a number, an effective date and its distribution types, each with its reward types and their attribute fields. `types.NewTypeDefinitions` checks them and works out each type's first and last dates once. `TypeDefinitions.AlgorithmFor(day)` is the one rule for which algorithm a date has. Nothing about an algorithm is stored: store prefix 6 is retired, genesis field 7 is reserved, and the three algorithm-version messages are gone.
- **Start-up.** `NewKeeper` refuses, with `ErrInvalidTypeConfig`: a number of 0 or used twice; an effective date of 1970-01-01; numbers and effective dates that do not both strictly increase; a type listed twice, malformed or with no reward types; more than 32 types or 32 reward types in a type; a bad reward type or attribute field; and a type that an earlier algorithm left out (D-193). At genesis and at the first block after each start, a node refuses an `APPROVED` or `FINALIZED` date whose approved summary names an algorithm the code does not define or does not give for the date (D-194), naming every such date. The checks on limit rules still refuse only at genesis.
- **The algorithm check.** A vote fails with `ErrUnsupportedAlgorithm` for an algorithm the code does not define, checked first, and with `ErrWrongAlgorithm` for one that is not the code's for the date. The tally skips a root under another algorithm. Finalization is blocked with the reason `algorithm_mismatch`. A claim fails with the same two errors, whatever `skip` names.
- **No fingerprint.** `limits.CheckNetwork` takes a written-out copy of the algorithms and compares it with the code (`limits.CheckAlgorithmsMatch`). The order of types and reward types does not count; the order of attribute fields does.
- **Names.** A summary's field 5 is `algorithm`, with the same number and type, so no leaf and no root changed: the tree vectors pass unchanged. Queries: `Algorithm`, `Algorithms`, `ActiveAlgorithm` and `AlgorithmsInUse` replace the five algorithm-version queries; `RewardType` and `RewardTypes` take an algorithm number.
- **Claims.** `MsgClaim.skip` is field 5; fields 3 and 4 are reserved. The handler's order: the message and each item on its own, including a recipient the bank module sends to and an amount of at least 1; every distribution named exists and is `FINALIZED` or `CLOSED`; any paused date fails the message with `ErrDistributionPaused`, naming every paused date, also when its rewards are already paid; a `FINALIZED` date has `leaves_claimed` below R and no `closed_height`, and a `CLOSED` one has `leaves_claimed` equal to R (`ErrRecordMismatch`); the rest of the validity checks and every proof; already paid; eligibility; the sender's choice; the totals; the writes. An ineligible reward is skipped only if every one of its reasons is in `skip`. `leaves_claimed` plus the rewards paid never passes R.
- **The claim check.** `types.ClaimCheck` gains `Reasons() []string`. `NewKeeper` refuses a reason with fewer than two parts, with characters an action name cannot have, listed twice, or starting with `claim`. A claim fails with `ErrInvalidTypeConfig` when the check gives a reason it did not list.
- **Supply.** `Config.Supply.MaxSupply` (0 for none) is checked against the reward coin's whole supply plus the message's total, with one supply read shared with `supply.check`. The stored `supply_cap` and `emitted_before` are gone; `EmissionSettings` fields 2 and 3 are reserved and `base_decimals` stays. (Stage 15 removed the emission settings altogether.) `Totals` shows `max_supply` when it is set. A claim that pays anything checks that the module account can mint (`ErrMinterUnavailable`).
- **Claim chunks.** `Config.Performance.PruneClaimChunks` is false by default, and then no chunk is pruned. A date joins the prune queue when it closes with every reward and its whole total paid, whatever the setting, so turning it on later prunes earlier dates too. Before a date's chunks are pruned its distribution is read again; if it is not `CLOSED` with `leaves_claimed` equal to R and `amount_claimed` equal to the summary's total, the chunks are kept, the date leaves the queue, and `EventClaimChunksKept` says why.
- **Challenges and wallet holds.** Filing needs a challenger the bank module sends to (`ErrInvalidAddress`) and a bond that is set (`ErrChallengeBondNotSet`). Only a `VOTING` or `APPROVED` date's challenge period is extended (`ErrChallengePeriodNotExtendable`); a ruling on a `STALE` date's challenge still works. A `min_remaining` below the minimum is `ErrInvalidDuration`. A hold or release with no wallet is `ErrNoWallets` and one that lists a wallet twice is `ErrDuplicateWallet`, both before anything is read.
- **Queries and errors.** `ErrUnknownDistributionType`, `ErrDistributionNotFound`, `ErrVotingAgentNotFound`, `ErrChallengeNotFound`, `ErrWalletHoldNotFound` and `ErrAlgorithmNotFound` carry the gRPC status `NotFound`; a failed transaction's code is unchanged. `x/distro/ERRORS.md` lists every registered code and its text; `TestErrorsFile` fails when it is out of date and rewrites it with `-update-errors`. `CorrectSnapshot` emits `EventSnapshotCorrected`.
- **Error codes.** New: 1199 `ErrAlgorithmNotFound`, 1200 `ErrNoClaims`, 1201 `ErrInvalidSkipReason`, 1202 `ErrMaxSupplyExceeded`, 1203 `ErrNoWallets`, 1204 `ErrDuplicateWallet`, 1205 `ErrChallengeBondNotSet`, 1206 `ErrChallengePeriodNotExtendable`, 1207 `ErrInvalidAmount`. Renamed with the code kept: 1115 `ErrWrongAlgorithm`, 1191 `ErrUnsupportedAlgorithm`, 1178 `ErrWalletAlreadyOnHold`, 1197 `ErrClaimIneligible`, 1198 `ErrClaimAlreadyPaid`. Back in use with its old code: 1162 `ErrDistributionPaused`. Retired and not reused: 1111, 1112, 1113, 1116, 1117, 1157, 1174. Registered and returned nowhere: 1140 `ErrInvalidVoteLimit`, and 1176 and 1177, which wait on Q-33.
- **This repository's app.** `app/distro_types.go` defines algorithm 1 from the app's start date. `scripts/testnet.sh` reads the binary's start date from its build information, since genesis no longer carries it. The app keeps claim chunks.
- **Gas.** A vote measures 255,192 gas and 6,222 bytes (256,792 before: it no longer reads a stored algorithm version, and the emission settings record is smaller). Published: 319,000 gas and 7,808 bytes. A zero-fee transaction with one vote may declare 399,000 gas. Authorizing and revoking a voting agent are unchanged. (Superseded by stage 15: 318,000 and 398,000.)

Chosen during the build, beyond section 3's list:

- **A date that closes with less than its total paid is never queued for pruning,** and the claim that closes it emits `EventClaimChunksKept`, whether or not pruning is on. The queue is not in genesis and is rebuilt on import from the distributions and chunks, so what it holds has to follow from them alone. The design emits the event only when a prune is refused.
- **A skip list** is checked before anything is read: no empty reason, none above 128 bytes, none twice, and each one a reason the network has.
- **A recipient or challenger "the chain can pay"** is one the bank module does not block.
- **A voted root under another algorithm is accepted at genesis,** since the tally skips it.
- **`ErrAlgorithmNotFound`** is also what `ActiveAlgorithm` returns for a date before the first algorithm.

Checked on 2026-12-17 by removing each rule and running the tests. Forty-two removals. Part 1's rules: the algorithm check at the vote, at the tally, at finalization and at the claim; the start-up check of approved and finalized dates; a type that returns; effective dates that do not increase. Part 2's: a reward skipped only when every reason is named; the already-paid skip; the wallet-hold reason; the paused date; the two status checks of D-187 and the count above R; the maximum supply, with supply minted elsewhere counted; a negative maximum; the Minter check, for a missing permission and for a stored account without it; a reason the claim check did not list; a reason starting with `claim`; an unknown skip reason; an empty message; an amount of 0; a blocked recipient; a blocked challenger; a bond that is not set; an extension on a stale date; a wallet listed twice; no wallets; the pruning switch; the check before pruning, its event, and a kept date not being tried again; the queue holding only fully paid dates; `leaves_claimed` and `finalized_height` never cleared; the not-found status; the error file; the snapshot-corrected event. Forty-one failed a test. Exempting a `CLOSED` date from the paused-date rule failed none, so `TestClaimPausedClosedDateFails` was added, and the removal then failed it. A pause can start on or before a closed date, so the rule is reachable.

Review (2026-12-17) read the algorithm definitions and their checks, the start-up check, the vote, tally and finalization sites, the claim handler in full, the mint limits, pruning, the challenge and wallet-hold handlers and the proto changes. Nothing else was sent back. Build, vet and tests pass in each Go module of this repository, `go mod tidy` changes nothing, and `x/distro`'s tests pass with the race detector.

Known limits, accepted for now:

- **There is no migration.** The summary's JSON name, the emission settings, the claim message and the stored algorithm versions changed, and the consensus version did not move. A network that ran `v0.4.3-alpha.5` or earlier with this module is rebuilt, not upgraded in place. No network that keeps its state runs it yet.
- **The start-up check of D-194 reads every distribution** once per node start: about one record per type per day of the chain's life.
- **A leaf with amount 0 can never be claimed,** so a tree that has one never closes. A vote cannot see the leaves, so nothing on chain refuses such a tree.
- **An upgrade that adds an algorithm must land before its effective date.** Nothing on chain enforces it; dates already approved or finalized under the old algorithm stop the node at start-up, and dates still voting are voted again.
- **`scripts/testnet.sh` was not run end to end,** and `golangci-lint` was not run, as in the stages before.
- **Not run on more than one node.**

### Stage 15 — What the design's tasks ask beyond its documents

Section 4.10 lists the changes and the choices made where the tasks and the documents are silent.

| | |
|---|---|
| Scope | No stored emission settings and no decimals on chain; `ErrFeeExemptClaimForOthers`, `ErrClaimQuotaExceeded` and `ErrInvalidVoteLimit` removed; the wording of error texts; the error list checked against the Technical reference in both directions |
| Needs | TSC's app sets no emission settings in genesis, states 18 decimals in its network test, drops its script's `emission-settings` check and pins the new vote figures, in TSC's repository (section 10) |
| Done when | Each new or changed rule has a test that fails when the rule is undone. The tree vectors are unchanged. Every Go module builds, vets and passes its tests |

As built (2026-12-17):

- **Nothing about emission is stored.** The `EmissionSettings` message, the genesis field (4, reserved with its name), the collection (prefix 23, retired), `GetEmissionSettings`, the `EmissionSettings` query with its REST path and CLI command, `MaxBaseDecimals` in `types` and `ErrInvalidEmissionSettings` are gone. A genesis file that still carries `emission_settings` fails to parse.
- **The limit rules interface** has four methods: `Allocation`, `RewardTypeLimits`, `ScheduledEmission` and `ScheduledEmissionThrough`. The keeper never asks the rules for decimals. Its start-up check of them, the failure a mismatch gave votes, tallies, finalization and claims, and the read of the settings in the vote, the limits reads, the schedule reads and the algorithm queries are removed. The keeper floors a reward-type limit's share to a whole base unit as before.
- **The test helper** is `limits.CheckNetwork(network, written, rules, rewardDecimals, genesis)`. It reports rules whose `BaseDecimals` is not the decimals the network states, with or without a genesis. This repository's app test states 18.
- **`limits.Rules`** keeps `BaseDecimals`, which its arithmetic needs, and a plain `Decimals()` method. `limits.Versioned` has no `Decimals()`; its `Validate` compares the decimals of the entries that state them.
- **Errors removed:** 1120 `ErrInvalidEmissionSettings`, 1140 `ErrInvalidVoteLimit`, 1176 `ErrFeeExemptClaimForOthers`, 1177 `ErrClaimQuotaExceeded`. No code returned the last three. The codes are retired.
- **Error texts.** Seven texts say "proof hashes" or "proof hash" where they said "aunts" or "aunt". Six name no decision or question number any more. `ErrApprovedRootMismatch` reads "the distribution's roots don't match its approved root". `TestErrorTexts` checks the registered texts and `ERRORS.md`; `TestNoFaultsInErrorTexts` reads the module's source and checks every string given to an error or a panic. It does not see a text built elsewhere and passed in a variable.
- **The error list.** The Technical reference's section 11 lists 92 errors and the code registers the same 92. Each is returned by code outside tests.
- **This repository's app** uses the module's own default genesis. `app.DistroGenesis()` and the basic-manager wrapper that existed to set the decimals are removed.
- **Gas.** A vote measures 254,183 gas and 6,222 bytes (255,192 before: it no longer reads the emission settings). Published: 318,000 gas and 7,808 bytes. A zero-fee transaction with one vote may declare 398,000 gas. Authorizing and revoking a voting agent are unchanged.

Chosen during the build, beyond section 4.10's list:

- **A bound on the rules' decimals.** The stored value was at most 36 and the rules had to equal it, so rules with absurd decimals were refused before their arithmetic ran. `limits.MaxBaseDecimals` is 36: `Rules.Validate` refuses more, and so does `TruncP`, the one place that raises 10 to a power of the decimals, before it computes the power. On a running chain such rules give `ErrLimitUnavailable`.
- **Genesis import refuses limit rules that fail on a type's first date with `ErrInvalidLimitRule`,** as the Technical reference's section 11 says of that error. It was `ErrInvalidTypeConfig`; the decimals check was the only genesis path that gave `ErrInvalidLimitRule`, and it is gone. A restart still only logs.
- **The check that the app gave the keeper limit rules stays** (`checkRulesGiven`). With no algorithms and no rules, only the `Totals` query with `supply.check` on reaches it, and it gives a limit failure that names the missing rules.

Checked on 2026-12-17 by undoing each rule and running the tests. The build's own checks: the decimals comparison in `CheckNetwork`; a retired code registered again; the old `ErrApprovedRootMismatch` text; a text with "aunt" and one with a decision number; the bound in `Rules.Validate` and in `TruncP`; the rules-given guard, which no test covered until `TestTotalsWithNoLimitRules` was added. Ten more by the reviewer, all caught: the genesis refusal's error, the decimals comparison, the two bounds, the rules-given guard, the two kinds of text, the `ErrApprovedRootMismatch` text, a retired error registered again, and the vote's pinned gas.

Review (2026-12-17) read the limits reads, the start-up checks, the test helper, the limits package's changes, the genesis, key, error and proto changes, the app's wiring and the README. Three things were sent back and fixed: the genesis refusal's error, the bound on the decimals, and the missing test. Build, vet and tests pass in each Go module of this repository, `go mod tidy` changes nothing, and `x/distro`'s tests pass with the race detector.

Known limits, accepted for now:

- **Nothing on chain checks the limit rules' decimals.** Rules written for other decimals than the reward coin's give allocations off by a power of ten, and only the network's own test catches them.
- **There is no migration,** as in stage 14. A chain that ran an earlier build keeps an unread entry under prefix 23.
- **`scripts/testnet.sh` was not run end to end,** and `golangci-lint` was not run, as in the stages before.
- **Not run on more than one node.**

### Stage 16 — Fixes from the code audit of 2026-12-17

Section 4.11 lists the findings and what each fix was allowed to change.

| | |
|---|---|
| Scope | The audit's findings F1 to F5, F7 to F10 and F12 to F16, and the ceiling on the limit rules' decimals lowered from 36 to 18 (D-196) |
| Needs | Nothing from another module. TSC's repository removes its own audit findings separately (section 10) |
| Done when | No state, event, error or pinned gas figure moves, apart from the changes section 4.11 names. Each changed rule has a test that fails when the rule is undone. Every Go module builds, vets and passes its tests |

As built (2026-12-17), in two parts: the fixes that change what the code does, then the tidying.

- **F1.** `limits.Versioned.Validate` compares every entry that is not a `limits.Rules` with the `limits.Rules` entry, whatever their order.
- **F2.** A date already flagged as blocked, and still failing, stops after its own checks. Nothing is written or emitted for it, as before.
- **F3.** `MsgSupportChallenge` no longer reads the params. The block's weights no longer carry them.
- **F4.** A paying claim and the `Totals` query ask the rules for the schedule's total through yesterday once.
- **F5.** The block step reads each type state once and reads the params and builds the tally's weights only when a date needs them. An idle block with one date per type reads 6 keys where it read 9. The audit's third point, not reading one date past the newest, was not done: a genesis can carry dates later than the block time, so the bound is not safe.
- **F7.** `NewKeeper` refuses a claim check reason longer than 128 bytes, with `ErrInvalidTypeConfig`.
- **F14.** A claim item's recipient is decoded once (`types.ParseAddress`) and its attribute words are worked out once. The error texts are the same.
- **The ceiling on the rules' decimals** (`limits.MaxBaseDecimals`) is 18.
- **F9.** One copy each of: approved-or-later, the earliest first date, the join of the summary and rewards roots, the threshold comparison, the distribution lookup in the vote and the query, the challenge-period-extended event, the schedule window a claim and `Totals` share, "type defined, then the signer holds the action", the three attributes most distribution events start with, the range checks of params and config, and the last date a type gets a distribution for. The config's range table uses the named constants; each pair was equal.
- **F10.** `CheckChallenges` checks only what genesis validation cannot see: keys, the index and the bonds held. The four rules it repeated are still reported by `CheckInvariants`, through genesis validation, which stops at the first. `CheckVotingRecords` is renamed `CheckExportedGenesis`.
- **F12.** Removed, none of them read by any chain: `types.AttributeIndex`, `TypeDefinitions.NetworkActions`, `TypeDefinitions.NextEffectiveDay`, `LicenseWeights.Has`, `types.RouterKey`, `types.QuerierRoute`, `types.HashBytes` (use `merkle.WordSize`), the `ClaimLeaf.AttributeWords` field, the codec fields of the keeper and the module, three test-fixture helpers, the package `x/distro/testutil/sample` (use `access/testutil/sample`), and a branch of the claim handler that could not be reached. `NewKeeper` and `NewAppModule` keep their parameters.
- **F13.** Comments, CLI help and README lines corrected. The `extend-challenge-period` help no longer offers STALE, and the held-wallet help says what a hold does now.
- **F15.** The standard library's bit count, varint reader (with the nine-byte limit kept) and sorted map keys replace hand-written ones.
- **F16.** One fixture method, `ImportFresh`, replaces twelve copies of "a fresh keeper like this one, importing this genesis". Three import helpers now carry the source chain's config and chain ID, where they silently used the defaults. No test failed under the new set-up. One duplicated test is removed.

Left as they were, because the copies differ:

- **`checkMinter` and `checkSlashDestination`** give different texts, and the second checks more.
- **"The last step on or before a day"** is written three ways that answer differently on unsorted input, and one of them is a public type an app can call without validating.

Gas and reads, before and after: a vote 254,183 gas and 6,222 bytes; authorizing an agent 65,018 and 161; revoking 11,682 and 158; a claim's store gas 23,910 for one item, 74,279 for fifty grouped and 1,270,215 for fifty one per message. `ERRORS.md` and the tree vectors are unchanged.

Checked on 2026-12-17 by undoing each rule and running the tests, by the reviewer, all caught: the flagged date that passes again must still finalize; the early stop for a flagged date; the comparison of entries of another kind; the schedule asked once; the 128-byte bound; the ceiling of 18; a citation of a decision later than D-196; the canonical-form check in `ParseAddress`; the params read only when needed; the vote's pinned gas. After the tidying, twelve more: approved-or-later without CLOSED; the last date a type gets a distribution for; a threshold met exactly; an unknown type at a reset and at a vote; the varint's nine-byte limit; the order of the challenge-period-extended event's attributes; the join of the roots at a claim; the prune queue at import; a support under its own key; the range of an amount; the vote's pinned gas. Ten were caught. Nothing tested the nine-byte limit or the attribute order, before or after this stage, so `TestUvarintNineByteLimit`, `TestValidateCIDTenByteVersion` and `TestChallengePeriodExtendedEventAttributeOrder` were added, and both are caught now.

Review (2026-12-17) read the block step, the limits reads, the claim path, the invariants, the range checks and every other changed line outside tests. Two tests were asked for and added, as above; nothing else was sent back. Build, vet and tests pass in each Go module of this repository, `go mod tidy` changes nothing, and `x/distro`'s tests pass with the race detector.

Known limits, accepted for now:

- **Three decisions in the design are not built:** D-197, D-198 and the new wording of D-170 (section 4.11). The audit's points about reward-type limits wait for them. Stage 17 built them.
- **F6 and F11 are left as they are,** by the owner's word (section 4.11).
- **There is no migration,** as in stages 14 and 15.
- **`scripts/testnet.sh` was not run end to end,** and `golangci-lint` was not run, as in the stages before.
- **Not run on more than one node.**

### Stage 17 — Alignment with the design of 2026-12-18

Section 4.12 lists what changed in the design and what was chosen here.

| | |
|---|---|
| Scope | Decisions D-197, D-198 and D-199, the rewording of D-150 and D-170, the end of D-149 and D-196, and the Network Implementation Guide: a network's own schedule and limit rules, the module's two limits, the summary check, and the events, queries, errors and test helper that follow |
| Needs | Each network writes its own schedule, limit rules and summary check. TSC's repository does so separately (section 10) |
| Done when | Each new or changed rule has a test that fails when the rule is undone. Every Go module builds, vets and passes its tests. The tree vectors and the pinned gas figures do not move |

As built (2026-12-18):

- **The interfaces.** `types.LimitRules` is `AllocationForDay(day)`, `AllocationThroughDay(day)` and `DistributionTypeAllocationForDay(distributionType, day)`, with no context and no algorithm. `types.SummaryCheck` is `Reasons()` and `CheckSummary(distributionType, day, summary)`; `types.NoSummaryCheck{}` lists no reason and never fails. `types.AlgorithmForDay(algorithms, day)` is the lookup a network's own code uses, and the module's own lookup calls it.
- **`NewKeeper`** takes the codec, the store, the logger, the authority and the other keepers, then the network's parts in the design's order: config, algorithms, limit rules, summary check, claim check, network actions, tree formats. It stops the node on an empty algorithm list, on missing limit rules, summary check or tree formats, and on a summary check reason that breaks the rules a claim check's reasons follow. One function holds those rules for both checks.
- **What the module limits.** A summary's `reward_total` may not pass its distribution type's allocation (`ErrAllocationExceeded`), and a date's types together may not pass the date's `AllocationForDay` at finalization. Reward-type limits are gone, with their list bounds, share arithmetic and validation.
- **The summary check** runs after the allocation check: at each vote, where a reason fails the vote with `ErrSummaryCheckFailed` (1208) and the text names every reason; at the approving tally, only for the root that meets every enabled group, where a reason means nothing is approved (`limit_check` is `summary_check`); and at finalization, where a reason blocks the date with `summary_check` and `summary_check_reasons`. A claim never calls it. It is given a copy of the summary.
- **Failures.** An error, a panic, an amount that is unset or negative, a reason the check does not list or gives twice: each is `ErrLimitUnavailable`, with the source (`limit_rules` or `summary_check`) and the reason `error` or `panic`. A vote fails; a tally approves nothing, emits `EventLimitUnavailable` and tallies again after the interval; a finalization waits. An out-of-gas panic on a transaction's path is passed on, as before. There is no cached context, since the network's code is given none.
- **`ErrUnsupportedAlgorithm`** (1191) now means only that the running code does not define the algorithm. `ErrInvalidLimitRule` (1119) is retired.
- **Start-up.** Each type's allocation is asked on its first date not yet finalized. A failure refuses with `ErrInvalidTypeConfig` at `InitGenesis`, and so in `ReplaceEarlierModule`; at the first block after a later start it is logged and the node goes on.
- **Queries.** `Limits` returns `distribution_type_allocation` alone. The algorithm queries return the algorithm from code and nothing about the limit rules. `Totals` returns `allocation_through_day` and `allocation_from_start_day` and fails with `ErrLimitUnavailable` when the schedule cannot be read.
- **Events.** Approval and finalization carry `distribution_type_allocation` and no longer carry the algorithm or the reward-type groups. A blocked finalization carries the allocation and `allocation_for_day` when read, `summary_check_reasons` when the check gave reasons, and `limit_source` with the reason and detail when the network's code failed. `EventLimitUnavailable` carries `source`.
- **The limits engine is gone.** The package `x/distro/limits` is deleted. The module needed nothing from it but the share arithmetic that went with reward-type limits.
- **The test helper** is `networktest.CheckNetwork(definitions, written algorithms, limit rules, summary check, written schedule amounts, genesis)`. It checks the algorithms against the written copy and against the module's own rules, the summary check's reasons, the start-up check of the limit rules, the written schedule amounts with the difference of the totals on each written day, and that a date's types stay within its schedule on every written day, every algorithm's effective day and every type's first date. It needs at least one written schedule amount.
- **This repository's app** has its own schedule (four-year calendar cycles from 2025-03-29, 10,500,000 in the first, halving each cycle, 8 decimal places), limit rules (network 0.80, staking 0.20) and summary check (each half of the staking type at most half of its allocation, with the reasons `nodelabs.staking.standard_over_half` and `nodelabs.staking.extended_over_half`), tested against amounts written out.

Retired and not reused: error code 1119; in `QueryLimitsResponse` fields 2 and 3 (`reward_type_limits`, `algorithm`) and the message `RewardTypeLimitAmount`; in `AlgorithmEntry` fields 2 to 6 (`limits_supported` and the four with it); in `QueryTotalsResponse` field 9 (`schedule_error`). `QueryLimitsResponse` field 1 is renamed `distribution_type_allocation`, and `QueryTotalsResponse` field 5 is renamed `allocation_from_start_day` and is always set; field 11 is the new `allocation_through_day`. The event attributes `allocation`, `reward_type_limits` and `scheduled_emission` are gone.

Gas, before and after, unchanged: a vote 254,183 gas and 6,222 bytes; authorizing an agent 65,018 and 161; revoking 11,682 and 158; a claim's store gas 23,910 for one item, 74,279 for fifty grouped and 1,270,215 for fifty one per message. The network's code is not metered. The tree vectors are unchanged.

Checked on 2026-12-18 by undoing each rule and running the tests, by the reviewer. Thirty-seven of thirty-nine were caught at once: the allocation check and the summary check at the vote, the tally and finalization, with their failures; the event's source and reasons; the unlisted and the repeated reason; the copy of the summary; the unset and the negative amount; the out-of-gas pass-through; the total equal to the allocation; the missing parts at keeper build; the reason rules; the start-up refusal at genesis and the log at a restart; the algorithm's effective day; each check of the test helper; and the app's shares and halves. Two in this repository's app were not caught, and tests were added for them: the app passing its own summary check to the keeper, and the truncation of the staking half.

Review (2026-12-18) read the two interfaces, the readers and the guard, the vote handler, the tally, finalization, the start-up checks, the keeper build, the queries, the test helper and the app's schedule. Nothing was sent back but the two tests. Build, vet and tests pass in each Go module of this repository, `go mod tidy` changes nothing, and `x/distro`'s tests pass with the race detector.

Known limits, accepted for now:

- **Nothing on chain checks that the rules cover every type.** Rules that miss a type are caught at genesis on the type's first date not yet finalized, and by the test helper; on a running chain votes for the type fail with `ErrLimitUnavailable`.
- **Clients that read the renamed query fields or the removed event attributes by name must change.**
- **The blocked-finalization reasons keep their names,** `scheduled_emission_exceeded` and `schedule_unavailable` among them.
- **There is no migration:** no stored record changed.
- **`scripts/testnet.sh` was not run end to end,** and `golangci-lint` was not run, as in the stages before.
- **Not run on more than one node.**

### Stage 18 — Nodes on older software keep working

The owner's decision of 2026-12-18 on design feedback FB-7. It changes `feeexempt` and `x/network`, not `x/distro`, and ships in the same release. Section 15 of `docs/fee-exemption-implementation-plan.md` holds the design.

| | |
|---|---|
| Scope | Nodes on today's Node Software read `max_gasless_gas` and `max_gasless_msgs` from `x/network`'s `Params` query before every zero-fee transaction, declare the first as gas, and send nothing when the second is zero. Both fields were removed, so those nodes stop after the upgrade. A chain can now return them from its code and accept the gas those nodes declare |
| Needs | A chain that serves such nodes passes its two values to `x/network`'s keeper and the gas figure and message list to its fee-exemption gate. TSC's repository does so separately (section 10) |
| Done when | Each new rule has a test that fails when the rule is undone. Every Go module builds, vets and passes its tests. With the exception off, every limit and every pinned figure is what it was |

As built (2026-12-18):

- **The gate.** `Options.LegacyGas` and `Options.LegacyTypeURLs`. A zero-fee transaction with at least one message, whose every message is of a listed type, may declare up to `LegacyGas` when that is above its normal limit. Its quantity, message size, transaction size and admission checks do not change. `Limits.Legacy` says the exception set the limit, and the rejection text names it.
- **`NewGate` refuses** one option without the other, a type URL that is not a listed fee-exempt message, a type URL named twice, and a `LegacyGas` above a non-zero `MaxGas`. The gate keeps its own copy of the list.
- **`x/network`.** `Params` fields 8 and 9 are back, marked deprecated; field 10 stays reserved. `NewKeeper` takes options after its other arguments, so existing callers do not change, and `WithLegacyGaslessParams(gas, msgs)` gives the keeper the two values. The `Params` query sets them in its answer and nothing else reads them.
- **Never stored.** `setParams` is the one write of the settings in the module's code and clears both fields. The update message, the ownership transfer, genesis import and the 2→3 migration go through it. The migration had relied on decoding to drop the fields; now that the type knows them again it clears them itself. `CheckInvariants` reports a stored record that carries either.
- **No store change,** so `x/network` stays at consensus version 3 and there is no migration.
- **Off by default.** This repository's app turns neither part on: its query returns zero in both fields and its gate has no legacy options.
- **`x/distro` is unchanged,** and its vote is in no legacy list: a transaction that carries a vote, alone or beside a listed message, keeps its own gas limit.

With the exception off, the gate's limits are unchanged: 150,000 gas and 1,200 bytes for one test message, 700,000 and 10,200 for ten. The vote's figures and the tree vectors are unchanged.

Checked on 2026-12-18 by undoing each rule and running the tests, by the reviewer. Thirty-one edits: twenty-six were caught at once, among them the rule that every message must be listed (in the gate's tests and with a vote in the app's), the limit never being lowered, the size limit staying, each refusal of `NewGate`, the two copies of the list, each field cleared on a write, the option reaching the keeper, each field set by the query, each of the four writes going through `setParams`, and the invariant being run. One edit did not compile and one changes no behaviour. Three were not caught, all in the invariant: a record with only one of the two fields, each way, and settings not yet stored. A test was added for them and all three are now caught. The builder's own twenty-one edits were all caught.

Review (2026-12-18) read the gate's limit computation and its checks at build, the keeper option, the query, the one write and its four callers, the migration, the invariant, the proto change and the two READMEs, and the older node software's code for what it puts in one transaction. Nothing was sent back but the invariant's tests. Build, vet and tests pass in each Go module of this repository, `go mod tidy` changes nothing, and the tests of `feeexempt` and `x/network` pass with the race detector. `golangci-lint` 2.16.0 reports nothing new in `feeexempt`, and in `x/network` only two style notes on the query's two new lines, which follow the line above them; it does not flag the deprecated fields.

Known limits, accepted for now:

- **Not run against a live node on the older software.** What it reads and sends is taken from its code.
- **A genesis file exported by this code names the two fields, with zero.** A binary of `v0.4.3-alpha.6` or earlier rejects such a file.
- **A chain built with depinject cannot turn the keeper option on.**
- **`LegacyGas` has no upper bound on a chain that sets no gas ceiling.**
- **Until a chain removes the exception, a zero-fee transaction of the listed messages can declare the whole legacy figure,** as it could before the fee-exemption package. It still uses only the gas it needs.
- **The design does not record this yet.** Feedback FB-7 is open in AppStudio, and decisions D-130 and D-131 state no exception.

### Stage 19 — Alignment with the design of 2026-12-21

Section 4.13 lists what changed in the design and what was chosen here.

| | |
|---|---|
| Scope | Decisions D-201 to D-204, the rewording of D-164, and the Network Implementation Guide's rule on a network's own store: the minimum challenge window, four voter groups that each network defines, no wallet holds in the module, a supply check that is always on, zero-fee claims of one's own rewards where a network turns them on, and network prefixes from 100 |
| Needs | Each network defines all four voter groups, mounts the module's transient store, builds its fee-exemption gate from its configuration, and keeps any wallet holds in its own code. TSC's repository does so separately (section 10) |
| Done when | Each new or changed rule has a test that fails when the rule is undone. Every Go module builds, vets and passes its tests. The tree vectors do not move |

As built (2026-12-21):

- **The minimum challenge window.** `finalization.min_challenge_window` is field 3 of `FinalizationParams`, default 0. It is valid at 0, or from `approval.voting_period` plus `finalization.challenge_period` up to 60 days; the whole parameter set is checked together, so a change to either period that leaves a window too short is refused. At approval, `challenge_period_end_time` is the latest of the block time plus the challenge period, the end of the distribution date plus the window, and `min_challenge_period_end_time` (`challengeWindowEnd` in the tally). Nothing new is stored on a distribution. Parameters stored before the field existed read as 0.
- **Voter groups.** `VoterGroups` holds four pointers. `CheckDefined` runs before anything reads a group: at keeper build (the node does not start), and on every tally record in a genesis file. `DefaultVoterGroups` and the two default thresholds are gone, and `DefaultConfig` leaves the groups undefined. A disabled license group with weights or a cap above 0 is refused. A root never meets groups that are not all defined.
- **Wallet holds are gone:** the two messages, the two queries, the stored holds, the two genesis fields, the two actions, the reason, the two events, the five errors, the limit, and the commands. A genesis file that names the old fields is refused as an unknown field. Only the network's claim check can make a valid, unpaid reward ineligible. A network may now name its own actions `wallet.…`.
- **The supply check** runs on every claim that pays: the reward coin's whole supply plus the claim's total may not pass the schedule's total through the previous day (`ErrSupplyExceedsSchedule`). `supply.check` and `supply.base` are gone. `Totals` always returns `supply` and `supply_limit`.
- **Zero-fee claims of one's own rewards.** `Config.FeeExemptions` has `self_claims` and `voting_agent_messages`, both off by default. `FeeExemptMessages` takes that value and returns the vote, then the voting-agent messages and `MsgClaim` each only when its value is on. The start-up check stops the node when a value is on and the gate does not exempt its messages, or off and it does. Admission of a zero-fee claim checks, in order: the value is on; every item's recipient is the claimer (`ErrFeeExemptClaimForOthers`, 1176); every check of a claim passes, with the rewards already admitted in this block treated as paid; at least one reward would be paid. It then records each reward it will pay. The claim handler is split in two, the checks (`planClaim`) and the writes (`applyClaim`); admission runs only the checks.
- **The admitted rewards** are a key set of (type, day, index) in a transient store of the module's own (`transient_distro`), which the Cosmos SDK empties at every commit. The field is unexported; a test reads the source and fails if anything but admission names it. `NewKeeper` takes the transient store as its third argument and stops the node without it.
- **The zero-fee claim's figures** were measured on this repository's app with each item as costly as it allows: a date of its own, 32 proof hashes, signed with each key type, as the sender's first transaction and a later one. Ten items fit under the app's ceilings: 461,460 gas and 12,158 bytes beyond the base, published as 577,000 and 15,232, so a zero-fee claim may declare 657,000 gas and 15,488 bytes. Eleven would not fit. One `MsgClaim` per zero-fee transaction.
- **Network prefixes.** `FirstNetworkPrefix` is 100, and a test holds every prefix of the module under it.
- **This repository's app** defines the license and validator groups on at 66.7% and the other two off, leaves both fee exemptions off, and mounts the transient store. `scripts/testnet.sh` gives its test accounts less (10^24 base units, was 10^26), so the genesis supply is within the schedule.

Retired and not reused: store prefix 22; error codes 1178, 1179, 1180, 1203 and 1204; `GenesisState` fields 22 and 23; `LimitsConfig` field 8; `SupplyConfig` fields 1 and 2; `QueryTotalsResponse` field 6; the messages `MsgHoldWallets` and `MsgReleaseWallets`, the `WalletHold` and `WalletHolds` queries and the `WalletHold` type; the actions `wallet.hold` and `wallet.release`; the reason `claim.wallet_hold`; the events `wallet_held` and `wallet_released`. Error code 1176 is in use again with the meaning it had.

Gas, before and after: a vote 254,183 and 254,189 gas (6,222 bytes both); authorizing an agent 65,018 and 65,030 (161 bytes); revoking 11,682 and 11,688 (158 bytes). The parameters grew by two bytes. The published figures do not change (a vote 318,000 gas and 7,808 bytes). A claim's store gas fell with the hold reads: 23,910 to 22,847 for one item, 74,279 to 69,991 for fifty grouped, 1,270,215 to 1,216,753 for fifty one per message. The tree vectors are unchanged.

Checked on 2026-12-21 by undoing each rule and running the tests, by the reviewer. Eighteen edits, all caught at once: in admission, the recipient check, the refusal of a claim that pays nothing, the recording of the admitted rewards, the check that the value is on, and the admitted rewards counting as paid; the handler reading the admitted rewards (caught by the claim tests and by the test that reads the source); the supply check; the window, its start at the end of the date, its lower bound and its 60-day maximum; an undefined group; weights and a cap on a disabled license group; each direction of the start-up check on the fee exemptions; one `MsgClaim` per zero-fee transaction; and the first network prefix.

Review (2026-12-21) read admission and the split of the claim handler, the keeper build and the transient store, the start-up check, the window at approval and its validation, every read of a voter group, the supply check and the `Totals` query, the wiring helper and this repository's app. It sent back one case to prove and three wordings. The case is the first known limit below; `TestDistroSelfClaimOutOfGasIsFreeKnownLimit` pins it on the real app: a one-item zero-fee claim that declares 100,000 gas is admitted and runs out of gas in two blocks in a row (100,820 and 100,272 gas used), with no fee taken, its sequence used and the reward unpaid, and the same claim then pays with enough gas (108,825 used). Build, vet and tests pass in each Go module of this repository, `go mod tidy` changes nothing, and `x/distro`'s tests pass with the race detector.

Known limits, accepted for now:

- **A zero-fee claim that runs out of gas after admission is free, and can be sent again in the next block.** Admission passes while the reward is unpaid; a sender who declares enough gas for admission and too little for the payment has the claim fail with no fee, and the reward stays unpaid. Each such transaction uses a sequence, takes its block space and up to its declared gas, and blocks only the sender's other zero-fee claims for that reward until the block ends. One per unpaid reward of the sender's per block. Votes and voting-agent changes do not have this: admission counts them against an allowance. The design gives claims none (D-203), so a network should weigh this before it turns `fee_exemptions.self_claims` on. No network does today.
- **A refused zero-fee claim is free work for a node,** in `CheckTx` as often as it is sent: its reads, held to the zero-fee gas limit, and its proof hashes, which are not metered and are held only by the size limit (about 470).
- **The supply check counts every coin of the reward denomination.** If anything else mints it above the schedule, claims fail until the schedule catches up.
- **The figures assume a claim check that reads no state.** A network whose check reads state, whose proofs are deeper or whose ceilings differ measures its own.
- **`AdmitFeeExempt` is exported,** as the fee-exemption package needs. Nothing in this repository calls it but the gate.
- **There is no migration:** no stored record changed shape. A chain that stored wallet holds would need one to delete them; none has run this module with holds outside test networks.
- **A genesis file exported by `v0.4.3-alpha.7` or earlier with `supply`, wallet holds or the old group defaults is refused.**
- **`scripts/testnet.sh` was not run end to end,** and `golangci-lint` was not run.
- **Not run on more than one node.**

### Stage 20 — Revoke all, clear and renounce in Module Access

Section 4.14 lists what changed in the design and what was chosen here. The stage changes the `access` library, `x/distro`, `x/license` and `x/network`.

| | |
|---|---|
| Scope | Decisions D-205, D-206 and D-207 and task T-34: a revoke that removes everything one account holds, a message that clears every grant in a module, and a message by which a holder gives up its own actions |
| Needs | Nothing from a chain's own code. The new messages register through each module's existing codec and services. TSC's repository needs only the new module versions |
| Done when | Each new or changed rule has a test that fails when the rule is undone. Every Go module builds, vets and passes its tests |

As built (2026-12-21):

- **The library.** `ValidateRevokeSelection(pairs, all)` is the one stateless check of what a revoke or renounce removes: a list held to the old list rules, or `all` with an empty list. `Grants.RevokeFrom` reads each named pair and deletes it if held; `Grants.RevokeAll(grantee)` walks that account's own key prefix; `Grants.Clear()` walks the store. The last two collect their keys first and delete afterwards. An account whose text only starts with the grantee's is not in the walk: the key's first part ends with a terminator.
- **The event.** One helper emits `revoke_access` with the pairs removed and emits nothing when there are none. A revoke by list gives them in the order named, a pair named twice once; removing all gives them in key order; a clear gives one event for each account in key order. The event's type, attributes and joining are unchanged.
- **The messages,** the same in each module: `MsgRevokeAccess` gains `bool all = 4`; `MsgClearAccess { owner = 1 }` is signed by the owner; `MsgRenounceAccess { grantee = 1, actions = 2, all = 3 }` is signed by `grantee`. Amino names follow `nodelabs/x/<module>/Msg…`, and the HTTP routes are `/nodelabs/<module>/tx/clear_access` and `/renounce_access`.
- **The handlers** repeat the stateless checks. A revoke checks the owner, the canonical grantee, then the selection. A clear checks the owner and nothing else. A renounce checks the canonical grantee, which is the signer, then the selection; it has no owner check and no field that names another account. `x/network` refuses a scoped pair in a renounce as it does in a revoke.
- **Commands** in each module: `revoke-access [grantee] [action[:scope] ...]` takes `--all` with no pairs, and there are `clear-access` and `renounce-access [action[:scope] ...] [--all]`. The shared parsing is `ParseRevokeSelection` in `access/client/cli`.
- **Nothing mirrors grants** in any module: no index, count, invariant or start-up check needs a grant to exist, and every check reads the grant store when the message runs. `x/license/precompile` reads no grants itself and gets nothing new.
- **No fee exemption, no store change, no migration, no consensus version change.** `x/distro/ERRORS.md` is unchanged.
- **The READMEs** of the three modules describe the three ways to remove grants, who signs each, the event, that grants stay when the owner changes, and that after a clear nobody can send a protected message until the owner grants again.
- **The citation test** of `x/distro` now takes D-205 to D-207 as current decisions.

Checked on 2026-12-21 by undoing each rule and running the tests, by the reviewer. Twenty-one edits, all caught: in the library, the event naming only pairs that were held, no event when nothing was removed, removing all touching only the exact grantee, removing all and clearing deleting what they list, one event for each account on a clear, and the refusal of a list together with `all`; the command's refusal of `--all` with pairs; and in each of the three modules, the owner check on a clear, `all` being acted on, the handler's own selection check, and the canonical grantee on a renounce; in `x/network`, the refusal of a scoped pair. One edit did not compile as first written and was caught in a form that does.

Review (2026-12-21) read the library's three removal paths and the event helper, the selection check, the three handlers and `ValidateBasic` in each module, the codec registration, the command parsing and the READMEs. Nothing was sent back. Build, vet and tests pass in each Go module of this repository and `go mod tidy` changes nothing. TSC's branch builds, vets and passes its tests against this code through a local workspace, with no change of its own.

Known limits, accepted for now:

- **Removing all and clearing hold every key in memory before they delete, and are bounded only by gas.** A module with a very large number of grants needs a large gas limit to clear, or the owner removes accounts one at a time first. Only the owner creates grants.
- **A revoke that removes nothing emits no event.** Before this stage a revoke by list always emitted one, naming the pairs in the message.
- **A revoke by list reads each pair before it deletes it,** so it uses a little more gas than before.
- **A bad revoke list in `x/license` and `x/network` now carries `ErrInvalidRequest`,** not an unregistered error.
- **`x/license` reports a bad renounce signer with `ErrInvalidSigner`,** whose registered text speaks of the governance account. That is the module's existing error for every signer.
- **Renouncing only shortens the time a stolen key can be used** (D-207); it does nothing if the attacker acts first.
- **The modules have no amino JSON tests** for these or their other messages.
- **`golangci-lint` was not run, and the commands were not run against a live node.**

### Stage 21 — Simpler distribution queries, and `ClaimedRewards` in place of `ClaimStatus`

Section 4.15 lists what changed in the design and what was chosen here. The stage changes only `x/distro`.

| | |
|---|---|
| Scope | Task T-35: flat answers from `DistributionType`, `DistributionTypes` and `Distributions`, a ranged read in `Distributions`, and `ClaimedRewards` in place of `ClaimStatus` |
| Needs | A chain's own scripts and tools that read the old answers must change. A chain's Go code changes only if it used the removed query types |
| Done when | The task's cases are tested, each new or changed rule has a test that fails when the rule is undone, and every Go module builds, vets and passes its tests |

As built (2026-12-22):

- **The type queries.** `DistributionTypeInfo { id = 1, last_finalized_day = 2, pause = 3 }`. `QueryDistributionTypeResponse` carries `distribution_type = 2` and `QueryDistributionTypesResponse` carries `distribution_types = 2`; field 1 is reserved in both. A type with no state record gets the day before its first date in code and no pause. `DistributionTypeEntry` is removed.
- **`Distributions`.** `DistributionInfo` holds the record's 18 fields under their numbers and `paused = 19`. `pagedDistributions` reads each type's state record once, then walks the store from (type, `from_day`) to (type, `to_day`) for each type in id order. The page key is the full store key of the next selected distribution, so a page continues across the boundary between two types. It supports `key`, `limit` (default 100), `count_total`, `offset` (not with a key) and `reverse`, and refuses a malformed key and a key of another type when a type is named.
- **`ClaimedRewards`.** `GET /nodelabs/distro/claimed_rewards/{distribution_type}/{day}`; the answer is `status = 1`, `reward_count = 2`, `leaves_claimed = 3`, `bits = 4`. `bits` has `ceil(reward_count / 8)` bytes: reward *i* is bit *i* mod 8, counting from the lowest, of byte *i* / 8. Chunks hold the same positions, so the stored chunks are copied in at `chunk × 32` with zeros where none is stored. `ClaimStatus`, its messages, `LeafClaimStatus` and `MaxClaimStatusIndexes` are removed.
- **What each status gives.** Before approval and after a reset: count 0, no bits. `APPROVED`, and `STALE` after approval: the count and all zeros. `FINALIZED`: the chunks. `CLOSED`: all ones, whether or not its chunks were pruned.
- **Commands.** `claimed-rewards [distribution-type] [day]` replaces `claim-status`; `types.ClaimedIndexes` turns the bits into indexes. The module now has a hand-written query command, which autocli adds its own commands to.
- **The README** describes the new answers and the walk-through for a claimer; the OpenAPI file is regenerated. `ERRORS.md` is unchanged.
- **No store change, no migration, no consensus version change, no message change.**

Checked on 2026-12-22 by undoing each rule and running the tests, by the reviewer. Twenty-three edits. Twenty-two were caught at once: in `Distributions`, the read starting at `from_day` and stopping at `to_day`, a page key never reading before `from_day`, the key as the bound of a reverse page, the types a key has passed being skipped, `paused` worked out from the type, the status filter, the refusal of an offset with a key and of a key of another type, the total given only without a key, the offset, the limit, and a record field left out of the entry; in `ClaimedRewards`, the cleared bits past the reward count, all ones for a closed date, each chunk copied at its own place, chunks read for a finalized date, and the length of the bits; in the type queries, the day before the first date for a type not started, the pause, and the last finalized date; and the bound in `ClaimedIndexes`. One was not caught, a page key followed by extra bytes being refused; a test case was added for it, and the edit now fails that test.

Review (2026-12-22) read the pager and its range, the three handlers, the proto, the command and the README. Nothing was sent back. Build, vet and tests pass in each Go module of this repository and `go mod tidy` changes nothing.

Known limits, accepted for now:

- **`ClaimedRewards` has no cap.** Its answer is `reward_count / 8` bytes and a finalized date's read is `reward_count / 256` chunks. The reward count is bounded only by the approved summary: at most 2 to the power of `limits.max_proof_depth`, which is 512 MiB of bits at the default depth of 32. Reaching that needs the voter groups to approve such a summary; a date of 50,000 rewards answers in about 6 KB. A node can bound query work with its query gas limit. A point for the design.
- **`Distributions` paging changed where a status or a date filter is given:** `offset` and `count_total` now count selected distributions, and a page key from a node of the older code is refused when a type is named.
- **A status filter still reads every date in the range,** because there is no status index (D-125). With `count_total` the whole range is read.
- **`DistributionInfo` repeats the record's fields.** A field added to the record must be added to it; a test that sets every field of the record fails if one is missed.
- **Clients of the old answers break:** the type queries' `entries`, `entry`, `start_day`, `end_day` and state fields, and `claim_status`. A type's dates come from `Algorithms`.
- **`golangci-lint` was not run, and the queries were not run against a live node before the release.**

### Stage 22 — Prometheus metrics

Section 4.16 gives where the stage comes from, its rules and what was chosen. The stage changes `x/distro`, `x/license`, `x/network` and `feeexempt`.

| | |
|---|---|
| Scope | Metrics recorded through the Cosmos SDK's telemetry package in the three modules and the fee-exemption gate, a Metrics section in each README, and tests |
| Needs | Nothing from a chain's code. A node operator turns the metrics on in `app.toml`. A chain's own modules record their own metrics if it wants them |
| Done when | Every metric and label has a test that fails when it is undone, each README's list is checked against the code and against the SDK's Prometheus output, a chain run with metrics on gives the same blocks as one with them off, and every Go module builds, vets and passes its tests |

As built (2026-12-22):

- **One file per module holds the names, the labels and the recording:** `x/distro/keeper/metrics.go`, `x/license/keeper/metrics.go`, `x/network/keeper/metrics.go` and `feeexempt/ante/metrics.go`. Every function in them returns at once when the context is not in block execution; the SDK's telemetry calls return at once when telemetry is off.
- **Message handlers** have named results and one deferred call that records the name, the result and the time taken. The counts of what a message did (votes, claims, rulings) sit just before its successful return.
- **The block step** times itself as the SDK's modules do (`begin_blocker` with `module="distro"`), sets the gauges for every type from the state it has already read, and counts what it did. The tally keeps the summary check's reasons in memory so they can be counted; nothing stored changes.
- **The gate** wraps each refusal in one function that counts it and returns the same context and error, and counts the admitted messages just before it hands on.
- **Names as Prometheus shows them** are `distro_...`, `license_...`, `network_...` and `feeexempt_...`. Counters have no `_total` ending; the SDK's sink does not add one.
- **The READMEs** of the four packages have a Metrics section: how to turn them on, what they are and are not, and the list.
- **No store change, no migration, no consensus version change, no message, query, event or error change.**

Tested by:

- **A test for every metric and label,** on the module's own scenarios run in block execution, checking exact values.
- **A run of the test app twice, in two processes,** once with telemetry off and once on: 27 blocks with votes, a tally and claims give the same result hash for every block.
- **The README lists checked against the code,** in each package: the names in the table equal the constants, and every series a test records has a row with the same type and label keys.
- **The SDK's Prometheus output checked in a child process,** in each package: names, types and label keys as the README gives them.

Checked on 2026-12-22 by undoing each rule and running the tests. The reviewer's first run made 57 edits: 24 were caught, 3 did not compile and 30 were not caught, most of them counts in handlers that the first tests did not reach, and the `panic` result in three modules. The builder added a test for each. The second run made 69 edits: the 57 again, with the three corrected and one rewritten for the branch removed below, 7 more on values and labels and 5 that change a README row. All 69 are caught, and the reviewer ran them again with the same result. The files that are not tests were the same before and after the run.

One thing changed in code that is not a test because of this work: the gate's mode label had a branch for a `CheckTx` context that is marked as a recheck. The SDK marks a recheck only by a call that also sets the recheck mode, so the branch could never run. It was removed.

Review (2026-12-22) read the four metrics files, every changed handler, the block step and the gate, and the tests. It checked that each label's value comes from a fixed set: claim reasons from the network's listed reasons, summary reasons from its listed set, the gate's message types only from routed fee-exempt types. Nothing else was sent back. Build, vet and tests pass in each Go module of this repository and `go mod tidy` changes nothing.

Known limits, accepted for now:

- **A message counted `ok` can still be undone.** When a later message of the same transaction fails, the transaction is reverted and the count stays.
- **With optimistic execution on, a block that is executed and then thrown away is counted as well.**
- **Counts start from zero when a node restarts,** and a series not updated for the retention time set in `app.toml` leaves the output until it is next updated.
- **`global-labels` in `app.toml` are not added to the `_msg_duration` timings,** which are recorded directly through go-metrics as the SDK's own are.
- **The fee-exempt message type is a label.** Its values are the chain's listed fee-exempt types, a short fixed list.
- **License and node type IDs are labels.** They are created by the module's owner or its grantees, not by users, so their number is small; a chain that creates many should know each makes a series.
- **Not in the design.** Nothing in AppStudio records this stage.
- **`golangci-lint` was not run, and no running node's `/metrics` endpoint was read before the stage was committed.**

### Stage 23 — Names, removals, challenges and the vote rule

Section 4.17 gives where the stage comes from and what was chosen. The stage changes `x/distro`, with this repository's app, its test helpers and `scripts/testnet.sh` following.

| | |
|---|---|
| Scope | Tasks T-42, T-45, T-65, T-79, T-80, T-81, T-82, T-84, T-88, T-90 and T-91 of the design read on 2026-12-28 |
| Needs | Nothing from another module. A chain that uses the module changes its own code for the renamed and removed names (list below) |
| Done when | Each task's "Done when" is covered apart from migrations, every rule added or changed has a test that fails when it is undone, and every Go module builds, vets and passes its tests |

As built (2026-12-28):

- **The distribution type's record (T-45)** is `DistributionType`, with `id`, in the collection `DistributionTypes`, at the same storage prefix and field numbers. The older message of that name and `start_day` are gone. A type's first and last dates come only from the algorithms in code. Genesis compares `last_finalized_day` with the first date in code for a type with no distributions. The record keeps its two pruning fields until stage 25.
- **`tree_format` (T-79)** replaces `tree_format_version` in the summary, at field number 9. The test vectors' key is renamed, and every leaf, root and proof is unchanged.
- **The challenge record (T-80)** has `id`, its `evidence` declared last, and `ChallengeEvidence` entries with `uri`.
- **Trusted operators (T-84)** replace trusted members in the messages, their amino names, the collection, genesis, the query and its path, the events, the configuration (`voting.groups.trusted_operator`), the Go names and the CLI. The actions and the storage prefix are unchanged.
- **The round record (T-42)** no longer has `reset_by`, `reset_reason` or `approved_tally`, and `MsgResetDistribution` has no `reason`. The trusted operators at an approval, and which of them voted for the root, are in the approval event only.
- **The vote limit raise (T-88)** is removed: the action, the record and the genesis list, whose field is reserved.
- **No scopes (T-90).** Every action is checked with an empty scope and covers every distribution type. A grant, a revoke or a renounce that gives a scope fails with `ErrInvalidScope`, and genesis refuses a grant with one. Revoking everything still removes a grant an earlier build stored with a scope. `Scoped` is gone from `NetworkAction`, and `HasAction` and `RequireAction` take no scope.
- **Unset times (T-91)** are optional in the proto and `*time.Time` in Go: nothing is stored and a query returns null. Genesis and the invariants refuse a zero time in one of these fields. A block step that finds a time missing where the status needs one emits `record_mismatch` naming the field and leaves the date as it is.
- **A ruling's explanation (T-81)** is optional: `resolution_summary` and `resolution_uri` on the three ruling messages and on the record, with the new `ErrInvalidResolution` (1209). `resolved_by` is gone. The record holds `slashed_amount`, the coin the ruling moved, which is 0 of the bond's coin for an upheld challenge or a ruling with no slash and unset until the ruling.
- **Challenge support (T-82)** is a `ChallengeSupporter` record with no weights. Any account can support an open challenge, filing records the challenger's support in the same step, and the new `MsgWithdrawChallengeSupport` deletes an account's support while the challenge is open, without touching the challenge or its bond. `ErrNoVotingWeight` is removed and its code 1155 is not reused; `ErrNotSupporter` (1210) is new. Until stage 26 the `Challenge` and `Challenges` queries still return totals, worked out from current weights.
- **The vote rule (T-65, D-221).** The tally counts every vote of the current round with the operator's weight at that tally, whatever happened since to the agent that sent it or to its node. The check of each vote's agent and node is removed, with the `Vote` query's `counts`, the tally's `votes_skipped` and the event attribute of that name. A vote for the root the operator already holds always fails with `ErrDuplicateVote`. The checks when a vote is sent are unchanged. This reverses the rule of 2026-12-04 (section 4.17).
- **No migration, no consensus version change, no new dependency.**

The fee-exempt figures moved, because they are measured:

| | Was | Now |
|---|---|---|
| Vote, measured | 254,189 gas | 255,641 gas |
| Vote, published limit | 318,000 gas | 320,000 gas (one zero-fee vote with the base: 400,000) |
| Self-claim, measured | 461,460 gas, 12,158 bytes, 10 items | 473,606 gas, 13,366 bytes, 11 items |
| Self-claim, published limit | 577,000 gas, 15,232 bytes | 593,000 gas, 16,768 bytes |

The vote's costliest case is now a second agent of the operator replacing the standing vote with another root after the first agent's node was deactivated. That case was possible before and was not the one measured; the old figure was 0.6% under it, inside the headroom. A self-claim item costs less now, since the records it reads are smaller, so one more item fits under the app's ceiling. TSC's design document gives the vote figures as 318,000 and 398,000; it has to follow, at the owner's word.

What another chain's code changes to take this version: the trusted operator names (messages, the `operators` field, the voter group in its coded configuration, the CLI commands its scripts use); `DistributionType` for `DistributionTypeState`; `TreeFormat` for `TreeFormatVersion` in any summary it builds; no `Scoped` on its own actions and no scope argument to `HasAction` and `RequireAction`; no scope in any grant it makes or carries in genesis; no `reason` on a reset; `*time.Time` for the optional times; the renamed challenge fields and events; and the fee figures above in its own tests.

Tested by 28 new test functions and many new cases in existing ones. Twelve were removed or renamed with what they tested.

Checked on 2026-12-28 by undoing each rule and running the tests: 29 rules, in the challenge messages, the ruling, the genesis checks on a resolved challenge, the optional times, the scope refusals, the duplicate vote and the first-date check. 28 were caught. One was not: a reject, a close or an extension on an `APPROVED` date with no `challenge_period_end_time` is refused with `ErrRecordMismatch`, and no test reached it. Writing that test showed the refusal came after the ruling had paid out the bond. A transaction's revert would have undone the payment, so no coin was at risk on a chain, but the handler's own rule is that every check comes before a coin moves. The check was moved in front of the payment, and the test now shows that a refused reject or close moves no coin and changes no record, that an extension is refused, and that an uphold, which sets no time, still works. Undoing either copy of the check fails the test.

Review (2026-12-28) read the challenge messages and helpers, the tally, the vote check, the block step, the access changes, the time helpers and the genesis checks on challenges, and compared the test vectors before and after: only the key's name differs.

Left for later stages, by design: the tally record's shape (stage 24), the type record's pruning fields (stage 25), and the shape of the `Challenge`, `Challenges`, `ChallengeSupporters`, `Vote` and `Actions` answers (stage 26). Until stage 26 the `Challenge` and `Challenges` queries add up every supporter's current weights, and a challenge can have any number of supporters, so those two queries can be slow on a challenge with very many; stage 26 moves the totals to a query that is off unless a node's operator turns it on.

A block step that finds a required time missing emits `record_mismatch` in every block until the record is repaired; stage 24 builds the design's rule for that event.

### Stage 24 — The distribution's records, the tally record and the checks between records

Section 4.17 gives where the stage comes from and what was chosen. The stage changes `x/distro`.

| | |
|---|---|
| Scope | Tasks T-39, T-40, T-41, T-43, T-72 and T-73 of the design read on 2026-12-28 |
| Needs | Nothing from another module |
| Done when | Each task's "Done when" is covered apart from migrations, every rule added or changed has a test that fails when it is undone, and every Go module builds, vets and passes its tests |

As built (2026-12-28):

- **The approved root on the distribution (T-40).** `Distribution` has a new `root`, and its `summary` is optional. Approval copies `root`, `summary_root`, `rewards_root` and the summary from the approved root's `VotedRoots` record, after checking that record against its key and that its two halves give its root. A distribution has none of the four before approval. An upheld challenge clears all four on every date it makes stale, and a reset clears them too; the round record keeps its `approved_root`. Everything that reads the summary treats a missing one as no summary and never panics.
- **One check of the approved root (T-41),** `ApprovedRootMismatch`: the stored root is the round's `approved_root`; the two halves join to it; and the summary equals the approved root's voted summary, field by field. Finalization runs it and blocks the date with `approved_root_mismatch`. A claim runs it once per distribution in the message, before any coin moves, and fails with `ErrApprovedRootMismatch`; before that, a finalized date with a root or its summary missing fails with `ErrRecordMismatch`.
- **The tally record (T-43)** is `Tally`, in the collection `Tallies`: the voter groups' thresholds and eligible weights at that tally (a disabled group unset), whether a root was approved, the approved or the blocked root, and every reason the blocked root was refused, where the code stopped at the first before. `RootTally` has `vote_count`, `validator_weight`, `stakeholder_weight` and `trusted_operator_weight`; a root with no weight in any enabled group is not stored. The `tally_run` event gives the approved root, the blocked root and the reasons. The new `Tally` query returns one round's tally, and `RootTallies` returns entries without the repeated type, date and round.
- **The open challenge count (T-39)** is `open_challenge_count`. When it is 0 and every other check passes, finalization reads the date's challenges, and one that is open or under review blocks it with `open_challenge_mismatch`.
- **Times at approval (T-72).** Approval applies `min_challenge_period_end_time` and then clears it, and clears `next_tally_time`. A date made stale has no `next_tally_time`. Genesis holds both rules: `next_tally_time` is set exactly while `VOTING`, and the least end only while `VOTING` or `STALE`.
- **Records agree with the status (T-73).** `IsFinalized` reads the status only. Before a date is created, opened, tallied, finalized, made stale or reset, one check looks for what only finalizing writes on a date that is not finalized: a `finalized_height`, or a date on or before its type's `last_finalized_day`. A block step that finds it skips the date and emits `record_mismatch`, or blocks the finalization once with the reason `record_mismatch`; it never stops the chain. An uphold and a reset fail with `ErrRecordMismatch` before anything changes, and an uphold checks every date it would make stale. Opening a round never overwrites a round record that already exists.
- **No migration, no consensus version change, no new dependency.**

Choices made in building it:

- A tally held back by a record fault emits `record_mismatch` in each block while the tally is due. The design says "once" only for a blocked finalization.
- The summary check runs even when the root is over its allocation, since every check now runs; it does not run when the algorithm does not match.
- The reason `claims_already_recorded` is named but nothing raises it yet: the claims record is stage 25.
- The read of a date's challenges at finalization has no count limit. It runs when every other check passes, and each challenge cost its filer a bond.
- A date that `last_finalized_day` has been moved past is never reached by the block's walk, which starts after that day, so no event is emitted for it. The audit of stage 25 reports it.

The fee-exempt figures, measured again: a vote is unchanged at 320,000 gas. A claim now reads the approved root's voted record, so a self-claim item costs more and 10 items fit under the app's ceiling, as before stage 23: 603,000 gas and 15,232 bytes.

What another chain's code changes to take this version: `Tally` and `Tallies` for `TallyRecord` and `TallyRecords`; the renamed `RootTally` fields; `Distribution.Summary` as a pointer and the new `Root`; `OpenChallengeCount`; the `RootTallyItem` entries; and the changed `tally_run` attributes.

Tested by 14 new test functions and about 55 new cases in existing ones.

Checked on 2026-12-28 by undoing each rule and running the tests: 36 rules, in the tally's decision, the copy at approval, the clearing when stale and at a reset, the checks of the records before each step, the shared check of the approved root, the claim, and genesis. The first run caught 32. Four had no test: nothing approved under invalid voter group settings, the voted root's record matching its key in the shared check, a claim on a finalized date with one root missing, and a reset clearing the four approval fields. A test was added for each, with no change to the code, and all 36 are caught.

The first of those four can't happen on a chain built the normal way: the voter groups come only from the coded configuration, and the keeper refuses to start with settings that break the rule. The tally's own refusal is a second line, kept in case that check is ever loosened, and its test sets the settings through a test-only hook.

Review (2026-12-28) read the tally's decision, the block step, the claim's checks, the shared check, and the stale and reset paths.

### Stage 25 — Claims, closing, pruning and the audit

Section 4.17 gives where the stage comes from and what was chosen. The stage changes `x/distro` and the order of this repository's app's end-of-block steps.

| | |
|---|---|
| Scope | Tasks T-44, T-60, T-69, T-70, T-71 and T-74 of the design read on 2026-12-28. Their text was the same on 2026-12-29 apart from cross-references |
| Needs | Each app lists the module in its `EndBlock` order, after the Governance Module |
| Done when | Each task's "Done when" is covered apart from migrations, every rule added or changed has a test that fails when it is undone, and every Go module builds, vets and passes its tests |

As built (2026-12-29):

- **A claims record for each finalized distribution (T-69, T-44, D-222).** `DistributionClaims`, by type and date, holds `claimed_reward_count` and `claimed_reward_total`, the new names for `leaves_claimed` and `amount_claimed`, which leave `Distribution` with their field numbers reserved. Finalizing creates the record with nothing claimed, as its last check: a date that already has a claims record or any claim chunk is not finalized, and is blocked with `claims_already_recorded`. A claim reads the distribution and never writes it: it writes only the claims record and the claim chunks. A finalized distribution with no claims record, or one stored under another key, fails a claim and the `Distribution`, `Distributions` and `ClaimedRewards` queries with `ErrRecordMismatch`; it is never read as nothing claimed, and nothing creates the record again. A date that is not finalized and has a claims record is not opened or tallied. Genesis exports and imports the records and checks that exactly the finalized distributions have one.
- **Closing at the end of the block (T-71).** The claim that pays a distribution's last reward adds it to `DistributionsToClose`, in the transient store. The module's new `EndBlock` takes each one and makes six checks: it is `FINALIZED` and is the record of its key; it has a claims record of its key; it matches its approved root; the claimed count is the number of rewards; its claim chunks have exactly one bit set for each reward, with no faulty chunk; and the claimed total is the summary's total. If all hold it becomes `CLOSED`, joins `ClaimChunksToPrune` if it has chunks, and `distribution_closed` is emitted. If any fails it stays `FINALIZED` with its chunks, `closing_blocked` gives every reason, and it is not tried again: the chain never stops and no claim is undone. A date with no rewards goes through the same step when it is finalized. `Keeper.CloseDistribution` runs the step for one distribution, for an upgrade after a repair. A `FINALIZED` distribution may now have every reward claimed; a claim on it finds each reward already paid. `types.ValidateEndBlockerOrder` checks an app's order, and this repository's app lists the module last and does not start if the check fails.
- **Pruning settings (T-60).** The coded configuration has a `pruning` group: `votes`, `vote_counters` and `claim_chunks`, all off by default, `interval` (10 blocks, 1 to 1,000) and `max_records_per_block` (500, 1 to 10,000), the last two checked at start-up only when a kind is on. `performance` keeps only `max_finalizations_per_block`. Pruning runs only in blocks whose height is a multiple of the interval, and reads nothing in other blocks. It finds a type's oldest votes and counters from the type's first key, reads only keys, and deletes at most the limit across all kinds. `votes_pruned_day` and `closed_days_to_prune` leave the type's record. `ClosedDaysToPrune` is renamed `ClaimChunksToPrune`; a date joins it when it closes with chunks, whatever the settings, so turning chunk pruning on later covers dates closed before.
- **A pruning record for each distribution (T-70).** `DistributionPruning` has a progress for each kind, unset until pruning of that kind starts: `started_height`, written in the block of the first delete and before it, and `finished_height`, written when none is left. `Votes` and `Vote` fail with the new `ErrRecordsPruned` (code 1211, `NotFound`) once vote pruning of the date has started, and `VoteAllowance` once counter pruning has. A finalized date that pruning has not reached still answers. `ClaimedRewards` reads the stored chunks for a closed date too, and gives no bits once chunk pruning has started. Genesis exports and imports the records and checks each against what is left.
- **The audit (T-74).** `Keeper.Audit` checks every invariant of the Technical reference's section 13 over everything stored and returns each problem with its code, sorted so every node gives the same list. `UpgradeAudit` turns a non-empty list into `ErrRecordMismatch`, with the count and the first ten. `ReplaceEarlierModule` runs it on its cached copy as its last step and writes nothing if it finds a problem. A distribution whose closing was blocked is not a problem by itself; one with every reward claimed whose checks all pass now is reported as `closing_missed`. `CheckInvariants` is the audit plus validation of the exported state as genesis.
- **No migration, no consensus version change, no new dependency.**

Choices made in building it:

- The audit does not validate the state as genesis. Between an upgrade's handler and the next block the state can rightly fail genesis validation, as when a backfilling upgrade leaves its dates to the first block.
- Pruning takes each type in ID order, its votes and then its counters, oldest date first, then `ClaimChunksToPrune` with what is left of the limit. A block checks at most `max_records_per_block` dates of that list, so dates that can never be pruned can't make the walk unbounded.
- A date in `ClaimChunksToPrune` that fails the check before pruning leaves the list with `claim_chunks_kept` and is not tried again.
- `closing_blocked` and `claim_chunks_kept` name the key the module was working on, not the fields of the record stored under it, which differ when a record sits under another date's key.
- A branch of the pruner for a date with chunk pruning started, not finished and no chunk left was removed after review: the block that deletes a date's last chunk always finishes it, and genesis refuses that state.
- Keys from the collections library hold pointers, so they can't be map keys or be compared with `==`. The audit and the pruner use plain structs for that. The builder found and fixed wrong results from it before the stage was reviewed.

The fee-exempt figures, measured again: a vote is unchanged at 320,000 gas. A claim no longer writes the distribution, so a self-claim item costs less and 12 items fit under the app's ceiling: 620,000 gas and 18,240 bytes (603,000 and 15,232 for 10 items before).

Measured (T-60, T-74), on the test store:

- A pruning block with nothing to prune takes about 28 µs; one that deletes 500 records about 0.9 ms; a pruning block after 100,000 records are gone about 68 µs.
- The audit over one type with 20 votes, 20 counters and 20 claim chunks a date reads 28,545 keys for 365 dates and 57,197 for 730, and takes 27 ms and 54 ms on a committed store. It has no walk inside a walk: its work grows in line with the state. On a store that was never committed the same runs take 0.57 s and 3.1 s, because that store sorts all its unsaved keys for every new iterator; a real chain's upgrade runs on committed state.

What another chain's code changes to take this version: the module in the app's `EndBlock` order after the Governance Module (`ValidateEndBlockerOrder`); the transient store key mounted, as before; `Pruning` in place of `Performance.PruneClaimChunks` and `Performance.MaxPrunePerBlock`, with every kind off unless set; `ClaimChunksToPrune` for `ClosedDaysToPrune`; the claimed count and total read from the claims record; `UpgradeAudit` called at the very end of its upgrade handler if it changes the module's state after `ReplaceEarlierModule`; and the self-claim figures in its tests.

Tested by 30 new test functions, and new cases in existing ones, including one in the app where a real governance proposal pays a distribution's last reward and the distribution closes at the end of that block.

Checked on 2026-12-29 by undoing each rule and running the tests: 59 rules, in the closing checks, the claim's checks and writes, finalization, the pruner and its switches, the rule for which chunks may be pruned, the end-of-block order, genesis validation of the claims and pruning records, the queries after pruning, the audit, and the audit inside `ReplaceEarlierModule`. The first run caught 41. Sixteen had no test, and two of the edits did not compile. Of the sixteen, fifteen got a test with no change to the code: five details of the closing checks (a record of another date under the key, a claims record of another key, a bit at or past the last reward, a chunk past the last reward's, a chunk stored under another chunk's fields), a claim that pays nothing on a count above the number of rewards, a record of another key in the check before pruning, claim chunks staying when only votes or counters are pruned, the two rules on a pruning progress's heights, four audit checks, and the audit inside the replacing upgrade. The sixteenth was the unreachable branch above, which was removed. The two edits that did not compile were made again in a form that does, and existing tests caught both. A second run of all 58 that remain catches every one.

The gap that mattered most was the switch for claim chunks: with it off and another kind on, nothing checked that a closed date's chunks stay. The code was right; the test is there now.

Review (2026-12-29) read the closing step, the claim's checks and writes, finalization, the pruner, the audit, the queries' pruning checks and genesis validation of the claims and pruning records.

Two points for the design, not recorded in AppStudio: an app with another module that runs messages at the end of a block after this one would leave a fully claimed distribution `FINALIZED`, which the audit then reports as `closing_missed` and which stops a later upgrade until its handler closes it; and `ClaimChunksToPrune` grows by one key for each closed date while chunk pruning is off.

### Stage 26 — Query shapes, candidate roots and dates as text

Section 4.18 gives where the stage comes from. The stage changes `x/distro`'s queries, the names of some message and event fields, and how a network gives its tree formats. Nothing stored changes its bytes, apart from the name of one genesis field.

| | |
|---|---|
| Scope | Tasks T-46 to T-59, T-61 to T-63, T-66 to T-68, T-85 to T-87, T-89, T-100 and T-101 of the design read on 2026-12-29 (the copy of about 18:05 UTC, in which the Query, Message and Event references describe the module after every task) |
| Needs | Nothing outside the module |
| Done when | Each task's "Done when" is covered, every rule added or changed has a test that fails when it is undone, the query service matches the Query reference query by query apart from the four queries of stage 27, and every Go module builds, vets and passes its tests |

As built (2026-12-29):

- **`VotedRoots` is `CandidateRoots` (T-100).** The record, the collection (still store prefix 11), the query, the genesis field (`candidate_roots`, still field 12), the record name in a `record_mismatch` and the tally's reason `candidate_root_mismatch`.
- **A date is `YYYY-MM-DD` text everywhere outside storage (T-101).** `day` is `date` in `MsgVote`, `MsgFileChallenge`, `MsgExtendChallengePeriod`, `MsgResetDistribution`, a claim item and a claim result, with the same field numbers, so a signed message's bytes don't change and its JSON does. Event attributes are `date`, `start_date`, `end_date` and `previous_start_date`. Every query takes and returns dates as text. Stored records, store keys, leaves and genesis keep the Unix day number. A stored record with a date is returned as its `…View` model, built only in `types/views.go`: the record's fields in its order with the dates turned to text. A pause of every date, stored as day 0, is returned with a null `from_date`, never `1970-01-01`. A test walks every field of the message and query files and every event attribute and fails for a name that is `day` or ends in `_day`; its only exceptions are the pause and resume messages' `effective_day` and their two event attributes, which stage 30 renames (T-135), and `allocation_for_day`, which is an amount.
- **Distributions (T-46 to T-51).** `Distributions` and `Distribution` return `DistributionView`. `Distributions` takes several statuses and fails for an unknown type, a status that isn't one, and a range that ends before it starts. `UnfinalizedDistributions` is one flat list by type then date, with `root` while a date is approved and the height and time its current round opened, and fails for an unknown type. `DistributionRounds` moved under the distribution's path and `DistributionRound` is new. `Snapshots` reads only its range. `ClaimedRewards` moved under the distribution's path, with null `bits` before approval.
- **Algorithms and tree formats (T-52 to T-55, T-61).** `Algorithms` and `Algorithm` return the algorithm itself. `ActiveAlgorithm`, `RewardTypes`, `RewardType` and `AlgorithmsInUse` are removed. A network gives its SDK Tree Format versions as a list, `types.TreeFormats`, each entry a `TreeFormat` with `number` and `effective_day`: the keeper checks it when it is built (at least one, each at least 1, effective days strictly increasing) and keeps its own copy. The `TreeFormats` interface, `TreeFormatSchedule` and `OneTreeFormat` are gone. The `TreeFormats` query returns the list; `TreeFormatVersion` and `TreeFormatVersionsInUse` are removed. The test helper fails for a version the code doesn't support and for a type that starts before the first version.
- **Votes and tallies (T-56, T-57, T-67, T-68).** `Votes`, `Vote`, `CandidateRoots`, `Tally` and `RootTallies` take the round in the path: round 0 is refused, and a round that hasn't opened is `NotFound`. The lists give the type, date and round once and then items. `Vote` returns only the vote. `Votes` takes no filters. `VoteAllowance` moved under the distribution's path, returns the agent's operator, and fails when the agent can't vote on the date: not a voting agent, its node isn't active, or the date isn't `VOTING`.
- **Voting agents and trusted operators (T-62, T-63, T-66, T-85).** `VotingAgent`, `Vote`, `VoteAllowance` and `GranteeGrants` check the address first. `VotingAgents` and `TrustedOperators` return the whole list with no pages. `AgentChanges` is removed.
- **Challenges (T-58).** `Challenges` and `Challenge` return `ChallengeView` with no support totals; `Challenges` takes several statuses. `ChallengeSupporters` gives the challenge's type, date, round and ID once and then items. The keeper's supporter weight helpers stay, with no caller until stage 27's `ChallengeSupport`.
- **Supply (T-59, T-86).** `Totals` returns `start_date`, `through_date`, `minted_total`, `finalized_total`, `mint_limit`, `supply`, `supply_limit` and `max_supply`, which is null with no maximum. `Allocations` for a date replaces `Limits`: the date's algorithm, the most every type together can pay, and each type's allocation. It fails whole if a limit rule fails.
- **Access (T-87, T-89).** `Actions` is one list of `Action`, with `id` and a null `scope_type`, the module's own actions first. `GranteeGrants` is at `/grants/{grantee}`. `GrantsByScope` and `Can` are removed.
- **CLI and README.** Every query has a command, with the round as an argument after the date and `--status` taken several times by short name. The README's list of queries is rewritten.
- **No migration, no consensus version change, no new dependency.** The OpenAPI file is not regenerated: stage 27 does it once.

Choices made in building it:

- **The reference documents run ahead of this stage.** They show the module after stages 28 to 31. A view follows today's stored record, so `DistributionView` still has `min_challenge_period_end_time`, a pause still has `reason`, a challenge has no top-level `summary`, and `Config` shows today's limits. The stage that changes a record changes its view with it.
- **`DistributionView` follows the Query reference's field order,** which differs from the record's: `paused`, `open_challenge_count` and `finalization_blocked` come early and the claimed count and total last. Its test compares the fields without their order. Every other view keeps the record's order.
- **A null value is a `google.protobuf.StringValue`,** which is `null` over REST when unset: a pause's `from_date`, an action's `scope_type`.
- **A response field that changed type has a new number,** and the old number and name are reserved.
- **`VoteAllowance` has no pruning check.** It answers only while a date is `VOTING`, and counters are pruned only after finalization.
- **`record_mismatch` events name a stored field as `day`,** because they name the stored record's field.
- **The test helper takes the tree formats as an argument,** `CheckNetwork(network, written, rules, check, formats, schedule, genesis)`.

The fee-exempt figures did not move: renaming a field doesn't change a transaction's bytes. A vote is 320,000 gas and 7,808 bytes, a self-claim of 12 items 620,000 gas and 18,240 bytes.

What another chain's code changes to take this version: its tree formats as a `types.TreeFormats` list that starts on the first date the module handles; the new argument of `networktest.CheckNetwork`; `date` in place of `day` in the JSON of the four messages and of claim items, and in any signed-JSON or typed-data fixture; the new names of the events' date attributes; and any use of a removed or moved query. `VoteAllowance` now fails for a date that isn't `VOTING`.

Checked on 2026-12-29: every Go module builds, vets, passes its tests and is tidy (31 steps, twice: on the built tree and after the fix round). 72 rules were undone one at a time. 57 were caught by a test at once. A fix round added tests for the rest: a reverse page of `Snapshots` and its page key, a page key with extra bytes in `Snapshots` and `UnfinalizedDistributions`, `CandidateRoots` and `RootTallies` of a second round, the round `ChallengeSupporters` names, `GranteeGrants` pinned to `ErrInvalidAddress`, and one test that fills every field of every stored record and checks each view and item constructor copies it. After it every rule is caught but one, which no test can catch: `UnfinalizedDistributions` gives `root` only while a date is approved, and no unfinalized date in another status can hold a root, since it is set only at approval and cleared when a date goes stale or is reset. No production code changed in the fix round apart from two comments in the message file. 25 test functions are new and nine were removed with what they tested.

Review (2026-12-29) read the message handlers' and block steps' changes with the rename filtered out, the tree format list and its checks, every query, the view constructors and the two descriptor tests, and compared each query's path, request fields and response fields with the Query reference by script: all 32 match, apart from the three fields later stages change.

### Stage 27 — Page limits, the new queries and node options

Section 4.18 gives where the stage comes from. The stage changes only the query service of `x/distro`, this repository's app and its `app.toml`. No message, block step or stored record changes.

| | |
|---|---|
| Scope | Tasks T-75, T-76, T-77, T-78 and T-83 of the design read on 2026-12-29 |
| Needs | Each app reads the node's options from its app options and gives them to the keeper |
| Done when | Each task's "Done when" is covered, every rule added has a test that fails when it is undone, the query service is exactly the Query reference's 36 queries, and every Go module builds, vets and passes its tests |

As built (2026-12-29):

- **A largest page for every paged query (T-76).** One check, `Querier.page`, made first by each of the ten paged queries, the two grant queries included, before anything is read. A limit above the node's `distro.queries.max-page-size` fails with the new `ErrPageTooLarge` (code 1213), which gives the maximum; an answer is never cut short instead. A request with no limit gets 100 entries, and a list is counted only when the request sets `count_total`. A test built from the service's descriptor fails if a paged query is added without the check. The shared access package is unchanged.
- **Node options (T-76, T-75).** `distro.queries.max-page-size` (1,000, at least 100), `distro.queries.audit`, `distro.queries.tally-preview` and `distro.queries.challenge-support`, the last three off by default. `types.ReadQueryOptions` reads them from the app options, `Keeper.SetQueryOptions` receives them, and a value the module refuses stops the node at start with the reason. This repository's app adds the section to the `app.toml` that `nodelabsd init` writes. Only the query service reads them: a test runs the same blocks, messages and queries on two keepers, one with every option at its default and one with every option changed, and their stores and events are equal.
- **`VoteSummary` (T-78).** Each root of a round with how many operators voted for it and which, by count, highest first, then by root. It has no pages and no switch, and fails like `Votes` for a round not opened or votes pruned.
- **`TallyPreview` (T-77).** What the tally of a `VOTING` distribution would find now: the tally's own calculation, on a copy of the state that is thrown away, with its own event manager and in simulation mode, so nothing is written, emitted or counted by a metric. Off by default.
- **`ChallengeSupport` (T-83).** The weight a challenge's supporters have now in each enabled voter group, with the count of supporters that have any, until the challenge is resolved. It uses the keeper's supporter weight helpers. Off by default.
- **`Audit` (T-75).** Runs the audit of stage 25 on the node's state and returns the height, the count of problems and the first 100. `AuditProblem` is now a generated message. Off by default.
- **A query that is off fails with the new `ErrQueryDisabled`** (code 1212) before any read, and names the option that turns it on.
- **The four queries stop when the caller gives up or the node's query gas limit is reached, and then fail.** The SDK gives each query a gas meter with the node's `query-gas-limit`, and every store read uses it. The four run with a meter that first checks the caller's context at each read. A stopped run gives the gRPC status `Canceled` or `DeadlineExceeded`, running out of gas gives `ErrOutOfGas`, and neither returns a partial answer.
- **The OpenAPI file is regenerated.** Its 36 `GET` paths for this module are the Query reference's. No other module's paths changed.
- **No migration, no consensus version change, no new dependency.**

Choices made in building it:

- **The page check comes before request validation** in each paged query, and the switch comes before everything in the three queries that have one.
- **Both new errors have the gRPC code `Unknown`,** like the module's other input errors. The design gives no code.
- **`supporter_count` counts only supporters with weight in an enabled group,** as the Query reference defines it.
- **A depinject app calls `SetQueryOptions` itself:** the module's depinject inputs are unchanged.
- **The test that `nodelabsd init` writes the section is in `config/`,** because the repository's `.gitignore` pattern `nodelabsd` hides new files under `cmd/nodelabsd/`.

What another chain's code changes to take this version: read the options with `distrotypes.ReadQueryOptions(appOpts)` and give them to `DistroKeeper.SetQueryOptions` after the keeper is built, stopping the node on an error; add `distrotypes.QueryOptionsTemplate` and `distrotypes.AppConfig` to its app configuration so `init` writes the section. Without the call a node runs with the defaults. Clients: no total without `count_total`, and a limit above the maximum fails.

Checked on 2026-12-29: every Go module builds, vets, passes its tests and is tidy (31 steps, twice: on the built tree and after the fix round). 54 rules were undone one at a time. 46 were caught by a test at once. A fix round added tests for four more: a preview run in a block's own context moves no metric, a root whose votes have no weight in any enabled group is not in a preview's list, a caller that has already gone gets its error before the request is looked at, and a cancellation the audit itself notices comes back as the status `Canceled`. Three rules are safeguards no test can show today, and stay: the preview's copy of the state (nothing a tally reads can write on a chain that has its staking pool account), its own event manager (the SDK's copy already has one; undoing both is caught), and setting `passing_root` only when the tally would approve (the tally sets the root and the flag together). No production code changed in the fix round. 19 test functions are new.

Review (2026-12-29) read the page check and each call to it, the options and where they are read, the wrapper that stops a query, the four queries, the preview's use of the tally and the app's wiring, and compared every query with the Query reference by script: 36 queries, with only the three fields that later stages change.

Points for the design, not recorded in AppStudio: `ChallengeSupport` sums each supporter's own delegations, so a validator among the supporters does not carry its delegators' stake as it does in a tally of the stakeholder group; over a direct ABCI query the SDK turns a module error with no gRPC code into its own "unknown request", so `ErrQueryDisabled` and `ErrPageTooLarge` keep their codes only over gRPC and REST; and the OpenAPI file lists the module's messages as `POST` paths, from annotations in the message file, although the app registers no such routes.

### Stage 28 — Filing a challenge, its bond, evidence and support

Section 4.18 gives where the stage comes from. The stage changes the challenge messages of `x/distro`, where their bonds are held, and this repository's app wiring. No query is added or removed.

| | |
|---|---|
| Scope | Tasks T-110 to T-116, T-145 and T-146 of the design read on 2026-12-29, and the one row T-101 gained that day (`allocation_for_date`) |
| Needs | Each app registers the module's two accounts from `distrotypes.ModuleAccountPermissions` and blocks both from ordinary transfers |
| Done when | Each task's "Done when" is covered, every rule added has a test that fails when it is undone, the messages and events match the Message and Event references, and every Go module builds, vets and passes its tests |

As built (2026-12-29):

- **Bonds are held in their own module account, `distro_bonds` (T-111).** Filing sends the bond there, and every ruling returns or slashes it from there, for all three slash destinations. The `distro` account only mints and pays rewards, and no bond moves through it. `types.ModuleAccountPermissions(burn)` now returns both accounts: `distro` with Minter, and `distro_bonds` with Burner only when the chain lets a slashed bond be burned. `NewKeeper` refuses to build without either entry. The slash destination check reads the Burner permission of `distro_bonds`, and the bond check in genesis, the invariants and the audit (`bonds_not_covered`) compares the unresolved bonds with what `distro_bonds` holds, whatever `distro` holds.
- **`InitGenesis` sets up the bond account.** It stores the account when none is stored and keeps a stored bond account. Anyone can send coins to the address before that, which stores an ordinary account there, and the bank module panics on one. So any other account stored there, a vesting account included, is turned into the bond account with the same address, account number and sequence, and its balance stays. This step never fails, so it cannot stop a genesis or an upgrade. `ReplaceEarlierModule` runs `InitGenesis`, so an upgrade from an earlier module sets it up too.
- **The bond is stated in the filing (T-110).** `MsgFileChallenge.bond` is required and must be exactly `challenges.bond`, in denomination and amount. If it is not, the message fails with the new `ErrChallengeBondMismatch` (code 1214), whose text gives the current bond, and nothing is taken. It is checked by the handler, after `ErrChallengeBondNotSet` and before any coin moves.
- **A challenge has a summary of its own, and evidence is optional (T-145).** `Challenge.summary` holds what is wrong, within the new `limits.max_challenge_summary_bytes` (512; 32 to 4,096). `EvidenceInput` (a summary and an optional link) is what both messages carry. A filing with no evidence stores none.
- **One limit on evidence entries (T-113).** `limits.max_evidence_entries` (10; 1 to 50) counts every entry, the one given at filing included. `limits.max_evidence_additions` is gone, with its field number and name reserved, and `ErrTooManyEvidenceEntries` keeps code 1150.
- **Events (T-112, T-114, T-146).** `challenge_filed` and `challenge_evidence_added` no longer carry the summary or the link. An evidence entry's position is `evidence_index`, in the response and the event. A filing with evidence emits `challenge_filed`, then `challenge_supported`, then `challenge_evidence_added` with index 0.
- **Every message about a challenge names its distribution (T-115).** `distribution_type` and `date` come after `challenge_id` in the seven messages. A type or date that is not the challenge's fails with the new `ErrChallengeDistributionMismatch` (code 1215), which gives the challenge's own, right after the challenge is read and before the grant, the status and any change.
- **A review takes no reason (T-116).** The field number and name are reserved, and the event carries the challenge and the signer.
- **`EventFinalizationBlocked` gives `allocation_for_date` (T-101).**
- **The OpenAPI file is regenerated.** Every changed part is this module's.
- **The measured gas of a self-claim of 12 rewards is now 495,568** (it was 495,664), because the stored `distro` account no longer has the Burner permission and is shorter to read. The published limits are unchanged: 620,000 gas and 18,240 bytes.
- **No migration and no consensus version change.** The tasks ask for a migration on test networks already running the module (moving the bonds of open challenges from `distro` to `distro_bonds`, and taking a challenge's summary from its first evidence entry). It is not built, as for the other stages of this plan revision: such a network is rebuilt.

Choices made in building it:

- **New fields have new numbers, and each removed field's number and name are reserved.** The order the fields are declared in follows the Message reference.
- **The bond is compared only in the handler,** since `ValidateBasic` cannot read the parameters, and so the error always gives the current bond.
- **An account turned into the bond account drops its public key.** A vesting account's locked coins become the bond account's ordinary balance. Nothing can take the excess out.
- **A stored bond account is kept as it is, its permissions included.** The slash destination check reads the stored account's permissions, so a burn is refused where the stored account cannot burn.
- **A text-rule failure still gives `ErrInvalidText`,** which the Message reference does not list for these messages.
- **Genesis no longer requires an evidence entry at the filing's height and time.** Entries must be at or after the filing and in order.

What another chain's code changes to take this version: add both accounts to its module account permissions with `maps.Copy(perms, distrotypes.ModuleAccountPermissions(burn))` and block both addresses; its account keeper needs `SetAccount`, which the SDK's has; rename `MaxEvidenceAdditions` to `MaxEvidenceEntries` and add `MaxChallengeSummaryBytes` in its coded configuration; an upgrade from a module whose `distro` account had Burner rewrites that account with only Minter. Clients: the filing's `bond` and `evidence`, `distribution_type` and `date` in the seven messages, `evidence_index`, no `reason` on a review, and the two new errors.

Checked on 2026-12-29: every Go module builds, vets, passes its tests and is tidy (31 steps, twice: on the built tree and after the fix round). 65 rules were undone one at a time: every place a bond moves or is counted, each step of the bond account's set-up, the bond comparison, each check of the named distribution, the evidence rules, the limits and their ranges. 62 were caught by a test at once, two of them after the edit was rewritten to compile. A fix round added tests for the other three: a ruling by an account with no grant that names the wrong distribution fails on the distribution and not on the grant, adding evidence as another account with the wrong distribution fails on the distribution and not on who filed, and genesis refuses a reviewed challenge whose last evidence came after the review while it accepts one with no evidence. No production code changed in the fix round. 15 test functions are new.

Review (2026-12-29) read every place a bond moves or is counted, the account set-up in genesis, the bond comparison, the check of the named distribution and each call to it, the message validation and the genesis validation of a challenge, and compared the order of every check with the Message reference. It found nothing to fix in the module's code.

Points for the design, not recorded in AppStudio: the archived decision log gives D-226 a different meaning from the current one (the bond account); the Message reference does not list `ErrInvalidText` for the challenge messages; coins sent to the bond account's address beyond the bonds stay there, since nothing pays them out.

### Stage 29 — Rulings, stale distributions and extensions

Section 4.18 gives where the stage comes from. The stage changes the three rulings on a challenge, the extension of a challenge period, their events, and one stored field of a distribution. No query is added or removed.

| | |
|---|---|
| Scope | Tasks T-117 to T-130 of the design read on 2026-12-29 |
| Needs | Nothing new from an app. A chain whose coded `extensions.challenge.min` is above 24 hours must lower it |
| Done when | Each task's "Done when" is covered, every rule added has a test that fails when it is undone, the messages and events match the Message and Event references, and every Go module builds, vets and passes its tests |

As built (2026-12-29):

- **An uphold reads the challenged distribution and every later one of its type (T-119).** The walk no longer stops at a stale date. Each date it reads must be `WAITING`, `VOTING`, `APPROVED` or `STALE`, have no `finalized_height`, be after its type's `last_finalized_day`, and have no claims record. The first that fails, in date order, fails the uphold with `ErrRecordMismatch`, which names the date and what does not agree, before anything changes, the bond included. Every `VOTING` or `APPROVED` date read is made stale, one that comes after a stale date included.
- **A rejection must give `slash_fraction` (T-122).** A message without it fails with `ErrInvalidSlashFraction`, whose text says the field is required and that 0 slashes nothing. It is checked with the message's other fields. The CLI command needs the value and has no default.
- **A close always returns the whole bond (T-127).** `MsgCloseChallenge` has no `slash_fraction` (number and name reserved), and a close never reads or checks the slash destination, so it works when the destination is one the chain cannot provide. Genesis refuses a closed challenge with a slashed amount above 0, as it does an upheld one.
- **No least end is kept before approval (T-126).** `min_challenge_period_end_time` is gone from the distribution and its response model (number and name reserved), and from approval, the reset, genesis, the invariants and the audit. A rejection or close may give a time of at least `extensions.challenge.min` and at most `extensions.challenge.max` on an `APPROVED` distribution, or at most `finalization.challenge_period` on a `VOTING` or `STALE` one; anything else fails with `ErrInvalidDuration`, which gives the limit, before the bond moves. On an `APPROVED` distribution the end becomes the latest of its current value, now + `extensions.challenge.min` and now + the time given. In any other status no time moves and no extension event is emitted. `extensions.challenge.min` is now from 0 to 24 hours.
- **An extension works only on an `APPROVED` distribution and must move the end later (T-126, T-129).** Any other status fails with `ErrChallengePeriodNotExtendable`. The checks come in the order status, end set (`ErrRecordMismatch`), end later (`ErrInvalidDuration`, giving the current end); an equal end fails. A failed extension writes and emits nothing.
- **Renames and removals in the messages (T-125, T-128).** `min_remaining` is `min_challenge_period_remaining` in the rejection, the close and the extension, with the same field number. The extension has no `reason` (number and name reserved).
- **One event per ruling (T-120, T-118, T-121, T-123, T-124).** `challenge_upheld`, `challenge_rejected` and `challenge_closed` replace `challenge_resolved`. Each gives the challenge, the signer and `returned_amount`; a rejection also gives `slashed_amount`, `slash_destination` and `slash_recipient`. None carries the explanation, the fraction or the time given.
- **One `distribution_marked_stale` per distribution made stale (T-117),** in date order, after the ruling's own event, each with the challenge's id.
- **`challenge_period_extended` (T-130)** gives the distribution, the cause, the challenge, the signer and the new end, for all four causes, and is emitted only when the end moved.
- **The OpenAPI file is regenerated.** Every changed part is this module's.
- **No measured or published fee-exempt figure moved.**
- **No migration and no consensus version change.** The tasks ask for a migration that removes `min_challenge_period_end_time` from stored distributions on test networks already running the module. It is not built: such a network is rebuilt.

Choices made in building it:

- **Event order in a ruling:** the ruling's own event first, then `challenge_period_extended` (a rejection or close that moved the end) or the `distribution_marked_stale` events (an uphold).
- **A missing fraction can only come from a client that leaves the field out.** The generated Go type writes an unset fraction as `0`, so a Go client that forgets it still sends 0. The CLI requires the flag. A test sends the message without the field to show the refusal.
- **The metric `distro_challenge_resolved` keeps its name and its `outcome` label.**
- **Two differences from the Message reference's order of checks, both between errors about the same message:** a rejection with no fraction and a resolution summary that is within the coded ceiling but over the configured limit fails on the fraction first, since the fraction is checked with the message's fields and the configured limit by the handler; and a ruling checks its distribution's open count before its status, as before this stage, both with `ErrRecordMismatch`.

What another chain's code changes to take this version: `MinRemaining` is `MinChallengePeriodRemaining` in three messages; `MsgCloseChallenge` has no `SlashFraction` and `MsgExtendChallengePeriod` no `Reason`; `Distribution` has no `MinChallengePeriodEndTime`; `types.ValidateSlashFraction` and `types.ValidateMinRemaining` are replaced by `RequireSlashFraction`, `ValidateRulingRemaining` and `ValidateExtension`; the event names and attributes above; a coded `extensions.challenge.min` of at most 24 hours. Clients: a rejection gives its fraction, a close cannot slash, an extension is for an approved distribution and must add time.

Checked on 2026-12-29: every Go module builds, vets, passes its tests and is tidy (31 steps, twice: on the built tree and after the fix round). 49 rules were undone one at a time: each of the uphold's checks and where its walk starts and stops, the required fraction, a close that cannot slash, each limit on the time a ruling gives, each step of the extension, and each field of the new events. 43 were caught by a test at once, one of them after the edit was rewritten to compile. A fix round added tests for two more: `ValidateExtension` refuses 0 on its own (the message's own check had hidden it), and the ceiling of `extensions.challenge.min` is pinned by the error's text, since whole minutes are checked before the range and no accepted value can tell 24 hours from a nanosecond more. Four rules are safeguards no test can show today, and stay: the ruling slashes only for a rejection even if another ruling were given a fraction, and a close gives none (each hides the other; a close that slashed half the bond fails 24 tests), and `slash_recipient` is written only for the recipient destination (the parameters refuse a recipient with any other), and `markStale` returns each date as it wrote it (the events read only its type, date and round, which staleness does not change). No production code changed in the fix round. The module has 14 more test functions.

Review (2026-12-29) read the ruling from its first check to its last event, the uphold's walk and its checks, the limits on the time a ruling gives, the extension, and what is left of the removed field, and compared the checks and events with the Message and Event references. It found nothing to fix in the module's code.

Points for the design, not recorded in AppStudio: the third of the uphold's checks cannot fail on a later date alone, since a later date at or before `last_finalized_day` means the challenged date is too and it is read first; on a chain whose challenge period is shorter than `extensions.challenge.min`, a ruling on a `VOTING` or `STALE` distribution can only give no time; the resume's comment that no `VOTING` date follows a stale one is no longer a rule the uphold relies on, and is stage 30's to reword.

### Stage 30 — Votes, voting agents, pause, resume and reset

Section 4.18 gives where the stage comes from. The stage changes the vote's events and one of its errors, what the daily limit on voting agent changes counts, the pause and resume messages and the stored pause, and the reset's event. No query is added or removed.

| | |
|---|---|
| Scope | Tasks T-106 to T-109 and T-131 to T-140 of the design read on 2026-12-29 |
| Needs | Nothing new from an app. A chain's coded configuration renames one limit, and its launch value for the daily limit becomes 5 |
| Done when | Each task's "Done when" is covered, every rule added has a test that fails when it is undone, the messages and events match the Message and Event references, and every Go module builds, vets and passes its tests |

As built (2026-12-29):

- **A vote fails with `ErrSummaryCheckUnavailable` (code 1216) when the network's summary check can't run (T-106):** an error, a panic or a reason it does not list. The limit rules still give `ErrLimitUnavailable`. Tallies, finalization and the metric `distro_limit_unavailable` are unchanged.
- **No `snapshot_height_mismatch` event (T-107).** A vote with another snapshot height is still stored, its root still can't be approved, and `distro_vote_snapshot_mismatch` still counts it.
- **`vote` has six fields (T-108):** `distribution_type`, `date`, `round`, `operator`, `agent` and `root`.
- **The daily limit on voting agent changes covers only zero-fee changes (T-109),** and its default is 5. Fee-exempt admission is the only place a change is counted, and it runs only for a zero-fee transaction, so a paid change is never counted and never refused by the limit. A zero-fee change that passes admission and then fails at handling has still used one.
- **A valid pause always succeeds (T-131, T-135).** `from_date` is the first date paused, or every date when it is not given. A pause that names dates already paused leaves the stored pause as it is and emits nothing, so one transaction can pause every type. A pause never moves to a later date. `ErrAlreadyPaused` (1159) is retired.
- **A resume says what it releases (T-135, T-136).** `through_date` is the last date released, so the pause then starts the day after it; `resume_all` true ends the pause. Exactly one of them is given: neither, or both, fails with `ErrInvalidResumeDate`, in `ValidateBasic` and again in the handler. A type that is not paused fails with `ErrNotPaused`, and a `through_date` before the first paused date fails with `ErrInvalidResumeDate`, so a resume that would release nothing fails and changes nothing.
- **Two optional times in place of `extend` (T-137, T-138).** `min_voting_period_remaining` moves a released `VOTING` distribution's next tally and `min_challenge_period_remaining` a released `APPROVED` one's challenge period end. Each time becomes the latest of its current value, now + `extensions.resume.min` and now + the field. A field below `extensions.resume.min` or above `extensions.resume.max` fails with `ErrInvalidDuration` before anything changes; an explicit 0 fails unless the minimum is 0. "Not given" is carried apart from 0. Claims are never held up.
- **No `reason` (T-132)** in either message, the stored pause, its response model or the two events. `ErrInvalidReason` (1185) is retired. Each removed field's number and name are reserved.
- **`limits.max_reason_bytes` is `limits.max_resolution_summary_bytes` (T-133),** with the same field number, default and range. Only a ruling's resolution summary uses it.
- **Events (T-134, T-139, T-140).** `distributions_paused`: `distribution_type`, `from_date`, `signer`. `distributions_resumed`: `distribution_type`, `through_date`, `resume_all`, `signer`. `distribution_reset`: `distribution_type`, `date`, `round`, `signer`, with no root. An `APPROVED` distribution whose end a resume moved still gets `challenge_period_extended` with the cause `resume`.
- **No field of the module is named `day` any more:** the test that looks for one has no exceptions left.
- **The OpenAPI file is regenerated.** Every changed part is this module's.
- **No measured or published fee-exempt figure moved.** A vote still measures 255,587 gas and 6,222 bytes against the published 320,000 and 7,808: events are not charged gas.
- **No migration and no consensus version change.** The stored pause loses a field; the task's migration for test networks already running the module is not built: such a network is rebuilt.

Choices made in building it:

- **The order of a resume's checks follows the Message reference:** which of the two it gives, the date, the two times, the type, the grant, paused, and `through_date` against the first paused date.
- **A negative time fails in `ValidateBasic`,** before the range is read.
- **A resume through a date records itself on the pause that remains:** its height, time and signer.
- **A resume whose released dates are all finalized is accepted,** since it releases their claims. It moves no time.
- **A resume reads every released date that is not finalized and does not stop at a stale one,** as the uphold does since stage 29.
- **This repository's app charges a fee for voting agent changes,** so its chain never stores a counter; its genesis round-trip test writes one by hand to keep the counters covered.

What another chain's code changes to take this version: `MaxReasonBytes` is `MaxResolutionSummaryBytes` in its coded configuration; a launch value of 5 for `voting.agents.max_changes_per_day`; the pause has `FromDate` and no `Reason`; the resume has `ThroughDate`, `ResumeAll`, `MinVotingPeriodRemaining` and `MinChallengePeriodRemaining`; `types.ValidateReason`, `ErrAlreadyPaused`, `ErrInvalidReason`, the `snapshot_height_mismatch` event and the removed attribute names are gone; the new `ErrSummaryCheckUnavailable`.

Checked on 2026-12-29: every Go module builds, vets, passes its tests and is tidy (31 steps, twice: on the built tree and after the fix round). 48 rules were undone one at a time: each case of the pause, each row of what a resume must say, each of its checks and limits, which dates it releases and which times move, every field of the changed events, the summary check's error, and where a voting agent change is counted. 45 were caught by a test at once, four of them after the edit was rewritten to compile. A fix round added tests for the other three: a resume through a date records its own signer, height and time on the pause that remains; the date named by `through_date` has its time moved while the day after keeps its own; and a date before the first paused date keeps its time. No production code changed in the fix round. The module has 10 more test functions.

Review (2026-12-29) read the pause and the resume from their first check to their last event, the handlers of the two voting agent messages and fee-exempt admission, the vote's event and the error of the summary check, and compared the checks and events with the Message and Event references. It found nothing to fix in the module's code.

Points for the design, not recorded in AppStudio: the Message reference says both that giving `through_date` and `resume_all` together is fine if they agree and, in its table, that it fails; the code follows the table and the task. A paid voting agent change has no limit of any kind, by T-109.

### Stage 31 — Claims, trusted operators, params, access and metrics

Section 4.18 gives where the stage comes from. It is the last stage of the design reads of 2026-12-28 and 2026-12-29. It renames two parts of a claim's response, changes the events of claims, trusted operators and parameters, adds one rule to the shared access code, and brings the metrics in line with the end-of-block step. No query is added or removed.

| | |
|---|---|
| Scope | Tasks T-103, T-141, T-142 and T-147 to T-151 of the design read on 2026-12-29, and T-153, added that day |
| Needs | Nothing new from an app |
| Done when | Each task's "Done when" is covered, every rule added has a test that fails when it is undone, the messages and events match the Message and Event references, and every Go module builds, vets and passes its tests |

As built (2026-12-29):

- **A revoke or renounce that names an action the module doesn't have fails (T-153),** unless the account holds it. The rule is in the shared access code's `RevokeFrom`, so it applies to `MsgRevokeAccess` and `MsgRenounceAccess` in the Distro, License and Network Modules. Every entry is checked before anything is removed, so a message that fails removes nothing and emits no event. It fails with the access code's registered `ErrInvalidAction` in all three modules. An action the account holds can always be removed, even one the module no longer has; a real action the account doesn't hold is still ignored; `all` and `MsgClearAccess` are unchanged. The store is read for the check only for a name the module doesn't have, so a revoke of real actions costs the same gas as before. This changes what a block does in the License and Network Modules, so it goes out with a coordinated upgrade like the rest; it adds no stored record and changes no consensus version.
- **A claim's response (T-141, T-148).** `amount_paid` is `paid_total` and `RewardClaimResult` is `ClaimItemResult`, both with the same field numbers. The metric `distro_claim_amount_paid` keeps its name, and nothing stored changes.
- **`reward_claimed` (T-142, T-147)** has `distribution_type`, `date`, `index`, `recipient`, `reward_type`, `amount` and `claimer`. The amount is a coin, such as `7770000000000000000acoin`; `denom` and `round` are gone. One event per reward paid, none for one skipped. Every other event about a distribution keeps its round, and a test holds that.
- **Trusted operators (T-149, T-150).** One `trusted_operator_added` or `trusted_operator_removed` per operator, in the message's order, each with the operator and the signer, emitted only after every operator is checked and written. One shared check, `types.ValidateTrustedOperators`, for the two messages and genesis: an invalid address gives `ErrInvalidAddress`, and an address listed twice gives `ErrInvalidRequest`, naming it; nothing changes in either case.
- **`params_updated` (T-151)** has only the signer and is emitted on every success, even when no value changed. `ParamChanges` and its helpers are removed.
- **Metrics (T-103).** `distro_claim_chunks_kept` is new. `distro_distribution_closed` is counted when the distribution closes at the end of the block, `distro_closing_blocked` once per reason, and the SDK's `end_blocker` timing covers the module's end-of-block step. `distro_tally_run`'s `result` uses the tally's own names: `approved`, `no_root`, or the first blocked reason in the Technical reference's order. A metric never changes an outcome: the test that runs the same blocks with metrics off and on, now with one distribution that closes and one that can't, finds every block identical. The metrics were also read once from a running local node.
- **`scripts/testnet.sh` now turns the Prometheus output on.** Its edit of `app.toml` looked for a form of the setting the file does not use, so the local node's `/metrics` had been off.
- **The OpenAPI file is regenerated for the last time in this build.**
- **No measured or published fee-exempt figure moved.**
- **No migration and no consensus version change.**

Choices made in building it:

- **Addresses are checked before repeats** in a list of trusted operators, as the Message reference orders them.
- **T-142 says the claim's event keeps its round; T-147 and the Event reference remove it.** The code follows T-147.
- **Each metric's name is one constant,** since T-103 says names and labels may still change after a review of all the metrics.
- **The README's descriptions of the vote and the claim item still said `day` in four places** where the fields are `date`; they are corrected.

What another chain's code changes to take this version: `types.RewardClaimResult` is `types.ClaimItemResult` and `MsgClaimResponse.AmountPaid` is `PaidTotal`; the events above, for anything that reads them; a genesis file with a trusted operator listed twice is refused; the removed names `keeper.ParamChanges`, the `trusted_operators_changed` event and the keeper's old tally result names. No wiring changes.

Checked on 2026-12-29: every Go module builds, vets, passes its tests and is tidy (31 steps). 29 rules were undone one at a time: each case of the new revoke rule and its error, the claim's total and each changed field of its event, the trusted operator events (one per operator, their order, their signer, added and removed), the repeated-operator check and its place in the messages and in genesis, the parameter event, the tally result names and their order, and where the three metrics are counted. All 29 were caught by a test, five of them after the edit was rewritten to compile. No fix round was needed.

Review (2026-12-29) read the shared revoke from its first check to its event and its callers in the three modules, the claim's response and event, the trusted operator messages with the shared check, the parameter event, the tally result names and the three metric call sites, and compared the messages and events with the Message and Event references. It found nothing to fix in the modules' code.

Points for the design, not recorded in AppStudio: T-142 and T-147 disagree on whether `reward_claimed` keeps `round` (the code follows T-147 and the Event reference). The License and Network Modules return the access code's errors to a client under the access code's own codespace, as they did before this stage.

### Stage 32 — Reasons, errors and two rules

Section 4.19 gives where the stage comes from. It is the first of the three stages of the design read on 2026-12-30. It gives a reason and the error for the same problem one name, renames and merges errors, lists a network's own reasons in a tally, and changes two rules. No message, query or setting is added or removed, and no event changes its name or fields apart from one that is removed.

| | |
|---|---|
| Scope | Tasks T-155, T-159, T-163, T-164, T-169 and T-179 to T-187 of the design read on 2026-12-30, with the edits that read made to T-39, T-41, T-66, T-69, T-71, T-73, T-79, T-106, T-107, T-109 and T-110 |
| Needs | Nothing new from an app |
| Done when | Each task's "Done when" is covered, every rule added has a test that fails when it is undone, the errors and reasons match the Error reference, and every Go module builds, vets and passes its tests |

As built (2026-12-30):

- **Reason names (T-169, T-186, T-187).** A tally's reasons are `invalid_voter_groups`, `candidate_root_mismatch`, `wrong_snapshot_height`, `wrong_tree_format`, `wrong_algorithm`, `allocation_exceeded`, `limit_unavailable` and `summary_check_unavailable`. Finalization's are `record_mismatch`, `approved_root_mismatch`, `wrong_algorithm`, `allocation_exceeded`, `daily_allocation_exceeded`, `finalized_total_overflow`, `limit_unavailable` and `summary_check_unavailable`, with `summary_check` kept until stage 34. Closing's are `record_mismatch`, `approved_root_mismatch` and `claimed_total_mismatch`. `record_mismatch` now covers a round record that can't be used, an open challenge the count doesn't show, claims already recorded, and four of the six closing checks. An event lists each reason once, in the order of the checks, though several checks give the same one.
- **The metrics keep their words.** Each failed check is still counted under the label it had (`round_record`, `open_challenge_mismatch`, `over_allocation` and so on), since the design reviews every metric together later. The README gives the mapping from each label to the reason an event now shows.
- **A network's own reasons in a tally (T-163).** Where the network's summary check refuses a root, `blocked_reasons` lists the reasons the check gave, in the order it gave them, after the module's own, in place of `summary_check`: in the stored tally, the tally's event and the queries. They are bounded by what the check lists, each once, and a tally replaces the round's last one, so stored state doesn't grow. Genesis accepts in a stored tally a module reason or any name with the form of a network's reason.
- **Broken limit rules and a broken summary check (T-164)** give `limit_unavailable` and `summary_check_unavailable`, both when both break; the summary check is still asked when the limit rules fail. The `limit_unavailable` event is gone. Each failure is written to the node's log as an error at every tally where it happens, with the distribution, which of the two failed, and the error's message or that it panicked. Nothing is approved, and the date is tallied again after `approval.tally_interval`, as before.
- **Error names.** `ErrVotingAgentChangeLimitReached` (T-180), `ErrVotingAgentAlreadyAuthorized` (T-180), `ErrWrongRewardDenom` (T-182), `ErrUnsupportedTreeFormat` (T-182), `ErrWrongTreeFormat` (T-169) and `ErrWrongChallengeBond` (T-110) are renames with the same codes. `ErrInvalidTypeConfig` is merged into `ErrInvalidConfig` (T-183; code 1109 retired). `ErrInvalidSnapshot` (1217) replaces `ErrInvalidSeededSnapshot` and `ErrInvalidSnapshotCorrection` (T-184; 1182 and 1190 retired), and genesis returns it too for snapshots with a gap or a height below 0. `ErrClaimsPaid` is removed (T-181; 1165 retired): a reset that finds a claim chunk fails with `ErrRecordMismatch`. With these the module's 91 errors are the Error reference's, apart from the one stage 33 adds.
- **A failed claim check (T-185).** `ErrClaimCheckUnavailable` (1218) when the network's claim check returns an error or gives a reason it doesn't list. Either fails the whole message whatever `skip` names, pays nothing, and names the item.
- **Every claim error names its item (T-179):** an item's invalid date, recipient, reward type or distribution type now starts `item i: `, as the others did.
- **Attribute names (T-155)** must match `[a-z0-9_]{1,64}`, or the node does not start (`ErrInvalidConfig`). No attribute name in this repository had to change.
- **An approval changes no other date (T-159).** It no longer moves the next date's `next_tally_time`. The spacing between approvals is applied where it already was checked: when a tally comes due before `approval.min_interval` has passed since the previous approval, nothing is tallied and the time moves to when it will have passed. A test with several dates voting holds that no two approvals of a type are closer than the interval.
- **No measured or published fee-exempt figure moved.**
- **No migration and no consensus version change.** A stored tally with an old reason name is refused at genesis.

Choices made in building it:

- **A tally's reasons are in the order of its checks,** not the order of the Error reference's table: the snapshot height, the tree format, the algorithm, the allocation or `limit_unavailable`, then the network's reasons or `summary_check_unavailable`.
- **`ErrInvalidSnapshot` has a new code.** Neither old code is reused.
- **The claim check's own error is in the text** of `ErrClaimCheckUnavailable`, not wrapped, so a caller can't match it with `errors.Is`. A panic in a claim check is still not caught: the task names two cases, and this isn't one.
- **The audit's findings keep their own names** (`claims_already_recorded`, `open_challenge_mismatch`, `round_record_missing`), as T-187 says, apart from `invalid_voter_groups`.
- **Until stage 34 a tally and a finalization show a network's reasons differently:** the tally lists them in `blocked_reasons`, and `finalization_blocked` still says `summary_check` with them in `summary_check_reasons`.

What another chain's code changes to take this version: the renamed errors, and `ErrInvalidConfig`, `ErrInvalidSnapshot` and `ErrRecordMismatch` where it named the removed ones; the renamed reason constants (`TallyInvalidVoterGroups`, `TallyWrongSnapshotHeight`, `TallyWrongTreeFormat`, `TallyWrongAlgorithm`, `TallyAllocationExceeded`, `BlockedWrongAlgorithm`, `BlockedDailyAllocationExceeded`, `AuditInvalidVoterGroups`) and the removed ones (`TallySummaryCheck`, `TallyLimitsUnavailable`, `FirstTallyBlockedReason`, `BlockedRoundRecord`, `BlockedScheduleUnavailable`, `BlockedOpenChallengeMismatch`, `BlockedClaimsAlreadyRecorded`, four `Closing…` reasons, `EventTypeLimitUnavailable`, `AttributeKeySource`, `AttributeKeyDetail`); a test that expected its claim check's own error now gets `ErrClaimCheckUnavailable`; its attribute field names must match the new form; its summary check's reasons now appear in `blocked_reasons`. No wiring changes.

Checked on 2026-12-30: every Go module builds, vets, passes its tests and is tidy (31 steps), before and after the fix round. 63 rules were undone one at a time: the text of every renamed reason, which reason each finalization and closing check gives, that a reason is listed once and in the order of the checks, the network's reasons in a tally and their place, the two unavailable reasons and their log lines, what genesis accepts in a stored tally, the error a reset, a failed claim check, a refused snapshot and an unlisted claim reason give, the item named in each claim error, each part of the attribute name rule, and the approval spacing at a tally. 48 of the first 58 were caught. The ten that were not were gaps in the tests, not in the code: nine rules no test caught, namely the text of eight reason names, which the tests compared with the constants and not with the words an indexer reads, and the reason a queued date with no distribution record gives at closing; and one edit that did not compile. The fix round added a test that pins every tally, finalization and closing reason to its text and fails when a reason constant is added, renamed or removed, a test of the missing record, and the words themselves in the tests that run each reason through a real tally or finalization. All 63 are now caught.

Review (2026-12-30) read the finalization and closing checks with the list that gives each reason once, the tally's decision on a root with the network's reasons and the two unavailable reasons, the claim check's two failures, the reset, the snapshot errors in the keeper and in genesis, the attribute name rule, and the approval pass without the move of the next date's tally time, and compared the module's errors and reasons by name with the Error reference. It found nothing to fix in the module's code.

Points for the design, not recorded in AppStudio: a date's `next_tally_time` moves with no event when its tally comes due before the minimum voting time or the approval spacing has passed, which after T-159 is the usual path for the date that follows an approval, and the Event reference names only the resume as a case to read it for. Genesis accepts in a stored tally any reason with the form of a network's reason, whether or not the running network lists it. The metrics still count under the old words while the events use the new ones, until the design's review of the metrics.

### Stage 33 — Log lines and the audit queries

Section 4.19 gives where the stage comes from. It is the second of the three stages of the design read on 2026-12-30. It writes a line to the node's log where a distribution is blocked or a stored record is wrong, removes two events those lines replace, adds two queries and renames one. No message changes, and no event changes apart from the two that are removed.

| | |
|---|---|
| Scope | Tasks T-172, T-173, T-174, T-176 and T-177 of the design read on 2026-12-30, with the edits that read made to T-73, T-74, T-75, T-100 and T-103, and the part of T-187 that needed the log line and `FinalizationPreview` |
| Needs | A node's `app.toml` uses `distro.queries.module-audit` where it had `distro.queries.audit` |
| Done when | Each task's "Done when" is covered, every rule added has a test that fails when it is undone, blocks run on damaged state give the same state and events as before apart from the two removed events, and every Go module builds, vets and passes its tests |

As built (2026-12-30):

- **`distribution blocked` (T-172).** One line in the node's log, at error level, each time a tally, a finalization or a closing is blocked. Its keys are `step`, `distribution_type`, `date`, `round`, `reasons` and `detail`. `reasons` is the list the event has, joined by commas. `detail` has one part for each failed check, joined by `; `, with the amounts, heights or record that explain it; a tally's starts with `blocked_root` and the root. Stage 32's separate line for a failure of the limit rules or the summary check is folded into it.
- **`record mismatch` (T-174).** One line, at error level, when a stored record that is missing or wrong makes a step skip or stop. Its keys are `step`, `distribution_type`, `date`, `round`, `record`, `key` and `fields`, where `fields` names the fields that disagree with the key, or is `missing` or `already_exists`. The steps are `creation`, `opening`, `tally`, `finalization`, `closing` and `pruning`. The `record_mismatch` event is gone. `distro_record_mismatch` is counted where the line is written.
- **Claim chunks kept (T-176).** A closed date whose chunks are not pruned because a check failed writes a `record mismatch` line with the step `pruning`. The `claim_chunks_kept` event is gone, and `distro_claim_chunks_kept` is counted where the chunks are kept.
- **A log line reads no state** beyond what the step had already read, cannot fail the block, and is bounded: the reasons are a fixed list and each detail is one sentence.
- **`already_exists`** replaces `exists` in the log's `fields`, in the preview's details and in the text of `ErrRecordMismatch` from a reset or an uphold. No event attribute changes.
- **`FinalizationPreview` (T-173).** Always on. It gives what would stop an `APPROVED` distribution from being finalized at the height it is asked: `height`, `distribution_type`, `date`, `round`, and `problems`, each a `reason` and a `detail`, in the order of the checks and with the words the log line has. An empty list means every check passes, not that the date is due: its challenge period, a pause, its open challenges and the time between finalizations are left out. A distribution that is not `APPROVED` gives the new `ErrDistributionNotApproved` (1219). The checks are written once for the block and the query. The query makes every check that can be made; the block does too, except that for a date already marked blocked it stops after the first two checks when one fails, as it did, since nothing would be written for it. The two checks that read a date's challenges and claims records are made only when every other passes, in both. A distribution stored under another key gives one `record_mismatch` problem and nothing else.
- **`DistributionAudit` (T-177).** Off unless `distro.queries.distribution-audit` is on. It runs the module audit's checks of one distribution, and returns `problem_count`, the first 100 `problems`, `record_counts` (rounds, candidate roots, votes, vote counters, tallies, root tallies, challenges and claim chunks) and `pruning` (how far the pruning of the date's votes, vote counters and claim chunks has got).
- **`ModuleAudit` (T-75).** The `Audit` query under its new name, with the same REST path, `/nodelabs/distro/audit`, and the option `distro.queries.module-audit`. A node whose `app.toml` still has `distro.queries.audit = true` does not start, and the error names the new option. `distro.queries.audit = false` is ignored, since the earlier template wrote it.
- **The audit is written once for both queries (T-74).** One distribution's checks (its own record, its claims record, rounds, votes and counters, tallies, the challenge index and pruning) are used by the module audit, by the audit an upgrade runs last, by the invariant and by `DistributionAudit`. The checks of records with no distribution, of every challenge and of the module's totals stay in the module audit only. `open_challenge_count` is compared with the challenge index in both.
- **The audit takes about twice as long as it did.** It now checks one distribution at a time, which opens many more walks over the store. Measured on the same machine under the same load, with one type and 20 votes, 20 vote counters and 20 claim chunks a date: 55 ms for 365 dates and 103 ms for 730 on a committed store, where stage 32's code took 26 ms and 51 ms; on a store that was never committed, 5.2 s and 31 s, where it took 1.2 s and 5.2 s. The keys read are the same. The figures in stage 25's record are the earlier code's. A real chain's upgrade audits committed state plus what its handler wrote, so only a handler that rewrites most of the module's records would come near the second pair.
- **No measured or published fee-exempt figure moved.**
- **No migration and no consensus version change.** Nothing stored changes.

Choices made in building it:

- **The old option stops the node only when it is on.** The design does not say what an old `distro.queries.audit` does. Ignoring `true` would leave an operator believing the audit is served when it is not, so the node stops and names the new option; `false` asks for nothing, so it is ignored.
- **`DistributionAudit` returns at most 100 problems** with the count of all of them, so the answer is bounded on a badly damaged date.
- **`record_counts.challenge_count` counts the entries of the date's challenge index,** not the challenge records, so the query reads only what is stored under the date.
- **The metrics keep their labels,** as in stage 32.
- **The preview's details are the code's own words.** The Query reference's sample details differ in wording; the reasons and the fields are the reference's.

What another chain's code changes to take this version: `QueryOptions.Audit` and `types.QueryOptionAudit` are `QueryOptions.ModuleAudit` and `types.QueryOptionModuleAudit`; `QueryAuditRequest` and `QueryAuditResponse` are `QueryModuleAuditRequest` and `QueryModuleAuditResponse`; `types.EventTypeRecordMismatch` and `types.EventTypeClaimChunksKept` are removed; a node's `app.toml` uses the new option names; anything that watched for the two removed events reads the node's log or the metrics instead. No wiring changes.

Checked on 2026-12-30: every Go module builds, vets, passes its tests and is tidy (31 steps), on the first build and after each fix round. 133 rules were undone one at a time, in copies of the code: the text of both log messages and of every step, each key of each line, the reasons and the details of a blocked tally, finalization and closing, where each `record mismatch` line is written and what it names, the two metrics counted with the lines, each check of `FinalizationPreview` and its errors, each check, count and limit of `DistributionAudit`, each check the module audit kept or gained, the option names, what the old option does, and what the `app.toml` template writes. 84 of the first 124 were caught. Of the other 40, 11 were edits that did not compile, and 29 were gaps in the tests, not in the code: the words of the log messages and steps, which the tests compared with their own constants, several audit checks, details of a blocked closing and finalization, two cases of the preview, one pruning count, and the template's keys. The fix rounds added a test for each, and for the rules the review's fixes added. All 133 are now caught, two of them by the tests of the repository's own app and the rest by the module's.

Review (2026-12-30) ran 1,860 blocks on damaged state through the code before and after the stage and compared the store's hash at each block, the events, the final store and the errors: they were the same apart from the two removed events. It compared the audit before and after on 714 calls of the test suite and on 1,058 states with one record damaged, checked that neither audit reports a problem on valid state and that problems come in a fixed order, and read every log call to see that it reads no state, cannot panic and is bounded. It found six things, all fixed: an approved round with no distribution and no tally was no longer reported by the module audit, and so by the audit an upgrade runs; `FinalizationPreview` gave the wrong answer for a distribution stored under another key; a claims record under a wrong key was not reported for a date not finalized or under a wrong-key distribution; three passages of the documents said `already_exists` reaches the `finalization_blocked` event, which it does not; finalization read the module's totals a second time only for a detail; and one audit finding named a challenge by the id in its record where it should name the id it is stored under.

Points for the design, not recorded in AppStudio: the design does not say what a node does with the old option `distro.queries.audit`. The Query reference's sample details for `FinalizationPreview` differ in wording from the code's. `record_counts.challenge_count` counts the entries of the date's challenge index. An `APPROVED` date with no summary still carries `distribution_type_allocation="<nil>"` in `finalization_blocked` until stage 34 removes those fields.

### After stage 33 — Gaps found when the tasks were checked

Each task built in stages 23 to 33 was read against the code, item by item against its "Done when" list, by readers who had not built it. Most passed. This change closes what they found in the others. Three items change code; the rest are tests the tasks name that the code never had, and texts that no longer matched the code.

As built (2026-12-30):

- **`RewardTypeTotal` (T-46).** The proto message `distro.v2.RewardTypeAmount` and the Go type `types.RewardTypeAmount` are renamed `RewardTypeTotal`, the name the Technical reference gives. Field names and numbers are the same, so the bytes and the JSON are unchanged; a test pins both. `merkle.RewardTypeTotal`, which the summary hash reads, is a different type and keeps its name.
- **`GranteeGrants` checks the address before the page (T-62),** as the other address queries did, so a request with both wrong fails with `ErrInvalidAddress`.
- **A message about a challenge that names no distribution type (T-115)** is refused by the handler once the challenge is read, with `ErrChallengeDistributionMismatch` giving the challenge's own type and date. Before, `ValidateBasic` refused it first and could not name them. A challenge that does not exist gives `ErrChallengeNotFound` whatever type is named.
- **Tests added** for T-40, T-41, T-46, T-48, T-49, T-56, T-59, T-68, T-73, T-86 and T-174: among them ten more ways an approved summary can differ from its root, at finalization and at a claim; every record query over REST; each cell of T-73's table of steps and records that can happen, and what happens in the cells that cannot; and the `distro_record_mismatch` count for every kind of `record mismatch` line. No test showed the code doing other than its task says.
- **Texts corrected** in the README, comments and the CLI's help: the daily limit on voting-agent changes counts only zero-fee changes (T-66, T-109), the removed `Limits` and `AlgorithmsInUse` queries (T-55, T-86), what `distribution_reset` carries (T-140), and smaller ones.

What another chain's code changes to take this: `types.RewardTypeAmount` is `types.RewardTypeTotal`.

Checked on 2026-12-30: every Go module builds, vets, passes its tests and is tidy (31 steps). The three code changes were each undone in a copy of the code, and a test failed each time: the order of the two checks in `GranteeGrants`, the handler's comparison of the type with the challenge's own, and the message's name. The other code changes were read line by line; they are the rename and comments.

### Stage 34 — Events

Section 4.19 gives where the stage comes from. It is the last of the three stages of the design read on 2026-12-30. It makes every event the module emits one of the Event reference's 32, with that event's fields in its order. No message, query, stored record, metric or setting changes.

| | |
|---|---|
| Scope | Tasks T-154, T-156, T-158, T-160, T-161, T-162, T-165 to T-168, T-170, T-171, T-175 and T-178 of the design read on 2026-12-30, with the edits that read made to T-43, T-71, T-81, T-101, T-107, T-108, T-112 and T-120, and the last item of T-174 |
| Needs | Nothing new from an app. Anything that reads the chain's events follows the new names and fields |
| Done when | Each task's "Done when" is covered, every event emitted in the tests is checked against the Event reference's fields and order, every rule added has a test that fails when it is undone, the same blocks give the same state before and after, and every Go module builds, vets and passes its tests |

As built (2026-12-30):

- **Names (T-160, T-161, T-178).** `tally_run` is `distribution_tallied`, with its `root` renamed `approved_root`. `vote` is `vote_recorded`.
- **The tally event (T-162)** has the distribution's type, date and round, then `approved`, `approved_root`, `blocked_root`, `blocked_reasons` and `next_tally_time`. The 15 fields with the tally's numbers are gone: the stored tally and the root tallies hold them, and the queries return them.
- **`distribution_approved` (T-165, T-166)** has the distribution, its `status`, then `root`, `summary_root`, `rewards_root`, `reward_count`, `reward_total` and `challenge_period_end_time`. The 16 fields about voter groups, weights and limits are gone, with the code that only fed them (which trusted operators voted for each root, the top roots list). The stored tally and root tallies are unchanged.
- **`status` (T-158)** follows `round` in the seven events that change a distribution's status (created, opened, approved, finalized, closed, marked stale, reset), and is the status the record has after the change, under its full name.
- **Totals are coins (T-167):** `reward_total` and `claimed_reward_total` carry the summary's reward denomination.
- **`finalization_blocked` (T-168, T-170, T-171)** has the distribution, then `reasons`, `root`, `summary_root`, `rewards_root`, `reward_count` and `reward_total`, always all of them. `reasons` is one list, each reason once, in the order of the checks, with the network's own reasons in place of `summary_check`; `FinalizationPreview` gives the same list, each of the network's reasons as its own problem. The 13 detail fields are gone. Each is in the `distribution blocked` log line and in the preview's `detail`. The metric still counts a refused summary check once, however many reasons it gives.
- **`distribution_closed` and `closing_blocked` (T-175, T-71)** carry `reward_count`, `reward_total`, `claimed_reward_count` and `claimed_reward_total`. A value that could not be read is empty, never 0.
- **`reward_claimed` (T-154)** has `attributes` after `amount`: the reward's attributes as `name=value`, joined by commas, in the reward type's order, leaving out an optional one with no value. T-155's rule on names and values (stage 32) is what keeps the list from being misread.
- **Rulings and evidence (T-120, T-81, T-112).** `challenge_upheld`, `challenge_rejected` and `challenge_closed` carry `resolution_summary` and `resolution_uri`. `challenge_filed` carries the challenge's `summary`. `challenge_evidence_added` carries the entry's own `evidence_summary` and `evidence_uri`.
- **Four events are removed (T-156):** `distribution_type_added`, `distribution_type_start_moved`, `snapshot_seeded` and `snapshot_corrected`, which only a software upgrade or a node's start caused. What they reported is still written and checked as before.
- **The last of T-174:** the attribute names `record`, `key` and `fields` are gone with the fields of `finalization_blocked` that used them.
- **One check holds every event to the reference.** A table in the tests has the 32 events with their fields in order, and every event any keeper test reads is compared with it; a retired name fails the test.
- **No measured or published fee-exempt figure moved.** Event names and attributes cost no gas.
- **No migration and no consensus version change.** Nothing stored changes.

Choices made in building it:

- **A figure that is within its limit is no longer reported in an event.** The allocation figures appear, in the log line and the preview, only when they are why a date is blocked. The `Allocations` query gives them at any time.
- **`closing_blocked` for a date whose distribution record is missing** gives `round` as 0 and the four counts and totals empty, since nothing past the missing record is read.
- **`claimed_reward_total` with no summary** uses the chain's reward denomination. Only `closing_blocked` can meet that case.

What another chain's code changes to take this version: `types.EventTypeTallyRun` is `EventTypeDistributionTallied`, `EventTypeVote` is `EventTypeVoteRecorded`, and `AttributeKeyReason` is `AttributeKeyReasons`; `types.BlockedSummaryCheck`, the `LimitCheck…` constants, `GroupSetting`, `LicenseWeightsSetting`, `TopRoots`, `RootTotalsString`, `MaxEventRoots`, the four removed event types and about 37 attribute keys are removed; `types.AttributeText` is new. A test, script or indexer that reads an event by name or field follows the Event reference. No wiring changes.

Checked on 2026-12-30: every Go module builds, vets, passes its tests and is tidy (31 steps), on the first build and after the fix round. 60 rules were undone one at a time, in copies of the code: the words of the renamed events and fields, the status each of the seven status events gives and its place, each value of the tally event, the roots of the approval and blocked events, the totals with their denomination and when they are empty, the blocked events' one list of reasons with each reason once and the network's own among them, the metric's count of a refused summary check, the claimed count and total at closing, each part of `attributes`, and the texts the challenge events carry. 41 of the first 58 were caught. Three of the other 17 were edits that did not compile. The 14 that no test caught were gaps in the tests, not in the code: ten were the words of event fields, because the tests' table of events was built from the code's constants and changed with them; four were values no test compared with the stored record. The fix round wrote the table as the words the Event reference has, added a test that reads every event and field constant from the source and holds it to its word, made the check of each event fail on a type it does not know and on a value of the wrong form, ran it on every block and message of the keeper tests (153,935 events, all 32 types), and compared the unpinned values with the stored records. 59 of the 60 are now caught. The one that is not is an unset amount shown as empty: genesis refuses an unset amount and the module never stores one, so no event can meet it and no test can reach it without a state the module cannot hold.

Review (2026-12-30) ran 2,777 scenarios through the code before and after the stage: 2,755 runs of blocks on healthy and damaged state, with the network's code failing and its summary check giving one to four reasons, 12 flows of every message, and 10 upgrade and start-up paths. The store matched at every block and after every message, and so did the gas, the order of store reads and every metric count. It checked every one of the 374,381 events the new code emitted, all 32 types, against the Event reference for name, fields, order and the form of each value, and every `status` against the stored status at the end of its block, and found none wrong. It found no defect in what the code does. What it found was fixed in the fix round: the tests' check of events against the reference passed an event type it did not know, never looked at values and ran only where a test read events one way; three tests checked less than before the stage; and several comments still described the old events.

Points for the design, not recorded in AppStudio: `finalization_blocked` has empty `root`, `summary_root` and `rewards_root` when a damaged record has none, which the Event reference does not say. `distribution_tallied` has an empty `blocked_reasons` when nothing was blocked, which the reference implies but does not say. `transfer_ownership` is also emitted by `MsgSetOwner`, with an empty `owner` when the module is left with none; the reference names only `MsgTransferOwnership`. `revoke_access` gives a stored grant's scopes as stored, which can hold characters the reference does not list. A `record mismatch` log line can carry the step `finalization`, which T-174's table does not list. `closing_blocked` for a date whose distribution record is missing gives `round` as 0. With this stage `FinalizationPreview` and the `distribution blocked` log line give a refused summary check as one problem for each of the network's reasons, where they gave one `summary_check`, so anything that matched that word there must follow.

### After stage 34 — The `Actions` queries of two other modules, and the last test gaps

Two tasks of the design are not in `x/distro`: T-104 and T-105 give the `Actions` queries of the License and Network modules the shape the Distro Module's has, one list of actions each with the type of scope its grants name. The owner said to build them (2026-12-30). The same change closes what the readers of stage 34's tasks and of the gap round's found.

As built (2026-12-30):

- **License Module `Actions` (T-104).** `license.v1.QueryActionsResponse` is one list, `repeated Action actions = 3`, in ascending order of `id`. `Action` has `id` and `scope_type`, a `google.protobuf.StringValue` that is unset (`null` over REST) for an action that takes no scope. `issue` and `revoke` give `license_type` (`types.ScopeTypeLicenseType`); `type.create` gives none. The value is read from the access configuration the grant path checks, so the query says what a grant accepts; a test grants each action with and without a scope and compares. The list of names (field 1) and the `unscoped` list (field 2) are removed and reserved, with the name `unscoped`.
- **Network Module `Actions` (T-105).** `network.v1.QueryActionsResponse` is `repeated Action actions = 2`, with the same `Action`; field 1 is reserved. No action of this module takes a scope, so every `scope_type` is unset.
- **Nothing stored changes.** No migration; the License Module stays at consensus version 2 and the Network Module at 3. `x/license/go.mod` names `google.golang.org/protobuf` directly, at the version it already used.
- **Tests added in `x/distro`:** that a claim of many rewards reads each distribution's approved root once, counted in the store itself (T-41); a candidate root's summary over REST with its `reward_type_totals` (T-46); the root an approved entry of `UnfinalizedDistributions` gives, and none on the others (T-48); the four queries of a round over REST for an earlier round, a round not opened, round 0 and an open round with no votes (T-56); and `challenge_filed` and `challenge_evidence_added` with summaries that differ from each other (T-112). No test showed the code doing other than its task says.
- **Texts corrected:** the README names the design's Event reference as the source of its list of queries to read after an upgrade (T-156), and says what `distribution_finalized` carries; comments in `keeper/abci.go` and `keeper/query_claims.go`; the CLI's help for `distribution-rounds`. `validateRuling` loses a parameter it never read.

What another chain's code changes to take this: a client of either module's `Actions` query reads `actions[].id` and `actions[].scope_type`; one that read the License Module's `unscoped` reads the actions whose `scope_type` is unset. A chain that publishes its own OpenAPI file regenerates it. No wiring changes.

Checked on 2026-12-30: every Go module builds, vets, passes its tests and is tidy (31 steps). Eight rules were undone one at a time, in a copy of the code, and a test caught each: the License Module's scope type set for `issue` and `revoke` and unset for `type.create`, its word, and the order of the list; the Network Module's order and its unset scope type; the root of an approved entry (T-48); and the summary `challenge_filed` carries (T-112).

## 7. Changes needed in other modules

"Stage" is the first distro stage that cannot finish without the item.

Stage 13 removed the three `x/license` items marked "Part L1" and "Part L2" below, except the license IDs and holders in events, which stay. The design of 2026-12-16 moved the vote weights and the cap into Distro's coded configuration and dropped license holds (D-176, D-177, D-179). `x/license` now gives the tally two reads, `CurrentCount` and `IterateActiveCounts`, and gives a network's own code `IterateActiveLicenses`. The rows are kept as the record of what stages 4 and 6 needed.

| Module | Item | Today | Stage |
|---|---|---|---|
| `x/license` | A count per holder and license type; `HasLicenseType`; holder accounts created at issuance | Exists | — |
| `x/license` | Settings for each license type's vote weight and for the per-holder cap, changed by governance | Missing. A working decision (section 3, Q-6). Part L1 below. | 4 |
| `x/license` | The capped total over all holders, adjusted on every issue and revoke and rebuilt when a weight or the cap changes | Missing. Part L1 below. | 4 |
| `x/license` | License holds chosen at issue, an explicit release, `HoldReleased` | Missing (Q-37). Part L2 below. | 6 |
| `x/license` | The design's proposed interface reads a count per license type and a decimal capped total, with the weights as Distro parameters | Not built: it depends on Q-6, and this plan keeps the weights in `x/license` (section 3) | — |
| `x/license` | License IDs and holders in issue and revoke events | Missing. Part L1 below. | Not blocking |
| `x/network` | `GetNodeOperator` and `IsActiveNodeOf` | `GetNode` and `IsActiveNode` exist; these are thin additions | 3 |
| `x/network` | Activation keeps requiring an active license, so a validator's voting account is licensed | Exists; must not regress (D-17) | — |
| `feeexempt` | The shared package for zero-fee messages: the list entry type, the gate and the admission interface | On `main` since 2026-12-04 | 3 |
| `feeexempt` | A mark on the transaction context when the gate admits a zero-fee transaction, and a helper to read it, so a handler knows admission already counted a message (D-142) | On `main` since 2026-12-07. Part F1 below. | 4a part 3 |
| `feeexempt` | A way to ask whether a message type is fee-exempt on this chain, so the module can refuse to start when votes are not (D-143) | On `main` since 2026-12-07. Part F1 below. | 4a part 3 |
| `feeexempt` | Checks when a block is proposed: leave out a zero-fee transaction that fails admission, and refuse a block that holds one | Missing, and open in the design (Q-53). Part F2 below. | Release |
| `feeexempt` | A shared daily counter type | Open (Q-52). Distro builds its own counter as the Technical reference specifies. | Not blocking |
| The app | The module's registration added to the `NewGate` call. The start-up check that every listed message has a handler already exists. | Done in stage 3 | 3 |
| The app | The network's distribution types, reward types and coded configuration, passed to the keeper. The module account's permissions from the module's exported list. An optional community pool keeper. | Missing | 4a part 1; the pool keeper at 5 |
| `access` | Clearing a replaced owner's grants | Open (Q-8) | 7 at the earliest |

**The capped total: what `x/license` needs.** One stored number: the sum over all holders of each holder's capped weight. It is adjusted wherever the per-holder counts are written. When a weight or the cap changes it is recomputed from the stored counts, in the block that executes the change, which walks every holder (P-5). Distro reads a holder's capped weight and the total, one read each. An invariant recomputes the total and compares it with the stored one.

### 7.1 The License Module work

This work is on its own branch, `feature/distro-v2-license`, cut from `feature/distro-v2` and merged back into it. It is part of the same feature and is never merged into `main` on its own. No distro stage before stage 4 needs it, so it is built alongside stages 2a and 3.

**Removed in stage 13 (2026-12-16).** Everything parts L1 and L2 below added was taken out again, except the license IDs and holders in the issue and revoke events: the vote settings, holder weights, the capped total, license holds and the entry point for holding existing licenses, with their messages, queries, genesis fields, events, errors and the action `hold.release`. `x/license` is back at consensus version 2 with one migration, 1 to 2. Its store prefixes 6, 7, 13, 14 and 15, its error codes 1121 to 1128, 1130 and 1131, and the field numbers the removed parts used are retired and not reused. The text below is the record of what was built.

**Part L1: vote weights, the capped total and events.** Built in stage 4.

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

**Part L2: license holds.** A hold keeps a license's rewards from being claimed until the hold is released. Distro's claim rule asks `x/license` whether the hold for (recipient, license type, hold date) is released, and at what height (stage 6). The design leaves three points open (Q-37). They were answered for this plan on 2026-12-07 (P-17): the issuer chooses a hold when issuing; a hold ends only when it is released and never expires; releasing is an action the module's owner grants, like issuing and revoking.

As built (2026-12-07), then audited, fixed and merged into `feature/distro-v2` the same day. It changes only `x/license` and its protos:

- **Placing a hold.** An issue entry carries a `hold` flag. Each held license records its hold day, the UTC day of the issuing block.
- **The hold record.** One per holder, license type and hold day: the count of licenses it covers, whether it is released, and the height, time and account of the release. Held issues for the same holder, type and day join the one record, so its count only rises. A held issue on a day whose hold is already released fails the whole message, and nothing is issued.
- **Releasing.** `MsgReleaseLicenseHold` names the holder, the license type, the hold date and the count the releaser expects. The signer needs the `hold.release` action for that license type. A count that differs from the stored one fails and the hold stays in force, so licenses that joined after the releaser looked are not released with it (audit finding 1). A release cannot be undone.
- **What distro reads.** `HoldReleased(holder, license type, hold day)` returns whether the hold is released and the height of the release. That height is the one recorded on the chain that executed the release; after a genesis export and restart it can be above the new chain's height, so a caller must not compare it with the current height (audit finding 2). Distro's own interface for this call is provisional and takes the date as text; stage 6 aligns it to the day number.
- **Dates.** A hold date is `YYYY-MM-DD` in the message, the query request, the events and the CLI, and a Unix day number in stored records, as in `x/distro`. The parsing rule is the same strict one, written in `x/license` without importing `x/distro`. A hold day is 1970-01-02 to 9999-12-31.
- **Revoking** a held license leaves its hold and the hold's count as they are. Holds do not change license counts or vote weight.
- **Queries.** One hold, a holder's holds, and every unreleased hold. An index of unreleased holds backs the last.
- **Genesis** exports and imports holds, and rejects a released hold whose release time is before its hold day. Two invariants check holds against the licenses that name them and against the unreleased index.
- **Events** `place_license_hold` and `release_license_hold`. Errors `ErrHoldNotFound`, `ErrHoldAlreadyReleased`, `ErrInvalidHoldDate`, `ErrHoldCountMismatch` and `ErrInvalidReleaseHeight`.
- **Upgrade.** Consensus version 3 to 4. An existing chain has no holds, so the migration does nothing.
- **Cost.** A held issue of one license costs 37,439 gas against 26,586 unheld: one more read and two more writes for the entry. One hundred held licenses in one entry cost 1,974,944 gas against 1,952,211, since the hold is read and written once per entry.
- **Not in L2.** The EVM precompile gets no new methods.

The audit's four findings, all fixed: a release could not say which licenses it meant to release; genesis accepted a release time before the hold day; two errors named the wrong condition; the rule that a released hold cannot be joined was written twice. Each of the first three has a test that fails when the fix is undone.

**Holding licenses that already exist (2026-12-08).** In L2 a hold can only be placed when a license is issued. A network that issued licenses before holds existed needs to hold them in its upgrade, which TSC does for its Nano licenses (section 10). Two keeper methods were added for a chain's upgrade handler. No message, query or CLI command reaches them, and they check no signer or grant:

- **`LicensesOfType(license type)`** returns every license of the type, active and revoked, in id order. An unknown type is an error, so a misspelt type is not read as one with no licenses.
- **`HoldExistingLicense(license id, hold day)`** puts one issued license on hold for a day the handler chooses. The license ends as if it had been issued held on that day: it joins the hold for its holder, its type and that day through the code a held issue uses, its hold day is set, and the `place_license_hold` event is emitted. Counts and vote weight do not change.
- **Refusals**, each writing nothing: a hold day of 0, after 9999-12-31 or after the block's own day; an unknown license; a revoked license; a license already held (new error `ErrLicenseAlreadyHeld`); a hold already released. A day after the block's own is refused because genesis rejects a hold released before its day.
- **No stored format changes**, so the consensus version stays 4. A hold made this way is released, read by `HoldReleased`, checked by the invariants and carried by genesis like any other.
- **A holder stored in another spelling is refused (2026-12-09, audit finding 3).** A hold is keyed by the holder string as stored, and `HoldReleased` reads it by the canonical form of the address. A license whose stored holder is not in that form would get a hold that never reads as released, so its rewards could never be claimed. `HoldExistingLicense` now refuses such a license with `ErrEmptyHolder` and writes nothing. Every issue path stores the canonical form; only a license imported through genesis by release 0.3.1 or earlier can differ. All 47 Nano licenses on TSC's mainnet and the 3 on its testnet are canonical (read 2026-12-09).

**No account is created at a module account's address (2026-12-09, audit finding 1).** Issuing a license creates an account for a holder that has none, and the Network Module does the same for an operator wallet, an activation address and a node address. Each is an address a message names. If that address was a module account's and no account was stored there yet, an ordinary account was stored in its place, and the bank keeper panics when it loads a module account that is not one. For the `distro` account that meant every claim and every challenge failing until an upgrade rewrote the account. Both modules now refuse, with a new error `ErrModuleAccountAddress` (1129 in `x/license`, 1124 in `x/network`), to create an account at any address in the app's module account permission map. An address that already has an account is left as it is. Both account keeper interfaces gained `GetModulePermissions`, which the SDK's keeper has.

Nine tests cover it, including the genesis round trip and the invariants after each step of a mixed sequence. Nine deliberate faults in the new code were each caught by at least one test. My read of the change found nothing to fix.

**A hold period on the license type (stage 10, 2026-12-14).** TSC's design of 2026-12-14 puts on every Nano reward the date its license's hold can first be released: the license's start date plus 90 days. The claim rule looks a hold up by that date, and until now a hold was dated by the day its licenses were issued, with no way to name another. The owner chose a hold period on the license type, and confirmed that a hold is released by a message from that date on, never by the chain itself.

- **The type.** `LicenseType` gains `hold_days`, from 0 to 36,500. It is set when the type is created (`MsgCreateLicenseType`, and `--hold-days` on the command line) and by no message afterwards. `SetLicenseTypeHoldDays` sets it on an existing type for an upgrade handler, and changes only how licenses issued later are dated. A type with 0 behaves exactly as before.
- **Issuing.** Every license of a type with a hold period is issued on hold, whether or not the entry asks for one, under the day of its start date plus the period. That day may be in the future. Entries of one message can now join different holds; each distinct hold is still read once before anything is written, and a hold already released still refuses new licenses. A start date before 1970 or a hold day after 9999-12-31 fails the entry.
- **Release.** `MsgReleaseLicenseHold` is refused with `ErrHoldNotReleasable` while the block's date is before the hold's day. This keeps the rule genesis already had, that a hold is never released before its day.
- **Upgrades.** `HoldExistingLicense` accepts a day after the block's own, and `HoldDayForStart` gives the day a license of a type would be held under, so an upgrade dates existing licenses as new ones are dated.
- **No stored format changes** beyond the new field, which reads as 0 on existing types, so the consensus version stays 4 and there is no migration.
- **Not changed:** the precompile's `createLicenseType` has no hold period, so a type created through the EVM has none; licenses issued through the EVM for a type that has one are held like any other. A claim rule still passes a reward that carries no attributes at all, as the design says, so a network using a hold period must put the date on every reward of that type.

Tests cover creation, issue with and without the flag, several start dates in one message, joining a hold, a released hold, the date limits, release before, on and after the day, genesis with a hold dated in the future, the upgrade entry points, and a claim in `x/distro` against a hold dated this way. Three deliberate faults in the new code were each caught by a test. One existing test row was removed: the refusal of a future day by `HoldExistingLicense`.

### 7.2 The fee-exemption additions

Fee exemption was built on its own branch from `main`, merged there, and this branch rebased onto it. These additions follow the same route (P-21, answered): part F1 was built on `feature/fee-exempt-admitted-mark`, cut from `main`, and merged there on 2026-12-07 (pull request #11). This branch was rebased onto `main` the same day, so stage 4a part 3 has what it needs.

**Part F1: the admitted mark and the fee-exempt question.** Needed by stage 4a part 3.

| | |
|---|---|
| The mark | When the gate admits a transaction as zero-fee it sets a value on the transaction's context, and the package exports a helper that reads it. Only the gate sets it. It is not part of the transaction, and it is the same on every node. |
| The question | The gate reports whether a message type is in its fee-exempt set. |
| Done when | A handler reads the mark as set for a transaction the gate admitted and unset for one that paid a fee, including one that paid a fee and carries a fee-exempt message. The mark does not carry from one transaction to the next. The question answers for a listed and an unlisted type. |

As built and merged (2026-12-07): `feeexempt.Admitted(ctx)` reads the mark, and the gate's `IsFeeExempt(typeURL)` answers the question. The mark is also seen by messages a handler runs inside an admitted transaction.

**Part F2: checks when a block is proposed.** Open in the design (Q-53), and not built until it is answered. The Technical reference states the requirement: a zero-fee transaction that fails admission is never committed. Today a transaction check cannot see an earlier transaction in the same block, so a few zero-fee messages can fail in a block without being counted (stage 3's known limits). The Cosmos SDK's defaults do not close this.

## 8. Scenario tests

The design's scenarios become integration tests, named as the Scenarios document names them. Four were renamed on 2026-12-07 ("fails" for "is rejected", "rejected" for "dismissed"); the tests built in stages 3 and 4 are renamed in stage 4a. The Scenarios document now assumes five voting agents per operator and no limits on challenges.

| Scenario | First runnable |
|---|---|
| A normal day, end to end | Stage 6 |
| The chain halts across midnight | Stage 2a |
| A backlog clears at the catch-up pace | Stage 4; finalizations at 5 |
| Several dates voting at once | Stage 3 |
| A late vote fails | Stage 4 |
| Changing a vote, duplicates and the vote allowance | Stage 3; the reset steps at 5 |
| One voter group meets its threshold, another doesn't | Stage 4 |
| A validator's voting account needs a license | Stage 3 for the grant; stage 4 for the tally |
| Weights change while a date is voting | Stage 4 |
| Stakeholders vote their own stake | Stage 4 |
| A challenge is filed, then rejected | Stage 5 |
| An upheld challenge makes Nov 1–11 stale | Stage 5 |
| Stale dates reset out of order | Stage 5 |
| Claims and a reset in the same block | Stage 6 |
| Pausing and resuming | Stage 5; the claims part at 6 |
| A license revoked and re-issued on the same day | Stage 4 for vote weight. Reward validity is the Distributor App's. |
| A held reward, before and after the hold is released | Stage 6 |
| A double claim fails | Stage 6 |
| A forged proof using an inner node fails | Built in stage 1 for the tree; stage 6 for claims |
| A wrong snapshot height, fixed by an upgrade | Stage 7 |
| A license inflation attack, and recovery | Stage 7 |

## 9. Open questions

### The design's questions, by the stage they block

"Lean" is what this plan builds unless the design answers otherwise. An answered question names the decision that settled it. 32 of the design's 48 questions are open.

| Stage | Question | Lean |
|---|---|---|
| 2a | Q-31: how much of a network's emission is fixed in code | **Answered** by D-137: the distribution types, reward types and limits are all in each network's code. Stage 4a part 1. |
| 2a | Q-15: which proto package | **Answered** by D-134: `distro.v2`, as built |
| 2a | Q-21: how base precision is set | No longer asked: the precision is in the network's code (D-170). `base_decimals` stays, set in genesis or the deploying upgrade only, as built |
| 2a | Q-7: what the module provides for switching over | A first date per type, now in code (D-137), and an amount minted before, as built. No shadow voting (section 3). |
| 2a | Q-4: lockstep | Deferred. It is a configuration value now, and it must be false. |
| 3 | Q-1: late votes | No filtering in the first release, as proposed |
| 3 | Q-9: do the vote allowance and the grant limit bind transactions that pay a fee | **Answered** by D-142: yes, both. Admission counts a zero-fee message and the handler counts a paid one, on the same counter. Stage 4a part 3. This is not the one-vote-per-transaction limit, which stays zero-fee only (P-15). |
| 3 | Q-25: are voting-agent grants zero-fee | **Answered** by D-143: each network chooses. The module offers them as an optional fee-exempt list. Stage 4a part 3. |
| 3 | Q-26: raising one distribution's vote allowance | Not built until answered |
| 3 | Q-27: recording the app's implementation and version on a vote | Record it. The field is already in the vote. |
| 3 | Q-29, Q-45: where fee exemption lives, and its timing | **Answered** by D-128 to D-133: a shared package with limits in code, on `main`, shipping with this module |
| 4 | Q-2: keeping the tally within one block | Build as designed, with weights read once per block and shared between types (P-19, answered) |
| 4 | Q-3: license-weight changes for dates already voting | They apply at the next tally. One stored total leaves no other choice. |
| 4 | Q-6: how the License Module keeps the capped total | Option 2, as built (section 3). The question recommends it. **Superseded 2026-12-16 (stage 13):** the design made the license weights and the cap coded Distro configuration (D-176, D-178), and `x/license` keeps no vote settings, no holder weights and no capped total. |
| 4 | Q-12, Q-20: what a tally records; storing the trusted set's size | Record eligible totals, the groups and thresholds in force, and the trusted set's size, as built. The audit hash Q-12 recommends is not built until it is answered. |
| 4 | Q-13: the tally interval | 60 minutes, range 1 minute to 24 hours, which is the question's recommendation. The Technical reference has 10 minutes as the minimum; this plan keeps 1 for local testing (section 3). |
| 4 | Q-16: a root that has lost every vote | Rewrite the current round's set at each tally; keep earlier rounds |
| 4 | Q-19: which staking value is current bonded power | The power stored at the last validator-set update |
| 4a | Q-48: should the default coded configuration be versioned | `DefaultConfig()` as the Technical reference has it today. A test in this repository fails when a default changes, so a change is deliberate. |
| 4a | Q-52: a shared daily counter type in `feeexempt` | Distro builds its own counter, as the Technical reference specifies. It moves to a shared one if this is answered that way. |
| 4a | Q-51: how a type moves from shadow voting to paying | Not built (section 3) |
| 5 | Q-18: several open challenges per challenger | **Answered** by D-138 and D-144: no limit, per challenger or per distribution. The index built for a limit is not needed. |
| 5 | Q-49: where the slashed bond goes | **Answered** by D-139: a parameter chooses burn, the community pool or a recipient |
| 5 | Q-50: a challenger who refiles after every rejection | Not built until answered. The question recommends a bond that rises with each challenge on a distribution. |
| 5 | Q-46: what to keep after a reset | **Answered by D-169:** every round's votes and vote counters until the date is finalized; its tallies, voted roots and round record for good. Built in stage 10 |
| 5 | Q-47: a governance message that sets only the owner | Built (`MsgSetOwner`) |
| 6 | Q-33, Q-10: zero-fee self-claims, and recipients with no account | Claims pay a fee in the first release |
| 6 | Q-34, Q-37: claim rules and license holds | The fixed set of two rules; license holds in `x/license` (section 3) **Superseded 2026-12-16 (stage 13):** reward types have no claim rules; a network passes its own claim check (D-181), and `x/license` keeps no holds. |
| 6 | Q-5, Q-35: fraudulent licenses in past rewards; replacing a held wallet | Not built; wallet holds are the tool |
| 7 | Q-17: which errors | Audit against the Technical reference's catalogue **Answered 2026-12-17:** the Technical reference's catalogue, audited in stage 14; the list ships as `x/distro/ERRORS.md`. |
| Release | Q-53: should `feeexempt` check zero-fee transactions when a block is proposed | Not built until answered (section 7.2, part F2). The requirement behind it is real: today a few zero-fee messages can fail in a block without being counted. |

### This plan's own questions

| # | Question | Lean |
|---|---|---|
| P-1 | Does the Distributor App SDK team adopt the sort rule for reward-type totals (section 5.5)? | **Closed 2026-12-08.** The Tree Format now states the rule, byte order of the ID strings, and stage 8 part 1 follows it. The vectors in `x/distro/merkle/testdata` were regenerated for the new summary leaf and the new order, so any shared before are void. They still carry the two address encodings of P-27. |
| P-2 | With limits in code, what stays in the stored emission settings? `base_decimals` waits on Q-21, and `supply_cap` and `emitted_before` on Q-7. The 2026-12-07 design leaves both open and keeps no running total of what was minted. | Keep the three values, set at genesis or by an upgrade only, as built. **2026-12-14:** the design now checks what is minted against the schedule (D-164 to D-166) and has no fixed cap; the owner's word is to keep `supply_cap` and `emitted_before` as well **Superseded 2026-12-17 (stage 14):** the design's `supply.max_supply` (D-189) replaces the stored `supply_cap` and `emitted_before`, which are removed; `base_decimals` stays. |
| P-3 | Should a distribution store its reward-type limit amounts beside its allocation? | **Closed 2026-12-08.** D-148 stores neither. Stage 8 part 2 removed both, and the amounts are worked out each time the limits are read. |
| P-4 | The Technical reference says stake converts to tokens "by truncating per delegation", and the Plan says the rounding "follows governance". Governance does not truncate: it keeps exact decimals through the tally. | Follow the Technical reference, so stored stake totals are whole numbers, as built. Raise the mismatch with the design's authors. |
| P-5 | Rebuilding the capped total walks every holder in one block with no gas limit. Is that acceptable at 10,000 to 50,000 holders? | **Measured 2026-12-04** (section 7.1): about 30 ms at 10,000 holders and 200 ms at 50,000, in memory. Lean: acceptable, since it runs only on a governance change. **Superseded 2026-12-16 (stage 13):** no longer applies: `x/license` keeps no capped total (D-176, D-178). |
| P-6 | What does distro do on a chain where `x/license` has no vote weights set? | The license group has no eligible weight and blocks approval like any empty group (D-7). The network's genesis or deploying upgrade must set the weights before it enables the group. **Superseded 2026-12-16 (stage 13):** the weights are coded Distro configuration (D-176); a weight naming a license type the License Module does not have counts 0 and is logged at start-up. |
| P-7 | Do the memo rule and the one-vote rule apply to messages nested in authz or group executions? | Yes for the memo rule. A nested vote is never zero-fee, because the gate looks only at top-level messages, so the one-vote rule only needs the top level. |
| P-8 | The Technical reference takes a date as `YYYY-MM-DD` in messages, queries and events, and stores a day number. A query's response returns the stored record, so it shows the day number. | Follow the Technical reference. Settle in the proto review of stage 4a part 1. |
| P-9 | Cut an alpha tag for the Distributor App to vote against a testnet? | After stage 4a, not before: 4a changes the vote's summary leaf and most message shapes |
| P-10 | How does an upgrade correct a wrong snapshot record? The Scenarios document has the upgrade's migration do it. `SeedSnapshots` cannot: it refuses a date that already has a snapshot. | Export a keeper method that rewrites one date's snapshot record, for stale dates only **Built in stage 7 part 1** as `CorrectSnapshot`, for dates whose every distribution is waiting or stale. |
| P-11 | `MsgUpdateRewardType` replaces the description, claim rule and enabled flag together. | **Closed 2026-12-07.** Reward types are defined in code (D-137) and the message is removed in stage 4a. |
| P-12 | Which upgrade handlers does the app ship? | **Answered 2026-12-03: none** (section 3) |
| P-13 | `EventFinalizationBlocked` is emitted "once", which needs a stored marker. | Add a flag to the distribution in stage 5 |
| P-14 | A leaf whose recipient the bank module refuses can never be paid, so its distribution never closes. | Accept and document |
| P-15 | Does "one vote per transaction" also bind a transaction that pays a fee? | **Answered 2026-12-04: no.** The limit applies to zero-fee transactions only, through the list entry's `MaxPerTx`. A paid transaction may carry several votes. Each of them is counted against the agent's allowance (D-142). |
| P-16 | Are the license vote weights and cap changed through the License Module's existing settings message, which also carries the owner, or through a message of their own? | A message of their own, as built **Superseded 2026-12-16 (stage 13):** the message is removed; the weights and the cap change only by a software upgrade (D-176, D-178). |
| P-17 | License holds (Q-37): does the issuer choose a hold when issuing, or is every license of a type held? Does a hold end only when released, or expire? Who can release one? | **Answered 2026-12-07.** The issuer chooses at issue. A hold ends only when released. Releasing is an action the module's owner grants, like issuing and revoking. A working decision until the design answers Q-37. **Superseded 2026-12-16 (stage 13):** `x/license` keeps no license holds; a network holds rewards with its own claim check (D-181). |
| P-18 | The memo check looks inside governance proposals as well as authz and group executions, so a proposal carrying a Distro message cannot have a transaction memo. Wanted? | Keep it. A proposal has its own metadata field, and one rule for every wrapper is simpler than an exception. |
| P-19 | Build the tally as designed, or spread it across blocks? | **Answered 2026-12-04: build as designed,** reading each voter's weights once per block and sharing them between types. The client chain's block time is 15 seconds, so a tally of one to two seconds is acceptable. |
| P-20 | Does a vote still count at a tally after its agent's grant was revoked or its node deactivated? | **Answered 2026-12-04: no.** Validity is checked at the time of the tally, like everything else the tally reads. **Kept on 2026-12-07** although the rewritten Technical reference proposes that votes already cast stand after a revoke. No decision record covers it. To raise with the design's authors. Section 4.2 gives the rule on the new grant record. As built in stage 4a part 3, with one limit: a revoke and a new authorise in the vote's own block bring the vote back. |
| P-21 | The two `feeexempt` additions stage 4a needs (section 7.2, part F1) change a package that is on `main`. Where are they built? | **Answered 2026-12-07:** on their own branch from `main`, as fee exemption was. This branch is rebased onto `main` again once they are merged there. |
| P-22 | Does `nodelabsd` make authorise and revoke fee-exempt (D-143 leaves it to each network)? | **Answered 2026-12-07: no.** They are paid messages on `nodelabsd`. The module still publishes the optional list, as the design requires, and it is tested against a gate built in the tests. |
| P-23 | A license type's vote weight is a whole number in `x/license`. The design makes it a decimal. | Keep whole numbers. Distro reads a holder's capped weight and the total, and never a weight itself. Raise it with Q-6. **Superseded 2026-12-16 (stage 13):** the weights are decimals in Distro's coded configuration (D-176). |
| P-24 | Stage 4's tally record carries four figures the design's does not: votes counted, votes skipped, whether the groups were valid, and how many roots were seen. | Keep them. The skipped count is what shows the validity rule (P-20) at work. |
| P-25 | The design's ranges slow a local test chain: a challenge period of at least 24 hours, and a tally interval of at least 10 minutes. | **Answered 2026-12-07: both minimums stay as built** (section 3), 0 for the challenge period and 1 minute for the tally interval. A network's testnet and mainnet set longer values. The voting period's minimum of 1 hour is unchanged. |
| P-26 | A type whose first date is before the upgrade needs a seeded snapshot for every date up to the day before the upgrade block (stage 4a part 2). The heights for the days after the release is built are not known when the handler is written. Who supplies them? | The handler reads them from a source available in the upgrade block, or the network avoids the case by giving each type a first date after the upgrade, as the switch-over in section 10 does. Raise with the design's authors: the Technical reference does not say. |
| P-27 | The Tree format document says an address is 20 or 32 bytes, left-padded to 32. That lets a 20-byte address and a 32-byte one share a leaf field, which stage 6 part 1 closed by refusing a 32-byte address that starts with twelve zero bytes (audit finding 1). The document and the Distributor App SDK's encoder need the same rule. | Add one line to the Tree format document and tell the SDK team, with the two new test vectors. |
| P-28 | The Technical reference makes a node refuse to start when a reward type's last date is before its distribution type's newest distribution. A type keeps getting dates after one of its reward types ends, so the rule stops every restart from the day after (stage 7 part 2, audit finding 1). The module now holds a reward type's last date to the dates whose stored summaries name it. The same audit added three rules on a vote that the reference does not state: a reward count no larger than claims can prove, no total without leaves, and the implementation ID held to `limits.max_text_bytes`. The design saved late on 2026-12-07 now states the third itself, as `limits.max_implementation_id_bytes`; the start-up rule and the other two vote rules are still not in it. | Correct the Technical reference's start-up list, and add the three vote rules to its message section. Tell the Distributor App team: a vote for a tree with no leaves must state zero totals. |
| P-29 | The Technical Reference makes a node refuse to start when "the limit rules don't cover a type", and D-150 says a failing limit rule never halts the chain. It does not say which date the check reads. | **Answered 2026-12-08:** the checks on limit rules refuse only at genesis and log at a later start (section 3); the coverage check reads each type's first date not yet finalized. Tell the design's authors. **Also answered 2026-12-08:** a genesis import inside an upgrade (`ReplaceEarlierModule`) keeps refusing as genesis does. If the new rules are wrong the chain stops at the upgrade height with the earlier module's state untouched, and the upgrade can be skipped; logging instead would leave the earlier module deleted and nothing paying. A chain's upgrade test from state shaped like its mainnet catches this before release. |

## 10. Deploying on a chain, and replacing TSC's module

**For any chain.** The app:

- defines its distribution types, reward types and limit rules in code, and passes them to the keeper with a coded configuration built from `DefaultConfig()`. The reward denomination has no default and must be set;
- adds the module's `BeginBlock` in any position, and the memo check to its transaction checks;
- passes the module's required fee-exempt list (the vote) and its admission check to its `feeexempt` gate, and the optional list (authorise and revoke) if it wants those zero-fee (D-143). The node refuses to start if the vote is left out;
- gives the module account the permissions in the module's exported list, and passes a community pool keeper if slashed bonds are to go there (D-139);
- calls the module's test helper in its own tests, so a mistake in its types or limit rules is caught before release.

**Checks at start.** The coded types are checked against stored state after genesis and at the first block after each start (section 4.2). A node whose code and state disagree refuses to start, with an error that names the rule. A reward type's last date may pass while its type carries on; what the code may not do is end or drop a reward type on a date whose stored summary names it (stage 7 part 2). A type's first date cannot change once the type has distributions. Until then an upgrade may move it, and the stored record follows (stage 4a part 2).

**The deploying upgrade.** Some parameters have no usable default, so a default genesis is not a working configuration. The module exports one entry point, `ReplaceEarlierModule`, that deletes every key in the `distro` store, validates the genesis state it is given, and runs genesis with it. The chain's handler reads what it needs from the old module first, calls the entry point, and sets the module's entry in the version map itself. Store prefixes start at 1 and prefix 0 is never used, so an old entry left behind is never read as new state. A chain with no earlier `distro` module adds the store in its upgrade and may call the same entry point. This repository's app ships no handler (section 3).

**The module account.** The app declares the `distro` module account with the minter permission, which claims need, and with the burner permission if slashed bonds may be burned. The node refuses to start without the minter permission. Where an earlier module left an account stored at that address without one of them, the handler rewrites the stored account with the new permissions, keeping its number and balance, before the burn destination is set and before the first date is finalized. Until it does, the burn destination is refused and a slashing ruling fails, and every claim fails with `ErrMinterUnavailable`. An ordinary account at that address must be replaced by a module account, or filing a challenge fails.

Genesis now closes the route to that state (2026-12-09, audit finding 1). It stores the module account, with the app's permissions, when none is stored, so nothing can put an ordinary account there afterwards. It refuses to run, with `ErrMinterUnavailable` and before writing anything, when the account stored at the address is not the `distro` module account. `ReplaceEarlierModule` runs genesis, so a handler must rewrite or create the account before calling it; TSC's does. The audit found no way for an account without a grant to take, over-mint, double-claim or redirect rewards; this was a way to stop claims, not to move funds. It was not reachable on TSC's mainnet or testnet, where the account is already stored with both permissions.

**Snapshots.** They run from the earliest type's first date (D-135). A type whose first date is the day after the upgrade needs none seeded, which is the case in the switch-over below. A type whose first date is in the past needs a snapshot for every date from it to yesterday: the handler seeds them with `SeedSnapshots`, or the genesis state carries them. A seed must run up to the day before the upgrade block, so the handler supplies a height for every date, including the days between the release being built and the upgrade running (P-26). The module cannot check that a seeded height is the last block before that midnight.

**A first date before the upgrade day (2026-12-09).** The owner asked whether a network can set its first date to 1 January, upgrade on 9 January, and have the upgrade backfill the dates between. It can, and TSC does not plan to (its first date is on or after its upgrade day). The handler puts one snapshot per ended date, first date to yesterday, in the genesis state it passes to `ReplaceEarlierModule`. `SeedSnapshots` cannot be used for this, because the entry point clears the store and then refuses a past first date with no snapshots. The upgrade block creates and opens every backfilled date of every type, in date order, and nothing for the upgrade day, whose snapshot is recorded at the next midnight as usual. The network must not have paid those dates another way.

Testing this found a gap, now fixed. `ReplaceEarlierModule` took the genesis state's snapshots with only genesis validation, which checks for gaps and negative heights. It accepted a run that stopped before yesterday (the days left over were then recorded at the upgrade block's height less one, and paid from it), a height at or above the upgrade block's, decreasing heights, and a snapshot for the upgrade day or later (which was kept, so that day was never recorded properly). It now applies the rules `SeedSnapshots` applies to a seed into an empty store, before the store is cleared, and refuses with `ErrInvalidSeededSnapshot`. An ordinary start from a genesis file is unchanged: there a run that stops early is the export of a halted chain and is correct. Tests: the backfill of eight days for two types, with one date taken through vote, finalization and claim and the state exported and imported; six refusals, each leaving the old store untouched; and the past first date with no snapshots.

**Switching over.** A network switches in one upgrade (section 3). Call the UTC day the upgrade lands on U.

| | |
|---|---|
| Dates up to and including U | Paid by the old mechanism. Its last mint happens before the upgrade block. |
| Dates from U+1 | Paid only by this module. Each type's first date in code is U+1, so each date is paid by exactly one system. The upgrade date is therefore fixed when the release is built. If the upgrade lands on another day, the first date is wrong: a later day leaves dates unpaid by either system, and an earlier day needs seeded snapshots. |
| Amount minted before | Set once, in the genesis state the handler passes in (P-2) |
| First payouts | Once enough voters have authorised voting agents for a root to be approved, plus the voting period and the challenge period |

If roots do not agree after the upgrade, or a fault is found, the affected type is paused or simply stays unapproved. Dates keep being created, rewards accrue, and they are paid once the cause is fixed. The old mechanism is gone, so there is no fallback without another upgrade.

**Rehearsal.** Everything a phased rollout would prove is proved on a testnet that mirrors mainnet: a full day through to claims; an upheld challenge, reset and second round; a pause and a resume with a delay; a halt across midnight; the deploying upgrade against mainnet-shaped state; several apps calculating from mainnet-shaped data; operators authorising voting agents starting from none. A testnet does not show whether mainnet's real voters are set up. Grants cannot exist before the upgrade, and a shortfall delays the first payouts without losing them.

**TSC.** The shared module carries no TSC-specific code. TSC's schedule is the Technical reference's worked example and is this repository's test case for the arithmetic. With the package at `distro.v2` (D-134), TSC can keep its old `distro.v1` message types registered for decoding historical transactions.

Decided for TSC on 2026-12-08. The work itself is in TSC's repository, not this one:

| | |
|---|---|
| Releases | TSC is built against a local copy of this repository until its testnet rehearsal. Before the rehearsal this branch is merged and every module tagged. |
| Upgrade | One upgrade, named `v4.3`, with every node switching at the same block. It goes through a governance proposal, as TSC's `v4.2` did. |
| First dates | One binary for every TSC network. Each type's first date comes from a table in TSC's code keyed by chain ID, since its mainnet and testnet upgrade on different days. |
| The old mechanism's last mint | Everything TSC's old schedule allows up to the day before the first date is minted. The upgrade handler mints it, to the old mechanism's receiving address, before it reads the supply. The old limit is on total supply and lets a shortfall be minted later; this module's limits are per date and carry nothing over. A network whose supply is already above the old limit mints nothing. |
| The first date and the upgrade day | Because the handler mints through the day before the first date, a first date later than the day after the upgrade leaves no date unpaid. The first date is fixed in the release. On mainnet it is 2027-01-01 (decided 2026-12-11, as TSC's design has it), with the upgrade planned for the second half of December 2026, so mainnet needs no dates filled in behind it. The upgrade may land on the first date or any earlier day: TSC's handler accepts a first date on or after the upgrade day and mints through the day before it (2026-12-31 for that date). Where the two are the same day, the old mechanism must not be used that day before the upgrade block, or that day is paid by both; the owner accepted this on 2026-12-09, one day's emission being the most at stake. |
| Values that differ by network | The module's owner address and the old schedule's start date are set per chain ID, beside the first dates. On mainnet the owner is the address that owns `x/license` and `x/network` there (decided 2026-12-09, replacing a new key for each network); the testnet keeps its own distro owner. The handler gives no grants; the owner gives them by message after the upgrade (confirmed 2026-12-09). |
| Launch values | The upgrade writes every parameter, and none is left unset (2026-12-09). The challenge bond is 100 TSC, raised from 50 on the day it was set, and may change again. Slashed bonds go to the community pool. Two voter groups are on at launch, validators and trusted members; the license and stakeholder groups are off (decided 2026-12-09). The license vote weights are still set, so the license group can be turned on later by a parameter change. The validator threshold is 51% and the trusted threshold is 75% (decided 2026-12-11: the thresholds follow TSC's design, whose numbers came from the business; they replace 66.7% and the 100% of 2026-12-09). The two groups that are off hold a threshold of 0 (D-156). The upgrade seeds no trusted member on any network and refuses to complete if any is stored. The members are added by `MsgAddTrustedMembers` on upgrade day, by a holder of `trusted.add` or by governance, and their addresses are kept out of every repository (decided 2026-12-09). The upgrade grants no action; the owner gives every grant by message afterwards. A trusted group with no members is never met, so no root can be approved until the members are added. Every voter needs a voting agent, which is a licensed, active node under its own account, so each validator and each trusted member needs one before a root can be approved. Until the owner gives the review and ruling grants, a challenge can be filed and nobody can rule on it. |
| Size | Tested on real binaries with state shaped like mainnet's (52,487 licenses, 1,835 holders, with delegations and lockups), on one and on four validators, and at one license per holder at that size, at twice it and at half. Every run passed, with no consensus round above 0, and the upgrade block took under 1 s. The license types' own maximum is 240,000 Trust and 200,000 Nano, counting active licenses. A single node at that maximum, one license per holder, passed: the upgrade block took 13.2 s from the handler to the commit (2.4 s for 200,000 Nano holds, 4.8 s for the vote weights, 6.0 s for the commit), the node peaked at 8.1 GiB, and the blocks after it were back to about 1 s. Supply, holds and vote weights were exact, the invariants passed, and an export imported to the same state. Four validators at the maximum were not tested: four nodes of that size do not fit in the test machine's 36 GiB. The first block after a real 00:00 UTC on real binaries is not yet measured. |
| Nano licenses | The handler places a hold on every active Nano license, dated by the license's start date (section 7.1). The chain never ends a hold by itself; ending it after a period such as 90 days is a policy of whoever holds the release grant. |
| Amount minted before | Read from the total supply in the upgrade block, not written into the release. |
| Voting agents | Authorizing and revoking a voting agent pay a fee on TSC (D-143 leaves it to each network). |
| Nodes on older software (2026-12-18) | TSC's nodes run software that reads `max_gasless_gas` and `max_gasless_msgs` from the network settings and declares the first as the gas of every zero-fee transaction. They must keep working after `v4.3`. TSC turns on the exception of stage 18 with the values its settings hold today, 700,000 and 10, for the messages those nodes send: the status update, activation, deactivation and TSC's two attestation messages. The vote is not among them. The values are in TSC's code, not stored, and governance cannot change them. `v4.3` sets no end; a later upgrade removes the exception. |
| The module account | TSC's mainnet `distro` account already has the minter and burner permissions (read 2026-12-08). The handler checks this and rewrites the account only where a network's differs, and creates it where none is stored. |
| The stored module version | TSC stores its old module at consensus version 2. TSC sets this module's consensus-version offset to 2, so it reports 3 there and the stored version rises, as TSC's design asks (2026-12-11; before that it reported 1 and the stored version went down). The module has no migration from 2, so TSC's handler sets the version it passes to the SDK for `distro` to the reported one, which makes the SDK run none; with that line removed the upgrade fails with "no migrations found". TSC's upgrade tests and both rehearsals assert version 3. |
| Values aligned with TSC's design (2026-12-11) | Halving cycles of four calendar years from 2025-03-29 in place of 1,461 days; the two are the same until 2097, when the cycle that crosses the year 2100 has 1,460 days. Algorithm version 1 takes effect on the schedule's origin date. Coded configuration: extension maximums of 7 days, proof depth 32, 100 claims per message, 1 finalization per block, 500 records pruned per block (TSC's design leaves that last figure to be decided). A claim of 100 items was measured at 4,832,993 gas and 74,543 bytes against a tree of 250,000 leaves, and 5,316,979 gas and 122,341 bytes at the full proof depth; TSC's mainnet sets no block gas limit and allows blocks of 22,020,096 bytes. Not changed: the license vote weights (100 for Trust, 5 for Nano, at most 20,000 per holder, in `x/license`), which TSC's design gives as decimals among the Distro parameters and which wait on the question raised that day; and the supply cap, which this module enforces. |
| Rehearsals after the alignment | On real binaries, 2026-12-11. With a first date 14 days after the upgrade (mainnet's shape): a binary carrying the wrong date was refused, the supply after the upgrade equals the old limit through the day before the first date, no snapshot or distribution exists yet, and the trusted members were added by message and counted. With a first date 3 days before the upgrade (a chain outside the network table): six distributions opened for voting. Both report module versions distro 3, network 3, license 4. |
| Owed after stage 10 (2026-12-14) | Not yet made in TSC's repository. From TSC's design of 2026-12-14: the Nano reward's date attribute is `available_date`, the license's start date plus 90 days, on every Nano reward; the Nano license type gets a hold period of 90 days in the upgrade, and existing Nano licenses are held under their start date plus 90 days (section 7.1); genesis registers algorithm version 2, in effect from 2026-07-04, with no precision; the limit rules take the precision by cycle, 8 decimal places for cycles 1 to 3 and one more every 3 cycles up to 18, and give the schedule; the old mechanism's last mint is worked out from the same schedule total the supply check uses; the supply check is on for mainnet with a base of 0, to confirm. The check and its base must be values per network: a test network forked from mainnet has minted coins the schedule does not count. The fixed 21,000,000 cap stays. TSC's design sets the upgrade for 2026-12-22, with a decision on 2026-12-15 whether the release is ready. |

## 11. Risks

- **The design has been rewritten twice under built code.** Stage 2a and now stage 4a each rework stages that were finished and audited. The documents are still drafts, no decision has been confirmed by a person, and 32 of 48 questions are open, so a third rewrite is possible. Stages 5 and 6 are new code and carry less of this risk than building further on stages 1 to 4 would have.
- **Stage 4a changes audited code without adding a feature.** Each part is audited again, and every stage 3 and stage 4 scenario has to pass with unchanged figures after part 2.
- **Points where this plan and the design documents disagree** (section 3): shadow voting, where the license weights live, and whether a revoked agent's vote counts (P-20). The last is a rule of the tally, and the two sides give different results for the same votes, so it is the one to settle first.
- **Types' first dates are in code.** A release fixes the upgrade date of every network that deploys it (section 10).
- **Zero-fee transactions that fail admission can still reach a block** until the proposal-time checks exist (Q-53). The exposure is small and known; it is a release question, not a stage 4a one.
- **Tally cost.** A real constraint, not a formality (Q-2). Measured at up to two seconds for 50,000 voters with the stakeholder group. Stage 4a part 2 measured it again: the same or lower, except one cold run of two types in a block at 5.6 s.
- **Byte-level drift from the Distributor App SDK.** Mitigated by shared test vectors. The summary leaf changed in stage 4a and again in stage 8 part 1, so vectors shared before `x/distro` stage 8 are void. The layout and the sort rule now follow the Tree Format document, and the Python cross-check runs with the tests.
- **Weight can move after roots are visible.** An accepted trade-off of the design. Stated so nobody treats it as a bug in review.
- **Adoption.** Every bonded validator counts in the validator total, so validators without a licensed voting agent count against every root.
- **No fallback to the old mechanism** after a network's upgrade (section 10).
- **A challenger can hold up a distribution** by refiling after each rejection, for one bond a cycle, now that challenges have no limits (Q-50).
- **Rebuilding the capped total** in one block is measured in memory only: about 200 ms at 50,000 holders (P-5, section 7.1).
- **The vote's gas and size figures are fixed in code.** If they are set too low, valid votes cannot be sent with no fee until a coordinated upgrade. If the largest vote does not fit under a chain's ceilings, the chain has to raise them in the same upgrade. The same holds for authorise and revoke on a chain that makes them fee-exempt.

## 12. Not in this plan

- Shadow voting and a phased rollout. Left out for now (2026-12-07), although the design plans it (Q-7, Q-51).
- Lockstep (deferred, Q-4)
- Operator power caps (D-124)
- Challenges with evidence the chain can check (Q-22) and governance overrides for stuck challenges (Q-23), both deferred in the design
- Anything against repeated challenges, until Q-50 is answered
- A vote for stake holders without a voting agent
- Zero-fee self-claims, until Q-33 is answered
- The audit hash at approval, until Q-12 is answered
- Proposal-time checks of zero-fee transactions, until Q-53 is answered
- The Distributor App SDK, the Node Software and the claim screen
- TSC's upgrade handler and upgrade date, beyond section 10

## 13. Sources

Read in full on 2026-12-07 for revision 21: the four Distro Module documents (Plan, Technical reference, Tree format, Scenarios), all 122 decisions (D-1 to D-147) and all 48 questions (Q-1 to Q-53) of the Node Labs SDK product, and the fee-exemption plan on feature F-43, which had not changed. All four documents are drafts. The built code was compared with the Technical reference's state, parameters, configuration, messages and block-processing sections; section 4.2 is the result.

Read on 2026-12-16 for revision 47: the Node Labs SDK product's 152 decisions and 52 questions, the Distro Module's Plan, Technical reference, Tree format and Scenarios as saved at 17:21 and 17:37 UTC, and the TSC Blockchain and TSC Node Apps products' documents and decisions as saved by 18:05 UTC, for what a network's own code needs from the module. Copies are kept outside the repository.

Read on 2026-12-15 for revision 46: feedback items FB-4 and FB-6 as saved at 18:53 and 18:58 UTC, read again at about 19:10 UTC when they were in review and unchanged.

Read on 2026-12-15 for revision 45: the Node Labs SDK product's feedback items FB-1 to FB-6, its 139 decisions and 52 questions, and the Distro Module's Plan, Technical reference and Tree format as changed that day.

Earlier revisions: revision 11 read the design as it stood on 2026-12-03 (three documents, 102 decisions, 42 questions). Revision 12 read decisions D-128 to D-133, the rewritten F-43 plan, and `docs/fee-exemption-implementation-plan.md` (revision 11) and `feeexempt/README.md` on `main`. The stakeholder tally was checked against the SDK's governance tally at the pinned version, v0.53.8.

Not read for this revision: the Distributor App product's documents, and the License Module, Network Module and Module Access features, which have no documents yet.
