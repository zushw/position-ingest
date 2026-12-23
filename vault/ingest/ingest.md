---
tags: [ingest]
last_verified_commit: 04bfb4b
---

# The path of a packet

| Step | Where | It goes on only after |
|---|---|---|
| 1. HTTP `POST /v1/positions` | `cmd/receiver/main.go`, `receive` | the packet passes `Decode` and `Accept` |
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
- The broker confirms a message even when no queue takes it. `queue.go` publishes as mandatory and looks for what
  came back; from the first one on, it refuses everything until the receiver starts again.
- The library's deadline does not cover the write to the socket, so `Publish` waits for it in another goroutine.
- Deleting the queue loses what is inside it, confirmed or not. To change its limit: stop the receiver, let it
  empty, then delete.
- A lost connection ends the process, and Compose starts it again. Nothing reconnects inside.
- A duplicate key is not an error in `store.go`. In the history it means "already saved". In the last position it
  only means "there is one stored", older or newer, so the write is tried once more.
