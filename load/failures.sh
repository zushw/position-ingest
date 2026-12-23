#!/bin/sh
# Takes each part away in the middle of the load, brings it back, and shows what happened. Ends with an error if
# anything confirmed was lost, if a good message was set aside, or if it could not find out.
#
#   sh load/failures.sh [positions a second] [seconds away] [scenario ...]
#
# Scenarios: mongo-stop mongo-freeze rabbitmq-stop kill-processor kill-mongo kill-rabbitmq kill-receiver full-queue
# With none, all of them but the last, which keeps the database away until the queue holds its million messages. A part
# that is killed comes back after 2 seconds, whatever the second argument.
#
# It needs the computer free: a control run comes first, and stops here when it is not. ANYWAY=1 goes on.
set -eu
# Git Bash on Windows rewrites what looks like a path, and /dev/tcp is not one of its own.
export MSYS_NO_PATHCONV=1
cd "$(dirname "$0")/.."

rate=${1:-5000}
away=${2:-60}
[ $# -gt 2 ] && shift 2 || set -- mongo-stop mongo-freeze rabbitmq-stop kill-processor kill-mongo kill-rabbitmq kill-receiver

compose() { docker compose "$@" 2>/dev/null; }
# The clock of the machine the containers run on. It is not always the one of this computer.
now() { compose exec -T mongo date +%T.%1N || compose exec -T rabbitmq date +%T; }
# What docker says of its own work is dropped, and what the generator says is kept.
# Three minutes more than the load lasts is time enough to catch up; after that something is stuck.
load() {
  timeout $(($1 + 180)) docker compose run --rm loadgen -rate "$rate" -duration "$1s" 2>&1 | grep -vE '^ *Container ' \
    || echo "FAILED    the load did not finish in $(($1 + 180)) s"
}
passed() { grep -q 'missing in the database: 0$' "$1" && grep -q '^set aside 0 ' "$1"; }
ready() { # waits until the part takes connections again, for up to a minute
  case $1 in
  rabbitmq) set -- rabbitmq nc -z 127.0.0.1 5672 ;;
  mongo) set -- mongo bash -c '</dev/tcp/127.0.0.1/27017' ;;
  *) return 0 ;;
  esac
  for _ in $(seq 60); do
    compose exec -T "$@" && return 0
    sleep 1
  done
  echo "FAILED    $1 did not come back in a minute"
  return 1
}
report=$(mktemp)
trap 'rm -f "$report"' EXIT
failed=

echo "$rate positions a second, one per packet"
compose up -d --build >/dev/null
# By name, because the one that prepares the database ends, and to wait for it would be called a failure.
compose up -d --wait rabbitmq mongo receiver processor >/dev/null
# Until a position goes all the way: the control must not measure the start.
for _ in $(seq 60); do
  docker compose run --rm loadgen -rate 10 -duration 1s -vehicles 100 >"$report" 2>&1 && break
  sleep 1
done

echo
echo "== control: nothing goes away"
load 10 >"$report" || true
cat "$report"
passed "$report" || failed="$failed control"
got=$(awk '/^accepted/ {for (i = 1; i <= NF; i++) if ($i == "packets/s") print $(i-1)}' "$report")
if [ "${got:-0}" -lt $((rate * 95 / 100)) ]; then
  echo "NOT VALID: ${got:-0} a second with nothing away. The computer is busy, or the rate is above what it can do."
  [ "${ANYWAY:-}" = 1 ] || exit 1
fi

for scenario in "$@"; do
  after= # how long the load goes on once the part is back; by default, as long as it was away. A backlog takes longer
  case $scenario in
  mongo-stop) part=mongo take=stop bring=start for=$away after=$((2 * away + 15)) ;;
  mongo-freeze) part=mongo take=pause bring=unpause for=$away after=$((2 * away + 15)) ;;
  rabbitmq-stop) part=rabbitmq take=stop bring=start for=$away ;;
  kill-*) part=${scenario#kill-} take=kill bring=start for=2 ;;
  full-queue) part=mongo take=stop bring=start for=$((1000000 / rate + 20)) after=0 ;;
  *) echo "unknown scenario: $scenario" && exit 2 ;;
  esac
  echo
  echo "== $scenario: $for s"
  load $((10 + for + ${after:-$((for + 15))})) >"$report" &
  running=$!
  sleep 10
  gone=$(now)
  echo "$gone $part goes away"
  compose $take $part
  sleep "$for"
  memory=$(docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' | awk '/position-ingest-(rabbitmq|mongo|receiver|processor)/ {sub("position-ingest-", ""); sub("-1 ", " "); printf "%s %s  ", $1, $2}')
  compose $bring $part
  ready $part || failed="$failed $scenario"
  back=$(now)
  echo "$back $part takes connections again; the load goes on"
  wait $running || true
  cat "$report"
  echo "memory    $memory(at the end of the absence)"
  if ! passed "$report"; then
    echo "FAILED    something confirmed is missing or was set aside, or the check did not finish"
    failed="$failed $scenario"
  fi
  sleep 5
done

echo
if [ -n "$failed" ]; then
  echo "FAILED:$failed"
  exit 1
fi
echo "nothing confirmed was lost, and nothing good was set aside"
