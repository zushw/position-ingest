# State — updated on 2026-12-23

> **Rule of this file: state is REPLACED, never appended.** What happened lives in the `git log`.

## In flight

Two branches, one on top of the other, both waiting to enter `develop`: `chore/harness` installs the harness, and
`fix/stage-1-1-review` fixes what the review of Stage 1.1 found and holds the plan of Stage 1.2, `failures`.

## Deploy obligations

None: nothing is deployed.

## Waiting for a human decision

- The plan of Stage 1.2 ([`technical.md`](../stages/1.2-failures/technical.md)), rewritten after its
  first version was attacked with experiments. Four proposals in it are the owner's to decide.
- The merge of the two branches into `develop`.
- The GitHub repository: created only when the owner says so.

## Uncorrected findings

- **The load generator may say that the processor started again when it did not**: it compares a start time that Docker on
  Windows moves when it corrects its clock. Task 1 of Stage 1.2.
- **With the broker away the devices get no answer instead of `503`**, because the receiver ends. Task 3 of Stage 1.2.
- **The limit of the queue does not bound the disk**: it counts messages, whatever their size. Task 4 of Stage 1.2.
- **A closed publish channel would answer `503` until a restart** — fixed in the code by watching each channel, with no
  test: no ordinary way to trigger it was found.
- **The harness contradicts itself**: its runbook asks to change the `paths:` of `.claude/rules/testing.md`, and its
  hooks test fails when they change. It belongs to the `zushw/harness` repository.

## Pointers

- the roadmap: `../roadmap.md`
- the lessons: `lessons-learned.md`
