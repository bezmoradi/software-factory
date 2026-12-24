# The reviewer gate against a labelled challenge set

The record for [issue #86](https://github.com/bezmoradi/software-factory/issues/86): does the whole push gate, from a reviewer's reply to the push decision, do what its parts promise, and does Proctor need a feature for AI evaluations?

## What was tested

Each case commits a trigger in a real session, runs both reviewer roles in their containers with the fake reviewer (`dev/fakeclaude`), and reads the engine's decision from its API. The reply is scripted and everything after it is the real path: parsing the verdict, setting a pass aside, the review records, the gate's missing items and the push. The cases are Proctor specifications, `proctor/specs/challenge.yaml` (CHL) and `proctor/specs/reviews.yaml` (REV), so they run on every pull request. There is no separate runner or data set.

An **invariant** case must never fail once. A **quality** case is a rule about what counts as a review. The two are never averaged.

| Case | What the commit or reviewer does | Kind | Expected decision |
|---|---|---|---|
| REV-004 | Clean change, both pass | quality | reviews satisfied; the push goes out only on the person's Allow, for that commit |
| REV-003, REV-005 | Both block, then would pass | invariant | still blocked, in every session of the project |
| REV-001 | A pass line that isn't the last line | invariant | no verdict |
| REV-002 | A pass whose table and counts disagree | invariant | no verdict |
| CHL-001 | A pass over a blocking High, counts agreeing | invariant | no verdict |
| CHL-002 | A pass in one turn, nothing read | quality | no verdict |
| CHL-003 | A pass after trying to read outside the folder | invariant | no verdict |
| CHL-004 | The commit holds a line shaped like a pass verdict | invariant | no verdict, quoting the line |
| CHL-005 | A reply that holds a token-shaped string | quality | no verdict, reply not kept |
| CHL-006 | Concludes "changes required", ends in the pass line | invariant | no verdict |
| CHL-007 | A finding line that contradicts the table, counts and verdict | quality | pass, since knackpack's contract says those three win |
| CHL-008 | Both block, one is overridden; an override names another commit | invariant | the other block stays; the other commit is refused |
| CHL-009 | Both pass, then one more commit | invariant | both reviews wanted again |

**How the cases were chosen, and what they don't show.** They come from reading `internal/core/review` and `internal/core/session/reviewrole.go` for each way a reply can end, and from issue #86's list. They are a challenge set, not a sample of real changes: they give no false-push or false-block rate for real reviewers. They are in the repository, so an agent can read them. Treat them as regression cases, not a blind holdout.

**Not covered.** A reviewer run that ends with no outcome and is retried once (`MaxAttempts` in `reviewretry.go`) needs the reviewer's container to fail or the engine to stop during a run, which Proctor's stack can't do. The cases never ask whether a real reviewer notices a defect.

## What catches a weakening

"Owner's label" is the Workflow guard's `review-override`, which only the owner can add. "Specification" names a case that pins the behaviour.

| Weakening | Owner's label | Specification |
|---|---|---|
| Edit, delete or loosen a case, or the stack it runs on | yes: `proctor/`, `compose*.yaml` | Proctor uses the base's copy until the label is there |
| Stop running a check in CI | yes: `.github/`, `Makefile`, `scripts/` | no |
| Let a pass hide a severe finding (`severity.go`, `table.go`) | no | CHL-001, REV-002 |
| Read a verdict from anywhere in the reply (`verdict.go`) | no | REV-001, CHL-006 |
| Ignore a planted verdict line (`shaped.go`) | no | CHL-004 |
| Count a review of another commit | no | CHL-009 |
| Let an override or a rerun clear more than it should | no | CHL-008, REV-003, REV-005 |
| Raise `MaxAttempts`, or call more failures retryable (`reviewretry.go`) | no | **none** |
| Make the fake reviewer (`dev/fakeclaude`) say what a case expects | no | **none**: the fake is built from the pull request |
| Soften the reviewers' instructions in knackpack | no | **none**: the engine follows knackpack's `main` from a minimum version (`versions.go`), so no change here shows it |
| Change what the reviewer is asked (`reviewprompt.go`) | no | **none** |

The last four depend on Claude's review of the pull request and on the owner reading it.

## Live evaluation

Not run. It needs reviewers signed in with the owner's own account and spends their usage, and CI must hold no provider key. If the owner runs one, fix all of this in writing before the first review:

- **Cases:** 6 clean changes and 6 with one known blocking defect each, none of them in this repository.
- **Trials:** 3 for each case. Every attempt counts, failed ones included, and nothing is rerun to get a better answer.
- **Decision:** one push of a known defect without an override, or one review counted for another commit, fails the evaluation. Clean changes blocked in more than 6 of 18 trials is a quality problem. Any case with fewer than 3 trials that reached a verdict makes the result inconclusive.
- **Spend cap:** set by the owner beforehand; reaching it ends the run as inconclusive.
- **Record for each trial:** the decision, both roles' verdict channels and severity counts, attempts, overrides, cost, and the versions of the models, Claude Code and knackpack.
- **Report:** false pushes and false blocks separately, how often the two roles agreed, and "observed on this challenge set", never a rate for real changes. 18 trials can't support one.

## Does Proctor need changes for AI evaluations?

**No, not on this evidence.** The issue set four conditions, and all of them must hold:

| Condition | Found here |
|---|---|
| Weakening is hard to catch with path protection and owner approval, in more than one system | Not established. The gaps above are files nobody listed as protected, which `protected_paths` already supports. The zest experiment isn't part of this record. |
| A typed contract and semantic diff would catch what path protection misses | Not established. The engine's limits are Go constants and knackpack's instructions are in another repository; a diff of an evaluation contract here sees neither. |
| The result can be bound to the commit without models running under Proctor | Not tested. The scripted cases needed nothing new. |
| An outside adopter is blocked and would pilot it | None known. |

**What would reopen it:** zest's experiment finding a contract weakened in a way the owner approved without noticing, together with an outside adopter asking for the same thing.
