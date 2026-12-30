# Stage 1.4 — what the queue is worth, what limits the entry, and a broker that does not refuse     ·  Tier: M

## Why

The project puts a queue between the vehicles and the database, and nobody has measured what it is worth: ADR 1.1.0002 (one
bounded queue in RabbitMQ) left "no queue" open until this Stage. The highest rate is near 14,000 packets a second, and what
stops it there is not known. And with the database away for a minute at the rate of the target, the broker refuses packets for
some seconds, when the proposal asks for none.

The third one has its cause: a line of our configuration has no effect in this version of RabbitMQ. It is corrected first,
because the comparison would otherwise show a defect of the configuration as if it were of the queue.

## State

| # | Task | Status | Commit |
|---|---|---|---|
| 1 | The state of the work is right, and this plan is in the repository | done | the one that adds this file |
| 2 | The limit of the broker's log has effect, and a refusal in a minute without the database is a failure | done | `53c9281` |
| 3 | The receiver can save directly, only to be measured | done | `15e29b1` |
| 4 | One command for each measurement | done | `d589b34` |
| 5 | The measurements | done | the one that adds `docs/load/queue.md` |
| 6 | Audit | done | `484597b`, and the one that corrects `docs/load/queue.md` |
| 7 | Documentation closing | done | the last one of the branch |

**Decisions closed after approval:** approved on 2026-12-29.
**`[deviation]` / `[finding]` accumulated:** in *Post-execution*, by task.
**Waiting on the human:** the push; and one line in the skill `stage-plan`, for lesson L13.

## Problem

