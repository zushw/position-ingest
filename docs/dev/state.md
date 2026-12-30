# State — updated on 2026-12-29

> **Rule of this file: state is REPLACED, never appended.** What happened lives in the `git log`.

## In flight

Stage 1.4 is done on `feat/stage-1-4-experiments`, which is on GitHub and not yet in `develop`. The queue stays, the processor is what
limits the entry, and a minute without the database refuses nothing. Stages 1.1, 1.2 and 1.3 are in `develop`. Next is Stage 1.5,
one improvement found with `pprof` and the final README; it has no plan yet.

## Deploy obligations

None pending: nothing is deployed. One fact for every version is in `deploy-required.md`: the arguments of the queue.

## Waiting for a human decision

- Opening the pull request of `feat/stage-1-4-experiments` into `develop`.
- Making the GitHub repository public. It is private, and holds `develop`; `main` was not sent.

## Uncorrected findings

- **The last position of a vehicle is at the edge of the 50 ms wanted**, with 99% under 46, 46 and 53 ms in the three runs of the
  target. The four cores of Docker are almost all in use then; that this is the reason was not proven, though taking the processor away does make
  reads slower (`../load/results.md`). Stage 1.5.
- **One run of the previous index saved 843 a second, and only half of the reason is shown.** Right after a load the disk is still
  writing it: that alone, repeated three times, gave from 4,264 to 5,962, and from 8,668 to 9,902 some 20 s later. The slow run
  came after 50 minutes of writing without a rest. That a disk 90% full gets slower then is likely, and was not tested.
  The history as it is kept since Stage 1.3 hardly reads the disk to save.
- **After a minute without the database the answers can be very late**, up to 42 s in one run of three, when the disk takes 20 ms or more
  to confirm in place of 1. That a slow disk does it was shown by holding it slow on purpose; why it gets slow by itself for a
  minute was not found, nor whether the limit of 64 MiB makes it more frequent: 4 runs of 7 with it, 1 of 6 with the old one, too few
  to tell (`../load/queue.md`). The disk is 89% full, which was already a suspect above.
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
- the target, measured: `../load/results.md`
- what happened when each part was taken away: `../load/failures.md`
