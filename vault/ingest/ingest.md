---
tags: [ingest]
last_verified_commit: b918c5b
---

# The path of a packet

| Step | Where | It goes on only after |
|---|---|---|
| 1. HTTP `POST /v1/positions` | `cmd/receiver/main.go`, `receive` | the packet passes `Decode` and `Accept` |
| 2. Publish | `internal/queue/queue.go`, `Publish` | the broker confirms, within 5 seconds; otherwise `503`, and the device comes back in 5 to 30 s |
| 3. Answer `202` | `receive` | step 2 |
| 4. Group | `internal/batch/batch.go`, `Run` | the batch is full, or its first item waited `BATCH_WAIT` |
| 5. Save | `internal/store/store.go`, `Save` | MongoDB confirms that it is on the disk; otherwise everything in hand goes back to the queue, and the worker waits for the database, sleeping 0.1 s to 5 s between tries |
| 6. Acknowledge | `cmd/processor/work.go`, `consume` | step 5 |

One message in the queue is one packet, with 1 to 100 positions.

With `SAVE_DIRECTLY=true` the receiver does steps 4 and 5 by itself, in `cmd/receiver/direct.go`, and answers after them. It is off, and
only for measuring: the queue stays (ADR 1.4.0001).

## How a position is kept, and read

`{_id: {m: 14:32, v: "v000123", s: 7250}, lat, lon}`: the minute, the vehicle, the milliseconds inside the minute. The collection is
kept in that order and has no other index (ADR 1.3.0001). What arrives now goes to the end, and a vehicle is together inside each
minute, so an hour of it is 60 small ranges in one request.

| Read | Where |
|---|---|
| `GET /v1/vehicles/{id}/position` | `cmd/receiver/read.go`, `lastPosition`; from `last_positions` |
| `GET /v1/vehicles/{id}/positions?from=&to=` | `cmd/receiver/read.go`, `period`; `Between` in the store |

The receiver starts and receives without the database; only the reads need it.

## Where each limit is

| Limit | Value | Where |
|---|---|---|
| queue | 1,000,000 messages or 1 GB, whichever comes first | `internal/queue/queue.go` |
| records in one command of the history | 50,000 | `internal/store/store.go`, `maxRecords` |
| batch, wait, workers, prefetch | 500 packets, 50 ms, 4, 1,000 | `compose.yaml`, by environment |
| one try to save | 30 s | `cmd/processor/main.go` |
| silence of the broker before it is replaced | 10 s | `internal/queue/socket.go` |
| messages waiting for the broker at once | 10,000 | `internal/queue/queue.go` |
| an idle connection of a device | 2 minutes | `cmd/receiver/main.go` |
| connections of devices | 50,000 (`MAX_CONNECTIONS`); the next gets `503` and is closed, but for `/metrics` | `cmd/receiver/connections.go` |
| the time of a position | from 2020 to 2 minutes ahead of now | `internal/position/position.go` |
| reads at once, and one read | 32; 1.8 s of the database, 5 s in all; 10,000 positions | `cmd/receiver/read.go` |
| a stop | 5 s for all that is in hand, 9 s for the whole process | `cmd/processor/main.go`, `internal/stop/stop.go` |
| memory | broker 1024 MiB, database 1536 MiB, receiver 1400 MiB for its connections, processor 256 MiB | `compose.yaml` |
| the broker's log in memory, and its alarm | 64 MiB, 850 MiB | `deploy/rabbitmq.conf` |

## What bites

- The answer waits for the broker, and the broker for the disk. When the disk takes 20 ms to confirm in place of 1, about 5,000 a
  second get in, and more channels to the broker change nothing (`docs/load/queue.md`).
- A name that RabbitMQ no longer reads in its configuration is accepted without a word. The scripts of `load/` ask the running broker for
  the value that matters.
- Asked for a list of identities, or for the order, MongoDB 9.0 reads everything in between, or everything there is. Ask for one
  range for each minute, and sort in Go.
- The history goes as an `insert` command and not through `InsertMany`, which reads each record back to return its identity. A command does not take the
  request for the disk from the client: it is written in it, and `TestConfirmedMeansOnTheDisk` fails without it (`docs/load/profile.md`).
- The profile of the processor is at `/debug/pprof/`, on the port of its metrics. The receiver has none.
- A database with the history of before ADR 1.3.0001 is refused at the start, and not touched.
- Each worker has a channel of its own, so "acknowledge everything up to here" covers only its own messages.
- The broker confirms a message even when no queue takes it. `queue.go` publishes as mandatory and looks for what
  came back; from the first one on, it refuses everything until the next session declares the queue again.
- The library puts no limit on a write to the socket, and a stuck write holds the lock that closing needs. `socket.go`
  waits while the broker gives signs of life, because a busy one stops reading on purpose, and gives up when it is silent.
- MongoDB alone, asked for the majority, confirms before the write is on the disk: it leaves the waiting to a replication it
  does not have. The store asks for the disk and names no number of servers (ADR 1.2.0003).
- When the queue does not answer in 250 ms the broker reports zero messages, not an error.
- On one channel, closing while cancelling hangs for good: each takes the broker's answer to the other. `consume` cancels
  once, and closes after.
- A broker or a database that dies is started again by Docker; one that is stopped or killed through Docker is not, which is what the scripts of `load/` need.
- Deleting the queue loses what is inside it, confirmed or not. To change its limit: stop the receiver, let it
  empty, then delete.
- A lost connection ends the session, not the process: `queue.Keep` builds another one from nothing (ADR 1.2.0001).
- The length of the queue does not show what the workers hold, up to `PREFETCH` each.
- Losing a connection counts a failed delivery for every message in hand, and 20 of them send a message to the dead letter
  queue. That is why a worker holds nothing while the database is away (ADR 1.2.0002).
- A duplicate key is not an error in `store.go`. In the history it means "already saved". In the last position it
  only means "there is one stored", older or newer, so the write is tried once more.
