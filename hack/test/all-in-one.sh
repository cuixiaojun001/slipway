#!/usr/bin/env bash
# Exercise installation, Dex sign-in and CLI deployment in a disposable cluster.
# Usage from the repository root: [SLIPWAY_CLI=./bin/slipway] bash hack/test/all-in-one.sh <local-image>
set -euo pipefail
image="${1:?pass a trusted local all-in-one image}"
work="$(mktemp -d)"
cli="${SLIPWAY_CLI:-$work/slipway}"
export SLIPWAY_CONFIG="$work/config.json"
export NO_PROXY="localhost,127.0.0.1" no_proxy="localhost,127.0.0.1"
container=""
cli_pid=""
cleanup() {
  if [ -n "$cli_pid" ]; then
    kill "$cli_pid" 2>/dev/null || true
    wait "$cli_pid" 2>/dev/null || true
  fi
  if [ -n "$container" ]; then
    docker stop -t 10 "$container" >/dev/null || true
    docker container rm -v "$container" >/dev/null || true
  fi
  rm -f "$work/cookies" "$work/page" "$work/device" "$SLIPWAY_CONFIG" "$work/slipway" "$work/hello-world/index.html"
  if [ -d "$work/hello-world" ]; then rmdir "$work/hello-world"; fi
  rmdir "$work"
}
trap cleanup EXIT
if [ -z "${SLIPWAY_CLI:-}" ]; then go build -o "$cli" ./cmd/cli; fi
"$cli" version

# Publish only on loopback. Both OAuth origins must stay inside this test even
# when the developer's actual dashboard is listening on ports 80 and 8080.
container="$(docker run --pull=never -d --privileged --hostname slipway -p 127.0.0.1::80 \
  -e SLIPWAY_DOCKER_MIRROR "$image")"
request() {
  curl --noproxy '*' --connect-to "localhost:80:$endpoint" --connect-to "localhost:8080:$endpoint" \
    --fail --silent --show-error --max-time 15 --cookie "$work/cookies" --cookie-jar "$work/cookies" "$@"
}

wait_ready() {
  endpoint="$(docker port "$container" 80/tcp)"
  [[ "$endpoint" == 127.0.0.1:* ]] || exit 1
  local started deadline
  started="$(docker inspect -f '{{.State.StartedAt}}' "$container")"
  deadline=$((SECONDS + 1200))
  until docker logs --since "$started" "$container" 2>&1 | grep -F 'Slipway is ready' >/dev/null; do
    if (( SECONDS >= deadline )) || [ "$(docker inspect -f '{{.State.Running}}' "$container")" != true ]; then
      docker logs --tail 40 "$container"
      return 1
    fi
    sleep 5
  done
  request http://localhost:8080/healthz >/dev/null
  request http://localhost:8080/ | grep -F '<title>Slipway</title>' >/dev/null
  request http://localhost/dex/.well-known/openid-configuration | grep -F 'http://localhost/dex' >/dev/null
  request http://localhost/dex/static/slipway.js | grep -F 'slipway_locale' >/dev/null
  request http://localhost/dex/static/slipway.css | grep -F 'color-scheme: light dark' >/dev/null
}

signin() {
  # A new cookie jar forces a password check even if the previous session survived.
  : > "$work/cookies"
  local login approval req
  login="$(request -L -w '%{url_effective}' -o "$work/page" 'http://localhost:8080/auth/login?connector=local')"
  [[ "$login" == http://localhost/dex/* ]]
  grep -q 'name="password"' "$work/page"
  grep -q 'data-zh="登录 Slipway"' "$work/page"
  # Open another tab with the same browser cookies, then finish the first.
  request -L 'http://localhost:8080/auth/login?connector=local' >/dev/null
  approval="$(request -L -w '%{url_effective}' -o "$work/page" \
    --data-urlencode "login=$email" --data-urlencode "password=$password" "$login")"
  if [[ "$approval" == http://localhost/dex/approval* ]]; then
    req="$(sed -n 's/.*name="req" value="\([^"]*\)".*/\1/p' "$work/page" | head -1)"
    [ -n "$req" ]
    request -L --data-urlencode "req=$req" -d approval=approve "$approval" >/dev/null
  fi
  request http://localhost:8080/auth/status | grep -F "\"email\":\"$email\"" >/dev/null
  # Revisiting a consumed login URL must offer a fresh start without replaying credentials.
  request --no-fail "$login" | grep -F 'href="http://localhost:8080/auth/login"' >/dev/null
}

wait_cli() {
  local deadline=$((SECONDS + $1))
  while kill -0 "$cli_pid" 2>/dev/null; do
    if (( SECONDS >= deadline )); then
      echo "CLI $2 timed out after ${1}s on $endpoint" >&2
      return 1
    fi
    sleep 1
  done
  wait "$cli_pid"
  cli_pid=""
}

cli_deploy() {
  # The CLI connects to the ephemeral port. Approve its device code as the
  # signed-in browser user without touching the developer's saved CLI login.
  local code="" deadline=$((SECONDS + 30))
  "$cli" login "http://localhost:${endpoint##*:}" > "$work/device" &
  cli_pid=$!
  until [ -n "$code" ]; do
    if (( SECONDS >= deadline )) || ! kill -0 "$cli_pid" 2>/dev/null; then
      echo "CLI did not issue a device code on $endpoint" >&2
      return 1
    fi
    sleep 1
    code="$(sed -nE 's/^Open .* and enter the code: ([A-F0-9]{4}-[A-F0-9]{4})$/\1/p' "$work/device")"
  done
  printf '{"userCode":"%s"}' "$code" |
    request -H 'Content-Type: application/json' --data-binary @- http://localhost:8080/auth/device/authorize >/dev/null
  wait_cli 30 login
  grep -F "as $email." "$work/device" >/dev/null

  mkdir "$work/hello-world"
  printf '<h1>Hello World</h1>\n' > "$work/hello-world/index.html"
  "$cli" deploy "$work/hello-world" --workspace personal &
  cli_pid=$!
  wait_cli 1200 deploy
  "$cli" status --workspace personal |
    awk '$1 == "hello-world" && $2 == "running" && $3 == "http://hello-world.localhost" && $4 == "personal" { ok=1 } END { exit !ok }'
  "$cli" status --workspace team | grep -F 'No projects in the team workspace.' >/dev/null
}

check_app() {
  # Target only the disposable container, even if the same app exists locally.
  curl --noproxy '*' --fail --silent --show-error --max-time 10 --retry 10 --retry-delay 2 \
    -H 'Host: hello-world.localhost' "http://$endpoint/" | cmp - "$work/hello-world/index.html"
}

echo "Waiting for fresh install ($container)"
wait_ready
request http://localhost:8080/auth/status | grep -F '"needsSetup":true' >/dev/null
email=smoke@example.com
password="$(openssl rand -hex 18)"
printf '{"email":"%s","password":"%s"}' "$email" "$password" |
  request --max-time 45 -H 'Content-Type: application/json' --data-binary @- http://localhost:8080/auth/setup >/dev/null
signin

echo "Checking CLI device login, personal workspace and Hello World response"
cli_deploy
check_app

echo "Checking sign-in and Hello World after restart"
docker restart "$container" >/dev/null
wait_ready
signin
check_app
echo "Fresh install, Dex and CLI login, deployment, workspace and restart checks passed"
