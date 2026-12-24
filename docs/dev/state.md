# State — updated on 2026-12-23

> **Rule of this file: state is REPLACED, never appended.** What happened lives in the `git log`.

## In flight

Nothing in flight. Stages 1.1 and 1.2 are done, in branches one on top of the other, all waiting to enter `develop`. The last
one, `fix/what-mongodb-confirms-is-kept`, holds everything. Next is Stage 1.3, `measurement`: a position can be read back,
and the target is held for ten minutes with a full database.

## Deploy obligations

None pending: nothing is deployed. One fact for every version is in `deploy-required.md`: the arguments of the queue.

## Waiting for a human decision

- MongoDB as a replica set of one member (ADR 1.2.0003), or alone and asked for one server and the disk: both keep what is
  confirmed. The set is a quarter slower and goes on being right with more servers.
- The merge into `develop`.
- The GitHub repository: created only when the owner says so.

## Uncorrected findings

- **At 10,000 positions a second the system does not recover from a minute without the database while the load goes on.**
  Nothing is lost, and one device in ten is told to try later. Stage 1.3 decides whether the target stands.
- **The memory limit of the broker acts before the limit of the queue.** Both refuse with `503` and lose nothing. Stage 1.4.
- **The computer stood still for some five seconds at 20:09 of 2026-12-23, and what caused it is not known.** It was outside
  this system, and gave 2,048 refusals in one run. Ruled out: a jump of the clock, and another load. The runs now record
  such pauses.
- **A jump of five seconds in the clock, in a run of the morning of 2026-12-23, has a likely cause and no proof**: two
  programs setting the clock of the same Linux, found by `charge-service` on the same computer and corrected at 15:18. No
  run after that shows a jump.
- **`tools/go-junit.mjs` can hide a test that kills the whole program** when another of the same package was already failing.
  The Go pack of the harness has it fixed; the copy here is to be replaced.

## Pointers

- the roadmap: `../roadmap.md`
- the lessons: `lessons-learned.md`
- what happened when each part was taken away: `../load/failures.md`
