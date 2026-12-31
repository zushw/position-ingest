# Stage 1.3 — the target is held in the real case, and a position can be read back     ·  Tier: M

## Why

Everything measured so far was the easy case. The load generator invents 50,000 new vehicles in each run, and MongoDB puts
them together at one place of the index. Real vehicles are always the same ones, with a past, and each position goes to a
different place. With 50 million positions stored, a thousand for each vehicle, the same code saves from 843 to 10,396 a second,
with the state of the disk. The target is 10,000, all the time.

This Stage corrects that first. Then it lets a position be read back, holds the target for ten minutes in the real case, and
publishes the numbers with charts that anyone can draw again.

## State

| # | Task | Status | Commit |
|---|---|---|---|
| 1 | A position is identified by minute, vehicle and moment inside the minute, and there is no other index | done | `cb21a76` |
| 2 | The generator plays the same vehicles in every run | done | `8c76ece` |
| 3 | A database with a past, in one command | done | `f6ece28` |
| 4 | Two routes to read positions back | done | `bab9411` |
| 5 | Reading while saving, and with the database away | done | `25e67b5` |
| 6 | Charts drawn from the run | done | `4123967` |
| 7 | The measurements | done | `626ece9` |
| 8 | Audit | done | `0d303a9`, `9be2aee`, and the two that follow them |
| 9 | Documentation closing | done | the last commit of the Stage |

**Decisions closed after approval:** approved on 2026-12-24, with the identity by minute, vehicle and moment inside the minute.
The old measurement database is not touched: the Stage works in a Compose project of its own, with volumes of its own.
**`[deviation]` / `[finding]` accumulated:** under *Post-execution*.
**Waiting on the human:** whether the old measurement database is deleted, choice 5.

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

So the cause is the order, and not the refusal of repeats. The first two lines read the disk all the time, so they change with
it: measured eight more times on the same day, the first line gave from 4,264 to 10,396 a second, the lowest right
after a load, when the disk was still writing it, and once 843. The last line hardly reads it.

## What was tried before proposing

Measured on 2026-12-24 with MongoDB 9.0.9 and 0.75 GB of cache, four writers, batches of 500, each position waiting for the
disk, the last position saved too, the vehicles arriving mixed and each position with its own coordinates. Only the database was
running, so the whole system will do less. Each run began with 50 million positions stored and a restart of the database, and
went as fast as it could for 120 s (20 to 50 s the first line, 200 s the last, which is a whole period).

| How the history is kept | Positions a second | Lowest 10 s | 50 million take | One hour of a vehicle, middle and 99% under |
|---|---|---|---|---|
| as it is: unique index by vehicle and time | 843 to 10,396 | 150 | 3.1 GB | 138 and 275 ms |
| minute, vehicle and time | 49,226 | 33,150 | 1.5 GB | 13 and 22 ms |
| **minute, vehicle and moment inside the minute** | **48,338** | 30,650 | 1.4 GB | 14 and 24 ms |
| one record for each vehicle and minute, positions inside | 33,935 | 24,750 | 1.1 GB | 20 and 34 ms |
| one record for each vehicle and 10 minutes, positions inside | 24,770 | **10,950** | 1.0 GB | 2 and 6 ms |

- Ruled out: time and vehicle. Reading an hour of one vehicle passes by the 36 million positions of all of them to use 720.
- The minute beside the whole time says the same thing twice. Without the repetition the speed is a tie, and it takes 9% less disk.
- One record for each period writes again, in each save, the positions it already has. With 10 minutes it comes down to the
  target; with one minute it reads no faster than the line in bold, and saves 30% less.
- An index with a period in front, beside the record, was measured before: with 10 minutes it falls to 3,483 a second, with
  one minute it keeps 45,183 but takes one more structure on the disk and reads slower.
- In the three with one record for each position and no index, some 100,000 positions sent again were refused, and the count
  did not change. At 10,000 a second and with reads at the
  same time, the line in bold takes 0.29 of a core, and 99% of the batches end within 46 ms.

A review from outside, which did not know which one was proposed, ranked the record for each vehicle and minute first and the line
in bold second. It expected fewer records to make the read simpler and faster. The read came out about equal, and the save 30%
slower, and that decided it.

## Locked decisions

- The target, the ten minutes, the full database at the start, the two reads, batches of 1, 100 and 1,000 and three runs of each
  scenario — the proposal approved by the owner, `PROJETO.md`.
- A position is identified by vehicle and device time — ADR 1.1.0001 (the order of arrival does not matter). The minute and
  the moment inside it are that time cut in two, so the identity does not change.
