#!/usr/bin/env bash
# Exercise the local installer and the real Dex sign-in flow in a disposable cluster.
# Usage: bash hack/test/all-in-one.sh <locally-built-all-in-one-image>
set -euo pipefail
image="${1:?pass a trusted local all-in-one image}"
work="$(mktemp -d)"
container=""
cleanup() {
  if [ -n "$container" ]; then
    docker stop -t 10 "$container" >/dev/null || true
    docker container rm -v "$container" >/dev/null || true
  fi
  rm -f "$work/cookies" "$work/page"
  rmdir "$work"
}
trap cleanup EXIT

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

echo "Waiting for fresh install ($container)"
wait_ready
request http://localhost:8080/auth/status | grep -F '"needsSetup":true' >/dev/null
email=smoke@example.com
password="$(openssl rand -hex 18)"
printf '{"email":"%s","password":"%s"}' "$email" "$password" |
  request --max-time 45 -H 'Content-Type: application/json' --data-binary @- http://localhost:8080/auth/setup >/dev/null
signin

echo "Checking sign-in after restart"
docker restart "$container" >/dev/null
wait_ready
signin
echo "Fresh install, sign-in, and account persistence passed"
