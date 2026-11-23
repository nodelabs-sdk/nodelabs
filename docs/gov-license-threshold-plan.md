# License threshold on governance — implementation plan

*Status: revision 6, 2026-11-23. Stages 0 to 5 are implemented and committed on `feature/license-governance-threshold`, with one round of code review applied. Not pushed, not merged. Section 2 lists what is decided; section 9 lists what is not.*

Revision 6: the vote-erasing problem in the EVM gov precompile (LG-8) was confirmed on a local testnet and fixed. Fixes from code review are in: every upgrade handler now sets the voting params and runs the guard, and the tally no longer validates the voting params.

Revision 5 records the state of the implementation: the forced rejection in 5.2 passed its tests, the license tally reads votes in its own walk (5.1), and two questions came out of the build (LG-8, LG-9).

This is the build plan for making every governance proposal need the approval of license holders as well as stakers. It covers the rules, how they fit into the Cosmos SDK's `x/gov`, what changes in `x/license`, and the order to build it in.

It was written against Cosmos SDK v0.53.8 and cosmos/evm v0.6.4, the versions this repository pins. File and line references are as of the date above.

The design comes from `x/gov` and `x/license` as they are today. It does not use or depend on the Distro V2 design, and nothing in it is built for distro.

Revision 4: everything lives in `x/license`. The separate module planned in revisions 1 to 3 (`x/licensegov`) is dropped, and with it the new store and the upgrade store loader. Revision 3 made the license quorum and thresholds params, set the upgrade as its own, removed distro, and renumbered open questions `LG-n` so they do not collide with the `Q-n` ids in the distro plan.

## 1. Summary

- A proposal passes only if it passes the stock stake tally **and** a license tally. The stake tally is unchanged.
- The license tally is added through `x/gov`'s custom tally function hook (`WithCustomCalculateVoteResultsAndVotingPowerFn`). `x/gov` is not forked.
- The hook cannot add a pass condition directly, so the function forces a rejection by a specific return value (section 5.2). **This mechanism is derived from reading the gov code and has not been run.** Stage 0 proves it before anything else is built.
- Two license types count: full node and nano node. A nano license carries 1/20 of a full license's vote. Each holder's weight is capped at 200 full-node equivalents.
- The counted types, the weights and the cap are fixed in code. The license quorum, threshold and expedited threshold are params, starting at the stake values.
- There is no switch and no exemption. If license holders do not vote, no proposal passes. This is intended and there is no recovery path.
- All of it is in `x/license`: a maintained capped total, the voting params, the tally function, a gov hook and a per-proposal license tally record with its own query. There is no new module and no new store.
- It ships as its own chain upgrade.

## 2. Decisions so far

All made in review on 2026-11-23.

| Decision | Note |
|---|---|
| License approval is a requirement of the chain, from the whitepaper. If license holders do not vote, no proposal passes. | No recovery path for a stalled governance is wanted. |
| **All or nothing.** The check applies to every proposal, including param changes and software upgrades. No enable switch, no exemption by proposal type. | It must not be possible to disable it through governance. Applying it to some proposal types only was reconsidered and rejected. See LG-1 for how this holds now that the thresholds are params. |
| **Strict zero rule.** With no active counted licenses, no proposal passes. | An automatic pass was considered and rejected: whoever can revoke every counted license could switch the check off. |
| The license threshold is yes-weight over non-abstaining weight. A license quorum against all eligible weight is mandatory. | Mirrors gov's own quorum and threshold. |
| Licenses count only for holders who vote themselves. | A validator's vote still carries its non-voting delegators' stake, as in stock gov. It does not carry their licenses. |
| Two license types count: full node and nano node. Both have a max supply on the live network. | On TSC these are `tsc.node.trust` (max supply 240,000) and `tsc.node.nano` (max supply 200,000). |
| A nano license carries 1/20 of a full license's vote. | Implemented as whole units: nano = 1, full = 20. |
| Per-holder cap of 200 full-node equivalents (4,000 units), across both types combined. | Required in the first version. |
| **The counted types, the weights and the cap are fixed in code.** | A param for these is attack surface. They sit in each chain's app, because type ids differ by chain. |
| **The license quorum, threshold and expedited threshold are params.** | Only these three. They start at the stake values. |
| Expedited proposals have their own license threshold. | One quorum serves both, as in gov. |
| **Everything lives in `x/license`.** No new module. | A separate module would have held three params and a table of records and computed nothing of its own. |
| It ships as its own chain upgrade. | Not combined with any other module's upgrade. |
| This plan does not consider Distro V2. | The capped total in `x/license` is built for governance only. |
| Who can issue counted licenses is managed outside this plan. | Raised as a risk in review; under control. |
| Gov's own tally numbers stay the true stake tally. The license tally is shown separately. | Section 5.5. |

