---
last_verified_commit: 5dd8a59
---

# Test strategy

**Measured on:** 2026-12-23 · **Reference commit:** `5dd8a59`

Which tests keep a change in one part from breaking another. The names of the cases and the totals are in
`test-baseline.json`, written by `node tools/test-baseline.mjs --update`.

## Risk zones

| Zone | What lives there | The test that proves it |
|---|---|---|
| **A · What was confirmed is not lost** | answer after the broker, acknowledgement after the database, shutdown, a part that stops, hangs or dies | `int` and `worker` through a proxy that takes the service away (`internal/brokertest`), and `load/failures.sh` under load |
| **B · Repetition and disorder** | the identity of a position, "only a newer one" | `conc` against the real MongoDB |
| **C · What a device may send** | limits, clock, shape | `unit` |
| **D · Numbers** | the percentile and the count of the load generator | `unit`; a wrong number here is a lie in the README |

## Kinds

`unit` runs anywhere with `go test ./...`. `int`, `conc` and `worker` need the services, and run with
`docker compose run --rm test`, which also turns the race detector on. GitHub runs that same
command on every pull request and on every change of `develop` (`.github/workflows/tests.yml`).
