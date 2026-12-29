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
# While the database is away (mongo-stop, mongo-freeze), a read of each kind has to be refused with 503 in under 2 s,
# and every packet of the load has to be accepted. With SAVE_DIRECTLY=true there is no queue to hold them: refusals are
# expected. In both, the receiver has to answer in that time at least 95% of what was due: a generator that falls behind
# keeps load back for later, when it is accepted.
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
passed() { grep -q 'missing in the database: 0$' "$1" && grep -q '^set aside 0 ' "$1" && ! grep -q '^NOT VALID' "$1"; }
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
# 127.0.0.1 and not localhost, which costs 0.2 s of connecting on Windows: the port listens on IPv4 only.
reads_refused() { # both reads get 503, in under 2 s
  for route in position "positions?from=2026-01-01T00:00:00Z&to=2026-01-01T01:00:00Z"; do
    answer=$(curl -s -o /dev/null -m 10 -w '%{http_code} %{time_total}' "http://127.0.0.1:8090/v1/vehicles/v000000/$route") || true
    echo "read      ${route%%\?*}: status and seconds $answer"
    echo "$answer" | awk '{exit !($1 == 503 && $2 < 2)}' || return 1
  done
}
# Packets the receiver has answered, accepted or not; nothing when it cannot be asked.
answered() { curl -s -m 10 http://127.0.0.1:8090/metrics | awk '/^receiver_packets_total/ {n += $NF} END {if (NR) printf "%.0f", n}'; }
report=$(mktemp)
trap 'rm -f "$report"' EXIT
failed=

echo "$rate positions a second, one per packet"
compose up -d --build --wait >/dev/null
# Until a position goes all the way: the control must not measure the start.
for _ in $(seq 60); do
  docker compose run --rm loadgen -rate 10 -duration 1s -vehicles 100 >"$report" 2>&1 && break
  sleep 1
done

# A name the broker does not read is accepted without an error, so the value in use is asked back.
wanted=$(awk -F' *= *' '/^[^#]*wal_max_size_bytes *=/ {print $2}' deploy/rabbitmq.conf)
used=$(compose exec -T rabbitmq rabbitmqctl eval 'maps:get(wal_max_size_bytes, ra_system:fetch(quorum_queues)).' | tr -d '\r')
echo "limit of the broker's log: ${wanted:-none} bytes in deploy/rabbitmq.conf, ${used:-unknown} in the running broker"
if [ -z "$wanted" ] || [ "$used" != "$wanted" ]; then
  echo "FAILED    the broker does not use the limit of the file: check the name of the line, then docker compose restart rabbitmq"
  exit 1
fi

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
  before=$(answered) || before=
  since=$(date +%s.%N)
  case $scenario in
  mongo-*) sleep 3 && { reads_refused || { echo "FAILED    a read with the database away" && failed="$failed $scenario"; }; } && sleep $((for > 3 ? for - 3 : 0)) ;;
  *) sleep "$for" ;;
  esac
  memory=$(docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' $(compose ps -q) | awk '{sub(/-1$/, "", $1); sub(/^.*-/, "", $1); printf "%s %s  ", $1, $2}')
  after_it=$(answered) || after_it=
  during=$(awk -v a="$before" -v b="$after_it" -v s="$since" -v t="$(date +%s.%N)" -v r="$rate" \
    'BEGIN {if (a != "" && b != "") printf "%.0f %.0f", b - a, r * (t - s)}')
  compose $bring $part
  ready $part || failed="$failed $scenario"
  back=$(now)
  echo "$back $part takes connections again; the load goes on"
  wait $running || true
  cat "$report"
  echo "memory    $memory(at the end of the absence)"
  case $scenario in
  mongo-*)
    [ "${SAVE_DIRECTLY:-}" = true ] || grep -qE '^answers +map\[202:[0-9]+\]' "$report" || { echo "FAILED    a packet was not accepted with the database away" && failed="$failed $scenario"; }
    echo "absence   ${during% *} packets answered while the database was away, of ${during#* } due"
    if [ -z "$during" ] || [ "${during% *}" -lt $((${during#* } * 95 / 100)) ]; then
      echo "NOT VALID the generator fell behind its rate with the database away"
      failed="$failed $scenario"
    fi
    ;;
  esac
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
