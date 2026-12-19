#!/usr/bin/env bash
# Slipway installer: k3s -> KubeVela -> Slipway addon, on a fresh Ubuntu 22.04 / 24.04 server.
#
#   curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | sudo bash -s -- --domain slipway.example.com
#
# Options
#   --domain <host>   Base host for apps and the API. Apps get <project>.<host>, the API
#                     answers at api.<host>. Without it, hosts are derived from the node IP
#                     through nip.io (http://<project>.<ip>.nip.io), which is fine for trying it out.
#   --image <ref>     Server image. Default: ghcr.io/cuixiaojun001/slipway/server:dev
#   --image-tar <f>   Import a `docker save` tarball of the server image into the cluster
#                     instead of pulling --image from a registry (useful for CI and air-gapped hosts).
#   --mirror <url>    Docker Hub mirror for image pulls (helpful in mainland China).
#   --email <addr>    Enable HTTPS for the API and every app: installs cert-manager and
#                     requests Let's Encrypt certificates for --domain (or the nip.io hosts).
#   --github-app-id <id>          Enable the GitHub integration: deploy private repositories
#   --github-app-key <pem>        and redeploy on push. Pass the App ID, its private key file,
#   --github-app-slug <slug>      the app's URL slug and the webhook secret. See docs/GITHUB.md.
#   --github-webhook-secret <s>
#   --automation-token <token>   Also accept this static token as an administrator, for CI
#                     and scripts. People sign in with accounts instead.
#   --local           Run on a developer machine or inside Docker: everything answers on
#                     localhost (dashboard http://localhost:8080, apps at http://<name>.localhost).
#   --skip-k3s        Use the cluster in the current KUBECONFIG instead of installing k3s.
#   --skip-cli        Do not install the slipway CLI on this machine.
#
# Environment
#   GITHUB_PROXY      Optional prefix for GitHub download URLs, e.g. https://ghproxy.com/
#   KUBEVELA_VERSION  KubeVela CLI version to install (default: latest).
set -euo pipefail

IMAGE="ghcr.io/cuixiaojun001/slipway/server:dev"
IMAGE_TAR=""
DOMAIN=""
EMAIL=""
TLS="false"
GH_APP_ID=""
GH_APP_KEY=""
GH_APP_SLUG=""
GH_WEBHOOK_SECRET=""
AUTOMATION_TOKEN=""
MIRROR=""
SKIP_K3S=0
SKIP_CLI=0
LOCAL=0
GITHUB_PROXY="${GITHUB_PROXY:-}"

REGISTRY_REF="localhost:5000"
ADDON_DIR=""

log() { printf '\n\033[1;34m==> %s\033[0m\n' "$*"; }
warn() { printf '\033[1;33mwarning: %s\033[0m\n' "$*" >&2; }
die() { printf '\033[1;31merror: %s\033[0m\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --domain) DOMAIN="${2:?--domain needs a value}"; shift 2 ;;
    --email) EMAIL="${2:?--email needs a value}"; TLS="true"; shift 2 ;;
    --github-app-id) GH_APP_ID="${2:?--github-app-id needs a value}"; shift 2 ;;
    --github-app-key) GH_APP_KEY="${2:?--github-app-key needs a value}"; shift 2 ;;
    --github-app-slug) GH_APP_SLUG="${2:?--github-app-slug needs a value}"; shift 2 ;;
    --github-webhook-secret) GH_WEBHOOK_SECRET="${2:?--github-webhook-secret needs a value}"; shift 2 ;;
    --automation-token) AUTOMATION_TOKEN="${2:?--automation-token needs a value}"; shift 2 ;;
    --image) IMAGE="${2:?--image needs a value}"; shift 2 ;;
    --image-tar) IMAGE_TAR="${2:?--image-tar needs a value}"; shift 2 ;;
    --mirror) MIRROR="${2:?--mirror needs a value}"; shift 2 ;;
    --skip-k3s) SKIP_K3S=1; shift ;;
    --local) LOCAL=1; shift ;;
    --skip-cli) SKIP_CLI=1; shift ;;
    -h|--help) sed -n '2,30p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done

# Run from a checkout: prefer the addon directory next to this script.
ADDON_DIR="$(cd "$(dirname "$0")/../addon" 2>/dev/null && pwd || true)"

need_root() {
  if [ "$(id -u)" -ne 0 ]; then
    die "this step needs root; rerun with sudo"
  fi
}

ensure_tool() {
  if ! command -v "$1" >/dev/null 2>&1; then
    need_root
    log "installing $1"
    apt-get update -qq && apt-get install -y -qq "$1"
  fi
}

ensure_tool curl
ensure_tool openssl

