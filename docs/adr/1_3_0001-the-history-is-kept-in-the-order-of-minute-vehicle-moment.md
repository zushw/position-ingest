---
id: 1_3_0001
status: accepted
date: 2026-12-24
bounded_context: ingest
context_stage: 1.3
supersedes:
superseded_by:
---

# 1.3.0001 — A position is identified by minute, vehicle and moment inside the minute, and there is no other index

> **Erratum, 2026-12-24:** under *Where this is verified*, a read of an hour may examine one position of another vehicle
> for each minute, the one that tells the range of that minute to stop; not none.

## Context

The history had a unique index by vehicle and time, which keeps it in the order of the vehicle. Each round of the same
50,000 vehicles touched 50,000 distant places of it. With 50 million positions stored it saved from 843 to 10,396 a
second, with the state of the disk; without an index by vehicle, 46,476. The measurements and their conditions are in
[the plan of Stage 1.3](../stages/1.3-measurement/technical.md).

## Decision

The identity of a position is `_id = {m, v, s}`: the minute of the device's time, the vehicle, and the milliseconds inside
the minute, in that order. `positions` is a clustered collection on it, so the positions are stored in that order, and
it has no other index. A period of one vehicle is read as one range of identities for each minute, and put in order by
the reader.

## Consequences

**What this forces:**
- every read of the history says the minutes it wants; "everything of a vehicle" has no shortcut;
- each minute is a range: given a list of identities, or no bounds for each minute, MongoDB 9.0 reads from the first
  to the last, other vehicles included;
- the database is not asked for the order, which made it read the whole collection.

**What this costs:**
- an hour is 60 small reads, sent as one request;
- a database from before this decision cannot be used: opening it fails, and nothing is migrated;
- a device that sends hours late writes in an old minute, which is not in memory.

**Where this is verified:**
- `internal/store/store_test.go`: the first and last millisecond of a minute, a time zone, the order of the fields; a
  read of an hour examines no position of another vehicle; no index beside the history.

## Alternatives refused

- Time and vehicle — as fast to save, and an hour of one vehicle passes by the positions of all of them: 7 s.
- Minute, vehicle and whole time — the minute said twice; 9% more disk for the same speed.
- One record for each vehicle and minute — each save writes again what the record has, and saves 30% less.
- An index with a period in front, beside the record — one more structure, and slower to read.
- A key that expires, apart from the position — a fall between the two writes loses it or stores it twice.
- A time series collection — MongoDB gives it no unique index.
