#!/bin/sh
# Kills a MongoDB in the middle of writing, again and again, and counts what it had confirmed and does not have. Ends
# with an error if anything was lost when only the disk was asked for, which is what this system does.
#
#   sh load/durability.sh [seconds]
#
# It compares two disposable databases that differ in nothing but what they are asked for: the disk, or the majority of the
# servers and the disk. Both are deleted at the end, and the ones of the system are not touched.
set -eu
cd "$(dirname "$0")/.."
export MSYS_NO_PATHCONV=1

seconds=${1:-120}
image=$(awk '/image: mongo:/ {print $2; exit}' compose.yaml)
net=durability-$$
work=$(mktemp -d)
clean() {
  docker rm -fv "$net-disk" "$net-majority" "$net-disk-w" "$net-majority-w" >/dev/null 2>&1 || true
  docker network rm "$net" >/dev/null 2>&1 || true
  rm -r "$work"
}
trap clean EXIT

docker compose build -q receiver
docker network create "$net" >/dev/null
for which in disk majority; do
  docker run -d --name "$net-$which" --network "$net" "$image" --wiredTigerCacheSizeGB 0.25 >/dev/null
done

end=$(($(date +%s) + seconds))
rounds() { # which options
  which=$1
  shift
  k=0
  while [ "$(date +%s)" -lt "$end" ]; do
    k=$((k + 1))
    timeout 45 docker run --rm --name "$net-$which-w" --network "$net" position-ingest durability -mongo "mongodb://$net-$which:27017" "$@" >"$work/$which.now" 2>&1 &
    writer=$!
    for _ in $(seq 50); do
      grep -q writing "$work/$which.now" && break
      sleep 0.1
    done
    sleep "0.$((4 + k % 6))"
    docker kill -s KILL "$net-$which" >/dev/null
    docker start "$net-$which" >/dev/null
    wait $writer || true
    tail -1 "$work/$which.now" >>"$work/$which"
  done
}
rounds disk &
rounds majority -majority &
wait

echo "$image, killed while writing for $seconds s"
for which in disk majority; do
  awk -v which=$which '
    /^confirmed/ {n++; c += $2; l += $4; if ($4 > 0) bad++; next} {other++}
    END {printf "%-9s %d rounds, %d with loss: %d of %d confirmed documents lost; %d rounds without a result\n", which, n, bad, l, c, other}' "$work/$which"
done
grep -q '^confirmed' "$work/disk" || { echo "FAILED: no round finished"; exit 1; }
if grep '^confirmed' "$work/disk" | grep -qv 'lost 0$'; then
  echo "FAILED: the database lost what it said was on the disk"
  exit 1
fi
