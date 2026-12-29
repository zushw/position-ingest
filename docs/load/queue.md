# With and without the queue, and what limits the entry

Measured on 2026-12-29 with `sh load/measure.sh`, Go code of commit `a1cf406`. Every confirmed position is looked up in the
database, one by one, and none was missing in any run of this page.

**The computer:** Intel i5-12450HX (12 logical cores), 32 GB, one NVMe disk 89% full, Windows 11; Docker with 4 cores and 4 GB. The
load generator runs inside the same Docker and takes its share. Simulated data: 50,000 vehicles, each with a past, one position
per packet, so positions and packets are the same number here. 2,048 connections. 85 million positions stored at the start of the
first run, 124 million at the end of the last.

**The version without the queue** is the receiver with `SAVE_DIRECTLY=true`. It saves in groups with the numbers of the processor, 4 groups,
500 packets and 50 ms, and answers `202` only after the database confirmed. It exists to be measured.

## The answer

- **The queue stays, because of the goal**: to refuse nothing in a minute without the database. That the version without it refuses then was
  known before measuring, since it has nowhere to keep the packets. What was measured is the price.
- **Its price** is about one core at 10,000 a second, twice as many confirmations asked of the disk, and a highest rate of some 19,000 a second instead of about 29,000, or more.
- **What limits the entry is the processor**, the four cores together, and not one part of the system.
- **With the queue, the answers can be very late during a minute without the database and after it**, up to 42 s. The disk of this
  computer is slow then. Why it gets slow is not known, nor whether the new limit of the broker's log makes it more frequent.

## A normal day: 10,000 a second for two minutes

In turns, three runs of each. Each cell has the lowest and the highest of the three.

| | With the queue | Without it | |
|---|---|---|---|
| Accepted a second | 9,997 to 9,998 | 9,991 to 9,994 | 0.05% apart: both keep up |
| Refused | 0 | 0 | |
| Answer to the device, half under | 24 to 40 ms | 64 to 66 ms | |
| Answer to the device, 99% under | 218 to 272 ms | 126 to 260 ms | a tie: they overlap |
| Processor, with the generator | 2.6 to 2.9 cores | 1.5 to 2.0 cores | about one core |
| The disk takes to confirm | 2.2 to 2.7 ms | 2.3 to 2.6 ms | a tie |
| How often it is asked to, a second | 299 to 360 | 141 to 170 | twice as often |

- The time of the disk is the one of its flush, in the middle half of the run, from Linux inside Docker.
- Without the queue half of the answers take longer because a packet waits up to 50 ms for its group to close, and then for the save. With
  it, the broker answers before any grouping.
- The version without the queue turns each packet into JSON and back once more than it needs to, by the way it was fitted in. That is
  some 0.04 of a core, reckoned and not measured.

## A minute without the database, at 10,000 a second

The database is stopped after 10 s, and the load goes on for some 2 minutes after it is back: 2,050,000 packets in 3 min 25 s. The runs were
in turns, with the queue first, but for the last without it, which came after the third.

| | With the queue, runs 1, 2, 3 | Without it, runs 2, 3, 4 |
|---|---|---|
| Away | 73, 72, 71 s | 71, 71, 71 s |
| Refused with `503` | **0, 0, 0** | 730,772 · 692,035 · 704,242 |
| For how long | — | 73, 65, 70 s |
| Accepted a second, over the whole load | 9,760 · 9,995 · **8,967** | — |
| Confirmed and missing | 0, 0, 0 | 0, 0, 0 |
| Longest queue | 717,685 · 717,685 · 724,967 | — |
| Answer to the device, 99% under | 7.2 · 1.1 · **41.7 s** | 0.16 · 0.15 · 0.13 s |
| Longest answer | 7.7 · 1.5 · **42.1 s** | 0.4 · 0.4 · 0.2 s |
| Left to save when the load ended | 23, 26, 32 s | 0.4 s |
| Memory of the broker when the database came back | 438, 374, 422 MiB | — |

- **Before this Stage the same minute refused 30,034 to 40,059 packets** ([`results.md`](results.md)), **and what it accepted was quicker**: 99% under
  0.2 to 0.5 s, the longest 3 to 4 s, and the queue empty with the load still on. The refusals are gone, and in two runs of three the
  answers got worse. The broker kept up to 512 MiB of its log in memory,
  because the line that was meant to set 128 had a name it no longer reads, and reached its alarm. Now it is 64 MiB,
  and the scripts ask the running broker for the value.
- **An answer is timed from the moment the packet was due.** No request waited for more than 5 s, or it would have been a `503`: the
  42 s are packets that waited for one of the 2,048 connections, all of them busy. What 50,000 devices with a connection each would
  see was not measured.
- Without the queue the times are of the packets that were accepted. The refusal comes at once, after the first save fails.
- Run 1 without the queue is left out. The tests of another project ran for 39 s in the middle of it; that was decided before its result
  was read, and a fourth run took its place. It had given 735,211 refusals in 73 s, like the others. During run 1 with the queue and
  run 4 without it other short programs ran, for some seconds.

## Why the answers were late

The broker answers after the disk confirms. In the slow stretches the disk went from about 1 ms to 8 ms or more, for a minute or so,
and to more than 20 ms in part of it, up to some 40 s, and the broker could not get 10,000 a second through:

