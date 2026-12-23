---
paths:
  - "**/*_test.go"
---

# Tests in Go

The core testing rule (`.claude/rules/testing.md`) holds for these files too. What Go adds:

- **Two runs, and they are not the same.** `go test ./...` is fast and skips the cases that need a
  database. `docker compose run --rm test` runs everything against the real services with the race
  detector, which on Windows needs a C compiler this machine does not have. A Stage closes on the second.
- **A skipped case is not a passed one.** When a case needs a service, it skips only for a missing address
  (`TEST_MONGO_URI`), never for a failed connection.
- **Time is not slept through.** `testing/synctest` runs timers on a fake clock; a test that sleeps for
  real is slow on a good day and red on a busy one.
- **What two goroutines share is tested with two goroutines**, or the race detector has nothing to see.
