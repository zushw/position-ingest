---
id: 1_2_0003
status: accepted
date: 2026-12-24
bounded_context: ingest
context_stage: 1.2
supersedes:
superseded_by:
---

# 1.2.0003 — MongoDB is asked for the disk, and not for a number of servers

> **Erratum, 2026-12-30:** since Stage 1.5 the history goes as a command, which does not take the request from the client: it is written in
> the command, `{j: true}`, the same that `writeconcern.Journaled()` sends. `load/durability.sh` compares the two requests with the
> driver alone, and does not go through that command.

## Context

The queue forgets a message when the database confirms it, so "saved" has to mean "on the disk". The writes asked for the
majority of the servers. A MongoDB that runs alone answers that before the write is on the disk: it starts the sync and leaves
the waiting to the replication, which it does not have. A run that killed it lost 48 confirmed positions. The cause, with the
lines of its source and the proof, is in [`docs/load/durability.md`](../load/durability.md).

## Decision

The writes ask only for the disk: `writeconcern.Journaled()`. MongoDB runs alone.

## Consequences

**What this forces:**
- nothing in the database, and nothing to prepare before it is used.

**What it leaves open:**
- how many servers have to have the write is what the database says by default. Alone, it is that one. In a replica set it is
  the majority, unless the set has too many arbiters or somebody changed its default. Whoever creates a set has to look at it;
- one server does not keep the system working when it dies. That takes three;
- a power cut was not tried.

**Where this is verified:**
- `internal/store/store_test.go`, `TestConfirmedMeansOnTheDisk`: counts confirmations and syncs of the disk, and fails with
  the majority;
- `load/durability.sh`, and the kills in `docs/load/failures.md`.

## Alternatives refused

- **A replica set of one member, asked for the majority.** It makes the wrong request work by changing the database. It was
  built and taken out: a service to declare the set, a check at the start, special addresses, less speed and twice the disk.
- **Asking for one server and the disk.** The same on a lone database. In a set of three, 1,032 confirmed writes were gone
  when another server took over; asking only for the disk lost none.
- **The database syncing every 1 ms instead of 100.** It makes the interval shorter and does not close it: 6 kills in 9 lost.
- **Waiting for the disk once a batch.** As safe, no faster that could be measured, and one more thing to get right.
