# position-ingest

Vehicles send their position every few seconds. This takes them in over HTTP, holds them in a queue and
saves them in batches, without falling behind and without losing what it has confirmed.

**Go · RabbitMQ · MongoDB**

Work in progress: stage 4 of 5. The plan, in Portuguese, is in [PROJETO.md](PROJETO.md).

```
load generator ──HTTP──► receiver ──► RabbitMQ ──► processor ──► MongoDB
                                          └─► dead letter queue
```

Each step confirms only after the next one has: the device gets `202` once the queue holds the packet, and
the queue forgets it once MongoDB has it. A packet may be delivered twice or out of order; saving it again
changes nothing.

## What it holds

On one laptop, with Docker limited to 4 cores and 4 GB and the load generator inside it: **10,000 positions a second, one per
packet, for ten minutes**, three times, with the same 50,000 vehicles and more than 50 million positions already stored. All 18
million were accepted and none is missing. 99% were on the disk within 0.65 s of arriving, with 20 reads a second at the same time.
The conditions, the charts and what this does not show are in [`docs/load/results.md`](docs/load/results.md).

A device that sends hours late is saved right, but slower: that part of the history is no longer in memory.

**With and without the queue**, three runs of each: the queue costs about one core at that rate, and takes everything while the database
is away for a minute. Without it, everything is refused for as long. What limits the rate is the processor: some 19,000 a second with the
four cores in use. The numbers, and answers that took up to 42 s after that minute, are in [`docs/load/queue.md`](docs/load/queue.md).

## Run it

Needs Docker.

```bash
docker compose up -d --build
```

It is ready a few seconds later. Then, for the load:

```bash
docker compose run --rm loadgen -rate 10000 -duration 15s
```

Where a vehicle is, and where it was:

```bash
curl "http://127.0.0.1:8090/v1/vehicles/v000001/position"
curl "http://127.0.0.1:8090/v1/vehicles/v000001/positions?from=2026-12-24T12:00:00Z&to=2026-12-24T13:00:00Z"
```

An answer has at most 10,000 positions. When there is more, `next_from` says from what time to ask again.

## Measure it

```bash
docker compose run --rm fill
sh load/measure.sh
```

The first gives each vehicle a past, 50 million positions in all. The second takes about an hour and needs the computer free. The
comparison without the queue and the highest rate are asked for by name: `sh load/measure.sh queue-1 direct-1`.

## Take a part away

```bash
sh load/failures.sh 5000 60
```

Stops, freezes and kills each part in the middle of the load, and ends with an error if anything confirmed is missing.
What happened on one computer is in [`docs/load/failures.md`](docs/load/failures.md).

## Kill the database while it writes

```bash
sh load/durability.sh 120
```

Compares two databases that differ only in what they are asked for: the disk, which is what this system does, or the majority
of the servers, which on a lone MongoDB confirms too early. Why it matters is in
[`docs/load/durability.md`](docs/load/durability.md).

## Test it

```bash
docker compose run --rm test
```

Every test, against the real services and with the race detector. `go test ./...` is quicker and skips what needs a
database.

## How it is built

With an AI coding agent, under the rules of [harness](https://github.com/zushw/harness): since stage 2, each stage has a plan
approved before the code, and a review by an agent that did not write it. The decisions are in
[`docs/adr`](docs/adr/INDEX.md), and what has to be true, with the test that proves it, in
[`docs/business-rules`](docs/business-rules/00-INDEX.md).
