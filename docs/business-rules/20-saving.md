# Saving rules

> From the queue to the database: nothing confirmed is lost, and repetition or disorder changes nothing.
>
> Status and test-type legend: `00-INDEX.md` §1.

| ID | Rule | Status | Source / evidence | Test |
|---|---|---|---|---|
| BR-SAV-01 | A position is identified by its vehicle and the device's time; the same one is saved once | **LIVE** | unique index in `internal/store/store.go` | `int` `internal/store/store_test.go` ("TestSaveDoesNotDependOnOrderOrRepetition") |
| BR-SAV-02 | The order of arrival changes nothing in the final state | **LIVE** | ADR 1.1.0001 | `conc` `internal/store/store_test.go` ("TestSaveDoesNotDependOnOrderOrRepetition") |
| BR-SAV-03 | The last position only changes for a newer one | **LIVE** | `saveLast` | `conc` `internal/store/store_test.go` ("TestSaveDoesNotDependOnOrderOrRepetition") |
| BR-SAV-04 | A message is acknowledged only after the database confirmed its batch | **LIVE** | `cmd/processor/main.go`, `work`; read in the code, no test yet | — |
| BR-SAV-05 | A message that cannot be read goes to the dead letter queue and does not stop the others | **LIVE** | seen by hand on 2026-12-23; no test yet | — |
| BR-SAV-06 | With the database away, the processor waits and sends nothing to the dead letter queue | **ABSENT** | today it exits and the container starts again | — |
| BR-SAV-07 | A processor killed under load loses no confirmed position | **ABSENT** | expected from BR-SAV-04, the acknowledgement after saving; never tried | — |
| BR-SAV-08 | A processor asked to stop finishes the batch it has before leaving | **ABSENT** | written in `work`; never tried | — |
| BR-SAV-09 | A batch size the prefetch cannot fill stops the start | **LIVE** | `settings.check` | `unit` `cmd/processor/main_test.go` ("TestSettings") |

Scoreboard of this file: **9 rules** — recount with `grep -c '^| BR-' docs/business-rules/20-saving.md`.
