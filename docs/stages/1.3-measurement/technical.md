# Stage 1.3 — the target is held in the real case, and a position can be read back     ·  Tier: M

## Why

Everything measured so far was the easy case. The load generator invents 50,000 new vehicles in each run, and MongoDB puts
them together at one place of the index. Real vehicles are always the same ones, with a past, and each position goes to a
different place. With 50 million positions stored, a thousand for each vehicle, the same code saves **about 4,400** a second
for those vehicles, and 35,000 to 46,000 for invented ones. The target is 10,000.

This Stage corrects that first. Then it lets a position be read back, holds the target for ten minutes in the real case, and
publishes the numbers with charts that anyone can draw again.

## State

| # | Task | Status | Commit |
|---|---|---|---|
| 1 | The history index begins with the period | pending | — |
| 2 | The generator plays the same vehicles in every run | pending | — |
| 3 | A database with a past, in one command | pending | — |
| 4 | Two routes to read positions back | pending | — |
| 5 | Reading while saving, and with the database away | pending | — |
| 6 | Charts drawn from the run | pending | — |
| 7 | The measurements | pending | — |
| 8 | Audit | pending | — |
| 9 | Documentation closing | pending | — |

**Decisions closed after approval:** —
**`[deviation]` / `[finding]` accumulated:** —
**Waiting on the human:** the approval of this plan, with the five choices of *Locked decisions*.

## Problem

The unique index of the history is `{vehicle, time}` (`internal/store/store.go`, `Open`). With the same vehicles always
sending, each save touches 50,000 distant places of it, and they do not fit in the memory of the database.

## What was tried before proposing

Measured on 2026-12-24 with `Save` of this project, four workers, batches of 500, MongoDB 9.0.9 with 0.75 GB of cache, 50
million positions of 50,000 vehicles. Only the database was running, so the whole system will do less.

| | Positions a second | Index pages read a second |
|---|---|---|
| vehicles invented in the run | 54,358 | 208 |
| the same vehicles, with a past | 3,259 | 1,551 |

The index is what differs, and it is read again and again from the disk. Corrections, each on the same data, after a restart
of the database, for 40 s:

| Unique index | Positions a second | Size |
|---|---|---|
| `{vehicle, time}`, as it is | 6,411 | 705 MB |
| the same, with pages of 4 KB | 15,032 | 591 MB |
| `{period of 10 minutes, vehicle, time}` | **43,278** | 1,000 MB |

The third one gave 30,390 a second over three and a half minutes, with the reads below in the middle, but only 21,938 in the
second half. In a minute that crossed from one period to the next it gave 30,690.

Reading back with the third one, 200 to 300 reads of vehicles drawn at random:

| | Quiet, 99% under | While saving as fast as it can, 99% under |
|---|---|---|
| the last position | 1.6 ms | 1.5 ms |
| one hour of one vehicle, 720 positions | 19 ms | 569 ms |

An hour looks at 733 keys to return 720, and nothing is sorted in memory.

## Locked decisions

- The target, the ten minutes, the full database at the start, the two reads, batches of 1, 100 and 1,000 and three runs of each
  scenario — the proposal approved by the owner, `PROJETO.md`.
- A position is identified by vehicle and device time — ADR 1.1.0001 (the order of arrival does not matter). The period is
  worked out from that time, so the identity does not change.