## 3. What the gov hook allows

`x/gov` lets an app replace the function that turns votes into totals. Five facts about it shape the whole design.

| Fact | Consequence |
|---|---|
| The function returns only total voting power and the per-option results. Quorum, veto and threshold are checked afterwards in `Keeper.Tally`, which cannot be replaced. | A second pass condition has to be expressed through those two return values. |
| If the function returns an error, the gov EndBlocker returns it and the chain halts. | A failed license check must never be an error. |
| The default function is unexported, and it uses the gov keeper's private staking and account keepers. | The new function copies the default body and holds its own staking keeper and address codecs. The gov keeper's `Votes`, `Params` and `Proposals` collections are exported and usable. |
| The stored `final_tally_result` is built from the results map only. Total voting power is used for the pass/fail arithmetic and then discarded. | Total voting power can be changed without falsifying anything that is stored. |
| The function also runs for the `TallyResult` query while a proposal is in its voting period. | Anything it writes must be safe to repeat. Writes on the query path are discarded. |

After the tally, the EndBlocker saves the proposal and then calls the `AfterProposalVotingPeriodEnded` hook. Because `Proposals` is exported, that hook can rewrite the saved record. A hook error is logged and ignored, so it cannot halt the chain.

## 4. The rules

### 4.1 Weights

| Term | Meaning |
|---|---|
| Unit | The weight of one nano license. A full license is 20 units. |
| Holder units | 20 × the holder's active full licenses + their active nano licenses. |
| Capped units | Holder units, limited to 4,000 (200 full-node equivalents). |
| Eligible weight | The sum of capped units over every holder, whether or not they voted. |
| Voted weight | The sum of capped units over holders who voted on the proposal. |

Example: a holder with 150 full and 2,000 nano licenses has 5,000 units and votes with 4,000.

Weights are read when the tally runs, not when the vote is cast, the same as stake in stock gov. A license belongs to one holder at that moment, so it cannot be counted twice. A voter who splits their vote across options has their capped units split in the same proportions, as stake is.

"Active" means not revoked. `x/license` does not enforce `end_date`, so an expired license that has not been revoked still counts.

### 4.2 The license check

Checked in this order. The first failure is the recorded outcome.

| # | Condition | Outcome if it fails |
|---|---|---|
| 1 | Eligible weight is greater than zero. | `NO_ELIGIBLE_LICENSES` |
| 2 | Voted weight ÷ eligible weight is at least the license quorum. | `QUORUM_NOT_MET` |
| 3 | Voted weight minus abstain weight is greater than zero. | `ALL_ABSTAINED` |
| 4 | Yes weight ÷ (voted weight − abstain weight) is greater than the license threshold, or the expedited license threshold for an expedited proposal. | `THRESHOLD_NOT_MET` |

The comparisons match gov's: quorum fails when strictly below, threshold passes when strictly above. No-with-veto counts as no. There is no license veto.

### 4.3 Combined outcome

| Stake tally | License check | Result | Deposits |
|---|---|---|---|
| Passes | Passes | Passed | Refunded |
| Passes | Fails | Rejected | Refunded |
| Fails | Either | Exactly what stock gov does | Stock rules, including burn on veto or failed quorum where the gov params say so |

A failed expedited proposal is converted to a regular one and tallied again later, as in stock gov. The stock tally deletes the votes at the first tally, so voters vote again. A license failure follows the same path, and the second tally uses the regular license threshold.

## 5. Design

### 5.1 The tally function

One function, in its own package inside `x/license`, passed to the gov keeper at construction. It does the following.

1. Walks the votes once to read each voter's capped units and add them to the license results by option. As built, this is its own walk ahead of the stake tally, not part of it, so the copied code stays verbatim and the live query can run the same code. The cost is a second pass over a proposal's votes.
2. Runs the stock stake tally, copied verbatim: walk the votes, record validator votes, deduct delegators who voted themselves, delete the votes, then add the validators' remaining power.
3. Reads eligible weight and the voting params, and evaluates the license check (4.2).
4. Re-runs gov's own stake checks on the stake result: bonded tokens above zero, quorum, all-abstain, veto, and the regular or expedited threshold. This is about 20 lines copied from `Keeper.Tally`.
5. If the stake checks fail, returns the stock values untouched.
6. If the stake checks pass and the license check fails, returns the forced rejection (5.2).
7. Writes the license tally record and emits an event.

