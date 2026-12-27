#!/bin/sh
set -eu
probe() { curl -fsS --noproxy '*' --max-time 3 -H 'Host: localhost' "http://127.0.0.1$1"; }

probe / >/dev/null
probe /healthz >/dev/null
# A missing Dex rule can return the dashboard's HTML with status 200.
issuer="$(probe /dex/.well-known/openid-configuration | sed -n 's/.*"issuer":[[:space:]]*"\([^"]*\)".*/\1/p')"
test "$issuer" = 'http://localhost/dex'
