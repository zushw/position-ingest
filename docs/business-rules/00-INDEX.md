# Business rules — the normative layer

The answer to *"what has to be true in this system?"*: a numbered rule, with a source, a status and the kind of
test that proves it.

**Date of this consolidation:** 2026-12-23

## 1. How to read a rule

`BR-<DOMAIN>-<n>` | imperative statement | **status** | source/evidence | test that proves it

| Status | Meaning | What to do in the test |
|---|---|---|
| **LIVE** | implemented **and** desired | write the test now; it protects against regression |
| **DEFECT** | the code contradicts the desired rule | write the test and leave it red, with the issue linked |
| **ABSENT** | desired, without code | becomes an acceptance criterion when the feature enters |
| **PENDING** | decision pending | blocked in [90-pending-decisions.md](90-pending-decisions.md) |
| **AMBIGUOUS** | no concrete value | needs a number before being testable |

A rule is **LIVE** with a test only if that test fails when the line in *Source* is broken. A test that replaces that
line with a fake proves something else.

Kinds of test: `unit` · `int` (real services) · `contract` (HTTP) · `worker` (redelivery, shutdown) · `conc`
(concurrency) — [`docs/test-strategy.md`](../test-strategy.md).

| Prefix | File | Covers |
|---|---|---|
| `REC` | `10-receiving.md` | what a device may send and what the answer means |
| `SAV` | `20-saving.md` | from the queue to the database |
| `READ` | `30-reading.md` | what can be asked about a vehicle |

## 2. Scoreboard

**29 rules** in total — recount with `grep -c '^| BR-' docs/business-rules/[1-8]*.md`.

| File | Rules |
|---|---|
| `10-receiving.md` | 11 |
| `20-saving.md` | 11 |
| `30-reading.md` | 7 |
