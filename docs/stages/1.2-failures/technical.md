# Stage 1.2 — a part that stops loses nothing that was confirmed     ·  Tier: M

## Why

The system promises that a `202` is kept, and nobody has stopped a part on purpose to see. Today, with MongoDB away,
the processor exits and starts again in a loop: each round returns its messages as failed deliveries, and
[after 20 of them](https://www.rabbitmq.com/docs/quorum-queues) the broker moves good positions to the dead letter
queue. The full queue, the killed processor and the clean stop are written in the code and were never tried.

When this Stage merges, each of those cases has a test and a run under load with its result written down.

## State

| # | Task | Status | Commit |
|---|---|---|---|
| 1 | Metrics on a port of their own | pending | — |
| 2 | The processor waits for the database | pending | — |
| 3 | A stop that ends on time | pending | — |
| 4 | Acknowledge only after saving, and deliver again after a kill | pending | — |
| 5 | A full queue refuses | pending | — |
| 6 | Failures under load, in one command | pending | — |
| 7 | Audit | pending | — |
| 8 | Documentation closing | pending | — |

**Decisions closed after approval:** —
**`[deviation]` / `[finding]` accumulated:** —
**Waiting on the human:** approval of this plan.

## Problem

Four rules are ABSENT: `BR-REC-08` (the queue has a ceiling and refuses above it), `BR-SAV-06` (with the database away
the processor waits), `BR-SAV-07` (a killed processor loses nothing confirmed) and `BR-SAV-08` (a processor asked to
stop finishes its batch). `BR-SAV-04` (acknowledge only after saving) is true in the code and has no test.

## Locked decisions

- With the database away the processor waits, and positions stay in the queue — the owner's approval of the proposal,
  2026-12-23.
- Only what is not a packet goes to the dead letter queue — idem.
- **Proposed here:** the processor tries to save again **for as long as it takes**, waiting from 100 ms up to 5 s
  between tries, whatever the database error is. A packet was already checked by `Decode`, so an error is about the
  database and not about it. The cost: an error that never heals stops the processing, which shows in the log and in a
  metric, and the full queue then refuses new positions. Alternative: give up after a number of tries, which sends good
  positions to the dead letter queue.
- **Proposed here:** when the broker goes away, both services keep **ending and being started again** by Compose,
  instead of reconnecting inside. It is one path to test instead of two. The cost: requests in progress are cut and have
  to be sent again. Alternative: reconnect inside, with fewer cuts and more states to explain.

## Out of scope (explicit)

- Sending again what was refused: the load generator counts it and does not retry.
- Several copies of the broker or of the database; losing a disk or a machine.
- The two routes that read positions back. They are in the approved scope and had no Stage: they enter at the start of
  Stage 1.3, where reading under load can be measured.
- The ten-minute run and the full database: Stage 1.3.

## Acceptance criteria

- [ ] With MongoDB away for 60 s under 10,000 positions a second, no request is refused, the dead letter queue stays
      empty, no confirmed position is missing, and the time to catch up is written down — tasks 2, 6
- [ ] With MongoDB away for longer than the queue holds, new positions get `503`, the memory of every part stays under
      its limit, and no confirmed position is missing — tasks 5, 6
- [ ] A processor killed under load and started again leaves no confirmed position missing — tasks 4, 6
- [ ] A processor asked to stop ends in under 10 s, with the database there or away, and finishes the batch it has when
      the database is there — task 3
- [ ] A message is acknowledged only after its batch is saved: a test fails if the two are swapped — task 4
- [ ] The five rules above are LIVE, each with a test that fails when its line is broken — tasks 2 to 5, 8

## Audit pre-flight

| Item | Answer |
|---|---|
| Isolation boundary | N/A: one owner of the data, no tenants |
| Authorization | N/A: no routes are added, and the ports stay on the loopback address |
| Contract | the HTTP answers do not change; the metrics move to port 9090 inside the containers, 8091 outside stays |
| Persistence | no change of schema or index; the arguments of the queue do not change |
| Throttle | the refusal of the full queue is what this Stage proves |

## Tasks

| # | What it does | Files | How to verify |
|---|---|---|---|
| 1 | Serve `/metrics` on 9090 in both services. When the containers restarted together, about 4,000 requests got `404`; the likely cause, still to confirm, is the processor answering on the receiver's old address | `cmd/receiver/main.go`, `cmd/processor/main.go`, `compose.yaml` | a request to 8080 of the processor finds nobody; the load report still works |
| 2 | Save again with growing waits, at the start too; count the tries in a metric | `cmd/processor/main.go`, new `cmd/processor/retry.go` and its test | `unit` on a fake clock with a database that fails and comes back; `worker`: nothing in the dead letter queue |
| 3 | On a stop, end the wait of task 2 and leave the messages to the queue | `cmd/processor/main.go`, `cmd/processor/work_test.go` | `worker`: stops with a batch half full, and with the database away |
| 4 | Tests only: swap the acknowledgement and see it fail; cut the connection in the middle of a save | `cmd/processor/work_test.go` | `worker`: everything published is saved once |
| 5 | Tests only: a queue of 10 messages refuses, then takes again once it is read | `internal/queue/queue_test.go` | `int` |
| 6 | One script that starts the load, stops a part in the middle and keeps the report | new `load/failures.sh`, new `docs/load/failures.md` | the first three criteria, with the output in the document |

Order: 1 first, because the other runs need its numbers to be right; 6 last, because it uses all of them.

## Docs to touch

- `docs/business-rules/10-receiving.md`, `docs/business-rules/20-saving.md`, `vault/ingest/ingest.md`,
  `docs/test-strategy.md`, `docs/overview.md` §4, `README.md`, `docs/roadmap/step-1.md`, `docs/dev/state.md`
- an ADR for the two proposed decisions, if approved

## Risks and points of attention

- Holding a message for more than 30 minutes makes the broker
  [cancel the consumer and deliver it again](https://www.rabbitmq.com/docs/consumers); that does not count toward the 20
  deliveries. The worker then ends and starts again → accepted, and written in the note of the area.
- The full-queue run sends for longer than 100 s at 10,000 a second, and writes over a gigabyte → once, alone on the
  machine, with the free disk checked first.
- MongoDB may confirm a batch and the answer be lost → the batch is saved again and changes nothing (ADR 1.1.0001, the
  order of arrival does not matter).

## Post-execution

- —
