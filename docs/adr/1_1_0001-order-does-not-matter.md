---
id: 1_1_0001
status: accepted
date: 2026-12-23
bounded_context: ingest
context_stage: 1.1
supersedes:
superseded_by:
---

# 1.1.0001 — The order of arrival does not matter

> **Erratum, 2026-12-24:** the unique index named under *Decision* and *What this costs* no longer exists. The identity
> is still the vehicle and the device's time, and it is now the order in which the history is stored:
> [1.3.0001](1_3_0001-the-history-is-kept-in-the-order-of-minute-vehicle-moment.md). The decision itself stands.

> **Erratum, 2026-12-31:** one case does depend on the order. Of two different positions of the same vehicle in the same millisecond, the
> first to arrive stays, in the history and as the last one. A vehicle is in one place at a time, so one of the two is wrong and nothing
> here can tell which.

## Context

Messages arrive repeated and out of order: a phone sends again when it gets no answer, a vehicle leaves a tunnel
with minutes of delay, and the broker delivers again what was not acknowledged. The first design kept order with
one queue per group of vehicles and one consumer per queue.

Neither thing the system saves needs that order. The history is a set, and the last position is a maximum.

## Decision

Saving is idempotent and commutative. A position is identified by vehicle and device time, with a unique index.
The last position is replaced only by a newer one. Any number of workers may read from the same queue.

## Consequences

**What this forces:**
- every new thing saved per vehicle has to be a set or a maximum, or bring its own answer;
- the device's clock is trusted, within 2 minutes of ours.

**What this costs:**
- a unique index over the whole history, which grows with it;
- a calculation that depends on the sequence, such as "stopped for five minutes", needs another design.

**Where this is verified:**
- `internal/store/store_test.go`: every position twice, shuffled, by several workers at once.

## Alternatives refused

- One queue per group of vehicles with a single active consumer — parallelism limited by the number of queues,
  which is hard to change later, to protect something nothing reads.
