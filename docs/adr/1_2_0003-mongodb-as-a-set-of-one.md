---
id: 1_2_0003
status: proposed
date: 2026-12-23
bounded_context: ingest
context_stage: 1.2
supersedes:
superseded_by:
---

# 1.2.0003 — MongoDB runs as a replica set, even with one member

## Context

The queue forgets a message when the database confirms it. Asked for the majority, a MongoDB that runs alone confirms before
the write is on the disk: it starts the sync of the journal and leaves the waiting to the replication, which it does not
have. A run that killed it lost 48 confirmed positions. The cause, with the lines of its source and the proof, is in
[`docs/load/durability.md`](../load/durability.md).

## Decision

The database is a replica set of one member, and the writes ask for the majority and, in words, for the disk. The system asks
what the database is when it connects, and refuses one that is alone.

The words matter: without them a setting of the set decides whether the majority means the disk, and with it off 5 kills in 5
lost confirmed positions.

## Consequences

**What this forces:**
- a set has to be told that it is one, once: the `mongo-set` service of Compose does it;
- clients outside Docker need `directConnection=true`, because the set answers with the name of its member.

**What this costs:**
- about a quarter of the speed of saving, against a lone database that also waits for the disk: 20,000 positions a second
  instead of 27,000;
- up to 1 GB of disk for the record of operations;
- one member does not keep the system working when its server dies. That takes three.

**Where this is verified:**
- `internal/store/store_test.go`, `TestConfirmedMeansOnTheDisk`: counts confirmations and syncs of the disk, also with that
  setting off;
- `load/durability.sh`, and the kills in `docs/load/failures.md`.

## Alternatives refused

- Alone, asking for one server and the disk — it also loses nothing, it is faster and it needs less: no step to declare the
  set. Refused because it holds only while there is one server. With three, when another took over, 1,032 confirmed positions
  were gone. If the target of speed cannot be met with the set, this is the first thing to look at again.
- Alone, asking for the majority — what there was: confirms before the disk.
