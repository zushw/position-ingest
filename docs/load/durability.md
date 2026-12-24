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

## The two ways out, put to the test

Solution A is a set of one member asked for the majority **and the disk**. Solution B is a lone database asked for one server
and the disk. Each was attacked on 2026-12-23 with MongoDB 9.0.9.

**Killed while writing, with one server.** A third of the rounds sent new documents, a third repeated one that somebody else
had just written, and a third found a newer position and changed nothing, because the queue delivers twice and "I have it
already" also makes it forget.

| | Rounds | With loss | Confirmed documents lost |
|---|---|---|---|
| B | 14 | 0 | 0 of 6,939 |
| A, without naming the disk | 14 | 0 | 0 of 5,882 |
| the same, in a set with `writeConcernMajorityJournalDefault` off | 5 | **5** | **480 of 7,399** |
| A, in that same set | 6 | 0 | 0 of 2,554 |

The third line was a hole in this system: that
[setting of the set](https://www.mongodb.com/docs/manual/reference/replica-configuration/) decides whether the majority means
the disk or only the memory, and nothing here would have noticed it. The disk is now asked for in words.

**With three servers.** The main one is killed and another takes over; then the first comes back.

| | Killed | The other two out of reach for 3 s, then killed |
|---|---|---|
| one server and the disk | 0 of 476 lost | **1,032 of the last 1,500 lost**, and still lost when the first came back |
| majority | 0 of 1,500 lost | 0 of 605 lost |

So B is wrong from the moment that another server can take over, as the documentation of
[rollbacks](https://www.mongodb.com/docs/manual/core/replica-set-rollbacks/) says. With two of the three servers gone, the set
stopped accepting writes.

**What each costs.** `Save` of this project, history and last positions, batches of 500 from four workers, 6 s, three rounds:

| | Positions a second | Average |
|---|---|---|
| B | 27,440 · 28,103 · 26,596 | 27,400 |
| A, without naming the disk | 23,043 · 17,684 · 19,316 | 20,000 |
| A | 22,520 · 17,603 · 20,885 | 20,300 |

- **A is about a quarter slower than B.** Naming the disk costs nothing that could be measured.
- To accept writes again after being killed with 250,000 positions just written: A 2.1 to 2.6 s, B 1.1 to 3.2 s. No
  difference can be told from three rounds.
- After the same writes, A used 624 MB of disk and B 272 MB. The difference is the record of operations of the set, which is
  limited to 1 GB.

A was chosen: it loses nothing with one server and goes on losing nothing when others come, and MongoDB
[tells people](https://www.mongodb.com/docs/manual/tutorial/convert-standalone-to-replica-set/) to always use a set in
production. A set of **one** member does not keep working when its server dies: for that it takes three.

**Not tested:** a power cut. A `kill -9` ends the program and not the computer. Both solutions wait for the sync of the disk,
which is what a power cut depends on.
