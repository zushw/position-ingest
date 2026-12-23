---
id: 1_2_0003
status: accepted
date: 2026-12-23
bounded_context: ingest
context_stage: 1.2
supersedes:
superseded_by:
---

# 1.2.0003 — MongoDB runs as a replica set, even with one member

## Context

The queue forgets a message when the database confirms it. A MongoDB that runs alone was seen confirming writes and not
having them after being killed, in 19 of 29 rounds, asked for the journal and all
([`docs/load/durability.md`](../load/durability.md)). A replica set of a single member lost nothing in the same rounds.

## Decision

The database is a replica set of one member. The system asks what it is when it connects, and refuses one that is alone.

## Consequences

**What this forces:**
- a set has to be told that it is one, once: the `mongo-set` service of Compose does it;
- clients outside Docker need `directConnection=true`, because the set answers with the name of its member.

**What this costs:**
- every write also goes to the record of operations of the set, limited to 1 GB of disk. Emptying a backlog of a minute took
  29 s instead of 13 s.

**Where this is verified:**
- `load/durability.sh`, which fails if the set loses anything, and the kills in `docs/load/failures.md`;
- `internal/store/store.go`, `mustBeSet`: no test, because the suite has only a set to talk to.

## Alternatives refused

- Stay alone and ask for the journal in words — lost as well.
- Acknowledge the queue some time after saving — hides the loss behind a number that nothing gives.
