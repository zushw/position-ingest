# One improvement, found with the profile

Measured on 2026-12-30: "before" is commit `4a355ba`, "after" is `3ad35f7`, which differ only in how the history is saved. Every
confirmed position is looked up in the database, one by one, and none was missing in any run of this page.

**The computer:** Intel i5-12450HX (12 logical cores), 32 GB, one NVMe disk, Windows 11; Docker with 4 cores and 4 GB, the load
generator included. Simulated data: 50,000 vehicles, one position per packet, 2,048 connections. 135 million positions stored at the start
of the first run, 173 million at the end of the last.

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

In turns. A run counts here when the other programs of Windows used less than one core on average; the rest are below.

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

With the change, at 10,000 a second:

| | Refused | Confirmed and missing | Answer to the device, 99% under |
|---|---|---|---|
| a minute without the database, twice | 0, 0 | 0, 0 of 2,050,000 | **25.5 s** · 0.22 s |
| the database killed while it writes, three times | 0, 0, 0 | 0, 0, 0 of 290,000 | 0.14 · 0.23 · 0.39 s |

Three kills are too few to show a rare loss. What shows that the history waits for the disk is a test that counts: taken out of the command, 14,483
saves were confirmed by 9 syncs.

**The very late answers are still there.** It was one of the two minutes without the database, and one of the runs with reads on a normal day, with 12.6 s: the
disk took more than a second to confirm once, and the entry fell to 4,157 a second with processor to spare. It is what [`queue.md`](queue.md) describes, seen
before this change, and why the disk does it is still not known.

**All of those of this night, with the computer free, were with the version after**, so it was asked whether the change brings them:

| | Before | After |
|---|---|---|
| Written by the database, per position, two runs | 195 · 229 bytes | 200 · 197 bytes |
| Written by the broker, per position, two runs | 494 · 500 bytes | 495 · 503 bytes |
| 30 s of load, 12 of each in turns: answers over 1 s | none | none |
| the same: 99% of the answers under | 115 to 219 ms | 130 to 197 ms |

Nothing says that it does. The disk was not slow once in those 24, so they do not say how often it happens either.

## The runs beside other programs

For part of the night a program that is not of this system, and the antivirus with it, took from one to almost three cores of the computer, and Windows ran the processor
slower. Those runs were made again and are not hidden: with that beside it the highest rate went down to 12,952 before and 14,150 after, one
control run got 8,203 of 10,000 and stopped the part, and the processor of positions used 0.40 of a core before and 0.31 after. The first run of each was made
without a record of what else was running: 14,459 and 13,036 a second, and 0.34 and 0.28 of a core. In every pair the version after used less.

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

Joining the writes of the receiver to the broker, 10% of its time, made no difference beyond the variation in one run of each.

## Again

```bash
docker compose up -d --build
docker compose run --rm loadgen -rate 10000 -duration 60s &
go tool pprof -top "http://127.0.0.1:8091/debug/pprof/profile?seconds=20"                   # its time
go tool pprof -top -sample_index=alloc_space "http://127.0.0.1:8091/debug/pprof/allocs"    # what it throws away
sh load/measure.sh queue-1 ceiling-asis-1 target-1                                          # with a full database
```