if [ -f /etc/os-release ]; then
  . /etc/os-release
  case "${ID:-}:${VERSION_ID:-}" in
    ubuntu:22.04|ubuntu:24.04) ;;
    *) warn "tested on Ubuntu 22.04 / 24.04; this machine reports ${PRETTY_NAME:-unknown}" ;;
  esac
fi

K3S_KUBECONFIG="/etc/rancher/k3s/k3s.yaml"

# ---------------------------------------------------------------------------
log "step 1/4: Kubernetes"
if [ "$SKIP_K3S" -eq 1 ]; then
  command -v kubectl >/dev/null || die "--skip-k3s needs kubectl in PATH"
  kubectl get nodes >/dev/null || die "kubectl cannot reach a cluster"
else
  need_root
  if [ ! -f "$K3S_KUBECONFIG" ]; then
    install -d /etc/rancher/k3s
    {
      echo "mirrors:"
      echo "  \"$REGISTRY_REF\":"
      echo "    endpoint:"
      echo "      - \"http://127.0.0.1:5000\""
      if [ -n "$MIRROR" ]; then
        echo "  \"docker.io\":"
        echo "    endpoint:"
        echo "      - \"$MIRROR\""
      fi
    } > /etc/rancher/k3s/registries.yaml
    log "installing k3s"
    curl -sfL https://get.k3s.io | INSTALL_K3S_EXEC="server --write-kubeconfig-mode 644" sh -
  elif ! grep -q "$REGISTRY_REF" /etc/rancher/k3s/registries.yaml 2>/dev/null; then
    warn "k3s is already installed; add a mirror for $REGISTRY_REF to /etc/rancher/k3s/registries.yaml and restart k3s, or builds will not be pullable"
  fi
  export KUBECONFIG="$K3S_KUBECONFIG"
  command -v kubectl >/dev/null || ln -s /usr/local/bin/k3s /usr/local/bin/kubectl
fi

log "waiting for the node to be ready"
n=0
until kubectl wait --for=condition=Ready nodes --all --timeout=60s >/dev/null 2>&1; do
  n=$((n+1)); [ $n -lt 10 ] || { kubectl get nodes; die "nodes did not become ready"; }
  sleep 5
done

if [ -n "$IMAGE_TAR" ]; then
  # `docker save` keeps the image name, so --image must match the name inside the tarball.
  log "importing $IMAGE_TAR"
  need_root
  if command -v k3s >/dev/null 2>&1; then
    k3s ctr -n k8s.io images import "$IMAGE_TAR"
  else
    ctr -n k8s.io images import "$IMAGE_TAR"
  fi
fi

# ---------------------------------------------------------------------------
log "step 2/4: KubeVela"
if ! command -v vela >/dev/null 2>&1; then
  need_root
  curl -fsSL https://kubevela.io/script/install.sh | bash -s ${KUBEVELA_VERSION:-}
fi
if ! kubectl get namespace vela-system >/dev/null 2>&1; then
  log "installing KubeVela core"
  vela install
fi
kubectl -n vela-system wait --for=condition=Available deployment/kubevela-vela-core --timeout=600s

# ---------------------------------------------------------------------------
log "step 3/4: Slipway configuration"
SCHEME="http"
if [ "$TLS" = "true" ]; then
  SCHEME="https"
fi
if [ "$LOCAL" -eq 1 ]; then
  BASE_DOMAIN="localhost"
elif [ -z "$DOMAIN" ]; then
  NODE_IP="$(kubectl get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')"
  [ -n "$NODE_IP" ] || die "could not determine the node IP; pass --domain"
  BASE_DOMAIN="$NODE_IP.nip.io"
else
  BASE_DOMAIN="$DOMAIN"
fi
# In local mode the browser reaches everything through http://localhost:8080 (or port 80).
PUBLIC_API_URL="$SCHEME://api.$BASE_DOMAIN"
DEX_ISSUER="$SCHEME://dex.$BASE_DOMAIN"
DEX_REDIRECT="$SCHEME://slipway.$BASE_DOMAIN/auth/callback"
if [ "$LOCAL" -eq 1 ]; then
  PUBLIC_API_URL="http://localhost:8080"
  DEX_ISSUER="http://localhost/dex"
  DEX_REDIRECT="http://localhost:8080/auth/callback"
fi

kubectl create namespace slipway --dry-run=client -o yaml | kubectl apply -f -

