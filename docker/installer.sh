#!/bin/bash
# Supervisor for the all-in-one image: waits for the embedded cluster, then runs the
# installer in local mode. Re-running is idempotent, so container restarts converge.
set -uo pipefail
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

echo "==> Installing Slipway (the first run downloads images and takes a few minutes; later runs are quick)"
MIRROR="${SLIPWAY_DOCKER_MIRROR:-}"
attempt=0
until bash /slipway/install/install.sh --skip-k3s --skip-cli --local ${MIRROR:+--mirror "$MIRROR"} \
        --image "${SLIPWAY_SERVER_IMAGE:-ghcr.io/cuixiaojun001/slipway/server:dev}"; do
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
