---
status: closed
updated_at: 2026-12-30
bounded_context: ingest
---

# Step 1 — from the vehicle to the database

**What this Step establishes, in one sentence:** how many positions a second this design sustains on a known
machine, what stops it, and what happens when a part fails.

## Stages

| Stage | Name | Tier | State | What becomes true |
|---|---|---|---|---|
| **1.1** | walking-skeleton | M | ✅ done on 2026-12-23 | a position crosses every part, and a first measurement confirms the target |
| **1.2** | failures | M | ✅ done on 2026-12-23 | a part that stops loses nothing that was confirmed, and each case has a test |
| **1.3** | measurement | M | ✅ done on 2026-12-24 | a position can be read back, and the target is held for ten minutes with a full database, in charts anyone can reproduce |
| **1.4** | experiments | M | ✅ done on 2026-12-29 | the queue is compared with writing directly, and the first part to give way is known |
| **1.5** | tuning | M | ✅ done on 2026-12-30 | one improvement found with `pprof`, before and after, and the final README |

Stage 1.1 was built before the harness was installed: it has no plan, and its review was made afterwards. The review
found three serious defects and seven others that mattered; all were fixed before Stage 1.2.

## Order, and why

Failures come before measurement: a number taken on a system that loses data is worth nothing. The project can
be shown after 1.3. If time runs short, the comparison of ways to store the history leaves first; the comparison
with and without the queue stays.

## Decisions this Step is waiting on

None.

## Warnings for whoever picks up the next Stage

- **The generator runs inside Docker.** Through the port forwarding of Docker on Windows, connections dropped
  before the system was at its limit.
- **The number of connections changes the result.** Each request waits for the broker to confirm, so with few
  connections the test measures the connections.
- **The queue's arguments cannot be changed after it exists.** A new limit means deleting the queue first.
- **The numbers of Stage 1.1 were taken with heavy health checks running**, since replaced, and with an almost empty
  database. They are to be taken again.
- **The disk of this computer gets slow for a minute, some of the times, and the answers wait for it.** Each run of `load/measure.sh` with or
  without the queue says how long the disk took to confirm. Compare that before comparing two versions.
- **The computer is shared, and it shows**: the same load once delivered a fifth of the usual. No number without a control
  run just before.