The voter's address is re-encoded from the vote key's bytes before the license read, so it always matches the canonical form `x/license` stores holders in.

The function has its own package because it contains code copied from the SDK. Keeping that code in one place makes it easy to compare against the SDK on every version bump.

### 5.2 Forcing a rejection

When stake passes and licenses fail, the function returns the true results and a raised total:

`total = abstain + yes ÷ threshold + 1`

where `threshold` is the gov threshold that applies to the proposal (expedited or regular). Gov then computes yes ÷ (total − abstain), finds it below the threshold, and rejects.

Why this is safe, from reading `Keeper.Tally`:

- The stake tally passed, so the true total is smaller than the raised one. Quorum still passes and the veto ratio only falls, so neither burn path can trigger. Deposits are refunded.
- Total minus abstain is at least 1, so nothing divides by zero.
- Gov's param validation requires the threshold to be positive, so the division is always defined.
- The `+ 1` is a whole unit of margin against 18-decimal rounding.
- `final_tally_result` is built from the results, which are untouched.

### 5.3 The capped total

Eligible weight has to count every holder, so it cannot be computed cheaply at tally time. `x/license` maintains it.

| Change | Detail |
|---|---|
| Voting configuration | The counted type ids, their weights and the cap, given to the keeper at construction as an option. A keeper built without it keeps no total and runs no license check, so other chains are unaffected. |
| New state | One stored number, the capped total. A holder's units come from the two per-type counts the module already stores, so no per-holder state is added. |
| Maintenance | Every write to a holder's counts goes through one pair of functions in `x/license/keeper/keeper.go`. They compute the holder's capped units before and after and adjust the total by the difference, once per holder and type in a batch. Measured cost: about 4,500 gas for a single issued license below the cap, and about 45 per license in a batch of 100. |
| Rebuild | A function that recomputes the total from the stored counts. Used by the migration and whenever the configuration changes in an upgrade. |
| Migration | Store version 2 → 3, backfilling the total. |
| Invariant | `CheckInvariants` also checks the stored total against a recomputation. |
| New reads | A holder's capped units, and the capped total. |
| Genesis | The total is not exported. It is derived on import, as the per-holder counts already are. |

There is no license transfer message today. If one is added, it must go through the same two write functions.

### 5.4 What else `x/license` gains

| Part | Content |
|---|---|
| Voting params | License quorum, license threshold, expedited license threshold (5.6). Stored as their own item, separate from the module's existing `Params`. |
| Message | A new `MsgUpdateVotingParams`, signed by the module authority, which is the gov module account. It replaces all three values. |
| Tally records | One per tallied proposal: weight for each option, voted weight, eligible weight, the quorum and threshold applied, the license outcome, whether the stake tally passed, and the block height. |
| Tally function | Section 5.1. |
| Gov hook | Rewrites `failed_reason` after the tally (5.5). Does nothing while a proposal is still in its voting period, which is the state after an expedited conversion. |
| Queries | The voting params. The license tally for a proposal: during the voting period it is computed live by reading the votes without deleting them, and afterwards it is the stored record. |
| Genesis | Two new fields: the voting params and the tally records. Runs the startup guard (section 7). |
| Not present | A switch, any voting param other than the three above, begin or end blockers. |

**Why the voting params are a separate item.** The module's existing `Params` holds only `owner`, and the existing `MsgUpdateParams` replaces the whole set. An empty owner is valid. If the thresholds were added to that set, a proposal meant to change a threshold that left the owner field blank would remove the module owner. A separate item and message means a threshold change cannot touch the owner, and an owner change cannot touch the thresholds. Only the authority can change the voting params; the module owner cannot.

A proposal that changes the voting params is tallied like any other, so it needs license approval at the values in force when it is tallied.

### 5.5 Display

Gov's tally has a fixed shape: four numbers, in both the stored proposal and the `TallyResult` query. The EVM gov precompile's `getTallyResult` reads the same query. License numbers cannot be added to it without forking gov's protos.

| Surface | What it shows |
|---|---|
| Gov's four numbers | The true stake tally, always. |
| Proposal status | `REJECTED` when either check fails. |
| `failed_reason` on the proposal | Stock gov writes "proposal did not get enough votes to pass" on every rejection. When the license check failed, the hook replaces it, for example "license quorum not met: 120,000 of 1,000,000 eligible units voted, 334,000 required". If the stake tally failed too, the text names both. |
| License tally query and CLI | The full license tally, live during voting and stored afterwards, for passed and rejected proposals alike. |
| Event | A license tally event in the block where the proposal is tallied. Gov's own event still says `proposal_rejected`. |