| In stretches of five seconds, over two runs, the disk confirms in | Stretches | Answered a second |
|---|---|---|
| less than 5 ms | 48 | 9,900 on average, 4,200 to 21,900: the start and the end of a load are here |
| 5 to 15 ms | 19 | 10,300 on average, 7,700 to 14,600 |
| 15 to 20 ms | 4 | 8,500 on average, 7,000 to 9,900 |
| 20 ms or more | 8 | **4,700 on average, 2,900 to 5,900** |

The five stretches in which the broker was refusing are left out, since a refusal does not wait for the disk. With them the last row would not
show anything. The run without a single refusal shows the same by itself: 5,000 to 5,900 in its three stretches of 20 ms or more. The
three runs of the table of the minute without the database have no such reading, so for the 42 s the disk is inferred.

What was tried, on the same day:

| Question | What was seen |
|---|---|
| Is it the 64 MiB? | **Not they alone, and it is not known if they make it more frequent.** In turns with the old 512 MiB, both had slow stretches: longest answers of 32.9, 0.4 and 7.8 s with 64, and of 0.5 and 19.9 s with 512. Counting every run there is, an answer took more than 5 s in 4 of 7 with 64, and in 1 of 6 with 512: too few to tell. With 512 it refused in all 6, up to 414,922 packets; with 64, in none of the 7 |
| Is it the processor, or another program? | Not the processor: about half of the four cores or more were idle in the slow stretches. No other program was seen to do it: the browser moved up to 28 MB a second in part of them, and as much in quick ones, and one slow stretch began without it |
| Does a slow disk alone make the answers late? | Yes, though not by as much. With the disk of the broker held at 70 writes a second, 10,000 a second for 15 s became 7,553 and 7,765, and half of the answers took over 2 s |
| Would more channels to the broker help? | No: 7,102 and 7,599 with 32, against those two with 8. A tie |
| Does the disk get slow without this system? | Not seen, in seven minutes of 10 MB a second written by a small program. Writing to new files, as the broker does, took about twice as long as writing over the same room, 4.0 ms against 1.7 and 2.3, with some seconds near 11. That is far from what was seen with the broker. In ten minutes more, of zeros, there were three moments of about a second, 2.5 minutes apart, with 33 ms seen from Windows and under 5 ms from inside Docker |

**So the late answers come from the disk, and why this disk gets slow for a minute is not known.** Without the queue it was not seen
in four runs, which says little: nothing is written while the database is away then, and that is when the slow stretches began. The same
broker with the same 64 MiB, in the night of 2026-12-25, answered everything in under 0.5 s, in one run. Two more pairs were begun and
stopped before they had a result.

## The highest rate

What is accepted when 30,000 a second are asked for 15 s, three rounds of all the cases.

| Case | Accepted a second | Processor used, all of Docker |
|---|---|---|
| as it is | 18,426 · 19,515 · 18,701 | **3.9 of 4 cores**, in the three |
| 3 cores in place of 4 | 15,674 · 16,154 · 15,750 | 3.1 to 3.2; the containers, 2.8 to 2.9 of their 3 |
| only the generator and the receiver, on a route that does nothing | 29,982 · 29,986 · 29,983 | 1.5 to 1.6 |
| without the queue | 29,712 · 29,051 · 28,838 | 3.5 to 3.6 |

- **It is the processor.** Nothing is left over at the limit, and with a core less the rate falls by 16%. The generator can send what
  was asked, and the disk was quick, 1.2 to 1.9 ms wherever something was saved.
- **No part stands out.** At the limit the receiver uses 1.0 core, the database 0.8, the generator 0.7, the broker 0.7 and the processor of
  positions 0.5. A computer without the generator would have that share for the system; how much more it would take was not measured.
- **A core less takes 16% and not a quarter**: Linux itself still had the fourth core, and each position cost some 10% less
  processor. Why it did was not looked for.
- **Without the queue the limit may not have been reached**: it took 96% or more of what was asked. It is about 29,000, or more.
- **The highest rate used to be given as near 14,000.** That came from one run of 10 s of Stage 1.1, which asked for 15,000 and got 13,862, with
  other code and heavier health checks. It was not taken again in those conditions, so what made the difference is not known.
- The cases with the database stopped, the broker in memory and 32 channels were to be run only if cores were left over. None was.

Asking for less than the limit, the answers are quick:

| Asked | Accepted a second | Half under | 99% under |
|---|---|---|---|
| 12,000 | 11,960 to 11,981 | 17 to 20 ms | 292 to 315 ms |
| 14,000 | 13,974 to 13,984 | 24 to 26 ms | 325 to 365 ms |
| 16,000 | 15,942 to 15,977 | 28 to 44 ms | 345 to 412 ms |

15 seconds show what gets in, and not that it can go on for an hour. Asked for 30,000, half of the answers take over 4 s: that is a queue of
packets in the generator, and not a rate to work at.

## Again

```bash
sh load/measure.sh fall-1 direct-fall-1          # some 9 minutes; and -2, -3
sh load/measure.sh queue-1 direct-1              # some 6 minutes
sh load/measure.sh ceiling-asis-1 ceiling-16000-1 ceiling-calibrate-1 ceiling-cores-1 ceiling-direct-1
```
