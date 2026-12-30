# Stage 1.5 — one improvement found with `pprof`, and the final README     ·  Tier: M

## Why

The last thing `PROJETO.md` promises to prove is one improvement in Go, found with the profile and measured before and after. The
profile was taken first, and chose it: the processor of positions throws away 10 KB of memory for each position, to save a record of about
100 bytes. Half of that is one step of the MongoDB driver that should not be there: it reads back each record it has just
written, to return an identity that this system never looks at. Sending the batch as one command does not go through that step.

It makes the processor of positions cheaper. It is not expected to raise the highest rate in a way these runs can show, and the pages say so.

The README still says "stage 4 of 5". Whoever evaluates the project reads it and little else, so it closes the Step.

## State

| # | Task | Status | Commit |
|---|---|---|---|
| 1 | This plan is in the repository | done | the one that adds this file |
| 2 | The processor of positions can be profiled by anyone | done | `3963fc8` |
| 3 | The test of "confirmed means on the disk" sees the history by itself | done | `4a355ba` |
| 4 | A batch of the history goes as one command | done | `3ad35f7` |
| 5 | Before and after, three times each, in turns | done | the one that adds `docs/load/profile.md` |
| 6 | A test that ends the program is seen by the gate | done | `64b68a3` |
| 7 | The final README | done | the one that changes `README.md` |
| 8 | Audit | done | the same, and the test before it |
| 9 | Documentation closing | done | the last one of the branch |

**Decisions closed after approval:** approved on 2026-12-30.
**`[deviation]` / `[finding]` accumulated:** in *Post-execution*, by task.
**Waiting on the human:** the push, at the end.

## Problem

**What the profile shows.** Taken on 2026-12-30 from commit `1629ee1`, in a copy outside the repository that only adds the address of the
profile; 124 million positions stored, 30,000 a second asked for 16 s, 8 s of profile, the disk confirming in 1.5 ms. The files are in
`results/1.5/before-the-plan/`, out of git.

| Program | Cores | Where its time goes |
|---|---|---|
| receiver | 1.01 | 36% system calls, nearly all to read and write the network: the answers to the devices 16%, the reads 11%, the broker 10%. JSON 7%. Cleaning memory 6% |
| processor of positions | 0.43 | **31% cleaning memory**, 46% with the asking for it. JSON 12% |

**Why it cleans so much.** Two things, and only one of them is wrong.

