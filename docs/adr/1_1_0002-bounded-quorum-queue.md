---
id: 1_1_0002
status: accepted
date: 2026-12-23
bounded_context: ingest
context_stage: 1.1
supersedes:
superseded_by:
---

# 1.1.0002 — One bounded quorum queue in RabbitMQ, not Kafka

> **Erratum, 2026-12-29 (Stage 1.4).** "No queue", left open below, is refused: ADR 1.4.0001, the queue stays for about one core.
>
> **Erratum, 2026-12-23 (Stage 1.2).** The queue is also limited to 1 GB: a message has up to 100 positions, and a million
> of the largest would take almost 8 GB. The refusal now has a test. How good positions are kept
> away from the limit of 20 deliveries is in ADR 1.2.0002, the processor holds messages only while the database works.

## Context

Kafka is common in this domain: Uber, for one, describes
[locations going through it](https://www.uber.com/en-NL/blog/ubers-emergency-button-and-the-technologies-behind-it).
Here each position is processed once, by one kind of consumer, and nobody reads the past again.

## Decision

One [quorum queue](https://www.rabbitmq.com/docs/quorum-queues) with at most 1,000,000 messages, about 100 seconds
at the target. When full it refuses (`reject-publish`) and the device is told to try later. What cannot be read
goes to a dead letter queue with the `at-least-once` strategy, which requires `reject-publish`.

## Consequences

**What this forces:**
- the device keeps what was refused and sends it again;
- the arguments of the queue are fixed when it is created: another limit means deleting it.

**What this costs:**
- no replay: once acknowledged, a message is gone;
- one copy of the broker, so "nothing is lost" covers a process that dies, not a disk;
- after 20 failed deliveries a good message would be treated as a bad one, so the processor must not fail a
  message because the database is away.

**Where this is verified:**
- the arguments were read back from the broker by hand; the refusal has no test yet (Stage 1.2).

## Alternatives refused

- Kafka — its strength is retention and reading again, which nothing here uses. It would win if the past had to be
  processed again, if several systems read the same data, or if a normal backlog passed
  [5 million messages](https://www.rabbitmq.com/docs/quorum-queues).
- A RabbitMQ stream — faster in published tests, but with
  [no dead letter queue and no flush to disk](https://www.rabbitmq.com/docs/streams) before confirming.
- No queue — not refused yet: Stage 1.4 measures it.
