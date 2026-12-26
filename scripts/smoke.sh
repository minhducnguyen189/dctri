#!/usr/bin/env bash
# End-to-end check of the dctri image with compose (story 001 acceptance criteria).
#
# Usage: scripts/smoke.sh <docker|podman> [--no-socket]
#
#   DCTRI_IMAGE  image to test (default: localhost/dctri:dev, build it with `make image VERSION=dev`)
#   SMOKE_PORT   host port (default 18080)
#
# Default mode: compose up → healthy → UI + /api/health (runtime matches the engine) →
#   first-run setup (201 + cookie, then 409) → /api/runtime (200, engine + version) →
#   /api/images (lists the dctri image itself) → /api/containers (the dctri container, running,
#   compose project dctri-smoke) → /api/images/{id} (its image, used by it; unknown id 404) →
#   container actions on a throwaway alpine container (start, stop, remove while running 409,
#   remove 204, gone 404) and on dctri itself (marked self, stop 409 self_container) →
#   container upgrades on throwaway images: settings, networks and volumes survive, a tag that
#   exits is rolled back with its log lines, dctri itself 409 →
#   session, logout, login (401 then 200) →
#   create user (201, duplicate 409) → forced password change → non-admin 403 →
#   delete user (non-admin 403, self 409, 204, their session 401, again 404) →
#   backup (named .tar.gz with only the manifest and the database, no snapshot left behind) →
#   restore it into a second dctri on empty volumes, during first-run setup (sign in with the old
#   password, nothing left behind, a file that is no backup 422, a second restore 409) →
#   recreate → installed_at unchanged, session kept, Trivy cache dir kept → trivy --version.
# --no-socket: plain run without the socket mount → healthy, runtime unavailable,
#   /api/runtime, /api/images and /api/containers 503 runtime_unavailable once signed in.
# Everything runs under the compose project "dctri-smoke" and is removed at the end.
set -euo pipefail

ENGINE=${1:?usage: smoke.sh <docker|podman> [--no-socket]}
MODE=${2:-}
export DCTRI_IMAGE=${DCTRI_IMAGE:-localhost/dctri:dev}
export DCTRI_PORT=${SMOKE_PORT:-18080}
PROJECT=dctri-smoke
TRIVY_VERSION=0.77.0
BASE="http://127.0.0.1:${DCTRI_PORT}"
cd "$(dirname "$0")/.."

case "$ENGINE" in
  docker) COMPOSE_FILE=compose.yaml ;;
  podman)
    COMPOSE_FILE=compose.podman.yaml
    if [[ $(id -u) -ne 0 && -z ${PODMAN_SOCKET:-} ]]; then
      export PODMAN_SOCKET="${XDG_RUNTIME_DIR:?XDG_RUNTIME_DIR unset}/podman/podman.sock"
    fi
    ;;
  *) echo "engine must be docker or podman" >&2; exit 2 ;;
esac

