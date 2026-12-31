---
status: draft
updated_at: 2026-12-30
---

# Overview — what this system is today

> Descriptive, not normative. What **has to be true** lives in
> [`business-rules/`](business-rules/00-INDEX.md), with a status per rule. It leaves `draft` when the
> owner validates it.

## 1. What the system does

Vehicles send their position every few seconds. The system takes the packets in over HTTP, holds them in a
queue and saves them in batches: the full history, and the newest position of each vehicle.

It exists to show throughput and concurrency with numbers, on one ordinary computer.
[`charge-service`](https://github.com/zushw/charge-service) is about not losing or repeating one charge;
here that is a requirement and the subject is how much gets through.

## 2. Who uses it

Nobody: it is a study project and nothing is deployed. The vehicles are played by a load generator.

## 3. The parts

| Part | What it does |
|---|---|
| `cmd/receiver` | validates a packet, publishes it, answers `202` after the broker confirms; answers where a vehicle is and was. With `SAVE_DIRECTLY=true` it saves by itself, without the queue, only to be measured |
| `cmd/processor` | reads from the queue with several workers, saves in batches, then acknowledges |
| `cmd/loadgen` | sends at a fixed rate, measures, and checks the database against what was confirmed |
| `internal/position` | the packet and the rules it must follow |
| `internal/batch` | groups items by size or by time |
| `internal/queue` | the queues, their limits, what a confirmation means, and a lost connection replaced |
| `internal/store` | everything that is asked of MongoDB |
| `internal/retry`, `internal/stop` | insisting without hammering, and ending on time |
| `load/failures.sh` | takes each part away under load and says whether anything was lost |
| `load/connections` | plays vehicles with a connection each |
| `load/fill`, `load/measure.sh` | give each vehicle a past, and measure with it: the target, the system without the queue, and the highest rate |

## 4. What it is not, yet

- The four cores are what limits it, at some 19,000 positions a second ([`queue.md`](load/queue.md)). Stage 1.5 took a fifth of the CPU
  of the program that saves, which is some 3% of the whole: the highest rate is the same ([`profile.md`](load/profile.md)).
- Nothing was measured for longer than ten minutes. What gives way first with more of everything is in [`growth.md`](growth.md).

Out of scope for good: maps, screens, login, routing, cloud, Kubernetes, several copies of the broker or the
database.

## 5. Questions to the owner

None open.
