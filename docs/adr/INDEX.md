---
status: active
updated_at: 2026-12-29
---

# Architecture decisions — index

One line per decision. **A session loads this index and opens the body only of what the Stage touches.**

| Enters | Does not enter |
|---|---|
| a decision **expensive to reverse** that **restricts future work** | calibration — a `[decision]` in the Stage's `technical.md` |
| a choice between real alternatives, with one refused for a reason | a measured fact — goes to the domain doc |

Ceiling of **80 lines** per ADR. An `accepted` body is **immutable**: a correction enters as a dated erratum at the
top. Template: `templates/adr.md`.

## Step 1 — from the vehicle to the database

| id | Decision | Stage | Context |
|---|---|---|---|
| [1.1.0001](1_1_0001-order-does-not-matter.md) | The order of arrival does not matter | 1.1 | ingest |
| [1.1.0002](1_1_0002-bounded-quorum-queue.md) | One bounded quorum queue in RabbitMQ, not Kafka | 1.1 | ingest |
| [1.2.0001](1_2_0001-start-again-from-nothing.md) | A lost connection to the broker is replaced whole, inside the process | 1.2 | ingest |
| [1.2.0002](1_2_0002-hold-messages-only-while-the-database-works.md) | The processor holds messages only while the database works | 1.2 | ingest |
| [1.2.0003](1_2_0003-ask-mongodb-only-for-the-disk.md) | MongoDB is asked for the disk, and not for a number of servers | 1.2 | ingest |
| [1.3.0001](1_3_0001-the-history-is-kept-in-the-order-of-minute-vehicle-moment.md) | A position is identified by minute, vehicle and moment inside the minute, and there is no other index | 1.3 | ingest |
| [1.4.0001](1_4_0001-the-queue-stays-for-one-core.md) | The queue stays: it takes what the database cannot, for about one core | 1.4 | ingest |
