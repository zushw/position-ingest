# State — updated on 2026-12-24

> **Rule of this file: state is REPLACED, never appended.** What happened lives in the `git log`.

## In flight

Stage 1.3, `measurement`, has its plan written and waits for approval: `../stages/1.3-measurement/technical.md`. Stages 1.1
and 1.2 are done and in `develop`.

## Deploy obligations

None pending: nothing is deployed. One fact for every version is in `deploy-required.md`: the arguments of the queue.

## Waiting for a human decision

- The plan of Stage 1.3 and its five choices. The first one changed on 2026-12-24, after every way of
  keeping the history was measured side by side.
- Making the GitHub repository public. It is private, and holds `develop`; `main` was not sent.

## Uncorrected findings

- **The target is not met in the real case.** With 50 million positions stored and the same vehicles sending again, the database
  alone saves from 843 to 10,396 a second, as the disk allows, and the target is 10,000 all the time. Every number published so
  far used vehicles invented in the run, which is the easy case. The plan of Stage 1.3 begins with the correction.
- **One run of the present index saved 843 a second, and only half of the reason is shown.** Right after a load the disk is still
  writing it: that alone, repeated three times, gave from 4,264 to 5,962, and from 8,668 to 9,902 some 20 s later. The slow run
  came after 50 minutes of writing without a rest. That a disk 90% full gets slower then is likely, and was not tested.
  The way proposed in Stage 1.3 hardly reads the disk to save.
- **The memory limit of the broker acts before the limit of the queue.** Both refuse with `503` and lose nothing.
  At 10,000 positions a second, a minute without the database reaches it for 6 s. Stage 1.4.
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
