#!/usr/bin/env bash
# End-to-end check of the self-update helper: it replaces a running dctri with
# a good version, then rolls back one that changes the database and exits.
#
# Usage: scripts/smoke-self-update.sh <docker|podman>
#
#   DCTRI_IMAGE  image to test (default: localhost/dctri:dev)
#   SMOKE_PORT   host port (default 18090)
#
# It starts the helper itself, with the state file dctri would have written, so
# it needs no registry and never touches the official image's tags.
set -euo pipefail

ENGINE=${1:?usage: smoke-self-update.sh <docker|podman>}
IMAGE=${DCTRI_IMAGE:-localhost/dctri:dev}
PORT=${SMOKE_PORT:-18090}
NAME=dctri-smoke-self
REF=localhost/$NAME:latest
BUILD_REF=localhost/$NAME:build
GOOD=
BASE=http://127.0.0.1:$PORT
ALPINE=docker.io/library/alpine:3
case "$ENGINE" in
  docker) SOCKET=/var/run/docker.sock ;;
  podman)
    SOCKET=${PODMAN_SOCKET:-/run/podman/podman.sock}
    [[ $(id -u) -eq 0 || -n ${PODMAN_SOCKET:-} ]] || SOCKET=${XDG_RUNTIME_DIR:?}/podman/podman.sock
    ;;
  *) echo "engine must be docker or podman" >&2; exit 2 ;;
esac

step() { printf '\n==> %s\n' "$*"; }
fail() {
  echo "FAIL: $*" >&2
  "$ENGINE" ps -a --filter "name=$NAME" >&2 || true
  "$ENGINE" logs "$NAME-dctri-update" 2>&1 | tail -n 20 >&2 || true
  exit 1
}
JAR=$(mktemp)
cleanup() {
  rm -f "$JAR"
  "$ENGINE" rm -f "$NAME-dctri-update" "$NAME" "$NAME-dctri-old" >/dev/null 2>&1 || true
  "$ENGINE" volume rm "$NAME-data" >/dev/null 2>&1 || true
  local image
  for image in "$REF" "$BUILD_REF" ${GOOD:+"$GOOD"}; do
    "$ENGINE" rmi -f "$image" >/dev/null 2>&1 || true
  done
}
trap cleanup EXIT
cleanup
JAR=$(mktemp)

field() { "$ENGINE" inspect --format "$1" "$NAME"; }
image_id() { "$ENGINE" image inspect --format '{{.Id}}' "$1" | sed 's/^sha256://'; }
running_image() { field '{{.Image}}' | sed 's/^sha256://'; }
in_data() { "$ENGINE" run --rm -i -v "$NAME-data:/data" "$ALPINE" "$@"; }
# Like a pull, tagging keeps the image that loses its tag. Building straight to
# $REF doesn't: Docker's containerd image store then forgets the old image.
build() {
  "$ENGINE" build -q -t "$BUILD_REF" - >/dev/null
  "$ENGINE" tag "$BUILD_REF" "$REF"
}
session() { curl -sS -o /dev/null -w '%{http_code}' -b "$JAR" "$BASE/api/session"; }
wait_up() {
  for _ in $(seq 1 60); do curl -fsS "$BASE/api/health" >/dev/null 2>&1 && return; sleep 1; done
  fail "dctri doesn't answer"
}

