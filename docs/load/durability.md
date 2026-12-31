# When MongoDB says "saved" and it is not

Measured on 2026-12-23 and 24 with MongoDB 9.0.9 and 8.0.40, driver for Go 2.11.0, in Docker on the computer described in
[`failures.md`](failures.md).

## What was seen

Killing the database under load lost 48 positions that it had confirmed: one batch, sent within 0.04 s of the death. The
processor had told the queue to forget them. Taken apart from this system, the same happened with the driver alone.

## The cause

A client that asks for the **majority**, on a MongoDB that runs **alone**, is answered before the write is on the disk.

1. For a write that wants the journal, MongoDB waits for the journal only when it asks for one server. When it asks for the
   majority it **starts** the sync and does not wait, because "waiting for replication with j:true already tracks the durable
   point": [`write_concern.cpp`, lines 394 to 412](https://github.com/mongodb/mongo/blob/r9.0.9/src/mongo/db/write_concern.cpp#L394-L412).
2. The majority always counts as having others to wait for, whatever the server is:
   [`write_concern_options.cpp`, line 200](https://github.com/mongodb/mongo/blob/r9.0.9/src/mongo/db/write_concern_options.cpp#L200-L203).
3. The replication that should do the waiting returns at once when there is no replica set:
   [`replication_coordinator_impl.cpp`, line 2450](https://github.com/mongodb/mongo/blob/r9.0.9/src/mongo/db/repl/replication_coordinator_impl.cpp#L2448-L2452).

So nobody waits. The [documentation](https://www.mongodb.com/docs/manual/reference/write-concern/) says that a lone MongoDB
confirms these writes from the journal on disk; the code and the measurements say otherwise.

## How it was proven

**Without killing anything.** A client that waits for each answer gets at most one per sync of the disk. With four of them,
more than four confirmations per sync means that somebody was answered early.

| MongoDB | Asked for | Confirmations per sync, with 4 clients |
|---|---|---|
| 9.0.9 alone | majority and journal | **49** |
| 8.0.40 alone | majority and journal | **38** |
| 9.0.9 alone | one server and journal | 2 |
| 8.0.40 alone | one server and journal | 2 |
| 9.0.9 set of one member | majority | 2 |

**In the journal itself.** Between the death and the return, none of the 123 lost documents was in the journal files, and 60 of
60 documents that were kept were found there.

**By a prediction that only this cause makes.** On a lone MongoDB, asking for what looks like less (one server) should lose
nothing, and asking for more (the majority) should lose. Killed while writing:

| MongoDB alone | Rounds | With loss |
|---|---|---|
| 9.0.9, one server and journal | 28 | **0** |
| 8.0.40, majority and journal | 28 | **24** |

`sh load/durability.sh` repeats it with two databases that differ only in what they are asked for. In 45 s, the one asked for
the disk lost nothing in 9 kills, and the one asked for the majority lost in 3 of 9. The script asks through the
driver alone. `TestConfirmedMeansOnTheDisk` in `internal/store/store_test.go` holds it in the suite for the two writes of this system, by counting syncs.

## The way out

The request was wrong, and not the database. What this system needs is the disk, and it was asking for a number of servers.
`writeconcern.Journaled()` asks for the disk and nothing else. How many servers must have it is left to
[the default of the database](https://github.com/mongodb/mongo/blob/r9.0.9/src/mongo/db/write_concern.cpp): one when it is
alone, the majority in a replica set.

A third of the rounds sent new documents, a third repeated one that somebody else had just written, and a third found a newer
position and changed nothing, because the queue delivers twice and "I have it already" also makes it forget.

| Killed while writing | Asked for the disk | Asked for the majority |
|---|---|---|
| alone | 0 of 11 with loss, and 0 of 9 with `load/durability.sh` | 30 of 52 with loss, in three runs of `load/durability.sh` |
| a set whose [`writeConcernMajorityJournalDefault`](https://www.mongodb.com/docs/manual/reference/replica-configuration/) is off | 0 of 9 | **5 of 5** without naming the disk, 0 of 6 naming it |
| a set of three: the main one dies, another takes over | 0 of 1,500 documents | 0 of 1,500 documents |
| the same, with the others out of reach for 3 s before | 0 of 695 documents | 0 of 605 documents |

Asked for **one server** and the disk, the last line lost 1,032 of the last 1,500: that is why the number is left out instead
of being written as one.

## The other ways

| | What came out |
|---|---|
| a replica set of one member, asked for the majority | loses nothing while its setting is on. It was built and taken out: more parts and less speed |
| the database syncing every 1 ms instead of 100 | 6 kills in 9 with loss: shorter, and not closed |
| waiting for the disk once a batch | as safe, and no faster |
| stopping the database calmly | nothing lost in 4, and it does not help when it dies |

`Save` of this project, history and last positions, batches of 500 from four workers, 5 s, positions a second:

| Round | Alone, the disk | Alone, once a batch | Set of one, the majority and the disk |
|---|---|---|---|
| 1 | 32,560 | 29,025 | 27,169 |
| 2 | 30,376 | 32,674 | 11,711 |
| 3 | 31,865 | 30,626 | 24,629 |

Why the set varied so much was not looked into. After the same writes it used 624 MB of disk, and the lone database 272 MB.

**Not tested:** a power cut. A `kill -9` ends the program and not the computer, and what the system had been given is still written. What a power cut depends on is
whether each confirmation waited for the disk, and that was counted on both sides:

- MongoDB, by `TestConfirmedMeansOnTheDisk`, above;
- RabbitMQ, on 2026-12-31, version 4.4.2: with one publisher that waits for each answer, 500 confirmations came with 1,031, 1,000 and 1,000 flushes of the disk, in three rounds, where an idle
  2 s has 2 to 4. The [page on quorum queues](https://www.rabbitmq.com/docs/quorum-queues) speaks of a majority of the copies and does not say that the disk is waited for; the broker, asked, says
  `wal_sync_method => datasync`.

That the disk keeps what it said it had kept is up to the disk.