A proposal rejected by licenses alone will show a passing-looking stake tally with status `REJECTED`. A front end must read `failed_reason` or the license tally query to explain it. Whether third-party explorers show `failed_reason` for rejected proposals has not been checked.

### 5.6 Fixed values and params

**Fixed in code.** Go constants in the chain's app, passed to the license keeper when the app is built. None is stored, so none can be changed by a transaction or a proposal.

| Value | Setting on TSC |
|---|---|
| Counted types | `tsc.node.trust` (full node) and `tsc.node.nano` (nano node) |
| Weights | `tsc.node.trust` = 20, `tsc.node.nano` = 1 |
| Per-holder cap | 4,000 units (200 full-node equivalents) |

Changing any of these requires an upgrade handler that rebuilds the capped total. A change without the rebuild would leave the total silently wrong (LG-3).

The type ids are specific to a chain: TSC's are `tsc.*`. `nodelabsd` in this repository uses `nodelabs.node.trust` and `nodelabs.node.nano`, and its local testnet script must seed both. TSC's app needs the wiring in section 5.7 with its own ids.

**Voting params.** Stored in `x/license` and changed by governance proposal.

| Param | Starting value | Stake param it mirrors |
|---|---|---|
| `quorum` | 0.334 | gov `quorum` |
| `threshold` | 0.5 | gov `threshold` |
| `expedited_threshold` | 0.667 | gov `expedited_threshold` |

The starting values are the SDK's gov defaults. Neither this repository nor TSC's sets gov's quorum or threshold in code or in its genesis scripts, but the values on the live TSC chain have not been read, and a genesis file or a past proposal could have changed them. To make sure the voting params start equal to the stake values, the upgrade handler copies gov's three values at the upgrade height (LG-2). A new chain gets the defaults above from genesis.

After launch the voting params and the stake params are separate. A proposal that changes one does not change the other.

Validation, on genesis import and on every update:

- each value is greater than zero and at most 1;
- `expedited_threshold` is greater than `threshold`, as gov requires of its own.

Gov allows a stake quorum of zero. The license quorum may not be zero, because that would let a proposal pass with almost no license holders voting. Whether there should also be a minimum above zero, fixed in code, is LG-1.

**Scale on TSC.** Total license weight can never exceed 240,000 × 20 + 200,000 = 5,000,000 units before caps. On the figures supplied on 2026-11-23 (52,221 active trust licenses, 8 active nano), the uncapped weight is 1,044,428 units, nearly all of it from trust licenses. A 0.334 quorum on that is about 348,800 units, the weight of roughly 17,400 trust licenses. The real eligible weight is lower by whatever the cap removes, which depends on how licenses are spread across holders and has not been measured (LG-4).

### 5.7 App wiring

| Change | Where |
|---|---|
| License keeper built with the voting configuration | `app/app.go:441` |
| Gov keeper construction moved below the license keeper and above the EVM precompiles, which take the gov keeper | From `app/app.go:402` to before `:466` |
| Tally function passed to `govkeeper.NewKeeper`, built from the license keeper, the staking keeper and the address codecs | `app/app.go:402` |
| Gov hook registered in place of the empty hook set | `app/app.go:407` |
| License module registered with read access to the gov keeper, for the live tally query. The module is registered after the gov keeper is built, so no setter is needed. | `app/app.go:593` |
| Upgrade handler: run migrations, set the starting voting params, then the startup guard | `app/upgrades.go` |

There is no new store key, so the upgrade needs no store loader.

## 6. Build stages

### Stage 0 — Prove the mechanism

| | |
|---|---|
| Scope | Tests only, against a stock gov keeper and one with a prototype function. |
| Done when | A copied stake tally gives identical pass, burn and results to stock gov across randomized votes, delegations and params, including a gov quorum of zero. The forced rejection gives a rejected proposal, refunded deposits and an unchanged `final_tally_result`, for regular and expedited proposals. |

If this fails, the design in 5.2 has to change before anything else is built.

### Stage 1 — Capped total

| | |
|---|---|
| Scope | Everything in 5.3. |
| Done when | After any random sequence of issues and revokes the stored total equals a recomputation. The cap holds for a holder above it in one type, in the other, and only when combined. The migration backfills a populated store. The added gas per issued license is measured. |

