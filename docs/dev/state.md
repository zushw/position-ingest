# State — updated on 2026-12-30

> **Rule of this file: state is REPLACED, never appended.** What happened lives in the `git log`.

## In flight

Stage 1.5 is done on `feat/stage-1-5-tuning`, **not sent**, and with it Step 1. The program that saves uses a fifth less CPU, and the README is the
final one. Stages 1.1 to 1.4 are in `develop`. There is no next Step yet.

## Deploy obligations

None pending: nothing is deployed. One fact for every version is in `deploy-required.md`: the arguments of the queue.

## Waiting for a human decision

- Sending the branch of Stage 1.5, and its pull request into `develop`.
- One line of `CLAUDE.md`: `node --test tools/` does not run with Node 25; it is `node --test "tools/*.test.mjs"`.
- Whether lessons L13, L14 and L15 become questions of the skills `stage-plan` and `docs-close-the-stage`.
- Making the GitHub repository public. It is private, and holds `develop`; `main` was not sent.

## Uncorrected findings

- **The last position of a vehicle went over the 50 ms wanted in one run of ten minutes of four**: 46, 46, 53 and, with the final code, 32 ms. It takes 160 to 212 beside programs
  that use a core or two. That it waits for a core is likely, and was not proven (`../load/profile.md`).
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
- **Three very late runs of the night of 2026-12-30 were all with the version after Stage 1.5.** 40 loads in turns, none slow, and the same bytes on the disk show no link; it cannot be
  ruled out (`../load/profile.md`).

## Pointers

- the roadmap: `../roadmap.md`
- the lessons: `lessons-learned.md`
- the target, measured: `../load/results.md`
- the improvement, before and after: `../load/profile.md`
- what happened when each part was taken away: `../load/failures.md`
