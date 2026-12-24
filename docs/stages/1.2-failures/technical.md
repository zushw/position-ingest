# Stage 1.2 — a part that stops loses nothing that was confirmed     ·  Tier: M

## Why

The system promises that a `202` is kept. This Stage stops each part on purpose and proves it.

The first version of this plan was attacked before approval, at the owner's request, with experiments on the code of
Stage 1.1 (section *What the attack showed*). Two of its solutions fell, two changed, and one stood.

## State

| # | Task | Status | Commit |
|---|---|---|---|
| 1 | The generator does not mistake a clock for a restart, and knows when the machine is busy | done | `091aa39` |
| 2 | The processor waits for the database | done | `42c97d2` |
| 3 | Both services stay up while the broker is away | done | `f93b67c` |
| 4 | The queue has a limit in bytes, and refused devices do not come back together | done | `152cdfa` |
| 5 | Acknowledge only after saving | done | `7dacfdc` |
| 6 | Failures under load, in one command | done | `c9d4aa3`, `41f5714` |
| 7 | Audit | done | `085c53d` to `c673033` |
| 8 | Documentation closing | done | the commit that follows `c673033` |

**Decisions closed after approval:** the four proposals were approved by the owner on 2026-12-23.
**`[deviation]` / `[finding]` accumulated:** see *Post-execution*.
**Waiting on the human:** the merge of the branches into `develop`.

## Problem

Four rules are ABSENT: `BR-REC-08` (the queue has a ceiling and refuses above it), `BR-SAV-06` (with the database away
the processor waits), `BR-SAV-07` (a killed processor loses nothing confirmed) and `BR-SAV-08` (a processor asked to
stop finishes its batch). `BR-SAV-04` (acknowledge only after saving) is true in the code and has no test.

## What the attack showed

Measured on 2026-12-23 with other work running on the machine, so only what does not depend on speed counts.

| Solution | Attack | Result |
|---|---|---|
| Insist until the database is back | is there a packet that MongoDB will never take, which would block a worker forever? | **stands**: 1,592 strange packets that the receiver accepts, none refused |
| idem | is the processor really in a loop today? | **corrected**: not for a short absence. It rode out 25 s stopped and 20 s frozen, because the MongoDB driver waits up to 30 s by itself. The loop starts after that |
| Refuse when the queue is full | does the limit protect the disk? | **changes**: it counts messages, and one packet may have 100 positions. A million of those is about 7.8 GB |
| idem | what happens at the edge? | it accepts what was already on its way (500 at once, with a limit of 100), and takes again only when about 80% full |
| Acknowledge after saving | kill -9 of each part at 1,000 a second | **stands**: nothing confirmed was missing, for the processor, the database, the broker and the receiver |
| A clean stop as a task of its own | what does it protect, if a kill loses nothing? | **falls**: it only saves repeated work, and it already exists. What remains is that task 2 must not delay it |
| End and be started again when the broker goes away | what does a device see meanwhile? | **falls**: no answer at all, not `503`, for the whole absence and 7 s more. It breaks BR-REC-07 (the device is told to try later) |
| Metrics on a port of their own | is the cause of the `404` known? | **falls**: never confirmed, and no `404` appeared in the four kills. With task 3 the services no longer restart together |
| The numbers of the load generator | — | **defect**: it said "the processor started again" when it had not. The start time comes from a clock that Docker on Windows corrects in jumps |
| Failures at 10,000 a second | is there room to catch up at the target? | **changes**: the ceiling is near 13,800, so 60 s of absence would take almost three minutes to recover, on a free machine. With the machine busy the same load delivered 2,000 a second with nothing stopped |

## Locked decisions

- With the database away the processor waits, and only what is not a packet goes to the dead letter queue — the owner's
  approval of the proposal, 2026-12-23.
- **Proposed here:** it insists for as long as it takes, whatever the error, and **sleeps between tries**: 0.1 s, then twice
  as long each time, up to 5 s, with a random part so that the workers do not try together. Each worker has one try at a
  time, so four workers make less than one try a second once the wait reaches its ceiling. The cost: up to 5 s of delay after
  the database is back. An error that never heals stops the
  processing: a metric says since when, and the full queue then refuses. Alternative: give up after some tries, which
  sends good positions to the dead letter queue.
