# position-ingest

Vehicles send their position every few seconds. This takes them in over HTTP, holds them in a queue and
saves them in batches, without falling behind and without losing what it has confirmed.

**Go · RabbitMQ · MongoDB**

Work in progress: stage 1 of 5. The plan, in Portuguese, is in [PROJETO.md](PROJETO.md).

```
load generator ──HTTP──► receiver ──► RabbitMQ ──► processor ──► MongoDB
                                          └─► dead letter queue
```

Each step confirms only after the next one has: the device gets `202` once the queue holds the packet, and
the queue forgets it once MongoDB has it. A packet may be delivered twice or out of order; saving it again
changes nothing.

## Run it

Needs Docker.

```bash
docker compose up -d --build
```

```bash
docker compose run --rm loadgen -rate 10000 -duration 15s
```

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
