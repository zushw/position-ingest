---
status: active
updated_at: 2026-12-31
---

# How this grows

What would have to change with more vehicles, more positions, more time and more computers. What has a number was measured on 2026-12-31 on the
laptop of [`results.md`](load/results.md), Docker with 4 cores and 4 GB, with an **almost empty database** and one or two runs of 12 to 50 s: it
says what gives way first, and is not a target held for ten minutes. What has none is said to be a reckoning.

## A connection for each vehicle

The load generator plays 50,000 vehicles over **2,048 connections**. Real ones have one each, and keep it: they send every 5 s, and an idle connection lives for 2 minutes.
`load/connections` opens one for each vehicle, sending every 5 s:

| Vehicles, a connection each | Memory allowed to the receiver | What happened |
|---|---|---|
| 10,000 | 256 MB, as it was | 215 MB, and 2.5 to 2.8 cores: Go cleaned its memory 517 times in some 10 s, for having no room |
| 10,000 | 1,600 MB | 277 MB, 0.2 of a core, cleaned once in the same time |
| on the way to 20,000 | 256 MB, as it was | ended for memory just above 10,000, started again, and ended again |
| **50,000** | **1,400 MB, as it is now** | **10,000 a second, none refused**, 99% of the answers under 158 ms; 1.23 GB, 0.7 of a core |
| **55,000**, two runs | 1,400 MB, as it is now | 50,000 are served as before, 99% under 255 and 390 ms. The others are told to come back later. 1.23 GB |
| 50,000, a new connection for each packet | 256 MB, as it was | 37 MB. 108,743 packets in 20 s and none refused; then the table of connections of Docker's Linux was full, 65,536, and that is its limit and not the receiver's |

A connection costs 20 to 30 KB, whether or not it is saying something. **So there is a limit, `MAX_CONNECTIONS`, of 50,000**, and memory for them. Without it one too many ended the process,
and with it all the others. Who comes after gets `503` and a time to come back, and is closed. The metrics can still be read then.

The first plan wanted each service under 256 MB. That holds for the load it was measured with, where the receiver takes some 130, and not for a connection for each vehicle. The other way is a
proxy in front that holds the connections and passes the packets on over a few. The limit counts connections: whoever opens tens of thousands in ten seconds and says
nothing still takes memory, until the time to read ends.

With 2,048 connections the change makes no difference: 12 s at 10,000 a second, in turns, 99% of the answers under 579, 325 and 259 ms before, and 179, 349 and 238 after.

```bash
docker compose up -d --build --wait
docker run --rm --network container:position-ingest-receiver-1 --entrypoint connections position-ingest -vehicles 50000
```

## 100,000 positions a second

What costs is the packet, and not the position. So the first step is in the device: **send ten positions every ten seconds in place of one each second.**

| 100,000 a second, ten in each packet, for 15 s | Accepted | To disk, 99% under | Left to save at the end | Missing |
|---|---|---|---|---|
| Run 1 | all, 9,907 packets a second | 1 s | 1.1 s | 0 of 1,500,000 |
| Run 2 | all, 8,798 packets a second: late | 6 s | 5.5 s | 0 of 1,500,000 |

That is the limit of this laptop, and not a rate to work at. The price is that "where is it now" is up to ten seconds older.

With one position in each packet, one computer of this size takes some 19,000 a second ([`queue.md`](load/queue.md)). By reckoning, 100,000 would ask for:

- **receivers**: some five cores of them. They keep nothing, so there can be any number behind a balancer;
- **processors**: some three. Any number can read from one queue, because the order does not matter (ADR 1.1.0001);
- **the queue**: a queue does its work [on one core](https://www.rabbitmq.com/docs/queues) of the server that leads it, however many there are. More queues, with the packets spread over
  them in any way, for the same reason as the processors;
- **the database**: 0.8 of a core at 19,000, so some five, and the next section.

## More than one database

The identity begins with the minute, so everything that arrives now goes to the same place. On one computer that is what makes it fast. Split by the identity as it is, **one server
would take all the writing** while the others hold the past. Tried with two servers of MongoDB 9.0.9 and 2,000 positions sent twice:

| Split by | Where they went | Sent again | What it costs |
|---|---|---|---|
| the identity as it is | all on one server | refused, 2,000 of 2,000 | nothing is gained |
| the vehicle, hashed | 1,011 and 989 | refused, 2,000 of 2,000 | MongoDB makes a second index, in no useful order. An index out of the order of arrival is what made this history slow before ([ADR 1.3.0001](adr/1_3_0001-the-history-is-kept-in-the-order-of-minute-vehicle-moment.md)) |

**What I would do**, and did not build: put a number in front of the identity, `{p, m, v, s}`, with `p` taken from the name of the vehicle, and split by it. Each server then
writes in the order of arrival, there is no other index, a repeated position goes to the same server, and a read knows from the vehicle which one to ask. It changes the
identity, so it is a new history and a copy of the old one.

Before that comes a set of three copies of the database and of the broker, which is about not losing a disk, and not about speed.

## Old positions

Nothing is deleted today. A day at 10,000 a second is 864 million positions, over 100 GB by reckoning.

The collections of this kind delete by themselves only when the identity [is a date](https://www.mongodb.com/docs/manual/core/clustered-collections/), and ours has the vehicle inside: asked to
expire after a second, MongoDB accepted the option and deleted nothing in 11 passes. **It is the price of an identity that does without an index.**

The way out is cheap for the same reason. The history is in the order of the minute, so the oldest is all together:

```js
db.positions.deleteMany({ _id: { $lt: { m: new Date(Date.now() - 30 * 86400e3) } } })
```

It deleted 1,200,000 in 1.9 s, some 600,000 a second, with the data in memory: 60 times what arrives. Run every minute, it would keep the size steady. With the old data on
the disk it is slower, and how much was not measured.

## A good message in the dead letter queue

The broker gives up on a message after 20 failed deliveries, and a connection lost while the database works counts as one for whatever was in hand. Cut 21 times in a row, 20 good positions
were set aside. They are not lost: they are in `positions.dead`. But nothing tells anybody except the length of that queue: `processor_messages_set_aside_total` counts only what
the processor could not read.

The broker itself gives them back, with no program of ours:

```bash
docker compose exec rabbitmq rabbitmq-plugins enable rabbitmq_shovel
docker compose exec rabbitmq rabbitmqctl set_parameter shovel give-back '{"src-uri":"amqp://","src-queue":"positions.dead","dest-uri":"amqp://","dest-queue":"positions","src-delete-after":"queue-length","ack-mode":"on-confirm"}'
```

It moves what is there at that moment and ends. Tried with a good message and one that is not a packet: the first was saved, and the second came back to `positions.dead`. Giving back something that is
already saved changes nothing. In a real system an alert on the length of that queue comes before any of this.

## What this page does not show

- Anything over a real network, or for longer than a minute.
- 50,000 connections with encryption, which costs more memory and more processor for each.
- The five cores of receivers, the queues in parallel and the number in front of the identity: those are reckonings.
