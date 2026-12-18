# Slipway

**Launch AI-coded apps in minutes.** Slipway is a self-hosted, open-source platform that turns a folder of code — the kind you get from Claude Code, Cursor, Bolt, or Lovable — into a running app with a URL. It is built on [KubeVela](https://kubevela.io) as the delivery control plane.

> Status: early development. The v1 target is a CLI-first core loop: install, deploy, status, logs, database.

## Why

AI coding tools let anyone produce working code, but "it works on my machine" is not "I can share it". Slipway closes that gap for people without an ops background: one command installs the platform on a server, one command ships an app from a laptop.

## How it works

```
install script ─▶ k3s ─▶ KubeVela ─▶ Slipway addon (server, Postgres, BuildKit, registry)

CLI ──HTTP + token──▶ server ──client-go──▶ OAM Application, Ingress, Secrets
```

- **Detect**: Slipway recognises Next.js, Vite, Node, FastAPI/Flask and Streamlit projects, and uses your own `Dockerfile` when one exists.
- **Build**: builds run inside the cluster with BuildKit, so nothing but the CLI is needed on your laptop.
- **Deliver**: every project becomes a KubeVela `Application`; the cluster is the source of truth for runtime state.
- **Data**: one command creates a Postgres database and injects `DATABASE_URL` into the app.

## Quick start (v1, in progress)

```bash
# on a fresh Ubuntu 22.04 / 24.04 server
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | bash

# on your laptop
slipway login https://<server-address> --token <token>
cd my-app && slipway deploy
slipway db create
```

## Local development

With Docker, [k3d](https://k3d.io), `kubectl`, the `vela` CLI and Go installed:

```bash
hack/dev/up.sh                      # k3d cluster, KubeVela, the addon and a locally built server
./bin/slipway login http://api.127.0.0.1.nip.io --token devtoken
cd examples/next-app && ../../bin/slipway deploy
curl http://next-app.127.0.0.1.nip.io/
```

In mainland China, point BuildKit at a Docker Hub mirror first: `DOCKER_MIRROR=docker.1ms.run hack/dev/up.sh`.

## Roadmap

- [ ] v1 core loop: install, deploy, status, logs, database
- [ ] Web UI
- [ ] Import from Bolt / Lovable exports; MCP server for agent-driven deploys
- [ ] Multi-cluster, teams, custom domains

## License

Apache-2.0
