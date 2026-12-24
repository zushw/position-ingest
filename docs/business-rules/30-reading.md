# Reading rules

> From the database to whoever asks where a vehicle is, or was.
>
> Status and test-type legend: `00-INDEX.md` §1.
>
> A vehicle that sends very densely, about 100 positions a second, may not be readable: a piece of 4 hours of it may not
> be read within the time of one request.

| ID | Rule | Status | Source / evidence | Test |
|---|---|---|---|---|
| BR-READ-01 | The last position of a vehicle is its newest; a vehicle with none gets `404` | **LIVE** | `cmd/receiver/read.go`, `lastPosition` | `int` `cmd/receiver/read_test.go` ("TestReadsAVehicle") |
| BR-READ-02 | A period gives the positions of one vehicle from `from` (included) to `to` (excluded), oldest first; a vehicle with none gets an empty list | **LIVE** | `internal/store/store.go`, `Between` | `int` `internal/store/store_test.go` ("TestAPeriodIsReadInOrderFromItsStartToBeforeItsEnd", "TestTheOldestAreTakenWhateverTheOrderTheyComeIn") · `cmd/receiver/read_test.go` ("TestReadsAVehicle") |
| BR-READ-03 | A period without both ends, with one that is not an RFC 3339 time, or that does not start before it ends, gets `400` | **LIVE** | `cmd/receiver/read.go`, `period` | `contract` `cmd/receiver/read_test.go` ("TestABadPeriodIsRefused") |
| BR-READ-04 | An answer has at most 10,000 positions and, when it is not the whole period, says from what time to go on: following it gives every position once | **LIVE** | `Between`; `maxPositions` | `int` `internal/store/store_test.go` ("TestALongPeriodIsGivenInParts") · `contract` `cmd/receiver/read_test.go` ("TestAPartOfAPeriodSaysWhereToGoOn") |
| BR-READ-05 | A read that stops looking through a long period, after about 1 s, says how far it went, and does not pass for a period with nothing; so does one whose time ends after a part was looked through | **LIVE** | `Between`, `inPieces`; `lookFor` | `int` `internal/store/store_test.go` ("TestAReadStopsLookingAndSaysHowFarItWent", "TestWhatWasFoundIsKeptWhenTheTimeEnds") · `contract` `cmd/receiver/read_test.go` ("TestAPartOfAPeriodSaysWhereToGoOn") |
| BR-READ-06 | With the database away or frozen a read gets `503` within 2 s, and packets go on getting `202`, also from a receiver that started without it | **LIVE** | `databaseTimeout`; `cmd/receiver/main.go`, `run` | `int` `cmd/receiver/read_test.go` ("TestWithoutADatabaseReadsAreRefusedAndPacketsAccepted") · `unit` `cmd/receiver/main_test.go` ("TestTheReceiverStartsWithoutADatabase") |
| BR-READ-07 | A read of a period passes by at most one position of another vehicle for each minute asked | **LIVE** | `internal/store/store.go`, `ofPeriod`, `oldest`; ADR 1.3.0001 | `int` `internal/store/store_test.go` ("TestAReadOfAnHourDoesNotLookAtOtherVehicles") |
| BR-READ-08 | At most 32 reads are answered at once, and the next gets `503` at once; one whose answer is not taken in 5 s loses it and its place | **LIVE** | `cmd/receiver/read.go`, `bounded` | `int` `cmd/receiver/read_test.go` ("TestReadersThatDoNotTakeTheirAnswerGiveTheirPlaceBack") |
| BR-READ-09 | A period longer than 4 hours is looked through from the oldest position stored, when that is later than its start, and finding it reads one record | **LIVE** | `Between`, `oldestMinute` | `int` `internal/store/store_test.go` ("TestALongPeriodBeginsAtTheOldestPositionStored") |

Scoreboard of this file: **9 rules** — recount with `grep -c '^| BR-' docs/business-rules/30-reading.md`.
