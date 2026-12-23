# Receiving rules

> What a device may send, and what each answer promises.
>
> Status and test-type legend: `00-INDEX.md` §1.

| ID | Rule | Status | Source / evidence | Test |
|---|---|---|---|---|
| BR-REC-01 | `202` is answered only after the broker confirmed that the queue holds the packet | **LIVE** | `internal/queue/queue.go`, `publish` | `int` `internal/queue/queue_test.go` ("TestPublishedMeansTheQueueHoldsIt", "TestPublishFailsWhenTheQueueIsGone") |
| BR-REC-02 | A packet is accepted whole or not at all, and a body holds exactly one | **LIVE** | `internal/position/position.go`, `Decode` | `unit` `cmd/receiver/main_test.go` ("TestBadPacketNeverReachesTheQueue") |
| BR-REC-03 | A position dated more than 2 minutes ahead is refused, or one wrong clock would freeze that vehicle's last position | **LIVE** | `MaxClockSkew` | `unit` `internal/position/position_test.go` ("TestAccept") |
| BR-REC-04 | A late position is accepted: it is still history | **LIVE** | owner's approval of the proposal | `unit` `internal/position/position_test.go` ("TestAccept") |
| BR-REC-05 | The time of arrival is ours: one sent by the device is ignored | **LIVE** | `Accept` overwrites it | `unit` `cmd/receiver/main_test.go` ("TestAcceptedOnlyWithTheQueue") |
| BR-REC-06 | An invalid packet never reaches the queue | **LIVE** | `cmd/receiver/main.go`, `receive` | `unit` `cmd/receiver/main_test.go` ("TestBadPacketNeverReachesTheQueue") |
| BR-REC-07 | When the queue does not take the packet, or the broker stops answering, the device gets `503` with `Retry-After`, within 5 seconds | **LIVE** | `cmd/receiver/main.go`, `receive`; `internal/queue/queue.go`, `Publish` | `unit` `cmd/receiver/main_test.go` ("TestFullQueueAsksToTryLater") · `int` `internal/queue/queue_test.go` ("TestPublishReturnsOnTimeWhenTheBrokerStopsReading") |
| BR-REC-08 | The queue holds at most about 1,000,000 messages and then refuses, so memory has a ceiling | **ABSENT** | declared in `internal/queue/queue.go`; never seen refusing | — |
| BR-REC-09 | A position without both coordinates is refused, never saved at 0,0 | **LIVE** | `internal/position/position.go`, `UnmarshalJSON` | `unit` `cmd/receiver/main_test.go` ("TestBadPacketNeverReachesTheQueue") |

Scoreboard of this file: **9 rules** — recount with `grep -c '^| BR-' docs/business-rules/10-receiving.md`.
