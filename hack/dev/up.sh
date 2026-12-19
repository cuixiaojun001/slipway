#!/usr/bin/env bash
# Local development environment on k3d: cluster, KubeVela, the Slipway addon and a
# locally built server image. Safe to re-run; the cluster is only created once.
#
# Requires: docker, k3d, kubectl, vela, go.
#
#   hack/dev/up.sh
#   ./bin/slipway login http://api.127.0.0.1.nip.io --token devtoken
set -euo pipefail
cd "$(dirname "$0")/../.."

CLUSTER="${CLUSTER:-slipway}"
TOKEN="${SLIPWAY_TOKEN:-devtoken}"
PG_PASSWORD="${SLIPWAY_POSTGRES_PASSWORD:-devpgpass}"
OIDC_SECRET="${SLIPWAY_OIDC_CLIENT_SECRET:-devoidcsecret}"
# Dex lives under http://localhost/dex so that GitHub accepts the OAuth callback
# (GitHub only allows localhost or https hosts for callback URLs).
DEX_ISSUER="http://localhost/dex"
DEX_REDIRECT="http://localhost:8080/auth/callback"
IMAGE="localhost:5000/slipway/server:dev"
# Apps answer at <project>.<BASE_DOMAIN>; set BASE_DOMAIN to <LAN-IP>.nip.io to demo from a phone.
BASE_DOMAIN="${BASE_DOMAIN:-127.0.0.1.nip.io}"

if ! k3d cluster list "$CLUSTER" | grep -q "^$CLUSTER"; then
  echo "==> creating k3d cluster $CLUSTER"
  # Port 80 serves *.127.0.0.1.nip.io through Traefik; 8080 is the same ingress on an alternate port.
  k3d cluster create "$CLUSTER" --registry-config hack/dev/registries.yaml \
    -p "80:80@loadbalancer" -p "8080:80@loadbalancer"
fi

if ! kubectl get namespace vela-system >/dev/null 2>&1; then
  echo "==> installing KubeVela"
  vela install
fi
kubectl -n vela-system wait --for=condition=Available deployment/kubevela-vela-core --timeout=600s

echo "==> configuring slipway"
kubectl create namespace slipway --dry-run=client -o yaml | kubectl apply -f -
kubectl -n slipway create secret generic slipway-secrets \
  --from-literal=SLIPWAY_TOKEN="$TOKEN" \
  --from-literal=SLIPWAY_POSTGRES_PASSWORD="$PG_PASSWORD" \
  --from-literal=SLIPWAY_OIDC_CLIENT_SECRET="$OIDC_SECRET" \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl -n slipway create configmap slipway-config \
  --from-literal=SLIPWAY_BASE_DOMAIN="$BASE_DOMAIN" \
  --from-literal=SLIPWAY_INGRESS_CLASS=traefik \
  --from-literal=SLIPWAY_TLS=false \
  --from-literal=SLIPWAY_REGISTRY=localhost:5000 \
  --from-literal=SLIPWAY_BUILDKIT_ADDR=tcp://slipway-buildkit.slipway.svc:1234 \
  --from-literal=SLIPWAY_POSTGRES_HOST=slipway-postgres.slipway.svc \
  --from-literal=SLIPWAY_POSTGRES_PORT=5432 \
  --from-literal=SLIPWAY_POSTGRES_USER=postgres \
  --from-literal=SLIPWAY_POSTGRES_ADMIN_DB=postgres \
  --from-literal=SLIPWAY_PUBLIC_API_URL="http://localhost:8080" \
  --from-literal=SLIPWAY_OIDC_ISSUER="$DEX_ISSUER" \
  --from-literal=SLIPWAY_OIDC_CLIENT_ID=slipway \
  --from-literal=SLIPWAY_OIDC_REDIRECT_URL="$DEX_REDIRECT" \
  --from-literal=SLIPWAY_OIDC_INTERNAL_URL="http://slipway-dex.slipway.svc:5556" \
  --from-literal=SLIPWAY_DEX_NAMESPACE=slipway \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl -n slipway create secret generic slipway-oidc \
  --from-literal=SLIPWAY_OIDC_CLIENT_SECRET="$OIDC_SECRET" \
  --dry-run=client -o yaml | kubectl apply -f -
