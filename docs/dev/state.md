# State — updated on 2026-12-24

> **Rule of this file: state is REPLACED, never appended.** What happened lives in the `git log`.

## In flight

Nothing. Stages 1.1 and 1.2 are in `develop`; Stage 1.3, `measurement`, is done on `feat/stage-1-3-measurement`, which was not
pushed. Next is Stage 1.4: the system with and without the queue, what limits the entry, and the memory of the broker.

## Deploy obligations

None pending: nothing is deployed. One fact for every version is in `deploy-required.md`: the arguments of the queue.

## Waiting for a human decision

- The push of Stage 1.3, and its pull request into `develop`.
- Whether the old measurement database, about 35 million simulated positions, is deleted. Nothing uses it any more.
- Making the GitHub repository public. It is private, and holds `develop`; `main` was not sent.

## Uncorrected findings

- **The last position of a vehicle is at the edge of the 50 ms wanted**, with 99% under 46, 46 and 53 ms in the three runs of the
  target. The four cores of Docker are almost all in use then; that this is the reason was not proven. Stage 1.5.
- **Reads of the past are refused when another heavy program uses the computer**, at a load that alone it holds with ease. The disk is
  the likely reason, not proven.
- **One run of the previous index saved 843 a second, and only half of the reason is shown.** Right after a load the disk is still
  writing it: that alone, repeated three times, gave from 4,264 to 5,962, and from 8,668 to 9,902 some 20 s later. The slow run
  came after 50 minutes of writing without a rest. That a disk 90% full gets slower then is likely, and was not tested.
  The history as it is kept since Stage 1.3 hardly reads the disk to save.
- **The memory limit of the broker acts before the limit of the queue.** Both refuse with `503` and lose nothing.
  At 10,000 positions a second, a minute without the database reaches it for 3 to 5 s. Stage 1.4.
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