run_helper() { # updates $NAME to the image $REF names now; prints the state file
  local old
  old=$(running_image)
  in_data sh -c 'mkdir -p /data/self-update && cat > /data/self-update/state.json' <<JSON
{"format":1,"id":"smoke","from":"1.0.0","to":"1.1.0","status":"running","step":"handover","imageRef":"$REF",
 "containerName":"$NAME","oldContainerId":"$(field '{{.Id}}')","oldImageId":"sha256:$old","newImageId":"sha256:$(image_id "$REF")",
 "recorded":true,"startedAt":"2026-01-01T00:00:00Z"}
JSON
  "$ENGINE" run -d --name "$NAME-dctri-update" --label io.dctri.self-update=smoke --network none --restart unless-stopped \
    --security-opt label=disable -v "$SOCKET:/var/run/docker.sock" -v "$NAME-data:/data" "$IMAGE" self-update >/dev/null
  for _ in $(seq 1 120); do
    "$ENGINE" container inspect "$NAME-dctri-update" >/dev/null 2>&1 || break
    # Podman without systemd timers never runs scheduled checks; trigger one.
    [[ $ENGINE == podman ]] && podman healthcheck run "$NAME" >/dev/null 2>&1 || true
    sleep 1
  done
  "$ENGINE" container inspect "$NAME-dctri-update" >/dev/null 2>&1 && fail "the helper is still there after 2 minutes"
  in_data cat /data/self-update/state.json
}

step "start dctri"
"$ENGINE" tag "$IMAGE" "$REF"
# See smoke.sh: Docker needs the image's own healthcheck, Podman the JSON form.
health=(--health-interval 2s)
[[ $ENGINE == podman ]] && health+=(--health-cmd '["/usr/local/bin/dctri","healthcheck"]')
"$ENGINE" run -d --name "$NAME" --restart unless-stopped -p "127.0.0.1:$PORT:8080" -e DCTRI_SCAN_TIMEOUT=7m -e DCTRI_UPDATE_CHECK=false \
  "${health[@]}" --security-opt label=disable -v "$SOCKET:/var/run/docker.sock" -v "$NAME-data:/data" "$REF" >/dev/null
wait_up
curl -fsS -o /dev/null -c "$JAR" -H 'Content-Type: application/json' "$BASE/api/setup" \
  -d '{"username":"smoke-admin","password":"smoke test password","passwordConfirm":"smoke test password"}'

step "update to a good version"
OLD_ID=$(field '{{.Id}}')
build <<EOF2
FROM $IMAGE
LABEL smoke=good
EOF2
GOOD=$(image_id "$REF")
STATE=$(run_helper)
[[ $STATE == *'"status": "succeeded"'* ]] || fail "state: $STATE"
[[ $(running_image) == "$GOOD" && $(field '{{.Id}}') != "$OLD_ID" ]] || fail "the container wasn't replaced"
[[ $(field '{{.Config.Env}}') == *DCTRI_SCAN_TIMEOUT=7m* ]] || fail "a setting was lost"
"$ENGINE" container inspect "$NAME-dctri-old" >/dev/null 2>&1 && fail "the old container is still there"
wait_up
[[ $(session) == 200 ]] || fail "the session was lost"
echo "updated: new image, settings and session kept, old container and helper gone"

step "roll back a version that changes the database and exits"
build <<EOF2
FROM $ALPINE
RUN apk add -q --no-cache sqlite
ENTRYPOINT ["sh", "-c", "sqlite3 /data/dctri.db 'CREATE TABLE smoke_broken (x)'; echo smoke-boom; exit 3"]
EOF2
STATE=$(run_helper)
[[ $STATE == *'"status": "rolled_back"'* && $STATE == *smoke-boom* && $STATE == *'"restoringDatabase": true'* ]] || fail "state: $STATE"
[[ $(running_image) == "$GOOD" && $(field '{{.State.Status}}') == running ]] || fail "the previous version isn't running"
[[ $(image_id "$REF") == "$GOOD" ]] || fail "$REF still names the version that failed"
wait_up
[[ $(session) == 200 ]] || fail "the session was lost in the rollback"
[[ $(in_data sh -c "grep -c smoke_broken /data/dctri.db || true") == 0 ]] || fail "the failed version's table is still in the database"
LEFT=$(in_data find /data/self-update -type f ! -name state.json)
[[ -z $LEFT ]] || fail "left behind: $LEFT"
echo "rolled back: previous image, database and session are back"

echo
echo "PASS: $ENGINE self-update helper"
