# Lessons learned

The errors that **escaped a gate**, and the check that came to exist because of each one.

A lesson is not a procedure: it is read by a **person** before the phase starts, and whoever reads it
does not know beforehand which skill will run. That is why it lives here, and not inside the skill
that executes it.

**The complete narrative of each lesson** — the concrete case, how it was found, the reasoning that
was wrong, the dated tightenings — goes in `history/lessons-narrative.md`. The two files are counted
with the same measure, which is the identifier and not the row:
`grep -oE '^\| L[0-9]+' <file> | sort -u | wc -l`, and the difference between them with `comm -23`
over the two lists of numbers. Rows here without a narrative there are declared debt, not a false
promise.

---

## The rule

**An error that escaped a gate becomes a row in this table, in the same turn it is discovered.**

> **A lesson is only learned when it has become a mechanical check or a question on a named list.**
> "Be more careful", "pay attention", "remember to check" **are not lessons** — they are the same
> intention that already failed. If the command or the question cannot be written, the row keeps the
> column empty, and that is visible on purpose.

Second demand: **the check lives where the phase happens.** A lesson about documentation goes to the
skill `docs-close-the-stage` or to `tools/docs-check.mjs`; one about an external contract, to
`cross-service-impact`; one about the audit, to the checklist of `phase-4-audit`. **Recording here
and not propagating is the same error with another subject: the record is not the request.**

**How to use:** at the start of a phase, read the rows whose *Phase* column is yours. At the end, if
something escaped, add the row **before** the report. When the human points out an error, it is by
definition one that escaped a gate, and the question to answer is not "how did I err" — it is
**"which check would have caught this on its own?"**

**What does NOT go here:** a product bug (it is a `DEFECT` rule), an open product decision (it is
`90-pending-decisions.md`), a finding the Stage did not fix (it is the state board). Only **process
errors** go here.

The classes of failure the harness already knows, and the mechanism each one produced, are in the
harness's `docs/design/failure-classes.md` — read it once; it is why the checks exist.

---

## The lessons