compose() { "$ENGINE" compose -p "$PROJECT" -f "$COMPOSE_FILE" "$@"; }
step() { printf '\n==> %s\n' "$*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

container_id() {
  "$ENGINE" ps -q --filter "label=com.docker.compose.project=${PROJECT}" | head -n1
}

wait_healthy() { # <container id or name>
  local status=""
  for _ in $(seq 1 60); do
    status=$("$ENGINE" inspect --format '{{.State.Health.Status}}' "$1" 2>/dev/null || true)
    [[ $status == healthy ]] && return 0
    # Podman without systemd timers never runs scheduled checks; trigger one.
    [[ $ENGINE == podman ]] && podman healthcheck run "$1" >/dev/null 2>&1 || true
    sleep 1
  done
  "$ENGINE" logs "$1" | tail -n 20 >&2
  fail "container $1 not healthy after 60s (last status: ${status:-none})"
}

health_field() { # <field>
  curl -fsS "$BASE/api/health" | sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p"
}

installed_at() {
  "$ENGINE" run --rm -v "${PROJECT}_dctri-data:/d:ro" docker.io/library/alpine:3 \
    sh -c "apk add -q --no-cache sqlite >/dev/null && sqlite3 /d/dctri.db \"select value from app_meta where key='installed_at'\""
}

# Throwaway images, containers, networks and volumes of the upgrade check.
APP_IMAGE="localhost/${PROJECT}-app"
remove_app() {
  local volumes
  volumes=$("$ENGINE" inspect --format '{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}} {{end}}{{end}}' \
    "${PROJECT}-app" "${PROJECT}-app-dctri-old" 2>/dev/null || true)
  "$ENGINE" rm -f "${PROJECT}-app" "${PROJECT}-app-dctri-old" >/dev/null 2>&1 || true
  # shellcheck disable=SC2086 # a list of names
  "$ENGINE" volume rm $volumes "${PROJECT}-app-data" >/dev/null 2>&1 || true
  "$ENGINE" network rm "${PROJECT}-app-net" "${PROJECT}-app-net2" >/dev/null 2>&1 || true
  "$ENGINE" rmi -f "$APP_IMAGE:1" "$APP_IMAGE:2" "$APP_IMAGE:bad" >/dev/null 2>&1 || true
}

JAR=$(mktemp)
BACKUP_DIR=$(mktemp -d)
cleanup() {
  step "cleanup"
  rm -rf "$JAR" "$BACKUP_DIR"
  "$ENGINE" rm -f "${PROJECT}-nosock" "${PROJECT}-victim" "${PROJECT}-fresh" >/dev/null 2>&1 || true
  "$ENGINE" volume rm "${PROJECT}-fresh-data" >/dev/null 2>&1 || true
  remove_app
  compose down -v >/dev/null 2>&1 || true
}
trap cleanup EXIT

if [[ $MODE == --no-socket ]]; then
  step "start $DCTRI_IMAGE without a runtime socket"
  # Docker runs a string --health-cmd through /bin/sh, which distroless lacks,
  # so on Docker rely on the image's exec-form HEALTHCHECK. Podman accepts the
  # JSON exec form and needs it when the image was built in OCI format.
  health_args=(--health-interval 5s)
  [[ $ENGINE == podman ]] && health_args+=(--health-cmd '["/usr/local/bin/dctri","healthcheck"]')
  "$ENGINE" run -d --name "${PROJECT}-nosock" -p "${DCTRI_PORT}:8080" \
    "${health_args[@]}" "$DCTRI_IMAGE" >/dev/null
  wait_healthy "${PROJECT}-nosock"
  curl -fsS "$BASE/" | grep -q '<app-root' || fail "UI not served"
  [[ $(health_field runtime) == unavailable ]] || fail "runtime should be unavailable"
  [[ -z $(health_field runtimeVersion) ]] || fail "runtimeVersion should be empty"
  [[ $(health_field db) == ok ]] || fail "db should be ok"
  NOSOCK_BODY='{"username":"smoke-admin","password":"smoke test password","passwordConfirm":"smoke test password"}'
  curl -fsS -o /dev/null -c "$JAR" -H 'Content-Type: application/json' -d "$NOSOCK_BODY" "$BASE/api/setup" || fail "setup failed"
  RT=$(curl -sS -b "$JAR" -w ' %{http_code}' "$BASE/api/runtime")
  [[ $RT == *'"error":"runtime_unavailable"'*' 503' ]] || fail "/api/runtime should be 503 runtime_unavailable: $RT"
  IMGS=$(curl -sS -b "$JAR" -w ' %{http_code}' "$BASE/api/images")
  [[ $IMGS == *'"error":"runtime_unavailable"'*' 503' ]] || fail "/api/images should be 503 runtime_unavailable: $IMGS"
  CTRS=$(curl -sS -b "$JAR" -w ' %{http_code}' "$BASE/api/containers")
  [[ $CTRS == *'"error":"runtime_unavailable"'*' 503' ]] || fail "/api/containers should be 503 runtime_unavailable: $CTRS"
  echo "PASS: no socket → healthy, UI served, runtime: unavailable, /api/runtime, /api/images and /api/containers 503"
  exit 0
fi

step "$ENGINE compose up ($COMPOSE_FILE, image $DCTRI_IMAGE)"
compose up -d
CID=$(container_id); [[ -n $CID ]] || fail "no container for project $PROJECT"
wait_healthy "$CID"

step "UI and health"
curl -fsS "$BASE/" | grep -q '<app-root' || fail "UI not served at $BASE/"
curl -fsS "$BASE/some/deep/link" | grep -q '<app-root' || fail "SPA fallback missing"
[[ $(health_field db) == ok ]] || fail "db not ok"
[[ $(health_field runtime) == "$ENGINE" ]] || fail "runtime is $(health_field runtime), want $ENGINE (is the socket mounted?)"
[[ -n $(health_field runtimeVersion) ]] || fail "runtimeVersion is empty"
echo "health: $(curl -fsS "$BASE/api/health")"

step "first-run setup"
setup_status() { curl -fsS "$BASE/api/setup"; }
[[ $(setup_status) == *'"required":true'* ]] || fail "fresh install should require setup: $(setup_status)"
SETUP_BODY='{"username":"smoke-admin","password":"smoke test password","passwordConfirm":"smoke test password"}'
HEADERS=$(curl -sS -o /dev/null -D - -c "$JAR" -H 'Content-Type: application/json' -d "$SETUP_BODY" "$BASE/api/setup")
grep -q '^HTTP/[0-9.]* 201' <<<"$HEADERS" || fail "POST /api/setup did not return 201: $(head -n1 <<<"$HEADERS")"
grep -qi '^set-cookie: dctri_session=.*HttpOnly' <<<"$HEADERS" || fail "no HttpOnly dctri_session cookie"
[[ $(setup_status) == *'"required":false'* ]] || fail "setup still required after POST"
CODE=$(curl -sS -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d "$SETUP_BODY" "$BASE/api/setup")
[[ $CODE == 409 ]] || fail "second POST /api/setup returned $CODE, want 409"
echo "setup: 201 + session cookie, then required:false and 409"

step "runtime info"
RT=$(curl -fsS -b "$JAR" "$BASE/api/runtime") || fail "GET /api/runtime failed"
[[ $RT == *"\"runtime\":\"$ENGINE\""* ]] || fail "/api/runtime = $RT, want runtime $ENGINE"
echo "runtime: $RT"

step "image list"
IMGS=$(curl -fsS -b "$JAR" "$BASE/api/images") || fail "GET /api/images failed"
[[ $IMGS == '{"images":['* ]] || fail "/api/images body: ${IMGS:0:200}"
# The dctri image itself is on the host, so it must be listed with its tag.
IMG_REPO=${DCTRI_IMAGE%:*} IMG_TAG=${DCTRI_IMAGE##*:}
[[ $IMGS == *"\"repository\":\"$IMG_REPO\",\"tag\":\"$IMG_TAG\""* ]] ||
  fail "/api/images does not list $DCTRI_IMAGE: ${IMGS:0:300}"
echo "images: $DCTRI_IMAGE listed"

step "container list and image detail"
CTRS=$(curl -fsS -b "$JAR" "$BASE/api/containers") || fail "GET /api/containers failed"
[[ $CTRS == '{"containers":['* ]] || fail "/api/containers body: ${CTRS:0:200}"
# The dctri container itself: running, in the smoke compose project, its image on the host.
[[ $CTRS == *'"imageExists":true,"state":"running"'*"\"composeProject\":\"$PROJECT\""* ]] ||
  fail "/api/containers does not list the running dctri container: ${CTRS:0:400}"
CID=$(container_id)
IMG_HEX=$("$ENGINE" inspect --format '{{.Image}}' "$CID" | sed 's/^sha256://')
DETAIL=$(curl -fsS -b "$JAR" "$BASE/api/images/$IMG_HEX") || fail "GET /api/images/$IMG_HEX failed"
[[ $DETAIL == *"\"tag\":\"$IMG_TAG\""*'"state":"running"'* ]] ||
  fail "/api/images/$IMG_HEX should show $DCTRI_IMAGE used by the running container: ${DETAIL:0:400}"
MISSING=$(curl -sS -o /dev/null -w '%{http_code}' -b "$JAR" "$BASE/api/images/$(printf '0%.0s' {1..64})")
[[ $MISSING == 404 ]] || fail "unknown image should be 404, got $MISSING"
echo "containers: dctri listed; image detail ok; unknown image 404"

step "container actions"
action() { # <method> <path> → status code
  curl -sS -o /dev/null -w '%{http_code}' -b "$JAR" -X "$1" "$BASE$2"
}
[[ $CTRS == *"\"id\":\"$("$ENGINE" inspect --format '{{.Id}}' "$CID")\""*'"self":true'* ]] ||
  fail "/api/containers should mark the dctri container as self: ${CTRS:0:600}"
SELF_ID=$("$ENGINE" inspect --format '{{.Id}}' "$CID")
[[ $(action POST "/api/containers/$SELF_ID/stop") == 409 ]] || fail "stopping dctri itself should be 409"
"$ENGINE" create -q --name "${PROJECT}-victim" docker.io/library/alpine:3 sleep 600 >/dev/null
VID=$("$ENGINE" inspect --format '{{.Id}}' "${PROJECT}-victim")
victim_state() { "$ENGINE" inspect --format '{{.State.Status}}' "${PROJECT}-victim"; }
[[ $(action POST "/api/containers/$VID/start") == 204 && $(victim_state) == running ]] || fail "start failed"
[[ $(action DELETE "/api/containers/$VID") == 409 ]] || fail "removing a running container should be 409"
[[ $(action POST "/api/containers/$VID/stop") == 204 && $(victim_state) != running ]] || fail "stop failed"
[[ $(action DELETE "/api/containers/$VID") == 204 ]] || fail "remove failed"
"$ENGINE" inspect "${PROJECT}-victim" >/dev/null 2>&1 && fail "container still exists after remove"
[[ $(action POST "/api/containers/$VID/start") == 404 ]] || fail "acting on a removed container should be 404"
echo "actions: dctri self 409; start 204 → running; remove running 409; stop 204; remove 204 → gone; 404"

step "container upgrades"
build_app() { # <tag> <version> <command as a JSON array>
  "$ENGINE" build -q -t "$APP_IMAGE:$1" - >/dev/null <<EOF
FROM docker.io/library/alpine:3
ENV APP_VERSION=$2
LABEL app.version=$2
STOPSIGNAL SIGKILL
CMD $3
EOF
}
json_field() { # <field>: its string value, from the JSON on stdin (the first one)
  grep -o "\"$1\":\"[^\"]*\"" | head -n1 | cut -d'"' -f4
}
app() { "$ENGINE" inspect --format "$1" "${PROJECT}-app"; }
upgrade_app() { # <container id> <tag> → the finished upgrade's JSON
  local options image up id
  options=$(curl -sS -b "$JAR" "$BASE/api/containers/$1/upgrade-options")
  image=$(grep -o "\"label\":\"$APP_IMAGE:$2\",\"imageId\":\"[^\"]*\"" <<<"$options" | cut -d'"' -f8 || true)
  [[ -n $image ]] || { echo "$APP_IMAGE:$2 not offered: $options"; return; }
  up=$(curl -sS -b "$JAR" -H 'Content-Type: application/json' -d "{\"ref\":\"$APP_IMAGE:$2\",\"imageId\":\"$image\"}" \
    "$BASE/api/containers/$1/upgrade")
  id=$(json_field id <<<"$up" || true)
  [[ -n $id ]] || { echo "not started: $up"; return; }
  for _ in $(seq 1 60); do
    up=$(curl -fsS -b "$JAR" "$BASE/api/upgrades/$id")
    [[ $(json_field status <<<"$up") != running ]] && break
    sleep 1
  done
  echo "$up"
}
remove_app
build_app 1 1 '["sleep","600"]'
build_app 2 2 '["sleep","600"]'
build_app bad 3 '["sh","-c","echo smoke-boom; exit 3"]'
"$ENGINE" network create "${PROJECT}-app-net" >/dev/null
"$ENGINE" network create "${PROJECT}-app-net2" >/dev/null
"$ENGINE" volume create "${PROJECT}-app-data" >/dev/null
APP_PORT=$((DCTRI_PORT + 1))
"$ENGINE" run -d --name "${PROJECT}-app" -e SMOKE_SETTING=kept -l smoke.label=kept -p "127.0.0.1:$APP_PORT:80" \
  --network "${PROJECT}-app-net" --network-alias smoke-alias --restart unless-stopped --ulimit nofile=1024:2048 \
  -v "${PROJECT}-app-data:/named" -v /anonymous "$APP_IMAGE:1" >/dev/null
"$ENGINE" network connect "${PROJECT}-app-net2" "${PROJECT}-app"
"$ENGINE" exec "${PROJECT}-app" sh -c 'echo named > /named/f; echo anonymous > /anonymous/f'
OLD_APP=$(app '{{.Id}}')
UP=$(upgrade_app "$OLD_APP" 2)
[[ $UP == *'"status":"succeeded"'* && $UP == *'"oldKept":false'* ]] || fail "upgrade did not succeed: $UP"
NEW_APP=$(app '{{.Id}}')
[[ $NEW_APP != "$OLD_APP" ]] || fail "the container was not replaced"
"$ENGINE" inspect "$OLD_APP" >/dev/null 2>&1 && fail "the old container is still here"
APP_ENV=$(app '{{json .Config.Env}}')
[[ $APP_ENV == *'"SMOKE_SETTING=kept"'* && $APP_ENV == *'"APP_VERSION=2"'* && $APP_ENV != *'"APP_VERSION=1"'* ]] ||
  fail "env after the upgrade: $APP_ENV"
APP_LABELS=$(app '{{json .Config.Labels}}')
[[ $APP_LABELS == *'"smoke.label":"kept"'* && $APP_LABELS == *'"app.version":"2"'* ]] || fail "labels after the upgrade: $APP_LABELS"
[[ $("$ENGINE" exec "${PROJECT}-app" cat /named/f /anonymous/f | tr '\n' ' ') == "named anonymous " ]] || fail "volume contents lost"
[[ $("$ENGINE" port "${PROJECT}-app" 80) == "127.0.0.1:$APP_PORT" ]] || fail "published port lost: $("$ENGINE" port "${PROJECT}-app")"
APP_NETS=$(app '{{json .NetworkSettings.Networks}}')
[[ $APP_NETS == *"\"${PROJECT}-app-net\""* && $APP_NETS == *"\"${PROJECT}-app-net2\""* && $APP_NETS == *'"smoke-alias"'* ]] ||
  fail "networks after the upgrade: $APP_NETS"
[[ $(app '{{.HostConfig.RestartPolicy.Name}}') == unless-stopped ]] || fail "restart policy lost"
[[ $("$ENGINE" exec "${PROJECT}-app" sh -c 'ulimit -Sn; ulimit -Hn' | tr '\n' ' ') == "1024 2048 " ]] || fail "ulimit lost"
echo "upgrade: env, label, port, networks, alias, volumes, restart policy, ulimit kept; the new image's own env used"

UP=$(upgrade_app "$NEW_APP" bad)
[[ $UP == *'"status":"rolled_back"'* && $UP == *'smoke-boom'* ]] || fail "upgrade to a broken tag: $UP"
[[ $(app '{{.Id}} {{.State.Status}}') == "$NEW_APP running" ]] || fail "original container not restored: $(app '{{.Id}} {{.State.Status}}')"
"$ENGINE" inspect "${PROJECT}-app-dctri-old" >/dev/null 2>&1 && fail "a -dctri-old container was left behind"
[[ $("$ENGINE" exec "${PROJECT}-app" cat /anonymous/f) == anonymous ]] || fail "volume contents lost in the rollback"
CODE=$(curl -sS -o /dev/null -w '%{http_code}' -b "$JAR" "$BASE/api/containers/$SELF_ID/upgrade-options")
[[ $CODE == 409 ]] || fail "upgrading dctri itself returned $CODE, want 409"
remove_app
echo "rollback: broken tag → original running again, log lines kept; dctri self 409"

step "login and logout"
api_code() { # <method> <path> [json body]; uses and updates the cookie jar
  local args=(-sS -o /dev/null -w '%{http_code}' -b "$JAR" -c "$JAR" -X "$1")
  [[ -n ${3:-} ]] && args+=(-H 'Content-Type: application/json' -d "$3")
  curl "${args[@]}" "$BASE$2"
}
LOGIN_OK='{"username":"smoke-admin","password":"smoke test password"}'
LOGIN_BAD='{"username":"smoke-admin","password":"wrong password"}'
[[ $(api_code GET /api/session) == 200 ]] || fail "setup cookie does not give a session"
[[ $(api_code POST /api/logout) == 204 ]] || fail "POST /api/logout did not return 204"
[[ $(api_code GET /api/session) == 401 ]] || fail "session still valid after logout"
[[ $(api_code GET /api/nope) == 401 ]] || fail "unknown API path reachable without a session"
[[ $(api_code POST /api/login "$LOGIN_BAD") == 401 ]] || fail "wrong password did not return 401"
[[ $(api_code POST /api/login "$LOGIN_OK") == 200 ]] || fail "login did not return 200"
[[ $(api_code GET /api/session) == 200 ]] || fail "no session after login"
echo "auth: session 200 → logout 204 → 401 → bad login 401 → login 200 → session 200"

step "user management"
NEW_USER='{"username":"smoke-user","password":"smoke user password","passwordConfirm":"smoke user password"}'
DUP_USER='{"username":"SMOKE-USER","password":"smoke user password","passwordConfirm":"smoke user password"}'
[[ $(api_code GET /api/users) == 200 ]] || fail "admin GET /api/users did not return 200"
[[ $(api_code POST /api/users "$NEW_USER") == 201 ]] || fail "admin POST /api/users did not return 201"
[[ $(api_code POST /api/users "$DUP_USER") == 409 ]] || fail "duplicate username (other case) did not return 409"
USER_JAR=$(mktemp)
user_code() { # <method> <path> [json body]; as smoke-user
  local args=(-sS -o /dev/null -w '%{http_code}' -b "$USER_JAR" -c "$USER_JAR" -X "$1")
  [[ -n ${3:-} ]] && args+=(-H 'Content-Type: application/json' -d "$3")
  curl "${args[@]}" "$BASE$2"
}
[[ $(user_code POST /api/login '{"username":"smoke-user","password":"smoke user password"}') == 200 ]] \
  || fail "new user cannot log in"
[[ $(user_code GET /api/nope) == 403 ]] || fail "user with initial password not restricted"
[[ $(user_code POST /api/me/password '{"currentPassword":"smoke user password","newPassword":"smoke user own password","newPasswordConfirm":"smoke user own password"}') == 204 ]] \
  || fail "POST /api/me/password did not return 204"
[[ $(user_code GET /api/users) == 403 ]] || fail "non-admin GET /api/users did not return 403"
[[ $(user_code POST /api/users "$NEW_USER") == 403 ]] || fail "non-admin POST /api/users did not return 403"
user_id() { # <username>; the account's id from GET /api/users (as the admin)
  curl -fsS -b "$JAR" "$BASE/api/users" | grep -o "\"id\":\"[0-9a-f-]\{36\}\",\"username\":\"$1\"" | cut -d'"' -f4
}
ADMIN_ID=$(user_id smoke-admin)
SMOKE_USER_ID=$(user_id smoke-user)
[[ -n $ADMIN_ID && -n $SMOKE_USER_ID ]] || fail "could not read user ids from GET /api/users"
CODE=$(user_code DELETE "/api/users/$ADMIN_ID")
[[ $CODE == 403 ]] || fail "non-admin DELETE /api/users/$ADMIN_ID returned $CODE, want 403 (ids: admin=$ADMIN_ID user=$SMOKE_USER_ID)"
[[ $(api_code DELETE "/api/users/$ADMIN_ID") == 409 ]] || fail "admin deleting themselves did not return 409"
[[ $(api_code DELETE "/api/users/$SMOKE_USER_ID") == 204 ]] || fail "admin DELETE /api/users/{id} did not return 204"
[[ $(user_code GET /api/session) == 401 ]] || fail "deleted user's session still valid"
[[ $(api_code DELETE "/api/users/$SMOKE_USER_ID") == 404 ]] || fail "deleting a deleted user did not return 404"
rm -f "$USER_JAR"
echo "users: list 200 → create 201 → duplicate 409 → new user restricted 403 → password changed 204 → non-admin 403"
echo "delete: non-admin 403 → self 409 → delete 204 → their session 401 → again 404"

step "backup"
curl -fsS -b "$JAR" -X POST -OJ --output-dir "$BACKUP_DIR" "$BASE/api/backup" || fail "POST /api/backup failed"
BACKUP=$(ls "$BACKUP_DIR")
[[ $BACKUP =~ ^dctri-backup-[0-9]{8}-[0-9]{6}\.tar\.gz$ ]] || fail "backup is named '$BACKUP'"
ENTRIES=$(tar -tzf "$BACKUP_DIR/$BACKUP") || fail "$BACKUP is not a readable archive"
[[ $ENTRIES == $'manifest.json\ndctri.db' ]] || fail "backup holds: $ENTRIES"
LEFT=$("$ENGINE" run --rm -v "${PROJECT}_dctri-data:/d:ro" docker.io/library/alpine:3 find /d -name 'tmp-backup-*')
[[ -z $LEFT ]] || fail "backup left $LEFT in the data volume"
echo "backup: $BACKUP with manifest.json and dctri.db, nothing left in the volume"

step "restore on a fresh install"
FRESH_PORT=$((DCTRI_PORT + 2))
FRESH="http://127.0.0.1:$FRESH_PORT"
"$ENGINE" run -d --name "${PROJECT}-fresh" -p "127.0.0.1:$FRESH_PORT:8080" -v "${PROJECT}-fresh-data:/data" "$DCTRI_IMAGE" >/dev/null
for _ in $(seq 1 30); do curl -fsS "$FRESH/api/health" >/dev/null 2>&1 && break; sleep 1; done
[[ $(curl -fsS "$FRESH/api/setup") == *'"required":true'* ]] || fail "the second dctri is not a fresh install"
restore() { # <path> [file]: answers with the body and the status code
  local args=(-sS -w ' %{http_code}' -X POST)
  [[ -n ${2:-} ]] && args+=(-H 'Content-Type: application/gzip' --data-binary "@$2")
  curl "${args[@]}" "$FRESH/api/setup/restore$1"
}
OUT=$(restore "" scripts/smoke.sh)
[[ $OUT == *'"not_a_backup"'*' 422' ]] || fail "uploading a script as a backup: $OUT"
OUT=$(restore "" "$BACKUP_DIR/$BACKUP")
[[ $OUT == *'"appVersion"'*' 200' ]] || fail "uploading the backup: $OUT"
OUT=$(restore "/$(json_field id <<<"$OUT")")
[[ $OUT == ' 204' ]] || fail "restoring the backup: $OUT"
[[ $(curl -fsS "$FRESH/api/setup") == *'"required":false'* ]] || fail "setup still required after the restore"
CODE=$(curl -sS -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d "$LOGIN_OK" "$FRESH/api/login")
[[ $CODE == 200 ]] || fail "signing in with the backed-up password returned $CODE"
OUT=$(restore "" "$BACKUP_DIR/$BACKUP")
[[ $OUT == *'"already_set_up"'*' 409' ]] || fail "restoring again without signing in: $OUT"
LEFT=$("$ENGINE" run --rm -v "${PROJECT}-fresh-data:/d:ro" docker.io/library/alpine:3 find /d -name 'tmp-*' -o -name '*.previous')
[[ -z $LEFT ]] || fail "the restore left $LEFT in the data volume"
"$ENGINE" rm -f "${PROJECT}-fresh" >/dev/null
echo "restore: wrong file 422 → backup 200 → restored 204 → old password works; again 409; nothing left in the volume"

step "Trivy binary"
"$ENGINE" run --rm --entrypoint /usr/local/bin/trivy "$DCTRI_IMAGE" --version | grep -q "Version: ${TRIVY_VERSION}" \
  || fail "trivy ${TRIVY_VERSION} not in image"

step "persistence across recreate"
BEFORE=$(installed_at); [[ -n $BEFORE ]] || fail "installed_at missing"
compose exec -T dctri /usr/local/bin/trivy --cache-dir /cache/trivy --version >/dev/null
compose up -d --force-recreate
NEW_CID=$(container_id); [[ $NEW_CID != "$CID" ]] || fail "container was not recreated"
wait_healthy "$NEW_CID"
AFTER=$(installed_at)
[[ $BEFORE == "$AFTER" ]] || fail "installed_at changed: $BEFORE -> $AFTER (database not persisted)"
[[ $(setup_status) == *'"required":false'* ]] || fail "admin account lost across recreate"
[[ $(api_code GET /api/session) == 200 ]] || fail "session lost across recreate"
"$ENGINE" run --rm -v "${PROJECT}_dctri-trivy-cache:/c:ro" docker.io/library/alpine:3 test -d /c \
  || fail "trivy cache volume missing"

echo
echo "PASS: $ENGINE compose → healthy, UI served, runtime $(health_field runtime) $(health_field runtimeVersion), setup 201/409, login/logout, trivy ${TRIVY_VERSION}, data persisted ($BEFORE)"
