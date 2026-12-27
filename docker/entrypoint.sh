#!/bin/bash
# Entrypoint of the all-in-one image. k3s must be PID 1 to set up its cgroups, so the
# installer runs as a background supervisor that talks to the API server once it is up.
set -euo pipefail

if [ ! -d /var/lib/rancher/k3s/data ]; then
  mkdir -p /var/lib/rancher/k3s
  cp -a /k3s-bundle/data /var/lib/rancher/k3s/data
fi
command -v kubectl >/dev/null || ln -sf /usr/local/bin/k3s /usr/local/bin/kubectl

MIRROR="${SLIPWAY_DOCKER_MIRROR:-}"
install -d /etc/rancher/k3s
# Keep the node identity with the cluster when the Docker container is replaced.
if [ ! -e /etc/rancher/node ]; then
  install -d -m 0700 /var/lib/rancher/k3s/slipway-node
  ln -s /var/lib/rancher/k3s/slipway-node /etc/rancher/node
fi
{
  echo "mirrors:"
  echo '  "localhost:5000":'
  echo "    endpoint:"
  echo '      - "http://127.0.0.1:5000"'
  if [ -n "$MIRROR" ]; then
    echo '  "docker.io":'
    echo "    endpoint:"
    echo "      - \"$MIRROR\""
  fi
} > /etc/rancher/k3s/registries.yaml

: > /run/slipway-ready
/installer.sh &
exec /bin/k3s server --write-kubeconfig-mode 644
