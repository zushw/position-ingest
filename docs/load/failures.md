# What happens when a part goes away

Measured on 2026-12-23 with `sh load/failures.sh`, commit `81a6b50`. Every confirmed position is looked up in the database, one by
one.

**The computer:** Intel i5-12450HX (12 logical cores), 32 GB, Windows 11; Docker with 4 cores and 4 GB. The load generator
runs inside the same Docker and takes its share. The database held about 24 million positions at the start and 31 million at
the end. One position per packet, 50,000 vehicles, 2,048 connections, simulated data.

**How to read it:** each set of runs starts with a control in which nothing goes away, and is thrown out when the control
delivers less than 95% of the rate. "Away" is from the command that takes the part away until it takes connections again.
"Caught up" is when less than a second of load was waiting, for good, with the load still on.

## 5,000 positions a second

| Part | Away | Refused with `503` | No answer | Longest queue | Caught up after | Confirmed and missing |
|---|---|---|---|---|---|---|
| MongoDB stopped | 68 s | 0 | 0 | 336,481 | 29 s | **0** of 1,025,000 |
| MongoDB frozen | 65 s | 0 | 0 | 315,087 | 51 s | **0** of 1,025,000 |
| MongoDB killed, five times | 12 to 25 s | 2,048 in one of them | 0 | 97,047 | 3 s and 5 s; three runs ended before | **0** of 722,952 |
| RabbitMQ stopped | 79 s | 382,670 | 0 | 17,676 | 13 s | **0** of 342,330 |
| RabbitMQ killed | 16 s | 76,715 | 0 | 5,832 | 2 s | **0** of 68,285 |
| Processor killed | 9 s | 0 | 0 | 34,632 | 5 s | **0** of 145,000 |
| Receiver killed | 7 s | 0 | 1,181 | 17,407 | 10 s | **0** of 143,819 |

Nothing was set aside in any of them.

- **With the database away the devices notice nothing.** The queue takes everything, and empties when the database is back.
- **With the broker away every device is told to try later**, and packets were taken again as soon as it took connections.
- **Only the death of the receiver leaves requests without an answer**: there is nobody to give one. A device sends again
  what was not confirmed.
- **The 2,048 refusals are one for each connection.** The computer stood still for some five seconds, and the receiver says
  "try later" when the broker does not confirm in five. Two things show it: the recovery of MongoDB, under way at that
  moment, advanced at 38,000 operations a second instead of 47,000 to 94,000; and stopping the broker for a little over five
  seconds on purpose gives exactly 2,048 refusals. What made the computer stand still is not known. It was not
  the clock, which did not jump in that run, nor another load, since none was running; and it did not happen in five more
  kills. Every run now records the longest pause of the machine and of the disk.
- **The database took longer to come back at each kill** because it always started from the same point. It writes a complete
  picture of itself every 60 s, and the kills were 37 s apart: it had 106,000 operations to do again, then 253,000, 399,000,
  541,000 and 685,000.

## 10,000 positions a second

| Part | Away | Refused with `503` | No answer | Longest queue | Caught up after | Confirmed and missing |
|---|---|---|---|---|---|---|
| MongoDB stopped | 70 s | 204,523 | 0 | 773,112 | **not with the load on**; 58 s after it ended | **0** of 1,845,477 |

**At this rate the system does not recover from a minute without the database while the load goes on.** The queue was still
growing two minutes after the return, and the broker reached its memory limit twice, which is most of the refusals. Nothing
was lost, and one device in ten was told to try later.

An earlier version caught up in 78 s, and it was not better: MongoDB was confirming before the disk had the write
([`durability.md`](durability.md)). What is left to know is how much of the limit is the disk and how much the size of the
database. That is for Stages 1.3 and 1.4.

## The queue full

MongoDB stopped for 229 s at 5,000 a second, until the queue held its million messages.

- It stopped at 1,000,141 messages, and 96,896 packets were refused with `503`. None was left without an answer.
- Of the 1,053,104 positions confirmed, **none is missing**.
- The million was saved a little over a minute after the return.
- The first 5 s of the refusals were the memory limit of the broker, and not yet the limit of the queue.

## What the runs found

- **A real loss.** One kill of the database in five lost 48 confirmed positions. See [`durability.md`](durability.md).
- **A limit of 3 s dropped good connections** to a broker that was only busy, and 48,000 packets of a million were refused or
  got no answer. Another load was running on the computer during that run, which made the broker slower; the defect was
  ours, and a test repeats it without any load. The receiver now looks for signs of life instead.
- **The broker went over its memory** while it emptied 345,000 messages. It has 1 GiB now, instead of 768 MiB.
- **The computer matters as much as the design.** With another project busy beside it, the same runs refused up to 11,000
  packets. The tables are from quiet runs.

## What this does not prove

- **A power cut.** `kill -9` ends a program, and the system still writes what it had been given. There is one copy of each
  part, so a lost disk is lost data.
- **That devices send again.** The generator counts what was refused and does not repeat it.
- **Speed.** The runs last a few minutes. Holding a rate for ten minutes is Stage 1.3.
