---
id: 1_2_0002
status: accepted
date: 2026-12-23
bounded_context: ingest
context_stage: 1.2
supersedes:
superseded_by:
---

# 1.2.0002 — The processor holds messages only while the database works

## Context

The broker gives up on a message after 20 failed deliveries, and sends it to the dead letter queue. That is its defence
against a message that ends every processor that takes it. But it counts a failure for **every message in hand** when a
connection is lost, whoever is to blame, and
[that cannot be turned off](https://www.rabbitmq.com/docs/quorum-queues). The processor used to keep its batch while it
insisted with the database, so an absence of the database together with a link that failed 21 times moved good positions
to the dead letter queue.

What the processor can do is say whose fault it is: giving a message back with `nack` is not counted, and rejecting it is.

## Decision

A worker takes messages only when the database answers. When a batch cannot be saved, it gives back everything in hand
with `nack` and waits with its hands empty, trying to save that same batch until it works; only then it takes messages
again. A stop gives back what is left in the same way. The limit stays at 20.

## Consequences

**What this forces:**
- nothing may be added between taking a message and saving it that can wait for long.

**What this costs:**
- the batch that was tried while waiting is saved twice, which changes nothing (ADR 1.1.0001, the order of arrival does
  not matter);
- a connection lost while the database works still counts, once, for what was in hand. For a message to reach 20 that way
  it has to go wrong twenty times in a row, and then it deserves the suspicion.

**Where this is verified:**
- `cmd/processor/work_test.go`: 25 connections cut with the database away, in two ways of being away, and 25 stops.

## Alternatives refused

- No limit of deliveries — tried first. It solved this and left the system open to one message that ends every processor
  and comes back forever. The documentation advises against it.
- A higher limit — moves the same problem further, with a number that nothing gives.