1. **What it throws away, which is wrong.** 13.9 GB for 1.42 million positions, near 10 KB each:

   | Where | Of what is thrown away |
   |---|---|
   | the driver, reading back the identity of each record of the history (`ensureID`, in `mongo/mongo.go` of v2.11.0) | **48%** |
   | the last position of each vehicle | 23% |
   | the messages of the broker | 14% |
   | turning the records of the history into BSON, and the rest | 15% |

   `InsertMany` returns the identities it saved, so the driver takes them out of each record, and asks for a buffer of 4 KB to read some 40
   bytes. The records already have their identity, and `Save` drops what comes back. The driver has
   [the same diagnosis and a correction](https://github.com/mongodb/mongo-go-driver/pull/2765), open since 2026-12-13, for `BulkWrite` and
   not for `InsertMany`.
2. **When it cleans, which is how Go works.** Go cleans when the memory in use grows by `GOGC` percent, 100 by default, and does not wait for
   less than 4 MiB ([guide to the garbage collector](https://go.dev/doc/gc-guide)). This program keeps little, some 4 MB, because it only
   holds what is on its way to the database, and that is right. So it cleaned 3,892 times in some minutes, and the receiver, with 62 MB in use, 195.

**What was tried before proposing**, the same night: 10,000 a second for 16 s, in turns, only the processor of positions changing.

| | Thrown away per position | Its processor time, in cores, three runs | Most memory |
|---|---|---|---|
| today | 10.4 KB | 0.38 · 0.32 · 0.31 | 20 MiB |
| **the batch of the history as one command** | **4.9 KB** | **0.26 · 0.27 · 0.27** | 18 MiB |
| the same, and the last positions too | 3.7 KB | 0.24 · 0.25 · 0.27 | 16 MiB |
| only cleaning less often (`GOGC` of 400) | 10.0 KB | 0.23 · 0.22 · 0.25 | 47 MiB |
| the second and the third together, cleaning less often | 3.5 KB | 0.20 · 0.20 · 0.19 | 27 MiB |

With the one command, what is left has no such step: the largest part is 13% of it. Cleaning still takes 21% of its time.

## Locked decisions

- Measured before and after, and written as it comes out — the proposal approved by the owner, `PROJETO.md`.
- 4 cores and 4 GB for Docker, 256 MB for each Go service — `CLAUDE.md` §2 and `PROJETO.md`.
- "Saved" means on the disk — ADR 1.2.0003 (MongoDB is asked for the disk, and not for a number of servers).
- **Proposed here (1):** `Save` sends the history as one `insert` command (`RunCommand`), in parts of at most 100,000 records, asking for the disk in
  the command itself. When the driver has the correction, it goes back to the function of the driver; the comment in the code says so.
- **Proposed here (2):** the address of the profile (`/debug/pprof/`) in the processor of positions, on the port of its metrics, which only this
  computer reaches. The receiver does not get one, since its port is the one devices use.
- **Proposed here (3):** the gate of the tests is corrected here, in a commit of its own. It is small, and the README points to the tests.
- **The last position at the edge of 50 ms** is measured in the same runs. If it is still at the edge, the README says so, with what is suspected and not proven.

## The proposal, attacked

| Option | Cost at the real volume | Each part: what breaks without it, and what it repeats | What argues against it |
|---|---|---|---|
| **The history as one command** | half of what is thrown away, and some 0.07 of a core less at 10,000 a second, a fifth of what the processor of positions uses. No more memory | the request for the disk: without it "saved" would not mean on the disk, since a command does not take it from the client. The parts of 100,000: MongoDB refuses more in one command, seen in a test. The other kind of error: a repeated position comes back in it, and it is not a failure | It is some 3% of what the whole system uses: the highest rate, which varies by 6%, will most likely be a tie. It leaves a function of the driver for something we write, some 15 lines. The second try of the driver is not lost: it does not do it with a MongoDB that runs alone (`retryWritesSupported`), and the processor of positions has its own |
| Cleaning less often, `GOGC` of 400 | some 0.10 of a core less, for 25 MiB more. One line | nothing breaks without it | It takes more processor away than the correction does, and leaves the waste where it is: it answers "it cleans too often" and not "why is there so much to clean". Added on top of the correction it gives some 0.06 more, 2% of the system |

`GOGC` stays out: with the waste gone, how often Go cleans is its usual way, and nothing needs the rest. The page gives its numbers, for whoever wants
it one day.

Tried and left out:
- Joining the writes to the broker, which are 10% of the receiver: in one run of each at 10,000 a second, 0.67 and 0.69 of a core against
  0.72, inside the variation. It would add some 40 lines to the most delicate part, the one that tells a busy broker from a dead one.
- The last positions as one command too: 0.24 to 0.27 against 0.26 to 0.27, a tie.
- A `GOGC` of 1,000: a tie with 400, with 192 MiB of the 256 in the worst case, against 119.

Ruled out by the reckoning:
- Waiting for the driver: its correction is open, with no date, and does not cover the function used here.
- `GOGC` in the receiver: 6% of one core is there to gain at most, and it already uses 134 MB of its 256.
- Another HTTP library: the system calls stay, so at most some 0.2 of a core, for a new dependency at the door of the system.
- Faster JSON: 7% of the receiver and 12% of the processor of positions, all of it 0.12 of a core if it cost nothing, which it does not.

No record changes shape in this Stage, so there is none to look for repetition in.

## Out of scope (explicit)

- Whether the limit of 64 MiB makes the slow stretches of the disk more frequent.
- `[deviation]` Why the disk gets slow was out of scope, and was looked into after the closing: it does so without the system (`docs/load/queue.md`).
- Making the receiver cheaper: no option above pays for itself.
- Making the repository public, which is the owner's decision.
- Proving why the last position is at the edge of 50 ms, if it still is.

## Acceptance criteria

- [x] Anyone can take the profile of the processor of positions with one command, written in the page — task 2
- [x] With the history not asked for the disk, a test fails; today the one meant for it passes — task 3
- [x] A batch of more than 100,000 records is saved, a repeated position is not a failure, and any other error is — task 4
- [x] The commit before the change and the one after, in turns, three runs of each: memory thrown away per position, processor time, memory, rate,
      answer, highest rate and last position, with the conditions and the machine — task 5
- [x] The highest processor time of the three "after" is under the lowest of the three "before"; if not, the page says that there is no gain — task 5
- [x] A minute without the database, and the database killed while it writes, with the change: nothing lost, nothing refused in the first — task 5
- [x] A difference smaller than the one between runs of the same case is called a tie — task 5
- [x] A test that ends the program while another of its package fails is named by the gate — task 6
- [x] The README, in English, says what it is, how to run it, the numbers with conditions and machine, the decisions, and the known limits
      with what was left without an explanation; each number is in a page of `docs/load/` — task 7
- [x] The commands of the README were run as they are written, but the hour of measurements — task 7

**What would be bad, written before measuring:**

| Number | Bad |
|---|---|
| memory thrown away per position | any "after" over 6 KB |
| processor of positions, cores at 10,000 a second | the highest "after" not under the lowest "before" |
| its memory | over 200 MiB, or ended for memory |
| accepted at 10,000 a second | under 9,900 |
| answer to the device | 99% over 500 ms, or any over 5 s, in a normal day. In the minute without the database it was seen up to 42 s: it is written whatever it is |
| from arrival to disk | 99% over 1 s |
| last position of a vehicle | 99% over 50 ms |
| highest rate | every "after" under every "before" |
| the disk, to confirm | over 10 ms on average: the run is repeated, and both are shown |

## Audit pre-flight

| Item | Answer |
|---|---|
| Isolation boundary | N/A: one owner of the data |
| Authorization | a new address without a password, in the processor of positions, on the loopback port of its metrics. The door of the devices gets none |
| Contract | none changes for the devices |
| Persistence | the records are the same, in the same shape, and still confirmed by the disk; the way back is the previous commit |
| Throttle | N/A: the profile answers one computer |

## Tasks

| # | What it does | Files | How to verify |
|---|---|---|---|
| 1 | The plan enters | this file, `docs/roadmap/step-1.md`, `docs/dev/state.md` | `node tools/docs-check.mjs` |
| 2 | The address of the profile in the processor of positions | `cmd/processor/main.go`, its test | a test that asks for it, seen failing first; `go tool pprof` reads what comes |
| 3 | "Confirmed means on the disk" is also tested with the history alone. Today the last position, written after it, waits for the disk and covers for it | `internal/store/store_test.go` | with the request for the disk taken out of the history, it fails; seen in a copy: 14,483 saves with 9 syncs |
| 4 | The history as one command, in parts | `internal/store/store.go`, its test | the tests of the store, which caught the limit of 100,000 in the copy; a test for an error that is not a repeated position. Full suite |
| 5 | The measurements, and their page | `docs/load/profile.md` (new) | the parts below; the tables come from the files in `results/1.5/` |
| 6 | `tools/go-junit.mjs` of the Go pack of the harness | `tools/go-junit.mjs`, `tools/go-stack.test.mjs`, `tools/harness.config.json` | the case seen failing with today's file; `node --test tools/`; the gate by name, on the whole suite |
| 7 | The README | `README.md` | each command run; each number found in its page |
| 8 | Audit, with a review by someone who did not write it | — | findings and what became of each |
| 9 | Documentation closing | below | `node tools/docs-check.mjs` |

Task 5 uses `load/measure.sh` as it is, from the commit before the change and from the one after, in turns, three times, each into a folder of its own:

| Part | What it gives | Time of each |
|---|---|---|
| `queue-N`, 10,000 a second for 2 minutes | processor time of each part, rate, answer, time to disk | 4 min |
| `target-N` with `SECONDS_OF_TARGET=120`, with 20 reads a second | last position of a vehicle, memory | 3 min |
| `ceiling-asis-N`, 30,000 asked for 15 s | highest rate | 2 min |
| `fall-1`, after the change only, once | a minute without the database | 5 min |
| `load/failures.sh`, the database killed, after the change only, three times | nothing confirmed is missing | 2 min |

About an hour, with nothing else heavy running. It can be stopped between parts.

## Docs to touch

- `docs/load/profile.md` (new), and a line in `docs/load/results.md` on the last position
- `README.md`, `docs/overview.md`, `vault/ingest/ingest.md` (the table of limits)
- `docs/roadmap/step-1.md`, `docs/dev/state.md`
- No ADR: going back is one function, and costs nothing. ADR 1.2.0003 gets a line in *Where this is verified*
- `docs/dev/lessons-learned.md`, L14: a symptom was tuned before asking what made it

## Risks and points of attention

- **The disk gets slow at times** → its time is read in `queue-N` and `ceiling-asis-N`, and compared before anything else.
- **The first run after a start is slower**: on 2026-12-30 it took 13,359 a second, and the next 16,776 → one run is thrown away before the first.
- **A command does not take the request for the disk from the client** → it is written in the command, and task 3 comes first, so that a test sees it.
- **The command is one document, of at most 16 MB** → 100,000 records with the longest name of a vehicle are some 14 MB, reckoned; a test saves that.
- **A README that only shows what went well** → the limits have a section of their own, with the answers of up to 42 s in it.

## Post-execution

**Task 2.** The test was seen failing with 404.

**Task 3.** Seen failing for each of the two writes when nobody asks for the disk. Until now it passed with the history alone not asking.

**Task 4.** Four lines broken one at a time each made a test fail. The full suite passed, with the race detector.

- `[deviation]` Parts of 50,000 records, and not of 100,000: with 100,000 repeated positions the list of refusals does not fit in the answer of MongoDB.
- `[finding]` That was already so before the change, and is corrected by it: a save of 100,000 repeated positions failed however many times it was
  tried. It takes a `BATCH_SIZE` near 1,000 with the largest packets, so the default of 500 never reached it.

**Task 5.** The first round had a last position over 50 ms and a highest rate of 14,459 and 13,036, in both versions. The measurements stopped to look
for the reason, and the same version gave 17,113 ten minutes later: it was the computer.

- `[decision]` From then on what else runs on Windows is recorded every 10 s. A run counts when it used less than one core on average, a rule set
  without looking at which version it favoured; the others are shown apart.
- `[deviation]` Six rounds, and not three: rounds 2 and 3 had other programs beside them for part of the time.
- `[deviation]` Task 6 was done before task 5 ended.
- `[finding]` One of the two minutes without the database answered 99% in up to 25.5 s, and one normal run in up to 12.6 s: over the 5 s written here as bad. The disk
  was slow in the second, seen; in the first it is likely. All such moments fell on the version after, so 24 short runs in turns and the bytes written were
  added to look for a link, and then 16 of two minutes. None was found.
- `[finding]` The last position is within 50 ms with the computer free, and at 160 to 212 ms beside programs that take a core or two.

**Task 7.** The commands were run on the full database, but `fill`, which was not run again, and the hour of measurements. Each part taken away at 5,000 a second, and 28 kills
of each request to the database, ended well.

- `[deviation]` The ten minutes of the target were run once more, with the final code: the README opens with them, and they were from before the last two Stages.

**Task 8.** A review by an agent that did not write it found no way for a failed save to be taken for a saved one. Corrected after it:

- `[finding]` The page left out a third very late run of the version after, which was in a file it quoted, and said that no link was found. It is there now, with
  16 more loads and what they can and cannot say.
- `[finding]` No test failed when an answer that says "not on the disk" was taken for a saved batch. `TestOnlyDuplicatesAreForgiven` does, seen for both writes.
- `[finding]` The first minute without the database was refused by the script, and the page did not say so.
- `[finding]` Two commits were made in the same command as a check, before its answer was read, which is lesson L11 again. One check was red: a link to a page not yet in
  git, right in the commit itself.
- `[finding]` The README had the highest rate without the time of its answers, a time for the queue to be empty that was in no page, and memory read after the load as if it
  were the most.
- `[finding]` `load/durability.sh` asks through the driver, and not through the new command. The rule and the ADR say so; the counting test and the kills are what covers it.

**Task 6.** Seen on a real package with a test that fails and one that ends the program: the version before named only the first.

- `[finding]` `node --test tools/`, the command in `CLAUDE.md`, does not run these tests with Node 25: it is `node --test "tools/*.test.mjs"`. The line of
  `CLAUDE.md` is the owner's to change.
