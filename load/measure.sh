#!/bin/sh
# Measures the target in the real case: the same 50,000 vehicles, with 50 million positions already stored.
#
#   docker compose run --rm fill        once, before
#   sh load/measure.sh [part ...]
#
# Parts: target-1 target-2 target-3 batches-1 batches-2 batches-3 fall-1 fall-2 fall-3
# With none, all of them: about an hour. Each can be run alone, so it can be stopped and gone on with later. What each
# one printed stays in results/.
#
# It needs the computer free: each part begins with a control of 10 s, and stops when it is not. ANYWAY=1 goes on.
set -eu
export MSYS_NO_PATHCONV=1 # Git Bash on Windows rewrites what looks like a path
cd "$(dirname "$0")/.."
[ $# -gt 0 ] || set -- target-1 target-2 target-3 batches-1 batches-2 batches-3 fall-1 fall-2 fall-3
rate=${RATE:-10000}
out=results
mkdir -p $out

mongo() { docker compose exec -T mongo mongosh --quiet positions --eval "$1"; }
load() { # seconds, then what else the generator takes
  seconds=$1
  shift
  timeout $((seconds + 400)) docker compose run --rm -v "./$out:/report" loadgen -rate "$rate" -duration "${seconds}s" "$@" 2>&1 | grep -vE '^ *Container '
}
passed() { grep -q 'missing in the database: 0$' "$1" && grep -q '^set aside 0 ' "$1" && ! grep -q '^NOT VALID' "$1"; }
control() {
  sleep 20 # the disk is still writing what came before
  load 10 >$out/control.txt || true
  got=$(awk '/^accepted/ {for (i = 1; i <= NF; i++) if ($i == "packets/s") print $(i-1)}' $out/control.txt)
  if [ "${got:-0}" -lt $((rate * 95 / 100)) ]; then
    cat $out/control.txt
    echo "NOT VALID: ${got:-0} a second in the control. The computer is busy, or this is above what it can do."
    [ "${ANYWAY:-}" = 1 ] || exit 1
  fi
}

docker compose up -d --build --wait >/dev/null 2>&1
stored=$(mongo 'db.positions.estimatedDocumentCount()')
if [ "$stored" -lt 50000000 ]; then
  echo "only $stored positions stored: run docker compose run --rm fill first"
  exit 1
fi
# The hours read are of the past that fill wrote, the oldest there is.
from=$(mongo 'db.positions.find().limit(1).next()._id.m.toISOString()')
to=$(mongo "new Date(new Date('$from').getTime() + 83 * 60000).toISOString()")
failed=

for part in "$@"; do
  echo
  echo "== $part, $(date +%H:%M:%S), $(mongo 'db.positions.estimatedDocumentCount()') positions stored"
  case $part in
  target-*)
    control
    load "${SECONDS_OF_TARGET:-600}" -reads 20 -reads-from "$from" -reads-to "$to" -report "/report/$part.md" >$out/$part.txt || true
    docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' $(docker compose ps -q) >>$out/$part.txt
    ;;
  batches-*)
    : >$out/$part.txt
    for size in 1 100 500 1000; do
      BATCH_SIZE=$size docker compose up -d --wait processor >/dev/null 2>&1
      sleep 10
      echo "-- batches of $size" >>$out/$part.txt
      # One at a time does not keep up, and what is left over takes minutes: it gets fewer.
      load $((size == 1 ? 5 : 20)) >$out/one.txt || true
      cat $out/one.txt >>$out/$part.txt
      passed $out/one.txt || failed="$failed $part"
    done
    docker compose up -d --wait processor >/dev/null 2>&1
    ;;
  fall-*)
    # At this rate the broker reaches its memory limit and refuses for some seconds: a result to write down, not a loss.
    sh load/failures.sh "$rate" 60 mongo-stop >$out/$part.txt || true
    ! grep '^FAILED  ' $out/$part.txt | grep -qv 'a packet was not accepted' || failed="$failed $part"
    ;;
  *) echo "unknown part: $part" && exit 2 ;;
  esac
  cat $out/$part.txt
  passed $out/$part.txt || failed="$failed $part"
done

echo
if [ -n "$failed" ]; then
  echo "FAILED:$failed"
  exit 1
fi
echo "nothing confirmed was lost, and nothing good was set aside"
