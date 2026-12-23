---
id: 1_2_0001
status: accepted
date: 2026-12-23
bounded_context: ingest
context_stage: 1.2
supersedes:
superseded_by:
---

# 1.2.0001 — A lost connection to the broker is replaced whole, inside the process

> **Erratum, 2026-12-23.** The part about deliveries without a limit no longer holds. The limit is 20 again, and good
> positions are kept out of the dead letter queue in another way: ADR 1.2.0002, the processor holds messages only while the
> database works.
>
> **Erratum, 2026-12-23.** A write to the broker no longer has 3 seconds. A broker that is busy stops reading for longer than
> that, on purpose, and its connection was being dropped at the worst moment. A write now waits while the broker gives signs
> of life, and gives up after 10 s of silence.

## Context

The services ended when they lost the broker, and Compose started them again. While the broker was away nobody answered:
the devices got a refused connection for the whole absence, instead of being told to try later.

## Decision

The process stays up. When a session with the broker is no longer good, for any reason, it is thrown away whole and
another is built the way the first one was: connect, declare the queue, open the channels. Between one and the other the
receiver answers `503`. Each write to the broker has 3 seconds, after which the connection is considered dead.

The queue has no limit of deliveries (`x-delivery-limit: -1`). Losing a session counts as a failed delivery for every
message in hand, and with the default of 20 a link that fails again and again sends good positions to the dead letter
queue.

## Consequences

**What this forces:**
- nothing may be kept from one session to the next: a new thing that needs the broker is built with the session;
- what cannot be read has to be rejected by our code at the first delivery, because the broker will not give up on it.

**What this costs:**
- a message able to crash the processor would come back forever. RabbitMQ
  [advises against](https://www.rabbitmq.com/docs/quorum-queues) turning the limit off for that reason. It would show at
  once, as a processor that keeps ending;
- a wrong password is retried forever, with the reason in the log. An address that cannot be read stops the start.

**Where this is verified:**
- `cmd/receiver/link_test.go`, `cmd/processor/work_test.go` and `internal/queue/keep_test.go`, through a proxy that cuts,
  hangs and restores the broker; under load in `docs/load/failures.md`.

## Alternatives refused

- End the process and let Compose start it — silence for the devices, measured.
- The automatic recovery of the library — it brings channels and consumers back one by one, which is more states to
  explain and to test for the same result. It was not tried.