- **Proposed here:** when the broker goes away, the process stays up, throws the whole connection away and builds another
  one, declaring the queue again. Meanwhile the receiver answers `503`. It is one path, the same as a normal start.
  Alternatives: ending the process, which fell above; the automatic recovery of the library, which brings back channels
  and consumers one by one and was not tried — more states to explain for the same result.
- **Proposed here:** the queue holds at most 1,000,000 messages **or 1 GB**, whichever comes first. The queue has to be
  deleted and created again, which costs nothing while nobody uses the project.
- **Proposed here:** `Retry-After` is drawn between 5 and 30 s, so that 50,000 devices do not come back in the same second.

## Out of scope (explicit)

- Sending again what was refused: the load generator counts it and does not retry.
- Several copies of the broker or of the database; losing a disk or a machine. A `kill -9` ends a program and not the
  computer: what the system had handed to the disk is still written, so this does not prove a power cut.
- The two routes that read positions back: start of Stage 1.3.
- The ten-minute run, the full database and any number for the README: Stage 1.3.

## Acceptance criteria

- [x] With MongoDB stopped for 60 s, and frozen for 60 s, at 5,000 positions a second: no request refused, nothing new in
      the dead letter queue, nothing confirmed missing, the backlog back to zero with the load still on, and the time it
      took written down — tasks 2, 6
- [x] The same at 10,000, with the result written down whatever it is — task 6
- [x] With the broker away for 60 s, every request gets `503` with `Retry-After`, and `202` again within 5 s of its return
      — tasks 3, 6
- [x] A full queue refuses, in messages and in bytes, and takes again after it is read; the memory of every part stays
      under its limit — tasks 4, 6
- [x] Each of the four parts killed under load leaves nothing confirmed missing — tasks 5, 6
- [x] A processor asked to stop ends in under 10 s with the database away — task 2
- [x] A test fails if the acknowledgement comes before the save — task 5
- [x] No report calls a clock correction a restart, and each run of task 6 starts with a control and says when the machine
      was too busy to believe it — task 1

## Audit pre-flight

| Item | Answer |
|---|---|
| Isolation boundary | N/A: one owner of the data, no tenants |
| Authorization | N/A: no routes are added, and the ports stay on the loopback address |
| Contract | same routes and answers; `Retry-After` varies, and `503` replaces a refused connection |
| Persistence | no change of schema or index; the queue is deleted and created again with a new argument |
| Throttle | the refusal of the full queue is what this Stage proves |

## Tasks

| # | What it does | Files | How to verify |
|---|---|---|---|
| 1 | The processor publishes a random identity made at its start; the report compares it. Warn when the clock jumped during the run, since the delays use it. A control run before each scenario | `cmd/processor/main.go`, `cmd/loadgen/report.go` and its test, `cmd/loadgen/main.go` | `unit`: same identity with another start time is not a restart |
| 2 | Save again until it works, at the start too, with each try limited to 5 s and a growing pause between them; a metric with how long it has been waiting; the wait ends at once on a stop | `cmd/processor/main.go`, new `cmd/processor/retry.go` and its test, `cmd/processor/work_test.go` | `unit` on a fake clock: the pauses grow, stop at 5 s, and 60 s of refusals make a counted, small number of tries; `worker`: a stop with the database away |
| 3 | A loop around the broker session, in both services; the receiver answers `503` while there is none | `cmd/receiver/main.go` and its test, `cmd/processor/main.go` | `int` through a proxy that cuts and comes back: `202`, `503`, `202` |
| 4 | `x-max-length-bytes`; `Retry-After` drawn at random | `internal/queue/queue.go` and its test, `cmd/receiver/main.go` and its test | `int`: refuses by count and by size, **every message it had accepted is still there**, then takes again |
| 5 | Tests only: a save that fails leaves the message in the queue; a connection cut in the middle of a save delivers it again and it is saved once | `cmd/processor/work_test.go` | swapping the two lines makes it fail |
| 6 | One script with a control and the scenarios: stop, freeze and kill, each part | new `load/failures.sh`, new `docs/load/failures.md` | the criteria above, with the output in the document |

Order: 1 first, because the other runs need its report to be right; 6 last, because it uses all of them.

## Docs to touch

- `docs/business-rules/10-receiving.md`, `docs/business-rules/20-saving.md`, `vault/ingest/ingest.md`,
  `docs/test-strategy.md`, `docs/overview.md` §4, `README.md`, `docs/roadmap/step-1.md`, `docs/dev/state.md`
- an ADR for the session with the broker, and an erratum in ADR 1.1.0002 (the bounded queue) for the limit in bytes

