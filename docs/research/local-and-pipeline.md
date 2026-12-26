# Why local and pipeline runs differ

The record for [issue #108](https://github.com/bezmoradi/software-factory/issues/108): why Proctor's specifications could pass on a developer's machine and fail in the pipeline, or the other way round, and what was fixed. The work is from 2026-12-25 and 26.

## The causes

| Cause | Applies | What was found, and what was done |
|---|---|---|
| A step acts before the app is ready | Yes | `/healthz` answers before the engine has installed Claude Code, which REP-001 to REP-004 read. A kept volume hid this locally. `up.sh` now waits for the install, and stops with the engine's reason when it fails |
| The environments differ | Yes | See [the differences](#the-differences) |
| One look, after a fixed wait | Yes | No step sleeps, but 16 reads of an event stream looked once, right after an unrelated answer. Each now first waits for a frame the engine sends later, and `scripts/check-specifications.sh` refuses such a read. This gap was found by reading: no run showed it failing |
| Measured time or CPU | Yes | SES-009 passed only when its two wakes were over 5 seconds apart, so a faster machine failed it. It now waits that gap out. REP-007 still depends on a clone that ends within a second ([below](#what-is-left)) |
| "Must not happen" is checked too briefly | Yes | See the next section |

Proctor's two notes: this suite has no `cli` driver, so no background process can hold a command's output open. No step in the pipeline's reports or in the runs below overran a sampling window (`samples_skipped`, which 0.28 also shows only in the JSON report).

All 626 `eventually` steps were counted by script, by what they read and how long they wait. In three passing pipeline reports only SES-003's `files-gone` used more than a third of its window: 25 of 45 seconds.

## The checks that something doesn't happen

The suite has 14 `consistently` steps and no `never`.

| Steps | Could a late event slip past? |
|---|---|
| EVS-011, EVS-013, EVS-014, EVS-015, EVS-019, EVS-020, EVS-070, EVS-080 | Yes. Each now starts after the listing without the session, the last frame the engine sends about it |
| EVS-095, EVS-096 | Yes, after their 2 or 3 quiet seconds. Each now also counts the engine's messages at the end |
| SES-002, two steps | No: they wait on the engine's own clock. They could fail wrongly while the container was still stopping, so each now starts once it is gone |
| REP-007 | No: the frame that ends the clone has arrived |
| EVS-008 | No event is due, since nothing was done. Its two seconds are all it claims |

EVS-010 looked once to see that a stream stays open. It now watches for a second.

## The differences

| Difference | Now |
|---|---|
| The pipeline installs the agents anew; a local run kept them | `--as-pipeline` removes the kept volume, and every run waits for the install |
| 3 stacks against 1; checked image IDs; Proctor's authoritative checks | `--as-pipeline` does the same |
| Scripts and Compose files come from the base commit | `--as-pipeline` does the same |
| The newest Proctor of the series against the one installed | Explained |
| amd64 in a VM with 3 CPUs, against the developer's machine | Explained |
| Names and ports pass through QEMU and SSH | Checked before any scenario runs |
| GNU tools against macOS's | Explained. The scripts are POSIX `sh`, checked by shellcheck |

The command, and what it can't reproduce, are in [Running as the pipeline does](../../.claude/rules/proctor.md#running-as-the-pipeline-does).

## Runs

| Run | Proctor | Passed of 2,586 |
|---|---|---|
| Before the fixes, 1 stack, on a machine busy with other work | 0.25.0 | 2,582 |
| `--as-pipeline`, 3 stacks | 0.28.0 | 2,586 |
| The stack's own containers held to 0.2 CPU each | 0.28.0 | 2,586 |
| The engine's process stopped for 0.3 to 0.8 s, then run for 0.2 to 0.5 s, all the time | 0.28.0 | 2,586 |
| The same, with the old event stream and session specifications only | 0.28.0 | 46 of 46 |
| `make proctor`, 1 stack | 0.28.0 | 2,585, then 2,586 when run again |

So the slowed engine didn't separate the old specifications from the new. The event stream changes close a gap in what a pass proves; they don't fix a failure anyone saw.

The four that failed before the fixes:

- **EVS-095**: Docker lost the session's container between creating and starting it. The box helper removes strays only when it starts, so something else on that machine did it. Not a fault of the suite.
- **EVS-096, EVS-097**: refused for starting within 3 seconds of that failed start.
- **GATE-040**: `/api/remove-session` answered 200, but after 10.6 seconds, and a call waits 10.

The one that failed after them, **SES-002**, is a wake that took over 10 seconds, where every other wake and start of that run took under 7. Its cause isn't known: `verify.sh` had deleted the engine's log, which it now keeps after a failure.

Two ways to slow a stack don't work, because the product notices them. The box helper refuses a session container whose CPU limit was changed (73 scenarios failed), and starts no session while Docker shows the engine as paused (9 failed).

## No name lookup

In three pipeline runs no name resolved in the VM from start to end, and the same 9 or 10 scenarios failed. A local stack whose name servers never answer did the same:

- The engine can't install Claude Code, so REP-001 to REP-004 fail.
- A wake takes 15 seconds instead of 5, and a call waits 10. The sandbox check looks up the git hosts (5 seconds at most), then has egress try an allowed host (10 at most).
- **A bug in the product:** the check waited 10 seconds for an answer egress may take 10 seconds to give, so an offline computer could be told that its sandbox check failed. The check now waits longer than egress does.

Why the VM couldn't look names up isn't known. Runs in the same Azure region both failed and passed, and nothing in the logs differs before the first scenario. The pipeline now looks a name up first, fails early naming the infrastructure, and prints what each layer answers, so the next failure should show it.

## What is left

- **REP-001's log race.** Its approved log ends with a line the engine writes in the background, which can swap with the line before it or miss the log's window. Every fix changes the approved file, which only the owner approves.
- **The 10-second call limit.** The engine allows a wake, stop or delete 45 seconds, and two local runs went over 10, in GATE-040 and SES-002. The pipeline's slowest took 5.3. Raising the limit on those steps is a weakening for the owner to decide.
- **Starts and wakes without name lookup are slow**, about 17 seconds. The two waits come one after the other. Shortening either makes the sandbox check see less.
- **REP-007** needs the demo repository's clone to end within a second, or the engine rightly reports progress. It took 0.5 seconds in these runs, and up to 0.9 with the engine stopping and starting.
- **The suite needs npm once per stack**, for the real Claude Code.
