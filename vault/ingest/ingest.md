---
tags: [ingest]
last_verified_commit: 055e0a5
---

# The path of a packet

| Step | Where | It goes on only after |
|---|---|---|
| 1. HTTP `POST /v1/positions` | `cmd/receiver/main.go`, `receive` | the packet passes `Accept` |
| 2. Publish | `internal/queue/queue.go`, `Publish` | the broker confirms, within 5 seconds |
| 3. Answer `202` | `receive` | step 2 |
| 4. Group | `internal/batch/batch.go`, `Run` | the batch is full, or its first item waited `BATCH_WAIT` |
| 5. Save | `internal/store/store.go`, `Save` | MongoDB confirms on disk (majority) |
| 6. Acknowledge | `cmd/processor/main.go`, `work` | step 5 |

One message in the queue is one packet, with 1 to 100 positions.

## Where each limit is

| Limit | Value | Where |
|---|---|---|
| queue length | 1,000,000 messages | `internal/queue/queue.go` |
| batch, wait, workers, prefetch | 500 packets, 50 ms, 4, 1,000 | `compose.yaml`, by environment |
| memory | broker 768 MiB, database 1536 MiB, each service 256 MiB | `compose.yaml` |
| the broker's log in memory, and its alarm | 128 MiB, 600 MiB | `deploy/rabbitmq.conf` |

## What bites

- Each worker has a channel of its own, so "acknowledge everything up to here" covers only its own messages.
- A lost connection ends the process, and Compose starts it again. Nothing reconnects inside.
- A duplicate key is not an error in `store.go`: in the history it means "already saved", and in the last position
  it means "the stored one is newer".