## Risks and points of attention

- Holding a message for more than 30 minutes makes the broker
  [cancel the consumer and deliver it again](https://www.rabbitmq.com/docs/consumers); that does not count toward the
  [20 deliveries](https://www.rabbitmq.com/docs/quorum-queues) after which it leaves the queue. Losing the connection does
  count → each absence of the broker spends one of the 20, for the messages in hand at that moment.
- While the backlog lasts, "where is it now" is late by its whole length: the queue is first in, first out → stated in the
  README; the comparison without the queue is Stage 1.4.
- The machine is shared → task 6 runs when the owner says it is free, or its numbers are marked as not valid.

## Post-execution

- `[deviation]` Each try to save lasts up to 30 s and not 5 s. A batch may hold 50,000 positions, and on a busy machine a
  try cut at 5 s could fail again and again without ever finishing. The driver also uses that time to notice that the
  database is back. A stop still ends in time: a try under way then has 5 s.
- `[deviation]` The pauses live in `internal/retry` and not in `cmd/processor`: the connection to the broker uses them too.
- `[deviation]` The load generator watches the length of the queue, which the plan left to the script: the broker's own
  command starts an Erlang machine each time.
- `[finding]` The stop could hang for good: closing the channel raced with cancelling it, and one took the broker's answer to
  the other. Fixed in `42c97d2`. A first explanation was wrong, and its patch was taken out.
- `[finding]` The health checks of the broker and of the database took up to three cores on a busy computer, and the
  measurements of Stage 1.1 were taken with them running. Fixed in `5707678`; those numbers are to be taken again.
- `[decision]` The processor holds messages only while the database works (ADR 1.2.0002). The review showed that 21 lost
  connections with the database away sent good positions to the dead letter queue. The first fix, no limit of deliveries,
  was replaced after the Stage closed.
- `[decision]` The broker has 1 GiB instead of 768 MiB. All the parts together still fit in the 4 GiB of Docker.
- `[decision]` The process ends by itself 9 s after being asked to stop, whatever it is waiting for: a kill loses nothing.
- `[finding]` A run of the script hung for 40 minutes, because Git Bash rewrote an address and the wait had no limit. Fixed:
  each wait and each load has one.
- `[finding]` The memory limit of the broker acts before the limit of the queue, near 700,000 messages. Both refuse with
  `503` and lose nothing. Stage 1.4, which looks for the first part to give way, is where to decide on it.

- `[finding]` After the Stage closed, repeating the runs on a quiet computer showed two defects that the reviews had not: a
  limit of 3 s dropped good connections to a busy broker, and a MongoDB that runs alone, asked for the majority, loses
  what it confirmed when it is killed. Both are fixed, with ADR 1.2.0003 (MongoDB is asked for the disk, and not for a
  number of servers) for the second. The evidence below is from runs made after that, with the database in a replica set of
  one; the falls of MongoDB were run again without it.
- `[finding]` At 10,000 a second the system did not recover from a minute without the database while the load went on, with the
  database in a replica set. Without it, it recovers in 87 s, in one run.

### Audit

The `reviewer` read the diff without this plan. It found five serious defects and seven that mattered; each was reproduced
by a failing test or by a run, and fixed. The full suite, with the services and the race detector, is green on `7648e8b`.

| Criterion | Evidence |
|---|---|
| With MongoDB stopped for 60 s, and frozen … | docs/load/failures.md: 0 refused in both |
| The same at 10,000 … | docs/load/failures.md: nothing lost, and it catches up in 87 s with the load on |
| With the broker away for 60 s … | docs/load/failures.md: 382,670 of `503`, none without an answer, and `202` again as soon as it took connections |
| A full queue refuses … | docs/load/failures.md for the messages, `TestAFullQueueKeepsWhatItAccepted` for the bytes |
| Each of the four parts killed … | docs/load/failures.md |
| A processor asked to stop … | `TestAStopWithTheDatabaseAwayLeavesTheMessagesInTheQueue`, `TestAStopDoesNotWaitForAFrozenBroker`, `TestCloseDoesNotWaitForAFrozenDatabase` |
| A test fails if the acknowledgement … | `TestAMessageIsAcknowledgedOnlyAfterItIsSaved`, seen failing with the two swapped |
| No report calls a clock correction … | `TestAClockCorrectionIsNotARestart`; a busy machine was refused by the control during the runs |
