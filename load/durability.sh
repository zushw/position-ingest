#!/bin/sh
# Kills a MongoDB in the middle of writing, again and again, and counts what it had confirmed and does not have. Ends
# with an error if the replica set, which is what this system uses, lost anything.
#
#   sh load/durability.sh [seconds]
#
# It compares two disposable databases of the same version: one alone and one in a set of a single member. Both are
# deleted at the end, and the ones of the system are not touched.
set -eu
cd "$(dirname "$0")/.."
export MSYS_NO_PATHCONV=1

seconds=${1:-120}
image=$(awk '/image: mongo:/ {print $2; exit}' compose.yaml)
net=durability-$$
work=$(mktemp -d)
clean() {
  docker rm -fv "$net-alone" "$net-set" "$net-alone-w" "$net-set-w" >/dev/null 2>&1 || true
  docker network rm "$net" >/dev/null 2>&1 || true
  rm -r "$work"
}
trap clean EXIT

docker compose build -q receiver
docker network create "$net" >/dev/null
docker run -d --name "$net-alone" --network "$net" "$image" --wiredTigerCacheSizeGB 0.25 >/dev/null
docker run -d --name "$net-set" --hostname "$net-set" --network "$net" "$image" --wiredTigerCacheSizeGB 0.25 --replSet rs0 --bind_ip_all >/dev/null
for _ in $(seq 30); do
  docker exec "$net-set" mongosh --quiet --eval "rs.initiate({_id: 'rs0', members: [{_id: 0, host: '$net-set:27017'}]}).ok" >/dev/null 2>&1 && break
  sleep 1
done

end=$(($(date +%s) + seconds))
rounds() { # which address options
  which=$1 uri=$2
  shift 2
  k=0
  while [ "$(date +%s)" -lt "$end" ]; do
    k=$((k + 1))
    timeout 45 docker run --rm --name "$net-$which-w" --network "$net" position-ingest durability -mongo "$uri" "$@" >"$work/$which.now" 2>&1 &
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
rounds alone "mongodb://$net-alone:27017" -journal &
rounds set "mongodb://$net-set:27017/?replicaSet=rs0" &
wait

echo "$image, killed while writing for $seconds s"
for which in alone set; do
  awk -v which=$which '
    /^confirmed/ {n++; c += $2; l += $4; if ($4 > 0) bad++; next} {other++}
    END {printf "%-6s %d rounds, %d with loss: %d of %d confirmed documents lost; %d rounds without a result\n", which, n, bad, l, c, other}' "$work/$which"
done
grep -q '^confirmed' "$work/set" || { echo "FAILED: no round finished with the set"; exit 1; }
if grep '^confirmed' "$work/set" | grep -qv 'lost 0$'; then
  echo "FAILED: the set lost what it confirmed"
  exit 1
fi
