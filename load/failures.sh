#!/bin/sh
# Takes each part away in the middle of the load, brings it back, and shows what happened.
#
#   sh load/failures.sh [positions a second] [seconds away] [scenario ...]
#
# Scenarios: mongo-stop mongo-freeze rabbitmq-stop kill-processor kill-mongo kill-rabbitmq kill-receiver full-queue
# With none, all of them but the last, which keeps the database away until the queue holds its million messages. It needs the computer free: a control run comes first, and says when it is not.
set -eu
cd "$(dirname "$0")/.."

rate=${1:-5000}
away=${2:-60}
[ $# -gt 2 ] && shift 2 || set -- mongo-stop mongo-freeze rabbitmq-stop kill-processor kill-mongo kill-rabbitmq kill-receiver

compose() { docker compose "$@" 2>/dev/null; }
# The clock of the machine the containers run on. It is not always the one of this computer.
now() { compose exec -T mongo date +%T.%1N || date +%T.%1N; }
load() { compose run --rm loadgen -rate "$rate" -duration "$1s"; }
ready() { # waits until the part takes connections again
  case $1 in
  rabbitmq) until compose exec -T rabbitmq nc -z 127.0.0.1 5672; do sleep 0.2; done ;;
  mongo) until compose exec -T mongo bash -c '</dev/tcp/127.0.0.1/27017'; do sleep 0.2; done ;;
  esac
}
set_aside() { curl -s http://localhost:8091/metrics | awk '/^processor_messages_set_aside_total/ {print $2}'; }

echo "$rate positions a second, one per packet; each part away for $away s"
compose up -d --build >/dev/null
sleep 5

echo
echo "== control: nothing goes away"
control=$(load 10)
echo "$control"
got=$(echo "$control" | awk '/^accepted/ {for (i = 1; i <= NF; i++) if ($i == "packets/s") print $(i-1)}')
if [ "$got" -lt $((rate * 95 / 100)) ]; then
  echo "NOT VALID: $got a second with nothing away. The computer is busy, or the rate is above what it can do."
  [ "${ANYWAY:-}" = 1 ] || exit 1
fi

for scenario in "$@"; do
  echo
  echo "== $scenario"
  after= # how long the load goes on once the part is back; by default, as long as it was away
  case $scenario in
  mongo-stop) part=mongo take=stop bring=start for=$away ;;
  mongo-freeze) part=mongo take=pause bring=unpause for=$away ;;
  rabbitmq-stop) part=rabbitmq take=stop bring=start for=$away ;;
  kill-*) part=${scenario#kill-} take=kill bring=start for=2 ;;
  full-queue) part=mongo take=stop bring=start for=$((1000000 / rate + 20)) after=0 ;;
  *) echo "unknown scenario" && exit 2 ;;
  esac
  before=$(set_aside)
  report=$(mktemp)
  load $((10 + for + ${after:-$((for + 15))})) >"$report" &
  sleep 10
  gone=$(now)
  compose $take $part
  sleep "$for"
  memory=$(docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' | awk '/position-ingest-(rabbitmq|mongo|receiver|processor)/ {sub("position-ingest-", ""); sub("-1 ", " "); printf "%s %s  ", $1, $2}')
  compose $bring $part
  ready $part
  back=$(now)
  wait
  echo "away      $part, from $gone until it took connections again at $back"
  cat "$report"
  rm "$report"
  echo "memory    $memory(at the end of the absence)"
  if [ "$part" = processor ]; then
    echo "set aside $(set_aside) since the processor started again"
  else
    echo "set aside $(($(set_aside) - before)) messages"
  fi
  sleep 5
done
