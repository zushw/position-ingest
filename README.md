# position-ingest

50,000 vehicles send their position every 5 seconds: 10,000 a second. This takes them in over HTTP, holds them in a queue and
saves them in batches, without falling behind and without losing what it has confirmed. Then it says where a vehicle is,
and where it was.

**Go · RabbitMQ · MongoDB · Docker Compose**

It is a study project: the vehicles are simulated and nothing is deployed. What it is about is measuring, and every number below
says in which conditions it was taken.

```mermaid
flowchart LR
  G[load generator] -- HTTP --> R[receiver]
  R --> Q[(RabbitMQ)]
  Q --> P[processor]
  P --> M[(MongoDB)]
  Q -. cannot be read .-> D[(dead letter queue)]
  R -- reads --> M
```

Each step confirms only after the next one has: a device gets `202` once the queue holds its packet on the disk, and the queue
forgets it once MongoDB has it on the disk. A packet may be delivered twice or out of order; saving it again changes nothing.

## What it holds

On one laptop: Intel i5-12450HX, 32 GB, one NVMe disk, Windows 11. Docker has **4 cores and 4 GB for everything**, the load generator
included. One position per packet, and the database already full: from 50 to 200 million positions. The first five lines are of four runs of ten minutes: three on 2026-12-24, and one on
2026-12-30 with the final code.

| | Result | Conditions |
|---|---|---|
| Sustained | **10,000 positions a second for ten minutes**, all 24 million accepted, none missing | with 20 reads a second at the same time |
| Answer to a device | 99% within 0.27 s | the same runs |
| From arrival to the disk | 99% within 0.65 s | the same runs |
| Last position of a vehicle | 99% within 46, 46, **53** and 32 ms; 50 was wanted | the same runs, asked 10 times a second |
| One hour of a vehicle | 99% within 0.35 s | the same runs, asked 10 times a second |
| Highest rate | some 19,000 a second | 30,000 asked, for 15 s. Half of the answers then take over 4 s: it is the limit, and not a rate to work at |
| Memory | receiver 129 MiB, processor 30 MiB at most | in the last of those runs, with 2,048 connections |

"None missing" is checked one by one: the generator keeps what was confirmed to it, and looks for each position in the database.
The charts and the runs are in [`docs/load/results.md`](docs/load/results.md) and [`profile.md`](docs/load/profile.md).

## What I wanted to find out

**What is the queue worth?** The same system with and without it, with MongoDB stopped for a minute at 10,000 a second:

| | With the queue | Without it |
|---|---|---|
| Refused in that minute | **0** | about 700,000, everything that came |
| Its price on a normal day | about one core of the four | — |
| Highest rate | some 19,000 a second | about 29,000, or more |

The queue then holds some 700,000 packets, and is empty again one to three minutes after the database is back. [The measurements](docs/load/queue.md).

**What limits it?** CPU: the four cores together, and no single part. With three cores the rate falls by 16%. On a route that saves nothing, the generator and
the receiver do all the 30,000 that are asked.

**What happens when a part dies?** Each part was stopped or killed under load, and MongoDB frozen too. With MongoDB or the processor away the devices notice nothing. With
RabbitMQ away every one of them is told to come back later, and when the receiver dies the requests under way get no answer. Nothing confirmed was
missing in the end, but getting there took a real loss: one kill of the database in five lost 48 confirmed positions. A
MongoDB that runs alone, asked for the majority of the servers, answers before the write is on the disk. [The cause, with the
lines of its source](docs/load/durability.md), and [each failure, measured](docs/load/failures.md).

**One improvement, found with `pprof`.** The processor, the program that saves, spent 31% of its CPU time cleaning memory. Cleaning less often would hide it; the question
was why there was so much to clean: 10 KB thrown away for each position. Half of it was the driver of MongoDB reading back each record it had just written, to
return an identity nobody looked at. Sending the batch as one command does not go through that:

| At 10,000 a second, four runs of each | Before | After |
|---|---|---|
| Memory thrown away per position | 10.3 KB | **4.8 KB** |
| CPU of the processor, in cores | 0.31 to 0.34 | **0.24 to 0.25** |
| Highest rate | 18,443 to 19,299 | 18,737 to 19,937: a tie |

It is a fifth of one program, and some 3% of the whole, so the system does not get faster in a way I could measure. [The profile, and what was
left out](docs/load/profile.md).

## Decisions

| Decision | Why | What it costs |
|---|---|---|
| The order of arrival does not matter ([ADR](docs/adr/1_1_0001-order-does-not-matter.md)) | the vehicle and the time of its device identify a position, and the last one is replaced only by a newer one. Any number of workers can read from one queue | something that depends on the sequence would need another design |
| A queue with a limit, in RabbitMQ and not Kafka ([ADR](docs/adr/1_1_0002-bounded-quorum-queue.md)) | each position is used once, by one kind of consumer. A million messages are some 100 seconds; after that the device is told to come back later | nobody can read the past again from the queue |
| The history is stored in the order minute, vehicle, moment, with no other index ([ADR](docs/adr/1_3_0001-the-history-is-kept-in-the-order-of-minute-vehicle-moment.md)) | what arrives now is written together. With the vehicle first, a full database saved from 843 to 10,396 a second, depending on how the disk was | an hour of a vehicle is 60 small ranges, and not one |
| The processor holds messages only while the database works ([ADR](docs/adr/1_2_0002-hold-messages-only-while-the-database-works.md)) | the broker gives up on a message after 20 failed deliveries, and an absence of the database would use them up | a batch may be saved twice, which changes nothing |
| MongoDB is asked for the disk, and not for a number of servers ([ADR](docs/adr/1_2_0003-ask-mongodb-only-for-the-disk.md)) | it is what "saved" has to mean here | one copy: a lost disk is lost data |

