# The lessons loop and the factory's other findings

The record for [issue #89](https://github.com/bezmoradi/software-factory/issues/89), which lists eight findings, each with an experiment and a reason to stop. That issue is closed, and its open ideas continue in [issue #90](https://github.com/bezmoradi/software-factory/issues/90). This says what was tried, what it showed and what wasn't built.

| Finding | Outcome |
|---|---|
| 1. Does an approved lesson stop the failure? | **Recording added.** It couldn't be answered before. |
| 2. Order waiting cards by what they block | Not built: the engine doesn't record how long a card waits, so its measure needs recording first |
| 3. Try the merge before a push | Not built: nothing logs merges that would conflict, so its measure needs that log first, then two weeks of parallel sessions |
| 4. Calibrate risk tiers | Not built: needs the owner's review history |
| 5. Classify CI failures | **Not built: the problem is real, but there are too few failures to test a classifier** |
| 6. Health ratios | Not built: needs the owner's data first |
| 7. Frozen task packet | Not built: needs a trial on new sessions |
| 8. Reviewers from several providers | Belongs to [the reviewer gate](reviewer-gate.md) |

## 1. Approved lessons

The engine offers a line for the project's instruction file once a finding has blocked three commits. When the owner approved one, the engine stopped offering that finding and kept nothing about it blocking again, so a lesson that did nothing looked the same as one that worked.

`/api/lessons` now gives each approved line `blockedBefore`, the commits its findings had blocked when it was approved, and `blockedSince`, the different commits they have blocked after that. Each finding keeps at most its 20 newest commits, and `blockedSince` stops at 20. Lines approved before this change show `blockedBefore: 0`, and count from the next block.

`blockedSince` counts from the approval, not from the commit that adds the line, so the first one or two can be commits made before the agent added it. It is a count, not a rate: compare it with the project's reviews over the same time (`/api/metrics`).

**To finish the experiment:** after four weeks, read both numbers for each approved line. If the findings still block about as often, the loop is a log, and more sources (overrides, stuck sessions, CI failures, reverts) aren't worth adding. They weren't added now for that reason.

## 5. CI failures

**Tried:** every failed attempt of this repository's CI, Proctor and Release workflows from 2026-11-13 to 2026-12-23, read by hand. A failed attempt that a re-run hid counts too. Runs that failed because a person's approval, a linked issue or Claude's review was missing aren't CI failures and were left out, as were the VM rehearsals.

| Class | Attempts | Share of 44 |
|---|---|---|
| Real: the change, or its CI setup, was wrong | 22 | 50% |
| Outside the change: 9 for Go advisories published since, 4 for a Proctor release its files didn't accept | 13 | 30% |
| Flake: 2 from the order the suites ran in (fixed in #79), 2 from two log lines racing in REP-001, 1 from a wake refused for coming too soon in SES-009 | 5 | 11% |
| Infrastructure: `registry.npmjs.org` couldn't be looked up from the stack | 4 | 9% |

**Result:** flakes and infrastructure are 20%, over the 10% bar, so the problem is real here. The second bar, 80% precision on held-out failures, couldn't be tested: there are 44 failures where the experiment asked for 100, and only 4 and 5 in the two classes a classifier has to find. All 9 come from one suite in one repository, so a rule fitted to them would say little about other projects. No classifier was built.

**What it did show:**

- The infrastructure failures share one plain sign, a failed name lookup in the log. The flakes share none: each was recognised only by comparing runs.
- The three classes leave out the second largest group. A new advisory or a new release of a tool fails a change that didn't cause it. Retrying doesn't help, and the fix belongs in a change of its own.
- Fixing the causes is cheaper than classifying them: REP-001's race and the stack's need for npm during a run explain 6 of the 9.

**To finish the experiment:** at 100 failures, write the rules from the older half and measure them on the newer half.

## The others

Findings 2, 3, 4, 6 and 7 each say to measure first and to build nothing if the measure is low. The measures for 4 and 6 come from the engine's own records of real sessions. Those for 2 and 3 can't: the engine doesn't record them, so more sessions alone won't answer either. The one for 7 needs weeks of new sessions. None was available here, so none was judged true or false. What each needs:

- **2:** how long cards waited, as a share of each session's time. Under 15%, build nothing. The audit file has an answered permission card, but not when it opened, and has no line for an answered question card. Record both kinds: permission cards alone would make the share look too low.
- **3:** a log of merges that would have conflicted, which the engine can't make yet (it warns only when sessions change the same files), and two weeks of it. No real conflict in 50 days with several sessions, stop.
- **4:** pushed commits labelled with today's tiers, against blocks and reverts.
- **6:** `/api/metrics` for each project already holds the counts for cost per push, review rounds per push, block rate and override rate. Work them out by hand once; if over 30% of sessions lack a field, fix the recording first.
- **7:** half of new sessions without Define and Plan started from a frozen goal, compared on review rounds.