### Stage 2 — Voting params, records and queries

| | |
|---|---|
| Scope | Protos, the voting params with validation, `MsgUpdateVotingParams`, the record store, queries, CLI and the two genesis fields. |
| Done when | Voting params and records round-trip through genesis export and import. An update with a zero value, a value above 1, or an expedited threshold not above the threshold is rejected. Only the authority can update. Changing the voting params leaves the owner unchanged, and changing the owner leaves the voting params unchanged. |

### Stage 3 — Tally function and hook

| | |
|---|---|
| Scope | Sections 5.1, 5.2 and 5.5. The live query. |
| Done when | Every row of 4.2 and 4.3 has a test. The stage 0 differential test runs against the real function. The live query does not delete votes. A hook failure does not change the outcome. |

### Stage 4 — Wiring, guard and upgrade

| | |
|---|---|
| Scope | Section 5.7, the startup guard, the upgrade handler, and `scripts/testnet.sh`, which today seeds one type with unlimited supply. |
| Done when | A local testnet starts with both types and rejects a start without them. An upgrade from the current release applies on a testnet carrying real license state, and the voting params equal gov's values afterwards. |

### Stage 5 — Scenarios and documentation

| | |
|---|---|
| Scope | The scenarios below on a local testnet. The `x/license` README. |

| # | Scenario |
|---|---|
| 1 | Stake and licenses both pass: proposal passes and executes. |
| 2 | Stake passes, license quorum not met: rejected, deposits refunded, reason set. |
| 3 | Stake passes, license threshold not met. |
| 4 | Stake fails with veto: deposits burned as stock, whatever licenses say. |
| 5 | No counted licenses exist: nothing passes. |
| 6 | A holder above the cap votes: their weight and the eligible weight are both capped. |
| 7 | A license issued or revoked during the voting period counts as it stands at the tally. |
| 8 | A validator votes and its delegators do not: their stake counts, their licenses do not. |
| 9 | An expedited proposal passes the regular license threshold but not the expedited one: it converts and is tallied again. |
| 10 | A weighted vote splits license weight across options. |
| 11 | A proposal changes the voting params: it needs license approval at the old values, and the next proposal is tallied at the new ones. |

## 7. Deploying on a chain

It ships as its own chain upgrade. The check is live from the block the upgrade lands. Proposals already in their voting period are tallied under the new rules (LG-5).

The upgrade handler, in order:

1. runs the module migrations, which backfills the capped total in `x/license`;
2. copies gov's quorum, threshold and expedited threshold into the voting params, if none are stored yet (LG-2);
3. runs the startup guard.

Steps 2 and 3 are one helper, and every upgrade handler in the app ends with it, not only this one. The license check is switched on by the binary's voting configuration, so any handler that runs the migrations activates it and must leave the params set and the guard passed. Once voting params are stored, a later upgrade does not overwrite them. A handler that changes the fixed values must rebuild the capped total before the helper runs.

**Startup guard.** Because of the strict zero rule, a chain can start in a state where no proposal can ever pass. The guard refuses that state. It applies only when the keeper was built with a voting configuration. It requires:

1. both counted types to exist;
2. both to have a finite max supply, which is fixed at creation and so holds from then on;
3. at least one active counted license, or a license module owner who can issue them. The owner is empty by default and only governance can set it, so without this a new chain would be stuck;
4. valid voting params.

It runs in the module's genesis init and in the upgrade handler. A failed guard in the upgrade handler halts the chain at the upgrade height, which is the standard failure for a handler. The upgrade must be rehearsed on a testnet that mirrors the live license state.

## 8. Risks and accepted consequences