All of them, with what was refused: [`docs/adr`](docs/adr/INDEX.md). What would change with more vehicles, more computers and more time, with what was tried of
it: [how this grows](docs/growth.md).

## Known limits, and what I could not explain

- **Some answers are very late: up to 42 s after a minute without the database**, and once 13 s on a normal day. **The disk of this laptop does not
  always bear the way a queue and a database write together**: it goes from 1 ms to confirm a write to 10 or 30, for some seconds at a time. Small programs that write that way, with this
  project stopped, bring it in a third of the seconds; writing only at the end of one file, in almost none.
  With the disk made slow by another program, half of the answers took 8 to 13 s; with the queue in memory and the rest the same, 7 ms
  ([the tests](docs/load/queue.md#the-disk-and-this-way-of-writing)). What the disk does inside in that time cannot be seen from here. Nothing is refused nor lost.
- **The last position of a vehicle went over the 50 ms wanted in one run of four**, and beside other programs that take a core or two it is 160 to 212 ms. A slow disk did it
  too, once: 98 ms. That it waits for a core is likely, and not proven.
- **Minutes, not days.** At this rate a day is 864 million positions, over 100 GB by reckoning. Nothing here ran for more than ten minutes at a time.
- **One computer.** The generator takes its share of the four cores, there is no real network in between, and there is one copy of the queue and of the
  database. A program can die and nothing is lost; a disk cannot. A power cut was not tried; that both wait for the disk before they confirm [was counted](docs/load/durability.md).
- **The 50,000 vehicles share 2,048 connections in the table above.** With one each, the receiver takes 1.2 GB and refused nothing at 10,000 a second, for
  some 20 s. It serves 50,000 connections at most, and tells the others to come back later ([how this grows](docs/growth.md)).
- **There is no login and no encryption.** Whoever reaches the port writes and reads any vehicle, so the ports are open to this computer only.
- **Nothing old is deleted.** The database only grows.
- **A device that sends hours late is saved right, and slower.** How much slower was not measured.
- **The devices do not send again what was refused.** The generator counts it.

## Run it

Needs Docker.

```bash
docker compose up -d --build --wait
docker compose run --rm loadgen -rate 10000 -duration 15s
```

Where a vehicle is, and where it was:

```bash
curl "http://127.0.0.1:8090/v1/vehicles/v000001/position"
hour=$(date -u +%Y-%m-%dT%H)
curl "http://127.0.0.1:8090/v1/vehicles/v000001/positions?from=$hour:00:00Z&to=$hour:59:59Z"
```

An answer has at most 10,000 positions. When there is more, `next_from` says from what time to ask again.

| To | Command | |
|---|---|---|
| run every test | `docker compose run --rm test` | real services and the race detector. `go test ./...` is quicker, and skips what needs a database |
| fill the database | `docker compose run --rm fill` | 50 million positions, several minutes |
| measure the target | `sh load/measure.sh` | an hour, with the computer free. The other parts are asked for by name, as `sh load/measure.sh queue-1 direct-1` |
| take each part away | `sh load/failures.sh 5000 60` | ends with an error if anything confirmed is missing |
| kill the database while it writes | `sh load/durability.sh 120` | |
| see where the processor spends its CPU time | `go tool pprof "http://127.0.0.1:8091/debug/pprof/profile?seconds=10"` | needs Go, during a load |

## How it was built

With an AI coding agent, under the rules of [harness](https://github.com/zushw/harness): since the second of its five stages, each one has a plan
approved before the code, and a review by an agent that did not write it. What has to be true, with the test that proves it, is in
[`docs/business-rules`](docs/business-rules/00-INDEX.md), and what escaped, with the check it left behind, in
[`docs/dev/lessons-learned.md`](docs/dev/lessons-learned.md). The first plan, in Portuguese, is [PROJETO.md](PROJETO.md). To see the system and not the process, skip
`.claude/`, `tools/`, `templates/` and `docs/stages/`.

The decisions that shape it were mine:

- **RabbitMQ and not Kafka**: each position is used once, and nobody reads the queue again.
- **The target**: 10,000 a second for ten minutes, one per packet, with the database already full. Empty, it looks faster than it is.
- **Measuring the system without its queue**, to know what the queue is worth and what it costs.
- **Keeping the limit of 20 deliveries** of the broker. Turning it off solved a problem and took away a protection, so the processor changed instead.
- **Asking MongoDB for the disk**, after a loss of 48 positions, and not building a set of servers around a wrong request.
- **Asking why there was so much memory to clean**, before cleaning it less often.
- **What stays out**: login, screens and cloud. The subject is how much gets through, and what is lost.
