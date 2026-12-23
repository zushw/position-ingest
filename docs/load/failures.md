# What happens when a part goes away

Measured on 2026-12-23 with `sh load/failures.sh`, commit `c673033`; the rows marked (2) with `363bf52`, the one before. Every confirmed position is looked up in the database, one
by one.

**The computer:** Intel i5-12450HX (12 logical cores), 32 GB, Windows 11; Docker with 4 cores and 4 GB. The load generator
runs inside the same Docker and takes its share. The database held about 10 million positions at the start and 17 million at
the end. One position per packet, 50,000 vehicles, 2,048 connections, simulated data.

**How to read it:** each run starts with a control in which nothing goes away, and is thrown out when the control delivers
less than 95% of the rate. "Away" is from the command that takes the part away until it takes connections again.

## 5,000 positions a second

| Part | Away | Refused with `503` | No answer | Longest queue | Caught up after | Confirmed and missing |
|---|---|---|---|---|---|---|
| MongoDB stopped | 67 s | 0 | 0 | 328,169 | 18 s | **0** of 1,025,000 |
| MongoDB frozen (2) | 66 s | 0 | 24 (1) | 319,258 | 44 s | **0** of 1,024,976 |
| RabbitMQ stopped (2) | 72 s | 362,937 | 0 | 464 | — | **0** of 362,063 |
| Processor killed (2) | 8 s | 0 | 0 | 31,537 | 7 s | **0** of 145,000 |
| MongoDB killed (2) | 14 s | 0 | 0 | 57,132 | 3 s | **0** of 145,000 |
| RabbitMQ killed (2) | 11 s | 54,114 | 0 | 1,375 | — | **0** of 90,886 |
| Receiver killed (2) | 6 s | 0 | 1,323 | 0 | — | **0** of 143,677 |

Nothing was set aside in any of them. "Caught up" is when less than a second of load was waiting, with the load still on.

- **With the database away the devices notice nothing.** The queue takes everything, and empties when the database is back.
- **With the broker away every device is told to try later**, and packets were taken again 1.5 s after it took connections.
- **Only the death of the receiver leaves requests without an answer**: there is nobody to give one. A device sends again
  what was not confirmed.

(1) All in the same tenth of a second, a minute after the return: the receiver was closing idle connections as those
requests arrived. Fixed after this run, and the first row was measured with the fix.

## 10,000 positions a second

| Part | Away | Refused with `503` | No answer | Longest queue | Caught up after | Confirmed and missing |
|---|---|---|---|---|---|---|
| MongoDB stopped | 69 s | 30,024 | 0 | 628,784 | 78 s | **0** of 2,019,976 |

The refusals are three seconds together, near the end of the absence: the broker reached its memory limit and closed the
door until it had written part of the queue to disk. The devices were told to try later.

## The queue full

MongoDB stopped for 226 s at 5,000 a second, until the queue held its million messages.

- It stopped at 1,000,206 messages, and 94,522 packets were refused with `503`. None was left without an answer.
- Of the 1,055,478 positions confirmed, **none is missing**.
- The first 11 s of the refusals were the memory limit of the broker, with some 700,000 messages waiting, and not yet the
  limit of the queue. The broker never went over its 1 GiB.
- The million was saved within about 35 s of the return.

## What the runs found

- The broker went over its memory limit while it emptied 345,000 messages, and refused everybody for a second. It has
  1 GiB now, instead of 768 MiB.
- The computer matters as much as the design: the same stop took 18 s to recover on a quiet machine, 67 s with another
  project building its image next to it, and over 75 s in the first try. The rows above are from quiet runs, except the
  frozen database, which had the end of that build beside it.

## What this does not prove

- **A power cut.** `kill -9` ends a program, and the system still writes what it had been given. There is one copy of each
  part, so a lost disk is lost data.
- **That devices send again.** The generator counts what was refused and does not repeat it.
- **Speed.** These rates were chosen to leave room to recover. The ceiling is the subject of Stages 1.3 and 1.4.