cat <<EOF | kubectl apply -f -
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: slipway-api
  namespace: slipway
spec:
  ingressClassName: traefik
  rules:
    - host: api.${BASE_DOMAIN}
      http: &paths
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: slipway-server
                port:
                  number: 8080
    - host: slipway.${BASE_DOMAIN}
      http: *paths
    # http://localhost is the one http origin GitHub accepts for app callbacks in development.
    - host: slipway.localhost
      http: *paths
    - host: api.localhost
      http: *paths
    - host: dex.localhost
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: slipway-dex
                port:
                  number: 5556
    - host: localhost
      http:
        paths:
          - path: /dex
            pathType: Prefix
            backend:
              service:
                name: slipway-dex
                port:
                  number: 5556
          - path: /
            pathType: Prefix
            backend:
              service:
                name: slipway-server
                port:
                  number: 8080
EOF

echo "==> enabling the slipway addon"
vela addon enable ./addon


# BuildKit pulls base images from Docker Hub; a mirror helps where that is slow or blocked.
if [ -n "${DOCKER_MIRROR:-}" ]; then
  kubectl -n slipway create configmap slipway-buildkit-config \
    --from-file=buildkitd.toml=<(printf '[registry."docker.io"]\n  mirrors = ["%s"]\n' "$DOCKER_MIRROR") \
    --dry-run=client -o yaml | kubectl apply -f -
  kubectl -n slipway rollout restart deployment/slipway-buildkit
fi

echo "==> building the server image"
go build -o bin/server ./cmd/server
go build -o bin/slipway ./cmd/cli
docker build -q -t "$IMAGE" .
k3d image import "$IMAGE" -c "$CLUSTER"
kubectl -n slipway set image deployment/slipway-server server="$IMAGE"
kubectl -n slipway patch deployment/slipway-server --type=json   -p '[{"op":"replace","path":"/spec/template/spec/containers/0/imagePullPolicy","value":"Never"}]' >/dev/null

for d in slipway-buildkit slipway-dex slipway-server; do
  n=0
  until kubectl -n slipway get "deployment/$d" >/dev/null 2>&1 || [ $n -ge 60 ]; do sleep 2; n=$((n+1)); done
done
# Keep accounts that were created through the dashboard when (re)applying the Dex config.
existing_users="$(kubectl -n slipway get configmap slipway-dex -o jsonpath='{.data.config\.yaml}' 2>/dev/null | awk '/^staticPasswords:/{f=1; print; next} f && /^[^ #-]/{f=0} f' || true)"
[ -n "$existing_users" ] || existing_users="staticPasswords: []"
cat <<EOF2 | kubectl apply -f -
apiVersion: v1
kind: ConfigMap
metadata:
  name: slipway-dex
  namespace: slipway
data:
  config.yaml: |
    issuer: $DEX_ISSUER
    storage:
      type: sqlite3
      config:
        file: /data/dex.db
    web:
      http: 0.0.0.0:5556
    telemetry:
      http: 0.0.0.0:5558
    enablePasswordDB: true
    staticClients:
      - id: slipway
        redirectURIs:
          - '$DEX_REDIRECT'
        name: Slipway
        secret: $OIDC_SECRET
    ${existing_users}
EOF2
kubectl -n slipway rollout restart deployment/slipway-dex >/dev/null
for d in slipway-buildkit slipway-dex slipway-server; do
  kubectl -n slipway rollout status "deployment/$d" --timeout=600s
done
kubectl -n slipway wait --for=condition=Ready pod/slipway-postgres-0 --timeout=300s

echo
echo "Slipway is running on k3d."
echo "  Dashboard : http://localhost:8080   (also http://slipway.$BASE_DOMAIN)"
echo "  API       : http://localhost:8080   (also http://api.$BASE_DOMAIN)"
echo "  Token     : $TOKEN   (automation token; people sign in with accounts)"
echo "  Sign-in   : open the dashboard once to create the first administrator account"
echo "  Apps      : http://<project>.$BASE_DOMAIN"
echo
echo "Next: ./bin/slipway login http://localhost:8080   (or --token $TOKEN for scripts)"
