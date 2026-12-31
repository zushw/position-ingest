# State — updated on 2026-12-31

> **Rule of this file: state is REPLACED, never appended.** What happened lives in the `git log`.

## In flight

The branch `fix/before-going-public`: what a review of the whole repository found, before it becomes public. Step 1 is done, and there is no next
Step yet.

## Deploy obligations

None pending: nothing is deployed. One fact for every version is in `deploy-required.md`: the arguments of the queue.

## Waiting for a human decision

- Whether lessons L13, L14 and L15 become questions of the skills `stage-plan` and `docs-close-the-stage`.
- Whether the receiver gets a limit of connections, and more memory. With one for each vehicle, 256 MB hold some 10,000 of the 50,000 (`../growth.md`).
- Whether a good message in the dead letter queue should be noticed by somebody, and not only be possible to give back (`../growth.md`).
- Making the GitHub repository public. It is private, and holds `develop`; `main` was not sent.

## Uncorrected findings

- **The last position of a vehicle went over the 50 ms wanted in one run of ten minutes of four**: 46, 46, 53 and, with the final code, 32 ms. It takes 160 to 212 beside programs
  that use a core or two. That it waits for a core is likely, and was not proven (`../load/profile.md`).
- **One run of the previous index saved 843 a second, and only half of the reason is shown.** Right after a load the disk is still
  writing it: that alone, repeated three times, gave from 4,264 to 5,962, and from 8,668 to 9,902 some 20 s later. The slow run
  came after 50 minutes of writing without a rest. That a disk 90% full gets slower then is likely, and was not tested.
  The history as it is kept since Stage 1.3 hardly reads the disk to save.
- **After a minute without the database the answers can be very late**, up to 42 s in one run of three, when the disk takes 20 ms or more
  to confirm in place of 1. The disk does not always bear a queue and a database writing side by side: small
  programs that write that way make it slow with nothing of the project running, and with the queue in memory the answers are not late. What the disk does inside in that time is not
  known; it is nearly full, which was already a suspect above (`../load/queue.md`).
- **The computer stood still for some five seconds at 20:09 of 2026-12-23, and what caused it is not known.** It was outside
  this system, and gave 2,048 refusals in one run. Ruled out: a jump of the clock, and another load. The runs now record
  such pauses.
- **A jump of five seconds in the clock, in a run of the morning of 2026-12-23, has a likely cause and no proof**: two
  programs setting the clock of the same Linux, found by `charge-service` on the same computer and corrected at 15:18. No
  run after that shows a jump.
- **Three very late runs of the night of 2026-12-30 were all with the version after Stage 1.5.** 40 loads in turns, none slow, and the same bytes on the disk show no link; it cannot be
  ruled out (`../load/profile.md`).

## Pointers

- how this grows: `../growth.md`
- the roadmap: `../roadmap.md`
- the lessons: `lessons-learned.md`
- the target, measured: `../load/results.md`
- the improvement, before and after: `../load/profile.md`
- what happened when each part was taken away: `../load/failures.md`
