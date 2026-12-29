---
id: 1_4_0001
status: accepted
date: 2026-12-29
bounded_context: ingest
context_stage: 1.4
supersedes:
superseded_by:
---

# 1.4.0001 — The queue stays: it takes what the database cannot, for about one core

## Context

ADR 1.1.0002, one bounded quorum queue in RabbitMQ, left one alternative open: no queue at all. A receiver that saves directly is a
simpler system, with one program and one service less. It was built with an option of the receiver, `SAVE_DIRECTLY=true`, and
measured in turns with the usual one, three times each ([`queue.md`](../load/queue.md)).

| At 10,000 a second | With the queue | Without it |
|---|---|---|
| A normal day: accepted, refused | all, 0 | all, 0 |
| Processor, with the generator | 2.6 to 2.9 cores | 1.5 to 2.0 cores |
| A minute without the database | 0 refused | everything refused, for 65 to 73 s |
| Longest answer in that minute and after it | 1.5 to 42 s | up to 0.4 s, of what was accepted |
| Highest rate, 4 cores for everything | some 19,000 | about 29,000, or more |

## Decision

The queue stays. The goal is that a device notices nothing while the database is away for a minute, and without a place to keep the
packets there is no way to do it. That was known before measuring; what was not known is the price, and it is accepted: the target
fits in the same computer with the queue.

`SAVE_DIRECTLY` stays off, and is only for measuring.

## Consequences

**What this forces:**
- the broker is one more part to run, watch and give memory to;
- the broker's log is limited to 64 MiB, or it reaches its memory alarm and refuses in that same minute.

**What this costs:**
- about one core at 10,000 a second, and a third of the highest rate or more;
- twice as many confirmations asked of the disk. During a minute without the database, and after it, the answers can be late when the
  disk is slow: up to 42 s in one run of three. Before the limit of the log, the same minute refused packets and answered in up to 4 s.

**Where this is verified:**
- `sh load/measure.sh fall-1` fails if one packet is refused in the minute without the database;
- `load/failures.sh` and `load/measure.sh` ask the running broker for the limit of its log, and stop if it is not the one of the file;
- `cmd/receiver/direct_test.go`: without the queue, `202` only after the database confirmed.

## Alternatives refused

- No queue — refuses everything while the database is away. It would win if refusing were acceptable, since each device would keep its
  packets and send them again, or if one core mattered more.
- The queue used only when the database is away — not measured. Two paths for a packet to go through, and the one that matters would only be
  used on a bad day.