- **Proposed here (1):** the history index begins with the period. Alternatives: smaller pages, which leaves little room above
  the target once the other parts take their share; more memory, which the 4 GB of Docker do not have; the collection for
  data in time of MongoDB, which [does not take a unique index](https://www.mongodb.com/docs/manual/core/timeseries/timeseries-limitations/).
  The cost: an index four tenths bigger, and one more number in each position.
- **Proposed here (2):** the receiver answers the two reads, straight from the database. Alternatives: a program of its own, one
  more container to run and to explain; the processor, whose address is for metrics. The cost: the receiver knows the
  database. Receiving must not depend on it: with the database away, reads get `503` and packets still get `202`.
- **Proposed here (3):** `GET /v1/vehicles/{id}/position` and `GET /v1/vehicles/{id}/positions?from=&to=`. The second returns at
  most 10,000 positions, almost 14 hours at one every 5 s, and says from what time to go on when there are more. Without a
  ceiling, one request could fill the memory of the receiver.
- **Proposed here (4):** the load generator writes the charts, in [Mermaid](https://mermaid.js.org/syntax/xyChart.html), inside
  the report. Alternative: Prometheus and Grafana, two more containers taking processor from what is measured, and already
  shown in `charge-service`. If GitHub does not draw them well, the same numbers become an SVG file.
- **Proposed here (5):** the database of the measurements so far, about 35 million simulated positions, is deleted. They have no
  period, and nothing reads them. Nothing is deleted without the owner's yes.

## Out of scope (explicit)

- Login and permissions: whoever reaches the port reads any vehicle. The ports stay on the loopback address, and login was left
  out of the project by the approved proposal.
- Deleting old history. It grows for good, and the project measures minutes and not days.
- A power cut. The approved proposal already says that losing the machine or the disk is not covered.
- What limits the entry, the memory of the broker, and the system without the queue: Stage 1.4.
- Making it faster than the target: Stage 1.5.

## Acceptance criteria

- [ ] With 50 million positions stored for the same 50,000 vehicles, the whole system takes 10,000 positions a second for ten
      minutes, one per packet: at least 99% accepted, none confirmed missing, 99% saved within 1 s of arriving, the queue not
      growing, each Go service under 256 MB — tasks 1, 2, 3, 7
- [ ] The same position sent twice is stored once, also when the copies arrive in different periods of time — task 1
- [ ] Each run ends with an error when a confirmed position is missing, also with the same vehicles in every run — task 2
- [ ] The last position and one period of a vehicle can be read; an unknown vehicle, a bad period and more than 10,000 positions
      have a defined answer — task 4
- [ ] With the database stopped and frozen, a read gets `503` within 2 s and packets go on getting `202` — task 5
- [ ] Under the load of the target, 99% of the last positions answer within 50 ms and of the hours within 1 s — tasks 5, 7
- [ ] Batches of 1, 100, 500 and 1,000 are compared, and the default is the one the numbers choose — task 7
- [ ] A minute without the database at 10,000 a second is repeated three times in the real case, with the result written down
      whatever it is — task 7
- [ ] Every number published has its conditions, and one command that produces it again with its chart — tasks 6, 7

## Audit pre-flight

| Item | Answer |
|---|---|
| Isolation boundary | N/A: one owner of the data. A read is always of one vehicle, by the id in the path |
| Authorization | none, declared above; the ports stay on the loopback address |
| Contract | two new routes; the one that receives does not change |
| Persistence | one more field and another unique index. No migration: the database starts empty, and the way back is the previous commit with an empty database |
| Throttle | a ceiling of positions per answer, and 2 s for each read |

## Tasks

| # | What it does | Files | How to verify |
|---|---|---|---|
| 1 | Each position stores its period, and the unique index begins with it. ADR 1.3.0001 | `internal/store/store.go`, its test, the ADR | the tests of repetition and disorder; a new one that the plan of the query uses the index without sorting |
| 2 | The vehicles have the same names in every run, and the check looks only at the time of the run | `cmd/loadgen`, `internal/store/store.go`, tests | two runs in a row, both right; a position deleted by hand makes it end with an error; memory of the generator in ten minutes |
| 3 | `load/fill` gives each vehicle a past | `load/fill/main.go`, `Dockerfile` if needed | 50 million counted, and the rate of the old index seen again |
| 4 | The two reads in the store and the two routes | `internal/store/store.go`, `cmd/receiver`, `compose.yaml`, tests | tests against the real database, each seen failing first |
| 5 | The generator also reads, at a fixed rate; `load/failures.sh` checks receiving with the database away | `cmd/loadgen`, `load/failures.sh`, tests | database stopped and frozen: `503` for reads, `202` for packets |
| 6 | Every ten seconds of the run: accepted, delay to disk, queue. Written as charts | `cmd/loadgen`, tests | the charts seen on GitHub |
| 7 | `load/measure.sh`: ten minutes three times, the three batches and the present one, of 500, three times, the fall three times; the middle one is published | `load/measure.sh`, `docs/load/results.md` | each scenario with a control before it |
| 8 | Audit, with a review by someone who did not write it | — | findings and what became of each |
| 9 | Documentation closing | below | `node tools/docs-check.mjs` |

Task 7 keeps the computer busy for about an hour, in parts that can be stopped. Nothing else heavy can run beside it.

## Docs to touch

- ADR 1.3.0001 (the history index begins with the period), and the erratum of ADR 1.1.0001 if its text needs one
- `docs/business-rules/20-saving.md`, BR-SAV-01 (a position is identified by its vehicle and the device's time), and a new file of
  rules for reading
- `docs/load/results.md` (new), and `docs/load/failures.md`: its numbers are of the easy case, and have to say so
- `README.md`, `docs/overview.md`, `vault/ingest/ingest.md`, `docs/roadmap/step-1.md`, `docs/dev/state.md`

## Risks and points of attention

- **The target may not hold with everything running.** The database alone has four times the target, but it will share the
  processor with the broker, the services and the generator. Task 7 starts with one run of ten minutes. If it fails, the
  Stage stops there and the highest rate that holds goes to the owner; the target is not lowered quietly.
- **It slows down along a run**: from about 39,000 to 22,000 a second in three and a half minutes. The part of the index in use
  grows until the period ends, which is the likely reason and was not proven. At the target it fills a third as fast. Task 7
  looks at the rate along the ten minutes, and not only at the average.
- **Ten minutes are six million packets, all kept in the memory of the generator** for the final check. Task 2 measures it, and
  the check goes in parts if it does not fit.
- **A device that sends hours late writes in an old period**, which is not in memory. It is right, and slower. Task 7 does not
  measure it; the README will say so.
- **Periods of 10 minutes were tried, and no other size.** Shorter ones make a long read look in more places, longer ones make
  the busy part of the index bigger.

## Post-execution

- —
