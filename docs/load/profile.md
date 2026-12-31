# One improvement, found with the profile

Measured on 2026-12-30: "before" is commit `4a355ba`, "after" is `3ad35f7`, which differ only in how the history is saved. Every
confirmed position is looked up in the database, one by one, and none was missing in any run of this page.

**The computer:** Intel i5-12450HX (12 logical cores), 32 GB, one NVMe disk, Windows 11; Docker with 4 cores and 4 GB, the load
generator included. Simulated data: 50,000 vehicles, one position per packet, 2,048 connections. 135 million positions stored at the start
of the first run, 209 million at the start of the last.

## The answer

- **The processor of positions threw away 10 KB of memory for each position, and half of it was a step nobody needs.** It is gone.
- **It uses 22% less processor for the same work**: 0.24 to 0.25 of a core at 10,000 a second, where it used 0.31 to 0.34.
- **The system as a whole does not get faster in a way these runs can show.** It is some 3% of the four cores, and the highest rate is a tie.

## What the profile showed

At the highest rate, before the change:

| Program | Cores | Where its time goes |
|---|---|---|
| receiver | 1.01 | 36% system calls, nearly all to read and write the network. JSON 7%, cleaning memory 6% |
| processor of positions | 0.43 | **31% cleaning memory**. JSON 12% |

