# State — updated on 2026-12-23

> **Rule of this file: state is REPLACED, never appended.** What happened lives in the `git log`.

## In flight

Nothing in flight. Stages 1.1 and 1.2 are done, in four branches one on top of the other, all waiting to enter `develop`:
`chore/harness`, `fix/stage-1-1-review`, `feat/stage-1-2-failures` and `fix/hold-nothing-while-the-database-is-away`. Next is Stage 1.3, `measurement`: a position can be
read back, and the target is held for ten minutes with a full database.

## Deploy obligations

None pending: nothing is deployed. One fact for every version is in `deploy-required.md`: the arguments of the queue.

## Waiting for a human decision

- The merge of the four branches into `develop`.
- The GitHub repository: created only when the owner says so.

## Uncorrected findings

- **The runs in `docs/load/failures.md` with the database away are from before ADR 1.2.0002** (the processor holds messages
  only while the database works). They are to be taken again, when the computer is free.
- **The memory limit of the broker acts before the limit of the queue**, near 700,000 messages. Nothing is lost: both refuse
  with `503`. To decide in Stage 1.4.
- **`tools/go-junit.mjs` can hide a test that kills the whole program** when another of the same package was already failing.
  The Go pack of the harness has it fixed; the copy here is replaced when the pack is merged there.

## Pointers

- the roadmap: `../roadmap.md`
- the lessons: `lessons-learned.md`
- what happened when each part was taken away: `../load/failures.md`
