---
status: active
updated_at: 2026-12-23
---

# Roadmap

The index of the work. The detail of each Step lives in [`roadmap/`](roadmap/), and the **state of now** in
[`dev/state.md`](dev/state.md). The owner approved the project from a proposal in Portuguese,
[`PROJETO.md`](../PROJETO.md).

## Glossary

| Word | What it is |
|---|---|
| **Step** | a front of work: a theme that takes several deliveries |
| **Stage** | a closed delivery, with its own plan and its own commits |
| **Task** | a task inside a Stage — **one commit** |

Numbers: `N.M` = Stage `M` of Step `N`. **One Stage in flight at a time.**

| Tier | When | What gets written |
|---|---|---|
| **S** | ≤ ~150 lines of source, no new concept, no contract touched | only the issue body |
| **M** | the common case | `docs/stages/<N.M>-<slug>/technical.md`, from `templates/stage-technical.md` |
| **L** | creates a new product concept | `concept.md` **and** `technical.md` |

## Steps

| # | Step | State | Detail |
|---|---|---|---|
| **1** | Positions go from the vehicle to the database at a measured rate, and what happens at the limit is known | ✅ done on 2026-12-30 | [`roadmap/step-1.md`](roadmap/step-1.md) |

## Out of the queue

| What | Tier | When | Why outside |
|---|---|---|---|
| A Go pack in the harness itself | S | when the owner wants it | `tools/stacks/go.mjs` is this project's; moving it changes another repository |

## Dependencies on other repositories

None.