Go cleans when the memory in use has grown by as much again, and does not wait for less than 4 MiB
([guide to the garbage collector](https://go.dev/doc/gc-guide)). This program keeps only what is on its way to the database, some 4 MB, and
that is right. What was not right is how much it threw away, 13.9 GB in 1.42 million positions:

| Where | Of what was thrown away |
|---|---|
| the driver of MongoDB, reading back the identity of each record it had just written | **48%** |
| the last position of each vehicle | 23% |
| the messages of the broker | 14% |
| turning the records of the history into BSON, and the rest | 15% |

`InsertMany` returns the identities of what it saved. To do that, the driver reads each record back, and asks for a buffer of 4 KB for some 40
bytes. Here the identity is made of the vehicle and the time, so it was known from the start, and what came back was dropped. The driver has
[the same diagnosis and a correction](https://github.com/mongodb/mongo-go-driver/pull/2765), open when this was written, for another
of its functions.

## What changed

The batch goes as one `insert` command, which does not go through that step (`insert` in `internal/store/store.go`). A command does not take from the
client the request for the disk, so it is in the command, and a test fails without it.

## Before and after

In turns. A run counts here when the other programs of Windows used less than one core on average; the rest are below. The first run after the start was thrown
away, as planned.

10,000 a second for two minutes, four runs of each:

| | Before | After | |
|---|---|---|---|
| Thrown away per position | 10.3 KB | **4.8 KB** | the same in every run |
| Processor time of the processor of positions, cores | 0.34 · 0.31 · 0.31 · 0.31 | **0.25 · 0.25 · 0.24 · 0.24** | 22% less |
| Times it cleaned its memory, in 1.3 million positions | 6,407 to 7,234 | 4,448 to 4,695 | a third less |
| Its memory, at most | 19 to 20 MiB | 16 to 18 MiB | |
| Processor time of everything, cores | 2.60 to 2.74 | 2.59 to 2.65 | a tie |
| Accepted a second | 9,981 to 9,997 | 9,996 to 9,998 | a tie |
| Answer to the device, 99% under | 200 to 349 ms | 176 to 249 ms | a tie |
| From arrival to disk, 99% under | 0.41 to 0.65 s | 0.41 to 0.52 s | a tie |
| The disk is asked to confirm, a second | 357 to 391 | 360 to 421 | a tie |

The highest rate, 30,000 a second asked for 15 s:

| | Before, three runs | After, four runs | |
|---|---|---|---|
| Accepted a second | 18,443 · 19,299 · 18,455 | 18,737 · 19,154 · 19,937 · 18,903 | a tie: they overlap |
| Processor time of the processor of positions, cores | 0.45 to 0.46 | 0.33 to 0.35 | |

## The last position of a vehicle

Asked 10 times a second during two minutes of 10,000 positions a second. 99% under, in every run there is:

| Beside it | Before | After |
|---|---|---|
| nothing heavy | 27 · 36 · 26 ms | 38 · 29 ms |
| nothing heavy, and the disk slow for half a minute | — | 98 ms |
| other programs, one core or more | 182 · 212 ms | 165 · 161 ms |
| not recorded | 93 ms | 150 ms |

- **The change makes no difference to it.** What does is the computer: within the 50 ms wanted when it is free, and three times that or more when other programs
  take a core or two. That is what one expects if the slow ones wait for a core, which was only suspected before.
- The runs of ten minutes gave 46, 46 and 53 ms ([`results.md`](results.md)). These are of two minutes, and do not replace them.

## Losing nothing, and the slow disk

With the change:

| | Refused | Confirmed and missing | Answer to the device, 99% under | Queue empty again after |
|---|---|---|---|---|
| a minute without the database, at 10,000 a second, first run | 0 | 0 of 2,050,000 | **25.5 s** | 102 s |
| the same, second run | 0 | 0 of 2,050,000 | 0.22 s | 64 s |
| the database killed while it writes, three times | 0, 0, 0 | 0, 0, 0 of 290,000 | 0.14 · 0.23 · 0.39 s | |
| each part taken away once, at 5,000 a second | as in [`failures.md`](failures.md) | 0 in all seven | | |

**The first of the two minutes does not count as a good run**, and the script said so: with answers that late the generator had no free connection, and only 82% of what
was due had been answered while the database was away. In Stage 1.4 the queue took from 149 to 180 s to be empty again after the database was back.

The kills are too few to show a rare loss. What shows that the history waits for the disk is a test that counts: taken out of the command, 14,587
saves were confirmed by 9 syncs.

**The very late answers are still there.** Three loads at 10,000 a second had them, within 22 minutes of the same night: that minute without the database, and two normal
ones, with 99% of the answers under 12.6 and 3.7 s. In the first of the normal ones the disk took more than a second to confirm once, and the entry fell to 4,157 a second with
CPU to spare. It is what [`queue.md`](queue.md) describes, seen before this change, and [the disk does it without this system, when it is written to in the same way](queue.md#the-disk-and-this-way-of-writing).

**All three were with the version after**, so it was asked whether the change brings them:

| 10,000 a second, in turns | Before | After |
|---|---|---|
| Written by the database, per position, two runs | 195 · 229 bytes | 200 · 197 bytes |
| Written by the broker, per position, two runs | 494 · 500 bytes | 495 · 503 bytes |
| 12 loads of 30 s: 99% of the answers under | 115 to 219 ms | 130 to 197 ms |
| 8 loads of 2 minutes: 99% of the answers under | 138 to 183 ms | 150 to 365 ms |
| Syncs of the disk in each of those 8 | 43,053 to 49,087 | 46,389 to 50,332 |

**No link was found.** The disk gets slow with nothing of this project running, which is enough to explain the three; that the change makes it more frequent cannot be ruled out by counting. What reaches the disk is the same, and none of those 40 loads was slow. Of the normal loads with the computer free, counted
all together, 2 in 30 were late after and 0 in 29 before, which is no difference to rely on. In the runs of the bytes the version after made fewer and larger writes, 0.011
a position against 0.015; those were also the slow ones, and in the 40 loads, with none slow, the syncs are as many. What else ran on Windows was not recorded during the kills, the
bytes, the second minute and the 12 short loads.

## Ten minutes with the final code

Once, with 209 million positions stored: 6,000,000 accepted of 6,000,000, none missing, 99% of the answers under 228 ms and 99% on the disk within 0.52 s. The last position
of a vehicle came within **32 ms** and an hour of it within 315 ms, 99%. The processor of positions took at most 30 MiB and the receiver 129.

## The runs beside other programs

For part of the night a program that is not of this system, and the antivirus with it, took from one to almost three cores of the computer, and Windows ran the processor
slower. Those runs were made again and are not hidden: with that beside it the highest rate went down to 12,952 before and 14,150 after, one
control run got 8,203 of 10,000 and stopped the part, and the processor of positions used 0.40 of a core before and 0.31 after. The first run of each was made
without a record of what else was running: 14,459 and 13,036 a second, and 0.34 and 0.28 of a core. In every pair the version after used less. One more run of the
version before was made to look for the reason, alone and out of the turns, and gave 17,113 a second.

## What was tried and left out

10,000 a second for 16 s, three runs of each, before the change was chosen:

| | Thrown away per position | Processor of positions, cores |
|---|---|---|
| as it was | 10.4 KB | 0.38 · 0.32 · 0.31 |
| the history as one command | 4.9 KB | 0.26 · 0.27 · 0.27 |
| cleaning less often (`GOGC` of 400), and nothing else | 10.0 KB | 0.23 · 0.22 · 0.25 |
| the last positions as one command too | 3.7 KB | 0.24 · 0.25 · 0.27 |

**Cleaning less often takes a little more away than the correction, and was not chosen**: it leaves the useless work in place and makes it cost less. On
top of the correction it would give some 0.06 of a core, 2% of the whole, for more memory.

At the highest rate cleaning less often was tried once with each value: 15,469 a second as it was, 17,758 with 400 and 18,340 with 1,000. The disk was slower in the first of
them, and one run of each says nothing where the same version varies by more.

Joining the writes of the receiver to the broker, 10% of its time, made no difference beyond the variation in one run of each.

## Again

```bash
docker compose up -d --build --wait
docker compose run --rm loadgen -rate 10000 -duration 60s &
go tool pprof -top "http://127.0.0.1:8091/debug/pprof/profile?seconds=20"                   # its time
go tool pprof -top -sample_index=alloc_space "http://127.0.0.1:8091/debug/pprof/allocs"    # what it throws away
sh load/measure.sh queue-1 ceiling-asis-1 target-1                                          # with a full database
```
