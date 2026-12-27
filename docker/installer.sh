#!/bin/bash
# Supervisor for the all-in-one image: waits for the embedded cluster, then runs the
# installer in local mode. Re-running is idempotent, so container restarts converge.
set -uo pipefail
# k3s needs the root cgroup to itself while it enables controllers; this supervisor
# must therefore live in its own cgroup.
mkdir -p /sys/fs/cgroup/slipway-supervisor 2>/dev/null && echo $$ > /sys/fs/cgroup/slipway-supervisor/cgroup.procs 2>/dev/null || true
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml
export PATH="/usr/local/bin:$PATH"

if [ ! -f /var/lib/rancher/k3s/server/token ]; then
  echo "==> Starting Kubernetes (first start)"
else
  echo "==> Starting Kubernetes"
fi
n=0
until kubectl wait --for=condition=Ready node --all --timeout=20s >/dev/null 2>&1; do
  n=$((n+1))
  if [ $n -ge 60 ]; then echo "Kubernetes did not become ready; run 'docker logs' and 'kubectl get nodes' to inspect"; exit 1; fi
  sleep 3
done

# On restart the API can briefly report yesterday's Ready status. Probe the
# actual KubeVela pod behind the admission webhook before updating the addon.
if kubectl -n vela-system get service/vela-core-webhook >/dev/null 2>&1; then
  echo "==> Waiting for the KubeVela webhook"
  for _ in {1..45}; do
    pods="$(kubectl -n vela-system get endpointslices -l kubernetes.io/service-name=vela-core-webhook \
      -o jsonpath='{.items[*].endpoints[?(@.conditions.ready==true)].targetRef.name}' --request-timeout=3s 2>/dev/null)"
    if [ -n "$pods" ] && kubectl get --request-timeout=3s \
      --raw="/api/v1/namespaces/vela-system/pods/${pods%% *}:9440/proxy/readyz" >/dev/null 2>&1; then
      break
    fi
    sleep 2
  done
fi

echo "==> Installing Slipway (the first run downloads images and takes a few minutes; later runs are quick)"
MIRROR="${SLIPWAY_DOCKER_MIRROR:-}"
attempt=0
# Let the installer import the bundled server and set its pull policy together.
TAR_ARGS=()
[ -f /images/server.tar ] && TAR_ARGS=(--image-tar /images/server.tar)
until bash /slipway/install/install.sh --skip-k3s --skip-cli --local ${MIRROR:+--mirror "$MIRROR"} \
        --image "${SLIPWAY_SERVER_IMAGE:-ghcr.io/cuixiaojun001/slipway/server:dev}" "${TAR_ARGS[@]}"; do
  attempt=$((attempt+1))
  if [ $attempt -ge 10 ]; then break; fi
  echo "==> Installation incomplete. Retrying in 60s ($attempt/9)"
  sleep 60
done
if [ $attempt -lt 10 ]; then
  for _ in {1..60}; do
    if /healthcheck.sh 2>/dev/null; then
      echo ready > /run/slipway-ready
      echo "==> Slipway is ready: http://localhost:8080"
      exit 0
    fi
    sleep 2
  done
  echo "The dashboard or Dex route did not become ready. Check Traefik and port 80."
fi
cat <<EOM

  Slipway installation failed; the output above explains why. The container keeps
  running so you can inspect it:  docker exec -it <name> kubectl -n slipway get pods

EOM
exit 1
