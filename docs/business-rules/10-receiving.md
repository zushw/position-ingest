# Receiving rules

> What a device may send, and what each answer promises.
>
> Status and test-type legend: `00-INDEX.md` §1.

| ID | Rule | Status | Source / evidence | Test |
|---|---|---|---|---|
| BR-REC-01 | `202` is answered only after the broker confirmed that it holds the packet | **LIVE** | `internal/queue/queue.go`, `Publish` | `unit` `cmd/receiver/main_test.go` ("TestAcceptedOnlyWithTheQueue") |
| BR-REC-02 | A packet is accepted whole or not at all | **LIVE** | `internal/position/position.go`, `Accept` | `unit` `internal/position/position_test.go` ("TestAccept") |
| BR-REC-03 | A position dated more than 2 minutes ahead is refused, or one wrong clock would freeze that vehicle's last position | **LIVE** | `MaxClockSkew` | `unit` `internal/position/position_test.go` ("TestAccept") |
| BR-REC-04 | A late position is accepted: it is still history | **LIVE** | owner's approval of the proposal | `unit` `internal/position/position_test.go` ("TestAccept") |
| BR-REC-05 | The time of arrival is ours: one sent by the device is ignored | **LIVE** | `Accept` overwrites it | `unit` `cmd/receiver/main_test.go` ("TestAcceptedOnlyWithTheQueue") |
| BR-REC-06 | An invalid packet never reaches the queue | **LIVE** | `cmd/receiver/main.go`, `receive` | `unit` `cmd/receiver/main_test.go` ("TestBadPacketNeverReachesTheQueue") |
| BR-REC-07 | When the queue does not take the packet, the answer is `503` with `Retry-After` | **LIVE** | `cmd/receiver/main.go`, `receive` | `unit` `cmd/receiver/main_test.go` ("TestFullQueueAsksToTryLater") |
| BR-REC-08 | The queue holds at most about 1,000,000 messages and then refuses, so memory has a ceiling | **ABSENT** | declared in `internal/queue/queue.go`; never seen refusing | — |

Scoreboard of this file: **8 rules** — recount with `grep -c '^| BR-' docs/business-rules/10-receiving.md`.
