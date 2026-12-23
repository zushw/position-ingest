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
go test ./...
```

The tests of the database are skipped unless `TEST_MONGO_URI` is set, for example to
`mongodb://localhost:27017`.