| Item | Status |
|---|---|
| Governance stalls if license holders do not turn out, including for software upgrades. | Accepted. Required by the whitepaper. |
| Anyone who can revoke every counted license can stop governance. | Accepted consequence of the strict zero rule. |
| A proposal can lower the license quorum or thresholds. | It needs license approval at the current values to pass. Zero is rejected. A minimum above zero is LG-1. |
| Anyone with an `issue` grant on a counted type can create voting weight, up to the type's max supply (5,000,000 units on TSC against about 1,044,000 active today). | Managed outside this plan, per review. |
| The cap is per address. A holder whose licenses sit on several addresses is capped on each separately. | Accepted. |
| The forced rejection is unproven. | Closed. It passed a 3,000-trial differential test against stock gov and tests through gov's EndBlocker. |
| A transaction could erase a proposal's votes through the EVM gov precompile. | Closed in this app (LG-8). TSC's app needs the same wrapper. |
| The app's default genesis no longer starts. A genesis must seed both counted types and either an owner or a counted license, or the startup guard stops the chain at its first block. `validate-genesis` does not catch it. | Accepted. It is the strict zero rule applied at start-up. |
| `x/license` now carries code copied from `x/gov`, which can drift from the SDK on an upgrade. | Kept in one package. The differential test must be re-run on every SDK bump. |
| `x/license` depends on the gov keeper type and a staking keeper. Chains that use the module without this check carry the code. | It is inert unless the voting configuration is passed in. |
| A change to the fixed values without a rebuild corrupts the total. | LG-3. |
| A store read error inside the tally halts the chain. | Same as stock gov. |
| Explorers may show a rejected proposal with a passing stake tally and no explanation. | Section 5.5. |

## 9. Open questions

| # | Question | Lean |
|---|---|---|
| LG-1 | Should the voting params have minimums fixed in code, so no proposal can set them near zero? | Yes. Without one, a quorum of 0.000001 is valid and is the check switched off in all but name, which the all-or-nothing decision rules out. The minimum values are needed. |
| LG-2 | Does the upgrade handler copy gov's live values into the voting params, or write 0.334, 0.5 and 0.667 directly? | Copy, so they match the stake values whatever the live chain holds. |
| LG-3 | How is a change to the fixed values without a rebuild caught? | Store a fingerprint of the configuration beside the total and have the upgrade handler fail if they differ. |
| LG-4 | How are licenses spread across holders on TSC? | A fact to gather, not a decision. It sets how much weight the cap removes and whether the quorum is reachable in practice. |
| LG-5 | Are proposals in voting at the upgrade height tallied under the new rules? | Yes, consistent with all or nothing. |
| LG-6 | What is the tally package called? | `x/license/govtally`. |
| LG-7 | Does `x/license`'s dependency-injection path need the voting configuration? | Not for `nodelabsd`, which wires by hand. |
| LG-8 | *Closed in revision 6.* The EVM gov precompile's `getTallyResult` ran gov's tally on the transaction's own context, and the tally deletes the proposal's votes. Confirmed on a local testnet: one transaction from an ordinary account erased every vote on a proposal, which was then rejected. The problem is in stock cosmos/evm v0.6.4 and exists without this work. | Fixed in `app/gov_precompile.go`: the app wraps the stock gov precompile so its query methods run on a branch that is reverted. Any other chain using these modules needs the same wrapper in its own app. Worth reporting upstream. |
| LG-9 | If gov's live quorum is zero, copying it into the voting params fails validation and the upgrade halts. Is that acceptable? | Yes. A zero license quorum is not allowed, so the upgrade should fail loudly and the stake quorum be raised first. |

Closed in earlier revisions: the type ids (`tsc.node.trust` as the full node, `tsc.node.nano`); where the values sit (types, weights and cap in each chain's app; quorum and thresholds as params); whether expedited proposals have their own license threshold (yes); whether this is a separate module (no).

## 10. Not in this plan

- Anything for Distro V2.
- A separate module. Revisions 1 to 3 planned `x/licensegov`. It was dropped because it needed a new store and an upgrade store loader, duplicated the fixed values across two keepers, and computed nothing that did not come from `x/license`.
- Applying the license check to some proposal types only. The tally function could do it, since it sees each proposal's messages. It was reconsidered in review on 2026-11-23 and rejected again: license votes are always required.
- A fork of `x/gov`. It would allow a real second threshold with its own status and tally fields, at the cost of maintaining a fork. The cosmos/evm gov precompile also depends on the stock keeper type.
- A license veto.
- An expedited license quorum. Gov has one quorum for both kinds of proposal and this mirrors it.
- Counting a validator's delegators' licenses.
- Enforcing `end_date` on licenses.
- License transfers.

## 11. Sources

- `x/gov` in Cosmos SDK v0.53.8: `keeper/tally.go`, `keeper/keeper.go`, `abci.go`, `keeper/grpc_query.go`, `types/v1/params.go`.
- `precompiles/gov` in cosmos/evm v0.6.4.
- `x/license` in this repository: `keeper/keeper.go`, `keeper/msg_server.go`, `keeper/migrator.go`, `types/msgs.go`.
- `app/app.go`, `app/upgrades.go`, `scripts/testnet.sh`.
- The whitepaper requirement, the fixed values and TSC's license figures come from review on 2026-11-23, not from a document in this repository.
