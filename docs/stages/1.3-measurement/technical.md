# Stage 1.3 — the target is held in the real case, and a position can be read back     ·  Tier: M

## Why

Everything measured so far was the easy case. The load generator invents 50,000 new vehicles in each run, and MongoDB puts
them together at one place of the index. Real vehicles are always the same ones, with a past, and each position goes to a
different place. With 50 million positions stored, a thousand for each vehicle, the same code saves **4,485** a second. The
target is 10,000.

This Stage corrects that first. Then it lets a position be read back, holds the target for ten minutes in the real case, and
publishes the numbers with charts that anyone can draw again.

## State

| # | Task | Status | Commit |
|---|---|---|---|
| 1 | The minute goes first in the identity of a position, and there is no other index | pending | — |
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

The unique index of the history is `{vehicle, time}` (`internal/store/store.go`, `Open`). It keeps the whole history in the
order of the vehicle, all the time. Each round of 50,000 vehicles touches 50,000 distant places of it, which do not fit in the
memory of the database, and are read from the disk again and again. MongoDB
[describes the same effect](https://www.mongodb.com/docs/manual/faq/indexes/).

What proves it, one change at a time, 40 s each, with 50 million positions stored (65 in the first line) and nothing else heavy
running on the computer:

| | Positions a second | Pages read a second |
|---|---|---|
| as it is | 4,485 | 3,857 |
| the same index, without refusing repeats | 4,925 | 3,426 |
| no index by vehicle | 46,476 | 12 |

So the cause is the order, and not the refusal of repeats.

## What was tried before proposing

Measured on 2026-12-24 with MongoDB 9.0.9 and 0.75 GB of cache, four writers, batches of 500, each position waiting for the
disk, the last position saved too, and the vehicles arriving mixed. Only the database was running, so the whole system will do
less. Each run lasted 200 s, as fast as it could, after a restart of the database.

| How the history is kept | Positions a second | In the last 30 s seen | 50 million take | One hour of a vehicle, 99% under |
|---|---|---|---|---|
| index by period of **10 minutes**, vehicle, time | 26,333 | **3,483** | 2.5 GB | 474 ms |
| index by **minute**, vehicle, time | 41,791 | 45,183 | 2.6 GB | 447 ms |
| **minute, vehicle and time as the identity, no other index** | **44,520** | 45,767 | **0.7 GB** | 67 ms |
| one record for each vehicle and 10 minutes, with its positions inside | 30,276 | 25,167 | 0.15 GB | 7 ms |

The first one was the proposal of this plan until it was measured with the vehicles mixed. The part of the index in use grows
until the period ends, stops fitting in memory, and the first problem comes back. With a minute it is ten times smaller.
At 10,000 a second for 60 s, the third takes 0.57 of a core and the fourth 0.70; 99% of the batches end within 89 and 101 ms.

## Locked decisions

- The target, the ten minutes, the full database at the start, the two reads, batches of 1, 100 and 1,000 and three runs of each
  scenario — the proposal approved by the owner, `PROJETO.md`.
- A position is identified by vehicle and device time — ADR 1.1.0001 (the order of arrival does not matter). The minute is
  worked out from that time, so the identity does not change.
- **Proposed here (1):** the identity of a position in MongoDB is `{minute, vehicle, time}`, in a
  [clustered collection](https://www.mongodb.com/docs/manual/core/clustered-collections/): the positions are stored in that
  order, and there is no index beside them. The minute comes from the time, so a repeat still finds itself. It takes away the
  index of today and the one MongoDB makes by itself, which nothing used. Alternatives: one record for each vehicle and 10
  minutes, which MongoDB [recommends for sensors](https://www.mongodb.com/docs/manual/data-modeling/design-patterns/group-data/bucket-pattern/),
  takes less disk and reads faster, but each save changes a record that exists and grows, and counting positions means opening
  records; more memory, which only delays it, because the history grows; the collection of MongoDB for data in time, which
  [does not take a unique index](https://www.mongodb.com/docs/manual/core/timeseries/timeseries-limitations/).
  The cost: reading an hour looks in 60 places. The reader puts them in order: asked for the order, MongoDB read the whole
  collection.
- **Proposed here (2):** the receiver answers the two reads, straight from the database. Alternatives: a program of its own, one
  more container to run and to explain; the processor, whose address is for metrics. The cost: the receiver knows the
  database. Receiving must not depend on it: with the database away, reads get `503` and packets still get `202`.
- **Proposed here (3):** `GET /v1/vehicles/{id}/position` and `GET /v1/vehicles/{id}/positions?from=&to=`. The second returns at
  most 10,000 positions, almost 14 hours at one every 5 s, and says from what time to go on when there are more. Without a
  ceiling, one request could fill the memory of the receiver.
- **Proposed here (4):** the load generator writes the charts, in [Mermaid](https://mermaid.js.org/syntax/xyChart.html), inside
  the report. Alternative: Prometheus and Grafana, two more containers taking processor from what is measured, and already
  shown in `charge-service`. If GitHub does not draw them well, the same numbers become an SVG file.
- **Proposed here (5):** the database of the measurements so far, about 35 million simulated positions, is deleted. They have the
  old identity, and nothing reads them. Nothing is deleted without the owner's yes.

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
- [ ] The same position sent twice is stored once, also when the copies arrive minutes apart — task 1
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
| Persistence | another identity for each position, and no index. No migration: the database starts empty, and the way back is the previous commit with an empty database |
| Throttle | a ceiling of positions per answer, and 2 s for each read |

## Tasks

| # | What it does | Files | How to verify |
|---|---|---|---|
| 1 | The identity of a position is its minute, vehicle and time, and the index goes away. ADR 1.3.0001 | `internal/store/store.go`, its test, the ADR | the tests of repetition and disorder; a new one that a read of an hour does not look at other vehicles |
| 2 | The vehicles have the same names in every run and send mixed, and the check looks only at the time of the run | `cmd/loadgen`, `internal/store/store.go`, tests | two runs in a row, both right; a position deleted by hand makes it end with an error; memory of the generator in ten minutes |
| 3 | `load/fill` gives each vehicle a past | `load/fill/main.go`, `Dockerfile` if needed | 50 million counted, and the rate of the old index seen again |
| 4 | The two reads in the store and the two routes | `internal/store/store.go`, `cmd/receiver`, `compose.yaml`, tests | tests against the real database, each seen failing first |
| 5 | The generator also reads, at a fixed rate; `load/failures.sh` checks receiving with the database away | `cmd/loadgen`, `load/failures.sh`, tests | database stopped and frozen: `503` for reads, `202` for packets |
| 6 | Every ten seconds of the run: accepted, delay to disk, queue. Written as charts | `cmd/loadgen`, tests | the charts seen on GitHub |
| 7 | `load/measure.sh`: ten minutes three times, the three batches and the present one, of 500, three times, the fall three times; the middle one is published | `load/measure.sh`, `docs/load/results.md` | each scenario with a control before it |
| 8 | Audit, with a review by someone who did not write it | — | findings and what became of each |
| 9 | Documentation closing | below | `node tools/docs-check.mjs` |

Task 7 keeps the computer busy for about an hour, in parts that can be stopped. Nothing else heavy can run beside it.

## Docs to touch

- ADR 1.3.0001 (the minute goes first in the identity of a position), and the erratum of ADR 1.1.0001 if its text needs one
- `docs/business-rules/20-saving.md`, BR-SAV-01 (a position is identified by its vehicle and the device's time), and a new file of
  rules for reading
- `docs/load/results.md` (new), and `docs/load/failures.md`: its numbers are of the easy case, and have to say so
- `README.md`, `docs/overview.md`, `vault/ingest/ingest.md`, `docs/roadmap/step-1.md`, `docs/dev/state.md`

## Risks and points of attention

- **The target may not hold with everything running.** The database alone has four times the target, but it will share the
  processor with the broker, the services and the generator. Task 7 starts with one run of ten minutes. If it fails, the
  Stage stops there and the highest rate that holds goes to the owner; the target is not lowered quietly.
- **Vehicles in the order of their names are another easy case.** It hid the fall of the first proposal. The generator sends
  them mixed, and task 7 looks at the rate along the ten minutes, and not only at the average.
- **Ten minutes are six million packets, all kept in the memory of the generator** for the final check. Task 2 measures it, and
  the check goes in parts if it does not fit.
- **A device that sends hours late writes in an old minute**, which is not in memory. It is right, and slower. Task 7 does not
  measure it; the README will say so.
- **Another program on the computer changes the result.** One using 8 cores halved a run in the middle. Task 7 writes down what
  else was running.

## Post-execution

- —