- **Proposed here (1):** the identity of a position in MongoDB is `{minute, vehicle, milliseconds inside the minute}`, in a
  [clustered collection](https://www.mongodb.com/docs/manual/core/clustered-collections/): the positions are stored in that
  order, and there is no index beside them. The minute first keeps what arrives now together, and the vehicle next keeps each
  vehicle together. Alternatives, besides the table: a key that expires, kept apart from the position. Saved before it, a fall
  between the two loses the position; saved after it, a fall stores it twice; and a copy that arrives after the key expired is
  stored twice. More memory only delays the problem, because the history grows. The collection of MongoDB for data in time
  [does not take a unique index](https://www.mongodb.com/docs/manual/core/timeseries/timeseries-limitations/).
  The cost: an hour is 60 small reads, one for each minute, sent in one request. Each has to be a range: given as a list of
  identities, MongoDB 9.0 read everything between the first and the last, 1.4 s in place of 11 ms. The reader puts them in order.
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

- [x] With 50 million positions stored for the same 50,000 vehicles, the whole system takes 10,000 positions a second for ten
      minutes, one per packet: at least 99% accepted, none confirmed missing, 99% saved within 1 s of arriving, the queue not
      growing, each Go service under 256 MB — tasks 1, 2, 3, 7
- [x] The same position sent twice is stored once, also when the copies arrive minutes apart — task 1
- [x] Each run ends with an error when a confirmed position is missing, also with the same vehicles in every run — task 2
- [x] The last position and one period of a vehicle can be read; an unknown vehicle, a bad period and more than 10,000 positions
      have a defined answer — task 4
- [x] With the database stopped and frozen, a read gets `503` within 2 s and packets go on getting `202` — task 5
- [x] Under the load of the target, 99% of the last positions answer within 50 ms and of the hours within 1 s — tasks 5, 7.
      The middle run gives 46 ms; the three gave 46, 46 and 53, so it is at the edge
- [x] Batches of 1, 100, 500 and 1,000 are compared, and the default is the one the numbers choose — task 7
- [x] A minute without the database at 10,000 a second is repeated three times in the real case, with the result written down
      whatever it is — task 7
- [x] Every number published has its conditions, and one command that produces it again with its chart — tasks 6, 7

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
| 1 | The identity of a position is its minute, vehicle and moment inside the minute, and the index goes away. ADR 1.3.0001 | `internal/store/store.go`, its test, the ADR | the tests of repetition and disorder; a new one that a read of an hour does not look at other vehicles; the first and the last millisecond of a minute |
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

- ADR 1.3.0001 (a position is identified by minute, vehicle and moment inside the minute), and the erratum of ADR 1.1.0001 if
  its text needs one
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
- **The disk is still busy after a big load.** Task 3 fills the database, and task 7 waits for the disk to rest before it measures.
- **Another program on the computer changes the result.** One using 8 cores halved a run in the middle. Task 7 writes down what
  else was running.

## Post-execution

- `[deviation]` Task 3: the slow rate of the old index was not measured again; the table under *Problem* has it.
- `[deviation]` Task 3: the one command is a `fill` service in `compose.yaml`, which the task did not list.
- `[decision]` Task 4: the answer says where to go on in `next_from`. A read looks through 240 minutes in each request to
  the database and starts no other after 1 s; the database has 1.8 s before the answer is `503`. `to` is brought back to
  2 minutes after now, since no later position is accepted.
- `[decision]` After review: a period of more than 4 hours begins at the oldest position stored; a read whose time ends
  with a part looked through answers with that part; 32 reads at once, each with 5 s to be taken.
- `[finding]` Task 5: an hour of the past is about 55 pages that are not in the cache of the database. With 10 of those
  reads a second beside 1,000 positions a second, on a computer with another heavy program running, packets slowed down
  and some got `503`; the same load without reads had none. Task 7 has to measure the reads with the computer free before
  anything is concluded.
- `[decision]` Task 6: `-report <file>` writes the charts and their numbers. A part that could not be measured is drawn as
  0 and named under the chart. In Docker the file needs a folder of the computer mounted, as `-v ./docs/load:/report`.
- `[finding]` Task 6: drawn with Mermaid, the line of the charts was almost white on white. It has a colour of its own now, seen in a
  browser with the same library. The page of GitHub itself was not opened: the repository was private then.
- `[decision]` After review: the generator no longer refuses to start in a time that has positions. A run that shares its
  time finds positions that are not its own, and fails; so does one that confirmed nothing.
- `[finding]` Audit: "TestABusyBrokerIsNotTakenForADeadOne" fails when run on Windows against the broker, which ends the
  connection for a frame too large. Cause: a write that ends by its deadline there says that nothing went, when all of it did, so
  going on sends it twice. A program apart showed it: 5 writes ended by the deadline, and exactly 5 writes too many arrived, for
  three sizes; on Linux the difference was zero. The services run only on Linux. The test is skipped on Windows, and the full suite
  runs it.
- `[decision]` Task 7: the batch stays at 500. With 1,000 it is a tie, and 100 is behind at times.
- `[deviation]` Task 7: one position at a time was measured with 5 s of load, and not 20: it takes three minutes to save them.
- `[finding]` Task 7: at the rate of the target, a minute without the database ends with 3 to 5 s of refusals, when the broker reaches
  its memory limit. Its log has the alarm at the second they begin, in the three runs. Stage 1.4.
- `[finding]` Task 7: the refusals of task 5 did not come from the disk, as suspected, but from a lack of processor: other heavy programs
  were running. With the computer free there is none at ten times the rate. The proof is in `docs/load/results.md`.
- Audit, by a reviewer who did not write the code: no way to lose a confirmed position, nor for the final check to pass with a loss.
  Of 12 findings, 11 were corrected in `0d303a9` and `9be2aee`. Kept: after the receiver is killed, the check may start
  before the last positions are saved and call them missing. It errs to the safe side, and is older than this Stage.
- `[finding]` Audit: the test of readers that do not take their answer failed beside other work. It took one of the places
  itself, and its answers were too large for a busy computer. Corrected, and it still fails without the write deadline.
- Contract: two new routes, and nobody consumes them outside this repository.
