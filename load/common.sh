# What load/measure.sh and load/failures.sh both do. They read it with ".", from the root of the repository.

# Starts the containers, and says what went wrong when it cannot.
up() {
  said=$(docker compose up -d --wait "$@" 2>&1) && return 0
  echo "$said"
  echo "FAILED    docker compose up"
  return 1
}
# Which database is measured, and how full it is. COMPOSE_PROJECT_NAME picks it.
which_database() {
  echo "project   $(docker compose config 2>/dev/null | awk '/^name:/ {print $2}'), $(docker compose exec -T mongo \
    mongosh --quiet positions --eval 'db.positions.estimatedDocumentCount()' 2>/dev/null | tr -d '\r') positions stored"
}
# A name the broker does not read is accepted without an error, so the value in use is asked back.
broker_limit() {
  wanted=$(awk -F' *= *' '/^[^#]*wal_max_size_bytes *=/ {print $2}' deploy/rabbitmq.conf)
  in_use=$(docker compose exec -T rabbitmq rabbitmqctl eval 'maps:get(wal_max_size_bytes, ra_system:fetch(quorum_queues)).' 2>/dev/null |
    tr -d '\r')
  echo "limit of the broker's log: ${wanted:-none} bytes in deploy/rabbitmq.conf, ${in_use:-unknown} in the running broker"
  [ -n "$wanted" ] && [ "$in_use" = "$wanted" ] && return 0
  echo "FAILED    the broker does not use the limit of the file: check the name of the line, then docker compose restart rabbitmq"
  return 1
}
