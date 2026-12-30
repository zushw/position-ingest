#!/bin/sh
# Measures the target in the real case: the same 50,000 vehicles, with 50 million positions already stored.
#
#   docker compose run --rm fill        once, before
#   sh load/measure.sh [part ...]
#
# Parts, N from 1 to 3. Each can be run alone, so it can be stopped and gone on with later. What each one printed stays in
# results/. With none, the parts of the target, about an hour:
#   target-N batches-N fall-N
# With and without the queue (SAVE_DIRECTLY), to be asked for in turns: queue-N direct-N, 2 minutes each; and
# direct-fall-N, the minute without the database that fall-N is with the queue. There refusals are the result.
# The highest rate, 15 s asking for more than it takes:
#   ceiling-asis-N        30,000 a second; ceiling-12000-N ceiling-14000-N ceiling-16000-N, the same asking for less
#   ceiling-calibrate-N   only the generator and the receiver, on the route that does nothing
#   ceiling-cores-N       3 cores in place of 4 (load/three-cores.yaml)
#   ceiling-direct-N      without the queue
# and, only if cores are left over:
#   ceiling-mongo-N       the database stopped, so that the queue only grows
#   ceiling-disk-N        the broker in memory (load/no-disk.yaml)
#   ceiling-channels-N    32 channels to the broker in place of 8
#
# Shorter runs, to see that it works: RATE, CEILING_RATE, SECONDS_OF_TARGET, SECONDS_OF_SIDE, SECONDS_OF_FALL,
# SECONDS_OF_CEILING, and OUT for another folder.
#
# COMPOSE_PROJECT_NAME picks the database that is measured.
#
# Refusals fail a part, but in direct-fall-N and ceiling-*, and in batches of 1. So does less than 95% of the rate in target-N,
# queue-N and direct-N; fall-N says that it was late, and passes. queue-N, direct-N and ceiling-* start the
# same way: containers made again, a control of 10 s in their own configuration, 20 s of pause.
#
# It needs the computer free: each part but the falls has a control of 10 s, and stops when it is not; with 3 cores it
# only says so. The falls have the one of load/failures.sh. ANYWAY=1 goes on.
set -eu
export MSYS_NO_PATHCONV=1 # Git Bash on Windows rewrites what looks like a path
cd "$(dirname "$0")/.."
. load/common.sh
[ $# -gt 0 ] || set -- target-1 target-2 target-3 batches-1 batches-2 batches-3 fall-1 fall-2 fall-3
usual=${RATE:-10000}
rate=$usual
out=${OUT:-results}
mkdir -p $out
unset SAVE_DIRECTLY PUBLISH_CHANNELS COMPOSE_FILE COMPOSE_PATH_SEPARATOR
changed= in_memory=
loader=loadgen-$$
first=$(mktemp)
second=$(mktemp)

mongo() { docker compose exec -T mongo mongosh --quiet positions --eval "$1"; }
load() { # seconds, then what else the generator takes
  seconds=$1
  shift
  timeout $((seconds + 400)) docker compose run --rm --name $loader -v "./$out:/report" loadgen -rate "$rate" -duration "${seconds}s" "$@" 2>&1 |
    grep --line-buffered -vE '^ *Container '
}
passed() { grep -q 'missing in the database: 0$' "$1" && grep -q '^set aside 0 ' "$1" && ! grep -q '^NOT VALID' "$1"; }
taken_all() { grep -qE '^answers +map\[202:[0-9]+\]' "$1"; } # nothing refused or left without an answer
on_time() { # what was accepted, at 95% of the rate or more: a load that ends late had answers that came late
  awk -v rate="$rate" '/^accepted/ {for (i = 1; i <= NF; i++) if ($i == "packets/s") got = $(i-1)} END {exit !(got >= rate * 0.95)}' "$1"
}
kept() { passed "$1" && taken_all "$1" && on_time "$1"; }
control() { # "may": it says what it got, and goes on
  load 10 >$out/control.txt || true
  got=$(awk '/^accepted/ {for (i = 1; i <= NF; i++) if ($i == "packets/s") print $(i-1)}' $out/control.txt)
  echo "control   ${got:-0} positions a second" >>$out/$part.txt
  if [ "${got:-0}" -lt $((rate * 95 / 100)) ]; then
    cat $out/control.txt
    echo "NOT VALID: ${got:-0} a second in the control. The computer is busy, or this is above what it can do."
    [ "${ANYWAY:-}" = 1 ] || [ "${1:-}" = may ] || exit 1
  fi
}

# Until a position goes all the way: what comes next must not measure the start.
settle() {
  for _ in $(seq 60); do
    docker compose run --rm loadgen -rate 10 -duration 1s -vehicles 100 >$out/settle.txt 2>&1 && return 0
    sleep 1
  done
  echo "FAILED    no position went all the way in a minute"
  return 1
}
empty() { # waits up to 5 minutes for the queue to have nothing left
  for _ in $(seq 150); do
    docker compose exec -T rabbitmq rabbitmqctl -q list_queues name messages 2>/dev/null | tr -d '\r' |
      grep -qE '^positions[[:space:]]+0$' && return 0
    sleep 2
  done
  echo "FAILED    the queue is not empty"
  return 1
}
# A memory mount that is asked for is not always given, so the broker is asked where it writes.
writes_in_memory() {
  docker compose exec -T rabbitmq sh -c 'df -P "$(rabbitmqctl -q eval "rabbit:data_dir()." | tr -d \\\")" | grep -q "^tmpfs "'
}
normal() { # takes back what a part changed
  [ -n "$changed" ] || return 0
  if [ -n "$in_memory" ] && ! empty; then
    echo "the broker in memory is left there, so that what it holds is not lost. Once it is empty: docker compose up -d"
    return 1
  fi
  unset SAVE_DIRECTLY PUBLISH_CHANNELS COMPOSE_FILE COMPOSE_PATH_SEPARATOR
  up || { echo "FAILED    the containers did not go back: docker compose up -d" && return 1; }
  changed= in_memory=
}
trap 'docker rm -f $loader >/dev/null 2>&1 || true; normal || true; rm -f "$first" "$second"' EXIT
trap 'exit 130' INT TERM

# Processor time: of each container from its own account, and of the whole Linux that Docker runs on from /proc/stat. And how
# long the disk takes to confirm what was written, which nobody here controls and which decides how long an answer takes.
reading() (
  for c in $containers loadgen=$loader; do
    docker exec "${c#*=}" cat /proc/uptime /sys/fs/cgroup/cpu.stat /proc/stat /proc/diskstats 2>/dev/null |
      awk -v name="${c%%=*}" 'NR == 1 {up = $1} /^usage_usec/ {own = $2} /^cpu / {all = $2 + $3 + $4 + $7 + $8 + $9}
        $3 ~ /^sd[a-z]+$/ {confirmed += $19; took += $20} END {if (own != "") print name, up, own, all, confirmed, took}' &
  done
  wait
)
used() { # between the two readings; no total unless every container was read both times
  awk -v expected="$read_of loadgen" 'NR == FNR {up[$1] = $2; own[$1] = $3; all[$1] = $4; confirmed[$1] = $5; took[$1] = $6; next}
    $1 in up {s = $2 - up[$1]; c = ($3 - own[$1]) / 1e6 / s; sum += c; whole = ($4 - all[$1]) / 100 / s; seen[$1] = 1
      n = $5 - confirmed[$1]; each = n ? ($6 - took[$1]) / n : 0; often = n / s
      printf "cpu       %-9s %.2f cores\n", $1, c}
    END {n = split(expected, e, " "); for (i = 1; i <= n; i++) if (!(e[i] in seen)) missing = missing " " e[i]
      if (missing != "") {print "NOT VALID no processor reading of" missing; exit 1}
      if (!often) {print "NOT VALID no reading of the disk"; exit 1}
      printf "cpu       together  %.2f cores; the whole Linux of Docker %.2f\n", sum, whole
      printf "disk      %.1fms to confirm what was written, %.0f times a second\n", each, often}' "$first" "$second"
}
# A load with the processor it takes, read a quarter and three quarters of the way, in $out/$part.txt.
measured() { # seconds, then what else the generator takes
  seconds=$1
  containers=$(for s in $read_of; do echo "$s=$(docker compose ps -q $s)"; done)
  load "$@" >>$out/$part.txt &
  running=$!
  until [ "$(docker inspect -f '{{.State.Running}}' $loader 2>/dev/null)" = true ]; do
    kill -0 $running 2>/dev/null || break
    sleep 0.2
  done
  sleep $((seconds / 4))
  reading | sort >"$first"
  sleep $((seconds / 2))
  reading | sort >"$second"
  if [ -n "$sent_then" ]; then
    until grep -q '^accepted' $out/$part.txt || ! kill -0 $running 2>/dev/null; do sleep 0.2; done
    $sent_then >/dev/null 2>&1
  fi
  wait $running || true
  used >>$out/$part.txt || failed="$failed $part"
}

up --build
stored=$(mongo 'db.positions.estimatedDocumentCount()')
if [ "$stored" -lt 50000000 ]; then
  echo "only $stored positions stored: run docker compose run --rm fill first"
  exit 1
fi
settle # the broker answers
which_database
broker_limit || exit 1
# The hours read are of the past that fill wrote, the oldest there is.
from=$(mongo 'db.positions.find().limit(1).next()._id.m.toISOString()')
to=$(mongo "new Date(new Date('$from').getTime() + 83 * 60000).toISOString()")
failed=

for part in "$@"; do
  echo
  echo "== $part, $(date +%H:%M:%S)"
  rate=$usual sent_then= check=kept read_of='rabbitmq mongo receiver processor'
  which_database >$out/$part.txt
  case $part in
  target-*)
    sleep 20 # the disk is still writing what came before
    control
    load "${SECONDS_OF_TARGET:-600}" -reads 20 -reads-from "$from" -reads-to "$to" -report "/report/$part.md" >>$out/$part.txt || true
    docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' $(docker compose ps -q) >>$out/$part.txt
    ;;
  batches-*)
    check=passed changed=1
    for size in 1 100 500 1000; do
      (export BATCH_SIZE=$size && up processor)
      sleep 10
      echo "-- batches of $size" >>$out/$part.txt
      # One at a time does not keep up, and what is left over takes minutes: it gets fewer.
      load $((size == 1 ? 5 : 20)) >$out/one.txt || true
      cat $out/one.txt >>$out/$part.txt
      passed $out/one.txt || failed="$failed $part"
      [ $size = 1 ] || taken_all $out/one.txt || failed="$failed $part"
    done
    normal
    ;;
  fall-*)
    check=passed
    sh load/failures.sh "$rate" "${SECONDS_OF_FALL:-60}" mongo-stop >>$out/$part.txt || failed="$failed $part"
    on_time $out/$part.txt || echo "LATE      nothing is lost by it, but the load ended after its time: see how long the answers took" >>$out/$part.txt
    ;;
  direct-fall-*)
    check=passed changed=1
    SAVE_DIRECTLY=true sh load/failures.sh "$rate" "${SECONDS_OF_FALL:-60}" mongo-stop >>$out/$part.txt || failed="$failed $part"
    normal
    ;;
  queue-* | direct-* | ceiling-*)
    options= may=
    case $part in
    ceiling-*)
      what=${part#ceiling-}
      what=${what%-*}
      check=passed long=${SECONDS_OF_CEILING:-15} asked=${CEILING_RATE:-30000}
      ;;
    *) what=${part%-*} long=${SECONDS_OF_SIDE:-120} asked=$usual ;;
    esac
    case $what in
    queue | asis) ;;
    [0-9]*) asked=$what ;;
    calibrate) options=-calibrate check= ;; # nothing is saved, so there is nothing to check
    cores)
      export COMPOSE_FILE='compose.yaml;load/three-cores.yaml' COMPOSE_PATH_SEPARATOR=';'
      may=may
      ;;
    direct) export SAVE_DIRECTLY=true ;;
    channels) export PUBLISH_CHANNELS=32 ;;
    disk)
      empty
      export COMPOSE_FILE='compose.yaml;load/no-disk.yaml' COMPOSE_PATH_SEPARATOR=';'
      in_memory=1
      ;;
    mongo) ;;
    *) echo "unknown part: $part" && exit 2 ;;
    esac
    # The same start for every case: nothing kept from the one before, and warmed up by the control.
    changed=1
    up --force-recreate
    [ -z "$in_memory" ] || writes_in_memory || { echo "FAILED    the broker does not write in memory" && exit 1; }
    settle
    control $may
    sleep 20
    if [ $what = mongo ]; then
      read_of='rabbitmq receiver processor'
      docker compose stop mongo >/dev/null 2>&1
      sent_then='docker compose start mongo' # before the load looks for what it sent
    fi
    rate=$asked
    measured "$long" $options
    normal
    ;;
  *) echo "unknown part: $part" && exit 2 ;;
  esac
  cat $out/$part.txt
  [ -z "$check" ] || $check $out/$part.txt || failed="$failed $part"
done

echo
if [ -n "$failed" ]; then
  echo "FAILED:$failed"
  exit 1
fi
echo "nothing confirmed was lost, and nothing good was set aside"