# Secrets survive re-runs: read what exists, generate what is missing.
existing() { kubectl -n slipway get secret slipway-secrets -o "jsonpath={.data.$1}" 2>/dev/null | base64 -d 2>/dev/null || true; }
PG_PASSWORD="$(existing SLIPWAY_POSTGRES_PASSWORD)"; [ -n "$PG_PASSWORD" ] || PG_PASSWORD="$(openssl rand -hex 24)"
OIDC_SECRET="$(existing SLIPWAY_OIDC_CLIENT_SECRET)"; [ -n "$OIDC_SECRET" ] || OIDC_SECRET="$(openssl rand -hex 24)"
AUTOMATION_TOKEN="${AUTOMATION_TOKEN:-$(existing SLIPWAY_TOKEN)}"
SECRET_ARGS=(--from-literal=SLIPWAY_POSTGRES_PASSWORD="$PG_PASSWORD" --from-literal=SLIPWAY_OIDC_CLIENT_SECRET="$OIDC_SECRET")
if [ -n "$AUTOMATION_TOKEN" ]; then
  SECRET_ARGS+=(--from-literal=SLIPWAY_TOKEN="$AUTOMATION_TOKEN")
fi
kubectl -n slipway create secret generic slipway-secrets "${SECRET_ARGS[@]}" --dry-run=client -o yaml | kubectl apply -f - >/dev/null

kubectl -n slipway create configmap slipway-config \
  --from-literal=SLIPWAY_BASE_DOMAIN="$BASE_DOMAIN" \
  --from-literal=SLIPWAY_INGRESS_CLASS=traefik \
  --from-literal=SLIPWAY_TLS="$TLS" \
  --from-literal=SLIPWAY_REGISTRY="$REGISTRY_REF" \
  --from-literal=SLIPWAY_BUILDKIT_ADDR=tcp://slipway-buildkit.slipway.svc:1234 \
  --from-literal=SLIPWAY_POSTGRES_HOST=slipway-postgres.slipway.svc \
  --from-literal=SLIPWAY_POSTGRES_PORT=5432 \
  --from-literal=SLIPWAY_POSTGRES_USER=postgres \
  --from-literal=SLIPWAY_POSTGRES_ADMIN_DB=postgres \
  --from-literal=SLIPWAY_GITHUB_APP_SLUG="$GH_APP_SLUG" \
  --from-literal=SLIPWAY_PUBLIC_API_URL="$PUBLIC_API_URL" \
  --from-literal=SLIPWAY_OIDC_ISSUER="$DEX_ISSUER" \
  --from-literal=SLIPWAY_OIDC_CLIENT_ID=slipway \
  --from-literal=SLIPWAY_OIDC_REDIRECT_URL="$DEX_REDIRECT" \
  --from-literal=SLIPWAY_OIDC_INTERNAL_URL="http://slipway-dex.slipway.svc:5556" \
  --from-literal=SLIPWAY_DEX_NAMESPACE=slipway \
  --dry-run=client -o yaml | kubectl apply -f -

if [ -n "$GH_APP_ID" ]; then
  [ -f "$GH_APP_KEY" ] || die "--github-app-key must point to the app's .pem file"
  log "storing GitHub App credentials"
  kubectl -n slipway create secret generic slipway-github \
    --from-literal=SLIPWAY_GITHUB_APP_ID="$GH_APP_ID" \
    --from-literal=SLIPWAY_GITHUB_WEBHOOK_SECRET="$GH_WEBHOOK_SECRET" \
    --from-file=SLIPWAY_GITHUB_PRIVATE_KEY="$GH_APP_KEY" \
    --dry-run=client -o yaml | kubectl apply -f -
fi

# BuildKit only needs configuration when Docker Hub is mirrored; the in-cluster registry
# runs next to buildkitd and is reached as localhost:5000, which BuildKit treats as plain HTTP.
if [ -n "$MIRROR" ]; then
  kubectl -n slipway create configmap slipway-buildkit-config \
    --from-file=buildkitd.toml=<(printf '[registry."docker.io"]\n  mirrors = ["%s"]\n' "$MIRROR") \
    --dry-run=client -o yaml | kubectl apply -f -
fi

if [ "$TLS" = "true" ]; then
  log "enabling HTTPS with cert-manager ($EMAIL)"
  vela addon enable cert-manager
  kubectl -n cert-manager wait --for=condition=Available deployment/cert-manager --timeout=600s
  cat <<TLS_EOF | kubectl apply -f -
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: letsencrypt-prod
spec:
  acme:
    server: https://acme-v02.api.letsencrypt.org/directory
    email: $EMAIL
    privateKeySecretRef:
      name: letsencrypt-prod-account-key
    solvers:
      - http01:
          ingress:
            ingressClassName: traefik
TLS_EOF
fi

DASHBOARD_URL="$SCHEME://slipway.$BASE_DOMAIN"
if [ "$LOCAL" -eq 1 ]; then
  DASHBOARD_URL="http://localhost:8080"
