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

The database is a replica set of one member, and the writes ask for the majority. The system asks what the database is when it
connects, and refuses one that is alone.

## Consequences

**What this forces:**
- a set has to be told that it is one, once: the `mongo-set` service of Compose does it;
- clients outside Docker need `directConnection=true`, because the set answers with the name of its member.

**What this costs:**
- about a third of the speed of writing, nearly all of it for waiting for the disk, which was being skipped. The record of
  operations of the set is about a tenth.

**Where this is verified:**
- `internal/store/store_test.go`, `TestConfirmedMeansOnTheDisk`: counts confirmations and syncs of the disk;
- `load/durability.sh`, and the kills in `docs/load/failures.md`.

## Alternatives refused

- Alone, asking for one server and the journal — correct too, and about a tenth faster. It becomes wrong, without a sign, the
  day the database gets a second member.
- Alone, asking for the majority — what there was: confirms before the disk.
