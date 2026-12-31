# Receiving rules

> What a device may send, and what each answer promises.
>
> Status and test-type legend: `00-INDEX.md` §1.

| ID | Rule | Status | Source / evidence | Test |
|---|---|---|---|---|
| BR-REC-01 | `202` is answered only after the broker confirmed that the queue holds the packet | **LIVE** | `internal/queue/queue.go`, `publish` | `int` `internal/queue/queue_test.go` ("TestPublishedMeansTheQueueHoldsIt", "TestPublishFailsWhenTheQueueIsGone"); with `SAVE_DIRECTLY`, only for measuring, it is the database that confirms: `cmd/receiver/direct_test.go` ("TestSavingDirectlyAnswersOnlyAfterTheDatabaseHasIt") |
| BR-REC-02 | A packet is accepted whole or not at all, and a body holds exactly one | **LIVE** | `internal/position/position.go`, `Decode` | `unit` `cmd/receiver/main_test.go` ("TestBadPacketNeverReachesTheQueue") |
| BR-REC-03 | A position dated more than 2 minutes ahead is refused, or one wrong clock would freeze that vehicle's last position | **LIVE** | `MaxClockSkew` | `unit` `internal/position/position_test.go` ("TestAccept") |
| BR-REC-04 | A late position is accepted: it is still history | **LIVE** | owner's approval of the proposal | `unit` `internal/position/position_test.go` ("TestAccept") |
| BR-REC-05 | The time of arrival is ours: one sent by the device is ignored | **LIVE** | `Accept` overwrites it | `unit` `cmd/receiver/main_test.go` ("TestAcceptedOnlyWithTheQueue") |
| BR-REC-06 | An invalid packet never reaches the queue | **LIVE** | `cmd/receiver/main.go`, `receive` | `unit` `cmd/receiver/main_test.go` ("TestBadPacketNeverReachesTheQueue") |
| BR-REC-07 | When the packet cannot be taken (full queue, broker away, stopped or frozen) the device gets `503` within 5 seconds, never silence | **LIVE** | `cmd/receiver/link.go`; `internal/queue/keep.go`; ADR 1.2.0001 | `int` `cmd/receiver/link_test.go` ("TestWithoutABrokerTheDeviceIsToldToTryLater", "TestAStuckConnectionIsReplacedUnderLoad"); without the queue, `cmd/receiver/direct_test.go` ("TestSavingDirectlyRefusesWhileTheDatabaseIsAway") |
| BR-REC-08 | The queue holds at most about 1,000,000 messages or 1 GB; full, it refuses what is new and keeps what it accepted | **LIVE** | `internal/queue/queue.go`, `Positions` | `int` `internal/queue/queue_test.go` ("TestAFullQueueKeepsWhatItAccepted") · `unit` `internal/queue/keep_test.go` ("TestTheLimitsOfTheRealQueue") |
| BR-REC-09 | A position without both coordinates is refused, never saved at 0,0 | **LIVE** | `internal/position/position.go`, `UnmarshalJSON` | `unit` `cmd/receiver/main_test.go` ("TestBadPacketNeverReachesTheQueue") |
| BR-REC-10 | A refused device is told to come back in a number of seconds drawn from 5 to 30, so that they do not come back together | **LIVE** | `cmd/receiver/main.go`, `receive` | `unit` `cmd/receiver/main_test.go` ("TestRefusedDevicesAreNotToldToComeBackTogether") |
| BR-REC-11 | A broker that is busy is waited for; one that has been silent for 10 s is replaced | **LIVE** | `internal/queue/socket.go` | `int` `cmd/receiver/link_test.go` ("TestABusyBrokerIsNotTakenForADeadOne", "TestAStuckConnectionIsReplacedUnderLoad") · `unit` `internal/queue/socket_test.go` ("TestAWriteWaitsWhileTheBrokerSpeaks") |
| BR-REC-12 | A position dated before 2020 is refused: it comes from a clock that was not set, and is not a late one. What is accepted can be read again at the other end of the queue | **LIVE** | `internal/position/position.go`, `Oldest` and `check` | `unit` `internal/position/position_test.go` ("TestAccept", "TestWhatIsAcceptedCanBeReadAgain") |
| BR-REC-13 | At most 50,000 connections are served (`MAX_CONNECTIONS`). The next is told to come back later and closed, those who were there first notice nothing, and the metrics can still be read | **LIVE** | `cmd/receiver/connections.go`, `limitConnections` | `int` `cmd/receiver/link_test.go` ("TestOneConnectionTooManyIsToldToComeBack") · by hand: `load/connections` |

Scoreboard of this file: **13 rules** — recount with `grep -c '^| BR-' docs/business-rules/10-receiving.md`.