fi
LOCAL_RULES=""
if [ "$LOCAL" -eq 1 ]; then
  LOCAL_RULES=$(printf '    - host: localhost\n      http:\n        paths:\n          - path: /dex\n            pathType: Prefix\n            backend:\n              service:\n                name: slipway-dex\n                port:\n                  number: 5556\n          - path: /\n            pathType: Prefix\n            backend:\n              service:\n                name: slipway-server\n                port:\n                  number: 8080')
fi
API_TLS=""
if [ "$TLS" = "true" ]; then
  API_TLS=$(printf '  annotations:\n    cert-manager.io/cluster-issuer: letsencrypt-prod\n  tls:\n    - hosts: [api.%s, slipway.%s, dex.%s]\n      secretName: slipway-api-tls' "$BASE_DOMAIN" "$BASE_DOMAIN" "$BASE_DOMAIN")
fi
cat <<INGRESS_EOF | kubectl apply -f -
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: slipway-api
  namespace: slipway
$API_TLS
spec:
  ingressClassName: traefik
  rules:
    - host: api.$BASE_DOMAIN
      http:
        paths: &paths
          - path: /
            pathType: Prefix
            backend:
              service:
                name: slipway-server
                port:
                  number: 8080
    - host: slipway.$BASE_DOMAIN
      http:
        paths: *paths
INGRESS_EOF

# ---------------------------------------------------------------------------
log "step 4/4: Slipway addon"
if [ -z "$ADDON_DIR" ] || [ ! -f "$ADDON_DIR/metadata.yaml" ]; then
  TMP="$(mktemp -d)"
  curl -fsSL "${GITHUB_PROXY}https://github.com/cuixiaojun001/slipway/archive/refs/heads/main.tar.gz" | tar -xz -C "$TMP"
  ADDON_DIR="$TMP/slipway-main/addon"
fi
vela addon enable "$ADDON_DIR"
kubectl -n slipway set image deployment/slipway-server server="$IMAGE"
if [ -n "$IMAGE_TAR" ]; then
  # The image was imported into containerd directly; never try to pull it.
  kubectl -n slipway patch deployment/slipway-server --type=json \
    -p '[{"op":"replace","path":"/spec/template/spec/containers/0/imagePullPolicy","value":"Never"}]' >/dev/null
fi

# KubeVela applies addon resources asynchronously; wait for the objects before their rollouts.
for d in slipway-buildkit slipway-dex slipway-server; do
  n=0
  until kubectl -n slipway get "deployment/$d" >/dev/null 2>&1 || [ $n -ge 60 ]; do sleep 2; n=$((n+1)); done
done

# Keep accounts that were created through the dashboard when (re)applying the Dex config.
existing_users="$(kubectl -n slipway get configmap slipway-dex -o jsonpath='{.data.config\.yaml}' 2>/dev/null | awk '/^staticPasswords:/{f=1; print; next} f && /^[^ #-]/{f=0} f' || true)"
[ -n "$existing_users" ] || existing_users="staticPasswords: []"
# Dex is the identity provider behind account sign-in. The addon starts it with a
# placeholder configuration; apply the real one and restart it before the server
# discovers the issuer.
cat <<DEX_EOF | kubectl apply -f - >/dev/null 2>&1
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
DEX_EOF
kubectl -n slipway rollout restart deployment/slipway-dex >/dev/null

for d in slipway-buildkit slipway-dex slipway-server; do
  kubectl -n slipway rollout status "deployment/$d" --timeout=600s
done
kubectl -n slipway rollout status statefulset/slipway-postgres --timeout=600s

if [ "$SKIP_CLI" -eq 0 ] && ! command -v slipway >/dev/null 2>&1; then
  ARCH="$(uname -m)"; case "$ARCH" in x86_64) ARCH=amd64 ;; aarch64) ARCH=arm64 ;; esac
  if curl -fsSL "${GITHUB_PROXY}https://github.com/cuixiaojun001/slipway/releases/latest/download/slipway_linux_$ARCH" -o /tmp/slipway; then
    need_root
    install -m 0755 /tmp/slipway /usr/local/bin/slipway
  else
    warn "no CLI release downloaded; build it from source with: go build -o slipway ./cmd/cli"
  fi
fi

# ---------------------------------------------------------------------------
log "Slipway is up"
cat <<EOF

  Dashboard   : $DASHBOARD_URL
  API address : $PUBLIC_API_URL
  Apps        : $SCHEME://<project>.$BASE_DOMAIN

if [ -n "$GH_APP_ID" ]; then
  printf '\n  GitHub webhook URL for your App settings:\n    %s://api.%s/webhooks/github\n' "$SCHEME" "$BASE_DOMAIN"
fi

Open the dashboard once to create the first administrator account, then invite
your team from the Team page. On your laptop:

  slipway login $SCHEME://api.$BASE_DOMAIN
  cd my-app && slipway deploy
  cd my-app && slipway deploy

EOF
