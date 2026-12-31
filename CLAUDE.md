# CLAUDE.md — position-ingest

Takes vehicle positions in at high volume: Go receives, RabbitMQ holds, Go saves in batches to MongoDB, and every
claim about speed or loss is measured.

The entry point. Loaded in every session, so it is short: only what **always changes behaviour**
goes here. **Ceiling: 200 lines** — the number from the official Claude Code guidance (*"target
under 200 lines per CLAUDE.md file"*), not a choice of ours. What really restricts is not the count:
it is the official list of what does **not** belong here — nothing derivable from the code, nothing
that applies to one file type only (that goes to `.claude/rules/`), nothing that is a multi-step
procedure (that goes to a skill). A phase procedure lives in a skill; a per-file-type rule lives in
`.claude/rules/`; the long *why* of each rule lives in `docs/dev/history/`.

**Language:** code, schema, routes, DTOs and commit messages in **English**; process documentation,
business rules, skills and plans in **English**.

---

## 1. Inviolable principles

1. **Understand before writing.** No line of code before the problem has been restated in the
   agent's words and confirmed — a paraphrase of the request does not count.
2. **Do not decide alone what is material.** A decision with a real alternative and a lasting
   consequence is the human's; the agent proposes and **recommends**. The list of what is material
   is in `.claude/rules/material-forks.md`.
3. **Plan before execution**, and nothing implemented without explicit approval.
4. **Strict scope.** Only what the plan needs. Outside the files it listed, a small change that is easy to undo is made and recorded as a `[deviation]`; a contract, stored data or anything irreversible → stop and ask.
5. **No evidence, no gate.** "The tests pass" without pasted output is an empty claim.
6. **A contradiction is never silenced** — the higher source wins (§4) and the contradiction goes
   back to the human.
7. **A rule with status `DEFECT` is not a bug to fix in passing.** `DEFECT` is a catalogued defect
   and `PENDING` is a locked decision; neither is resolved inside a task that was about something
   else.
8. **A cited identifier comes with a sentence saying what it is** — never `BR-XXX-57` alone. The
   numbering spaces of a project **collide** (an audit blocker `B1` and a decision `D9` can share
   a name with something in another repository). It applies in chat, in the plan, in the commit and
   in the card.
9. **Where the release branch deploys on push, say so here**, in one line: what happens between a
   commit and production, and whether anything tests it on the way. There may be no net.
10. **New work is born from the integration branch; the release branch is the release.** PRs point
    at the integration branch; integration → release is the act of publishing. Say whether branch
    protection exists — if it does not, this is an agreement, not an enforcement.

---

## 2. Stack and commands

Go 1.27, RabbitMQ 4.4, MongoDB 9.0, all in Docker Compose.

| for | command | note |
|---|---|---|
| quick tests | `go test ./...` | skips what needs a database |
| full suite | `docker compose run --rm test` | real services and the race detector; a Stage closes on this one |
| suite gate by name | `node tools/test-baseline.mjs` | compares failures with `test-baseline.json` |
| vet and format | `go vet ./...`, `gofmt -d .` | the hooks run both |
| run | `docker compose up -d --build --wait` | receiver on 8090, processor metrics on 8091, broker panel on 15672 |
| measure | `docker compose run --rm loadgen -rate 10000 -duration 15s` | never from Windows: its port forwarding drops connections first |
| documentation gate | `node tools/docs-check.mjs` | plain Node |
| hooks test | `node tools/hooks-test.mjs` | plain Node |
| the Go support of the hooks | `node --test "tools/*.test.mjs"` | `tools/stacks/go.mjs` is this project's, not the harness's |

This machine is shared: one heavy run at a time, at most 2 test processes, Docker capped at 4 GB and 4 cores. Do not
raise the cap without asking. Stop the containers and Docker Desktop when done.


---

## 3. The phases, and who executes each one

| Phase | What it is | Who executes |
|---|---|---|
| 0 · Understanding | clean tree, problem restated, map of the files, uncertainties | skill `phase-0-understanding` |
| 0.5 · Defect | **not a phase of every piece of work** — only when the report is "it is broken / slow". A red loop **before** any theory, and before the plan | skill `bug-diagnosis` |
| 1 · Questions | material forks, grouped, with a recommendation | which and in what order: skill `interview-in-rounds` · how to word: skill `explain-to-the-human` |
| 2 · Plan | tier, acceptance criteria, pre-flight, atomic tasks, docs to touch | skill `stage-plan` |
| 2.5 · Screens | only when a screen is to be built or redesigned: two to three prototypes, and the human picks one | skill `screen-prototypes` |
| Any · Diagrams | a flow, an architecture or a sequence that has to be drawn | skill `draw-diagrams` |
| 3 · Execution | strict scope, one commit per task, labelled deviations | `.claude/rules/git-and-delivery.md` |
| 3 · Who writes the code | a Stage heavy in reading and output goes whole to one subagent, the rest stays in the conversation | skill `task-routing` |
| 4 · Audit | criteria and risks in writing + clean-context pass where it applies + disposition | skill `phase-4-audit` |
| 4.5 · Docs close the Stage | interrogate the plan section by section, answer with a command | skill `docs-close-the-stage` |
| 4.5 · Card in another repo | a contract that forces the consuming apps to change | skill `cross-service-impact` |
| 5 · Report | the format, and the request for approval to push | skill `final-report` |

**The human asks for one `stage-runner` subagent for each Stage that meets the conditions of the
`task-routing` skill**, without asking again each time. Some agent tools call a subagent only when
asked; delete this sentence to be asked each time.

**Every phase with a gate starts by reading the lessons of its phase in
`docs/dev/lessons-learned.md` and ends by writing there if something escaped.** A lesson is only
learned when it has become a mechanical check or a question on a named list — "be more careful" is
not a lesson.

The complete contract (map of authority, gates, documentation obligations) is in
[`docs/dev/DEVELOPMENT-RULES.md`](docs/dev/DEVELOPMENT-RULES.md), which is the **map** of the
process.

---

## 4. Where each thing lives

| I need to know… | I go to… |
|---|---|
| what has to be **true** (normative, with status) | `docs/business-rules/` — `BR-<DOMAIN>-<n>` |
| a product decision **still open** | `docs/business-rules/90-pending-decisions.md` |
| a decision **taken**, expensive to reverse | `docs/adr/` + `INDEX.md` |
| how an area **works today** | `vault/00-MAP.md` → the area's note (hand-written) |
| the **state** of the work: in flight, behind, waiting for a decision | `docs/dev/state.md` — one screen, and the session-start hook already injects it |
| the **work and its order**: Steps, Stages, tiers, glossary | `docs/roadmap.md` → `docs/roadmap/step-N.md` |
| what the system **is** today, by domain | `docs/overview.md` (`draft` until the owner validates) |
| what **must not be forgotten at deploy** | `docs/dev/deploy-required.md` |
| a process error that escaped a gate | `docs/dev/lessons-learned.md` |
| the long **why** of a process rule | the case of each lesson in `docs/dev/history/lessons-narrative.md` |
| the suite's measurement | `test-baseline.json` (generated) — never a number in prose |
| a route, an environment variable, a command | `README.md`, `compose.yaml` |
| how to **write or prune** a skill, a rule or this file | `.claude/rules/writing-for-agents.md` — loads on its own when `.claude/` is touched |
| the runtime knobs of the harness (branches, test patterns, floors) | `tools/harness.config.json` |

**Hierarchy when two sources disagree:** the human's request > this file > business rules >
diagnosis (audit, test strategy, environment) > vault and domain docs > the approved plan > the
existing code. `business-rules/` says what **should** be true; the code says what **is** — the
divergence between the two already has a name, it is a `DEFECT` rule, and it is a finding to report.

---

## 5. Architecture

- The path of a packet, and what confirms what: [`vault/ingest/ingest.md`](vault/ingest/ingest.md).
- Saving is idempotent and does not depend on order (ADR 1.1.0001). A new thing saved per vehicle has to be a set or
  a maximum, or bring its own answer.
- `internal/store` is the only part of the services that knows MongoDB. `internal/queue` owns the queues, the confirmation and the connection to
  RabbitMQ; `cmd/processor` reads from it with the library itself. Nothing mechanical enforces it.
- **A number needs its conditions.** Rate in positions **and** in packets, time, how full the database was, and the
  machine. A run of seconds chooses a target; it does not go in the README.
- No deploy. The GitHub repository, `zushw/position-ingest`, is public. GitHub protects `main`: it takes only a
  pull request with the three jobs of `tests.yml` green, from anybody. `develop` is not protected: there principle 10 is an agreement.
- The owner has to be able to explain every decision: prefer the version that is easier to explain.
- Everything here is simulated. No code, name or data from the owner's jobs enters.


---

## 6. Commit

```
<type>: <an English sentence, in prose, saying what became true>

<why, in prose: what was wrong before, what was chosen, how it was verified>
```

`feat` · `fix` · `refactor` · `docs` · `chore`. **One task per commit** — the why and the check that
proves it are in `.claude/rules/git-and-delivery.md`, which loads in every session.
