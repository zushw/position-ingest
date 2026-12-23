# When MongoDB says "saved" and it is not

Measured on 2026-12-23 with MongoDB 9.0.9 and 8.0.40, driver for Go 2.11.0, in Docker on the computer described in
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

`sh load/durability.sh` repeats the comparison between a lone database and the set, and
`TestConfirmedMeansOnTheDisk` in `internal/store/store_test.go` holds it in the suite by counting syncs.

## The two ways out, and what they cost

Batches of 500 with a unique index, from four clients, average of three runs of 8 s:

| | Positions a second | |
|---|---|---|
| alone, majority | 146,000 | does not wait for the disk |
| alone, one server and journal | 98,000 | correct |
| set of one member, majority | 86,000 | correct |

Most of the difference is waiting for the disk, which is the work that was being skipped. The set was chosen: it is how
MongoDB is run in production, and the same request stays right if more members come. Asking for one server is right only
while there is one.

**Not tested:** a power cut. A `kill -9` ends the program and not the computer.