**The memory of the broker.** `deploy/rabbitmq.conf` sets `raft.wal_max_size_bytes` to 128 MiB, the part of the log of the queue
that also stays in memory. In RabbitMQ 4.4.2 the quorum queues read only `quorum_queue.wal_max_size_bytes`
([`rabbit_ra_systems.erl`, `get_config`](https://github.com/rabbitmq/rabbitmq-server/blob/v4.4.2/deps/rabbit/src/rabbit_ra_systems.erl)).
Asked while running, the broker said 536,870,912 bytes and 500,000 entries: the default. Nothing had read the value back.
The old name worked until 4.2, where the quorum queues took
[the general value](https://github.com/rabbitmq/rabbitmq-server/blob/v4.2.0/deps/rabbit/src/rabbit_ra_systems.erl); since
[4.3](https://github.com/rabbitmq/rabbitmq-server/blob/v4.3.0/deps/rabbit/src/rabbit_ra_systems.erl) they have one of their own, and
the general one is still accepted, without an error and without effect on them. The
[page on quorum queues](https://www.rabbitmq.com/docs/quorum-queues) still gives the old name in its example.

**What was tried before proposing**, on 2026-12-25, commit `997b1c7`, the database with some 78 million positions, nothing else heavy
running. `load/failures.sh 10000 60 mongo-stop`, one run of each, the memory of the broker read every 2 s:

| Limit of the log | Most memory of the broker | Of it, the log | Refused, of 2,050,000 |
|---|---|---|---|
| 512 MiB, what runs today | 953 MiB | 569 MiB | 60,083 |
| 128 MiB, what was meant | 774 MiB | 393 MiB | 0 |
| **64 MiB** | **529 MiB** | 184 MiB | 0 |

**The reckoning.** The log took at most 393 MiB with a limit of 128, and 184 with 64: three times the limit, which is also what the
documentation asks for. At those moments the other parts took some 340 to 380 MiB more. So 512 would need 1,536 MiB for the log alone, in a container of
1,024; 128 needs some 770, which leaves 80 under the alarm; and 64 some 530, which leaves 320. These runs had 720,000
messages waiting at most. With the queue full, a million, each message still costs at least 32 bytes, so the room of 128 gets smaller.

The alarm is at 850 MiB. In the first line it went off with 567 of 872 MiB in the log, and went away when the broker emptied the log to
the disk. The three runs of Stage 1.3 had the same refusals. The log is the sum of the parts `quorum_ets` and `binary` of the
broker's own account of its memory.

## Locked decisions

- With and without the queue, the same load and a full database; speed, time of the answer, and a minute without the database; three
  runs of each — the proposal approved by the owner, `PROJETO.md`.
- `202` means that the position is safe: BR-REC-01 (`202` only after the queue holds the packet). Without the queue it means that the
  database has it on the disk.
- 4 cores and 4 GB for Docker — `CLAUDE.md` §2.
- **Proposed here (1):** the log of the broker is limited to 64 MiB, by the name that has effect. It is one line.
- **Proposed here (2):** the version without the queue is the same receiver with `SAVE_DIRECTLY=true`, off by default. It groups the packets of
  all the devices as the processor does (up to 500, or 50 ms, 4 at a time), saves them with the same code, and answers `202` when the
  group is on the disk. When a save fails it refuses at once until the database answers, as it does today without the broker.
- **Proposed here (3):** the time of the processor is looked at first, because a reckoning points at it: at 10,000 a second the five programs,
  the generator among them, use some 3.3 of the 4 cores (`docs/load/results.md`), and at 14,000 the same cost for each packet would ask
  for 4.6. The disk and the talk with the broker are only tested if cores are left over at the highest rate.
- **What the comparison answers, and what it cannot.** That the version without the queue refuses in the minute without the database is
  known before measuring: it has nowhere to keep the packets. With the goal of refusing nothing, approved in `PROJETO.md`, some
  queue is needed, and the comparison does not judge that. It gives the price: how much of the rate, of the time of the answer and of
  the processor the queue takes on a normal day. If only the version without it holds the target, or if the queue refuses in that
  minute after task 2, the goal and the queue go back to the owner.

## The proposal, attacked

| Option | Cost at the real volume | Each part: what breaks without it, and what it repeats | What argues against it |
|---|---|---|---|
| **(1) the log limited to 64 MiB** | 3 × 64 MiB, and some 340 of the rest: 320 under the alarm. The log is emptied to the disk every 16 s and not every 60 s (seen in the runs). Whether that writes more in a normal minute was not measured: task 5 has the rate and the answer with it | the new name: without it nothing changes, as shown. The old line leaves, since it only repeats a wish | RabbitMQ says that these options are for advanced use, though its own page on quorum queues gives 64 MB as the example. One run only: task 5 repeats it three times, and the control of 10 s showed no slower answer |
| (1) the log limited to 128 MiB | the same, every 33 s | the same | it passed 76 MiB under the alarm, with 720,000 messages: little room for a full queue. It also caught up later, in one run, which proves nothing |
| **(2) the same receiver, saving directly** | 10,000 packets a second in 20 to 80 groups, the same work for the database as today | the grouping: without it each packet is a write of its own. The refusal at once: without it each connection waits 5 s, the generator holds the load back, and it would play the part of the queue | the receiver carries a way of working that is only for measuring, some 70 lines. The other way, a branch apart, leaves numbers that nobody can repeat |
| **(3) the processor first, the other parts only if cores are left over** | 3 cases of 15 s, three times; up to 3 more if they do not settle it | each case answers for one part, in the table under *Tasks* | everything shares 4 cores, so taking a part away also gives its processor to the others. The case with 3 cores tells the two apart |

Ruled out:
- More memory for the broker, or an alarm nearer to its 1 GiB: the log would take it, since its real limit is 512 MiB.
- Each packet saved alone, without the queue: 4 workers saved some 280 a second that way in Stage 1.3. It would be a weak opponent, chosen to lose.
- Answering `202` before saving, without the queue: a receiver that dies loses what it confirmed.
- Kafka in place of RabbitMQ: refused in ADR 1.1.0002, and nothing here changes its reasons.

One real record, to look for repetition: the message in the queue is
`{"vehicle_id":"v000123","positions":[{"recorded_at":"2026-12-25T05:36:10.25Z","lat":-23.5,"lon":-46.6}],"received_at":"2026-12-25T05:36:10.31Z"}`.
It does not change in this Stage, and nothing in it is there twice.

## Out of scope (explicit)

- Ways to keep the history: done in Stage 1.3.
- Making the entry faster, whatever limits it: Stage 1.5.
- Devices that send again what was refused. The generator does not, in both versions; the count of refusals is the result.
- The last position at the edge of 50 ms: Stage 1.5.

## Acceptance criteria

- [x] The running broker says 64 MiB when asked, and `load/failures.sh` stops when it says another value than the file — task 2
- [x] A minute without the database at 10,000 a second, three times: no packet refused, none confirmed missing — tasks 2, 5
- [x] With and without the queue, in turns, three runs of each, with the same load and a full database: positions a second, answer to
      the device (half and 99% under), processor used, highest rate, and a minute without the database — tasks 3, 4, 5
- [x] Without the queue, `202` comes only after the database confirmed, and with the database away the answer is `503` in under 5 s —
      task 3
- [x] With `SAVE_DIRECTLY` off, which is the default, the receiver does what it did — task 3
- [x] The part that limits the entry is named with the number that shows it, or it is written that it was not found — task 5
- [x] The price of the queue is written: rate, answer and processor, with and without it — task 5
- [x] A difference smaller than the one between runs of the same case is called a tie — task 5
- [x] ADR 1.1.0002 no longer has "no queue" open — task 7

## Audit pre-flight

| Item | Answer |
|---|---|
| Isolation boundary | N/A: one owner of the data |
| Authorization | no new route; the ports stay on the loopback address |
| Contract | none changes. `SAVE_DIRECTLY` is a new environment variable, off by default |
| Persistence | the shape in the database and in the queue does not change. The limit of the log is read when the broker starts; the way back is the previous line |
| Throttle | without the queue, what waits is at most one group for each worker and the requests under way |

## Tasks

| # | What it does | Files | How to verify |
|---|---|---|---|
| 1 | The state no longer lists the old database, deleted on 2026-12-25; this plan enters | `docs/dev/state.md`, this file | `node tools/docs-check.mjs` |
| 2 | The line with effect, 64 MiB. `load/failures.sh` compares the file with what the broker says, and `load/measure.sh` no longer lets refusals pass | `deploy/rabbitmq.conf`, `load/failures.sh`, `load/measure.sh`, `vault/ingest/ingest.md` | with the old line the script fails; with the new one it passes a minute without the database |
| 3 | `SAVE_DIRECTLY` in the receiver | `cmd/receiver/direct.go`, its test, `cmd/receiver/main.go`, `compose.yaml` | tests seen failing first: `202` only after saving; database frozen, `503` in under 5 s and at once after that; it takes packets again when the database is back. Full suite |
| 4 | New parts of `load/measure.sh`: the two versions side by side, the fall without the queue, the highest rate | `load/measure.sh`, `load/no-disk.yaml`, `load/three-cores.yaml` | a short run of each part |
| 5 | The measurements, three times each | `docs/load/queue.md` | a control before each; the tables come from the files in `results/` |
| 6 | Audit, with a review by someone who did not write it | — | findings and what became of each |
| 7 | Documentation closing | below | `node tools/docs-check.mjs` |

The highest rate is what is accepted when 30,000 a second are asked for 15 s, one position per packet:

| Case | When | What it tells |
|---|---|---|
| as it is | always | the number to compare with, and how many of the 4 cores are in use |
| only the generator and the receiver, on the route that does nothing | always | whether the generator is the limit |
| 3 cores in place of 4 (`load/three-cores.yaml`) | always | whether it is the processor time of all of them together: then it falls by about a quarter |
| without the queue | always, it is part of the comparison | how much of the rate the queue takes |
| the database stopped, so that the queue only grows | only if cores are left over | whether the processor and the database hold the entry back |
| the log of the broker in memory (`load/no-disk.yaml`) | only if cores are left over | whether it is the disk |
| 32 channels to the broker in place of 8 | only if cores are left over | whether it is the talk between the receiver and the broker |

The processor used by each part is written down in all of them.

Task 5 keeps the computer busy for a little over an hour, in parts that can be stopped. Nothing else heavy can run beside it.

## Docs to touch

- `docs/load/queue.md` (new), and a line in `docs/load/results.md` and `docs/load/failures.md` that the refusals have a cause and a correction
- an ADR with the answer on the queue, and the erratum of ADR 1.1.0002; `docs/adr/INDEX.md`
- `docs/business-rules/10-receiving.md`, BR-REC-01 (`202` only after the queue holds the packet) and BR-REC-07 (`503` when it cannot
  be taken); `docs/business-rules/90-pending-decisions.md` §3 (what limits the entry)
- `docs/dev/lessons-learned.md`: a value in a configuration file was never read back from the program that uses it
- `README.md`, `docs/overview.md`, `vault/ingest/ingest.md`, `docs/roadmap/step-1.md`, `docs/dev/state.md`

## Risks and points of attention

- **The 64 MiB are backed by one run.** If any of the three refuses a packet, the Stage stops there and goes back to the cause.
- **The generator can make the version without the queue look good.** With its 2,048 connections all waiting, it stops sending and sends
  later. That is why the refusal is at once, and the runs are thrown out when the generator falls behind its rate with the
  database away.
- **Asking for far more than it can take may give less than the highest rate.** The case "as it is" is also run at 12,000, 14,000 and 16,000.
- **The computer goes to sleep by itself**, seen on 2026-12-25. It is kept awake during task 5.
- **The version without the queue may be faster at the target.** It is likely: it does less work. It is written as it comes out.

## Post-execution

**Task 2.** `load/failures.sh` was seen stopping twice: with the old line (134,217,728 bytes in the file, 536,870,912 in the running
broker), and with the new line before the broker was started again (67,108,864 in the file, 536,870,912 running). Started again,
the broker says 67,108,864, and a short run passed: 1,000 a second, the database away for 5 s, nothing refused, none missing. The
minute at 10,000 a second was not run: the computer was busy with a language model. `load/measure.sh` was seen letting refusals
pass before the change and failing on them after it, with a stand-in for Docker.

**Task 3.** Four tests of the direct way were seen failing before the code, with `503` in place of `202`. The one of the option
being off passed then, since it describes what there was, and was seen failing with the option on by default. Broken one line at
a time in a copy, the code made these fail: the answer before the save, nothing refused at the door, a reply that someone has to
wait for, and never taking packets again. Dropping the check of the group broke no test: none had more packets than groups being
saved, which is the case under load. A test with that case was added, and seen failing. Full suite and the gate by name passed.

- `[deviation]` Nothing moved out of the processor: it is a program, so `cmd/receiver/direct.go` uses the same packages (the
  grouping and the store) and writes the three numbers again, 4 groups, 500 packets and 50 ms.
- `[deviation]` A save is given 4.5 s, not 5: it ends before the time of the request, so the devices of a group that failed are
  answered by it, and those who come next are already refused.
- `[deviation]` In `compose.yaml` the addresses both programs use moved to the top, so that `SAVE_DIRECTLY` reaches the receiver only.
- `[finding]` About 100 lines of production code, above the 70 aimed at: waiting for its own group, and trying again after a
  failure, are most of them.
- `[finding]` With the database away, the first packets still wait up to 4.5 s, until the first save fails. The generator holds
  load back in that time, which task 5 has to take into account.

**Task 4.** Every part ran once, short and light, on the full database, with its files in `results/short/`, and left the containers
as they were. These are not measurements: a language model was running. Also seen: an interrupted part putting the containers
back; the guard of the queue stopping with a message waiting; a fall being thrown out, with a stand-in for Docker.

- `[deviation]` `load/failures.sh` changed too, since the fall without the queue is its `mongo-stop`: there, refusals pass, and a
  line says how many packets were answered while the database was away, of how many were due.
- `[deviation]` "The generator falls behind" is judged over the whole absence: less than 95% of what was due, answered in it. Judged
  at each moment, every run without the queue would be thrown out, since the first packets wait until the first save fails.
- `[deviation]` `compose.yaml` gives the receiver `PUBLISH_CHANNELS`, for the case with 32 channels.
- `[deviation]` `load/no-disk.yaml` moves all the data of the broker to memory, and not the log alone: the broker starts empty, and the
  volume is not written.
- `[finding]` A memory mount in the place of the volume was silently not given: Compose keeps the volume the image declares when it
  makes the container again. The first short run of `ceiling-disk` measured the usual broker and said nothing. The data directory
  is moved in its place, and the part stops when the broker does not say that it writes in memory.
- `[finding]` The count of answers first left the refusals out, whose name has a space. A run on the real receiver showed it.

**The scripts, corrected before the long runs.** A review found these. Each was seen with stand-ins for Docker and curl, failing
on the scripts of `d589b34` and right after the change. The containers were run again at the start of task 5.

- `[finding]` Refused packets passed in `target`, `queue`, `direct` and `batches`. Now only `direct-fall`, `ceiling` and batches of 1
  may have them.
- `[finding]` A processor reading that failed was added as if complete, or as 0.00. Now there is no total, and the part fails.
- `[finding]` The cases did not start alike. Each `queue`, `direct` and `ceiling` now has its containers made again, one control in
  its own configuration, which is the warm-up, and 20 s of pause. With 3 cores a low control only says so.
- `[finding]` No result said which database was measured. Each begins with the project and the positions stored.
- `[finding]` An interrupted fall left the database stopped, and batches left their size. Both are put back.
- `[finding]` A failed `docker compose up` ended the script without a word.
- `[finding]` The 95% of a fall counted from after the database had stopped. It counts from before.
- `[finding]` Only the falls read the limit of the broker's log back. `load/measure.sh` does too, by the same lines, in
  `load/common.sh`.
- `[finding]` The test of the time of a `503` allowed 6 s, and the criterion says under 5. It is 5.
- `[finding]` No test closed the connections of the database with the receiver running, which is what stopping it does. One does.

**Task 5.** A light run of the parts passed on real containers first. Then all that the plan lists as "always", three times each, on
2026-12-29; the cases that depended on cores being left over were not run, since none was. The queue refused nothing in its three
falls, and it holds the target, so neither condition for giving the question back to the owner was met.

- `[finding]` The falls with the queue refused nothing and two of the three answered very late, up to 42 s. The scripts do not look at it, and
  the plan had no criterion for it. The measurements stopped there until the reason was looked for: the disk, which at
  times takes 20 times longer to confirm. Why the disk does it was not found, nor whether the 64 MiB make it more frequent.
- `[decision]` Each `queue`, `direct` and `ceiling` now says how long the disk took to confirm (`d035e66`). The rule, set before those runs: above
  10 ms on average a run is repeated, and both are shown. One passed it, `ceiling-calibrate-3` with 11.1 ms, and was not repeated: that
  case saves nothing, and accepted what the other two did. The falls came before that and do not have it.
- `[decision]` `direct-fall-1` had the tests of another project beside it for 39 s. It was given up before its result was read, and
  `direct-fall-4` took its place.
- `[finding]` A guess that did not hold: 256 messages at a time are allowed on the way to the queue, 32 for each of 8 channels, and that
  seemed to be what a slow disk multiplies. With 32 channels nothing changed. The channels stay at 8.
- `[finding]` The first two probes of the disk wrote zeros, and part of them did not reach it. It was done again with random data.
- `[finding]` The plan expected a core less to take about a quarter of the rate. It took 16%.
- `[finding]` A part interrupted while its containers were being made again did not put them back: it said so, and they were started by hand. Nothing
  was lost. It happened once, and the script was left as it is.

**Task 6.** The review read what changed since the first one, and the page of the results against the files of the runs. The cells of the
tables were right. Corrected after it, in the page and in the scripts:

- `[finding]` The page said that the 64 MiB were not the reason for the late answers. The runs do not show that, only that they are not alone.
- `[finding]` The page did not say what got worse: the answers of that minute were quicker before the change, and one run took in 8,967 a second.
- `[finding]` A run that did not keep up with its rate passed, and so did one without a reading of the disk. Neither does now.
- `[finding]` Five stretches with refusals had to be left out of the table of the disk, and only three were.
- Left as they are: the route that does nothing is not checked by the script, and its three runs were read by hand; the test of the closed
  connections does not have a save under way when they close, which another test has with a frozen database.
