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

# The server image ships inside this image; import it once containerd is up so the
# first boot does not depend on reaching ghcr.io from inside the container.
if [ -f /images/server.tar ]; then
  /bin/ctr -n k8s.io images import /images/server.tar >/dev/null 2>&1 \
    || echo "server image import failed; the installer will pull the image instead"
fi

# Pods left over from an earlier run of this container can hang in Terminating because
# their containers vanished with the previous runtime; clear them so controllers replace them.
for pod in $(kubectl get pods -A --field-selector=status.phase=Terminating -o jsonpath='{range .items[*]}{.metadata.namespace}/{.metadata.name}{"\n"}{end}' 2>/dev/null); do
  kubectl delete pod "${pod#*/}" -n "${pod%%/*}" --force --grace-period=0 >/dev/null 2>&1 || true
done

echo "==> Installing Slipway (the first run downloads images and takes a few minutes; later runs are quick)"
MIRROR="${SLIPWAY_DOCKER_MIRROR:-}"
attempt=0
TAR_ARGS=()
[ -f /images/server.tar ] && TAR_ARGS=(--image-tar /images/server.tar)
until bash /slipway/install/install.sh --skip-k3s --skip-cli --local ${MIRROR:+--mirror "$MIRROR"} \
        --image "${SLIPWAY_SERVER_IMAGE:-ghcr.io/cuixiaojun001/slipway/server:dev}" "${TAR_ARGS[@]}"; do
  attempt=$((attempt+1))
  if [ $attempt -ge 10 ]; then break; fi
  echo "==> Not everything is up yet (images are still downloading); retrying in 60s ($attempt/9)"
  sleep 60
done
if [ $attempt -lt 10 ]; then
  cat <<EOM

  Slipway is ready: open http://localhost:8080 and create the first account.
  Apps answer at http://<project>.localhost (port 80 must be published).

EOM
else
  cat <<EOM

  Slipway installation failed; the output above explains why. The container keeps
  running so you can inspect it:  docker exec -it <name> kubectl -n slipway get pods

EOM
fi