| # | Date | Phase | What escaped | The check that was born | Where it lives |
|---|---|---|---|---|---|
| L1 | 2026-12-23 | audit | Rules were marked LIVE citing tests that passed with the rule broken: one used a fake queue in place of the confirmation it was meant to prove, another missed a race | For each rule marked LIVE: break the line in its *Source* column and run the cited test. Did it fail? | `docs/business-rules/00-INDEX.md` §1 |
| L2 | 2026-12-23 | execution | The script that proves nothing is lost ended well when 777 positions were lost: nobody had seen it fail | A check, script or gate is run once against a failure made on purpose before it is trusted. Did it end with an error? | `load/failures.sh` was run against a fake Docker that loses positions |
| L3 | 2026-12-23 | audit | "Ends in under 10 s" was tested on one function, and the process took a minute somewhere else | A limit of time is tested on the whole that has to respect it, with each dependency frozen in turn. Which test does that? | `BR-SAV-08` in `docs/business-rules/20-saving.md` (a stop ends in under 10 s) names one per dependency |
| L4 | 2026-12-23 | execution | The broker's limit of deliveries was turned off, against its documentation, as a detail of a fix, and a better solution was missed | Does this change turn off a protection of a dependency, or go against its documentation? Then it goes to the human before it is written | `.claude/rules/material-forks.md`, "lowering a gate" |
| L5 | 2026-12-23 | audit | "A killed database loses nothing" was called proven after four kills without loss; the fifth lost 48 positions | A claim that something never happens says how many times it was tried, and how rare a failure those tries would show. Is one in ten excluded? | `load/durability.sh` counts rounds and reports them |
| L6 | 2026-12-23 | execution | A limit of 3 s, chosen without a source, dropped good connections when the broker was busy | A limit of time says what it tells apart. Is there a normal case that takes longer? Then it has a test with that case | "TestABusyBrokerIsNotTakenForADeadOne" |
| L7 | 2026-12-23 | audit | A loss of data was called solved with "the cause is not known", because a change made it disappear | For each defect closed: what was the cause, and what shows it? A change that makes it go away is not an answer. Without one, the Stage stays open | `docs/load/durability.md` gives the cause, the lines and a prediction that was tested |
| L8 | 2026-12-23 | plan | A wrong request to the database was answered by changing the database, and the change was then defended because it was built. The right request was one line | Which line of ours is the origin? What is the smallest change there that makes the defect impossible? It is tried before anything is added around it | ADR 1.2.0003 lists what was tried, the smallest first |
| L9 | 2026-12-24 | plan | A correction went into a plan as the recommended one with a speed that fell along the run and no proven reason. The vehicles were sent in the order of their names, an easy case; mixed, it fell to a third of the target | Does the load arrive as in the real case, in names, past **and order**? Does the rate hold until the end of the run? If it falls, what proves why? | The table of attempts in a plan has the rate at the end of the run beside the average |
| L10 | 2026-12-24 | plan | The plan repeated the minute inside the identity. An option that one line of reckoning rules out, 36 million records read to use 720, was measured and put before the human as if it could be chosen. Two numbers 2% apart were shown without saying that it was a tie | The four questions of *The proposal is attacked before the human reads it* | skill `stage-plan` §2.2, and the stop gate for the table |
| L11 | 2026-12-24 | execution | A correction was committed by the same command that ran its test, without waiting for the answer, and the test had failed. The reason written in that commit for one of two tests was wrong | Is the commit joined to the test by `&&`, or made after its result was read? | `.claude/rules/git-and-delivery.md` asks for one task per commit with the check that proves it |
| L12 | 2026-12-29 | execution | A line of the broker's configuration had a name it no longer reads. It is accepted without an error, and for six days a limit of memory was believed to be in place and was not | Was each value that matters read back from the program that uses it, and not from the file? | `broker_limit` in `load/common.sh`: the measurements stop when the two differ |
| L13 | 2026-12-29 | execution | Three runs were said to have passed because nothing was refused nor lost. In one of them an answer had taken 42 s: it was printed, and no check nor criterion looked at it. The rule set for the disk, 10 ms, was then said to hold in every run, and one had 11.1 | Which number of this output could be terrible with the check still passing? It is read before saying that a run passed | — (the place for it is the skill `stage-plan`, where a task gets its verification; the change waits for the owner) |
| L14 | 2026-12-30 | plan | The profile showed a program cleaning memory all the time, and the plan proposed to clean less often. What filled the memory was not asked, and half of it was a step nobody needs. That step had been seen, and ruled out by a reckoning that counted its own time and not the cleaning it caused | When a part works too much: who gives it that work, and is the work needed? The answer, with its share of the total, comes before any option that makes the part work less often | — (the place for it is the skill `stage-plan` §2.2; the change waits for the owner) |
| L15 | 2026-12-30 | documentation | A page said that no link was found between a change and some slow answers, and left out one more slow run, which was in a file it took other numbers from. It was seen when the runs were read, and led to more runs, and not to the page | Which numbers in the files this page quotes go against what it says? Each is in the page | — (the place for it is the skill `docs-close-the-stage`; the change waits for the owner) |
| L16 | 2026-12-31 | documentation | The two commands that open the README failed for whoever ran them one right after the other: the scripts wait for the broker, and the README did not. The author always had it running | Were the first commands of the README run from nothing, without a volume and without a pause between them? | `.github/workflows/tests.yml` runs them on each pull request, from nothing |
| L17 | 2026-12-31 | plan | 50,000 vehicles were measured over 2,048 connections, and the README did not say so. With one each, the receiver ends for memory at a fifth of them | What do the simulated clients share that the real ones do not: connections, clocks, names, order? Each is in the conditions of the number, or is measured apart | `load/connections` plays them with a connection each; the conditions are in `README.md` |

<!-- Phases: understanding · questions · plan · execution · audit · documentation · external
     contract · report. One row per lesson; L1, L2, … in order of discovery. -->

---

## The roots that repeated — and what the repetition forced

The rule of this file: **when the same root appears for the third time, the lesson is not a new row
— it is fixing the old check**, which either is not being read at the right moment, or is not
mechanical enough.

| Root | Occurrences | What the repetition forced |
|---|---|---|
| A proposal reached the human before its author had tried to bring it down | L8 · L9 · L10 · L14 | A step of its own in the plan, `stage-plan` §2.2, with a table that the stop gate reads |
