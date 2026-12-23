# Saving rules

> From the queue to the database: nothing confirmed is lost, and repetition or disorder changes nothing.
>
> Status and test-type legend: `00-INDEX.md` §1.

| ID | Rule | Status | Source / evidence | Test |
|---|---|---|---|---|
| BR-SAV-01 | A position is identified by its vehicle and the device's time, to the millisecond; the same one is saved once, and of two different ones in the same millisecond only one stays | **LIVE** | unique index in `internal/store/store.go` | `int` `internal/store/store_test.go` ("TestSaveDoesNotDependOnOrderOrRepetition") |
| BR-SAV-02 | The order of arrival changes nothing in the final state | **LIVE** | ADR 1.1.0001 | `conc` `internal/store/store_test.go` ("TestSaveDoesNotDependOnOrderOrRepetition") |
| BR-SAV-03 | The last position only changes for a newer one, also when the first two arrive at once | **LIVE** | `saveLast` | `conc` `internal/store/store_test.go` ("TestTheNewerOfTwoFirstPositionsWins") |
| BR-SAV-04 | A message is acknowledged only after the database confirmed its batch | **LIVE** | `cmd/processor/work.go`, `consume` | `worker` `cmd/processor/work_test.go` ("TestAMessageIsAcknowledgedOnlyAfterItIsSaved") |
| BR-SAV-05 | A message that is not a packet goes to the dead letter queue, is logged and counted, and does not stop the others | **LIVE** | `cmd/processor/work.go`, `decode` | `worker` `cmd/processor/work_test.go` ("TestWhatCannotBeReadIsSetAsideAndTheRestIsSaved") |
| BR-SAV-06 | With the database away, at the start or later, the processor waits for as long as it takes, with no message in hand and sleeping 0.1 s to 5 s between tries, and no good position is set aside | **LIVE** | `cmd/processor/work.go`, `work`; ADR 1.2.0002 | `unit` `internal/retry/retry_test.go` ("TestSixtySecondsAwayTakeFewTries") · `worker` `cmd/processor/work_test.go` ("TestADatabaseThatComesBackGetsEverything", "TestLostConnectionsWithTheDatabaseAwaySetNothingAside", "TestManyStopsSetNothingAside") |
| BR-SAV-07 | A processor killed under load loses no confirmed position, and what it had saved is there once | **LIVE** | follows from BR-SAV-04, the acknowledgement after saving | `worker` `cmd/processor/work_test.go` ("TestABatchSavedTwiceIsThereOnce") · under load in `docs/load/failures.md` |
| BR-SAV-08 | A processor asked to stop ends in under 10 s whatever is frozen, and finishes the batch under way when the database answers | **LIVE** | `cmd/processor/main.go`, `process`; `internal/stop/stop.go` | `unit` `cmd/processor/main_test.go` ("TestATryUnderWayFinishesAfterTheStop") · `worker` `cmd/processor/work_test.go` ("TestAStopDoesNotWaitForAFrozenBroker", "TestAStopWithManySlowBatchesInHandEndsOnTime") · `int` `internal/store/store_test.go` ("TestCloseDoesNotWaitForAFrozenDatabase") · `internal/stop/stop_test.go` ("TestAProcessThatHangsEndsAnyway") |
| BR-SAV-09 | A batch size the prefetch cannot fill stops the start | **LIVE** | `settings.check` | `unit` `cmd/processor/main_test.go` ("TestSettings") |
| BR-SAV-10 | What the database confirmed is still there after it is killed; a database that cannot promise it is refused | **LIVE** | `internal/store/store.go`, `mustBeSet`; ADR 1.2.0003 | `int` `internal/store/store_test.go` ("TestConfirmedMeansOnTheDisk") · by hand: `load/durability.sh` |

Scoreboard of this file: **10 rules** — recount with `grep -c '^| BR-' docs/business-rules/20-saving.md`.
