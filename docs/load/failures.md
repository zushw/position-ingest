# What happens when a part goes away

Measured with `sh load/failures.sh`: what happens to MongoDB on 2026-12-24, commit `c7f561b`, and the rest on 2026-12-23, commit
`81a6b50`, when the database was a replica set of one. Every confirmed position is looked up in the database, one by one.

**The computer:** Intel i5-12450HX (12 logical cores), 32 GB, Windows 11; Docker with 4 cores and 4 GB. The load generator
runs inside the same Docker and takes its share. The database held about 24 million positions at the start of the
first day and 35 million at the end of the second. One position per packet, 50,000 vehicles, 2,048 connections, simulated data.

**This is the easy case.** The vehicles were invented in each run, and the history had another order. The same minute without the
database, with vehicles that have a past, is in [`results.md`](results.md), measured three times.

**How to read it:** each set of runs starts with a control in which nothing goes away, and is thrown out when the control
delivers less than 95% of the rate. "Away" is from the command that takes the part away until it takes connections again.
"Caught up" is when less than a second of load was waiting, for good, with the load still on.

## 5,000 positions a second

| Part | Away | Refused with `503` | No answer | Longest queue | Caught up after | Confirmed and missing |
|---|---|---|---|---|---|---|
| MongoDB stopped | 66 s | 0 | 0 | 324,755 | 20 s | **0** of 1,025,000 |
| MongoDB frozen | 65 s | 0 | 0 | 315,590 | 21 s | **0** of 1,025,000 |
| MongoDB killed, three times | 10 to 13 s | 0 | 0 | 49,474 | 2 s | **0** of 435,000 |
| RabbitMQ stopped | 79 s | 382,670 | 0 | 17,676 | 13 s | **0** of 342,330 |
| RabbitMQ killed | 16 s | 76,715 | 0 | 5,832 | 2 s | **0** of 68,285 |
| Processor killed | 9 s | 0 | 0 | 34,632 | 5 s | **0** of 145,000 |
| Receiver killed | 7 s | 0 | 1,181 | 17,407 | 10 s | **0** of 143,819 |

Nothing was set aside in any of them.

- **With the database away the devices notice nothing.** The queue takes everything, and empties when the database is back.
- **With the broker away every device is told to try later**, and packets were taken again as soon as it took connections.
- **Only the death of the receiver leaves requests without an answer**: there is nobody to give one. A device sends again
  what was not confirmed.
- **One earlier kill gave 2,048 refusals, one for each connection.** The computer stood still for some five seconds, and the receiver says
  "try later" when the broker does not confirm in five. Two things show it: the recovery of MongoDB, under way at that
  moment, advanced at 38,000 operations a second instead of 47,000 to 94,000; and stopping the broker for a little over five
  seconds on purpose gives exactly 2,048 refusals. What made the computer stand still is not known. It was not
  the clock, which did not jump in that run, nor another load, since none was running; and it did not happen in five more
  kills. Every run now records the longest pause of the machine and of the disk.
- **In five earlier kills, with the replica set, the database took longer to come back each time**, because it always started from the same point. It writes a complete
  picture of itself every 60 s, and the kills were 37 s apart: it had 106,000 operations to do again, then 253,000, 399,000,
  541,000 and 685,000.

## 10,000 positions a second

| Part | Away | Refused with `503` | No answer | Longest queue | Caught up after | Confirmed and missing |
|---|---|---|---|---|---|---|
| MongoDB stopped | 66 s | 64,989 | 0 | 648,632 | 87 s | **0** of 1,985,011 |

**The system recovers from a minute without the database while the load goes on.** The refusals lasted 6 s, from the moment
the broker reached its memory limit until it was below it again, by its own log. Those devices were told to try later.

This is one run. With the database in a replica set, the day before, the queue was still growing two minutes after the
return. With a full database it was measured in Stage 1.3. **The refusals had a cause of ours, corrected in Stage 1.4**: a line
of the broker's configuration without effect. The same minute now refuses nothing ([`queue.md`](queue.md)). An absence longer than the
queue holds was measured at 5,000 a second only, below.

## Two or more at the same moment

Measured on 2026-12-31, commit `3a80a7f`: killed together with `docker kill -s KILL`, 1 to 9 s into a load of 3,000 positions a second, and started again 1 or
2 s later. An almost empty database.

| Killed together | Rounds | Confirmed and missing |
|---|---|---|
| MongoDB and RabbitMQ | 5 | **0** of some 27,000 each |
| RabbitMQ and the processor | 5 | **0** |
| MongoDB and the processor | 5 | **0** of 54,000 each: nothing refused |
| receiver and RabbitMQ | 5 | **0** |
| all four | 20 | **0** of some 25,000 each, once everything was saved |

Two of the last twenty first said that 4 and 16 positions were missing. The second was looked at again: 2 s later none was, and they had been in the queue. The generator
stopped waiting when the database had as many positions as were confirmed, and some of those were saved without their answers arriving. The first had the
same signs and could not be looked at again. The generator now waits until nothing more is saved before it calls a position lost.

No loss in 40 rounds rules out one that shows in one round of ten, and not one in a hundred.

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

- **A power cut.** `kill -9` ends a program, and the system still writes what it had been given. That both the broker and the database wait for the disk before they
  confirm was counted ([`durability.md`](durability.md)). There is one copy of each part, so a lost disk is lost data.
- **That devices send again.** The generator counts what was refused and does not repeat it.
- **Speed.** The runs last a few minutes. Ten minutes at a fixed rate are in [`results.md`](results.md).
