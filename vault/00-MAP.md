---
tags: [MOC, root]
type: MOC
---

# position-ingest — Map

> **Go, RabbitMQ, MongoDB.** Two services and a load generator.

How each area works today, hand-written, read from the code.

- [`ingest/ingest.md`](ingest/ingest.md) — the path of a packet, what confirms what, and where each limit is

## Where docs already live

- `docs/dev/state.md` — what is in flight and what waits for a human decision
- `docs/business-rules/` — what has to be true, with status
- `docs/adr/INDEX.md` — the decisions that restrict future work

Each note carries `last_verified_commit`. Whoever closes a Stage in an area rereads the note and bumps the field —
**bumping without rereading is fraud**.
