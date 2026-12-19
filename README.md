# Slipway

**Launch AI-coded apps in minutes.** Slipway is a self-hosted, open-source platform that turns a folder of code, or a zip exported from Bolt or Lovable, into a running app with a URL. It is built on [KubeVela](https://kubevela.io) as the delivery control plane.

> Status: early. The v1 core loop is verified end to end: install on a fresh Ubuntu server, deploy through the CLI or the dashboard, attach a database, roll back, delete.

> New to the project? Start with [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) (Chinese, illustrated): what the pieces are, what happens on a deploy, and what KubeVela, BuildKit and CNB mean here.

## Why

AI coding tools let anyone produce working code, but "it works on my machine" is not "I can share it". Slipway closes that gap for people without an ops background: one command installs the platform on a server, and deploying is a drag-and-drop or a single `slipway deploy`.

## Features

- **Dashboard** (Vercel-style): projects, drag-and-drop zip deploys, live build logs, rollbacks, environment variables, database creation and project deletion.
- **CLI**: `login`, `deploy`, `status`, `logs`, `db create`, `env`, `rollback`, `delete`.
- **AI agents**: `slipway mcp` exposes the same powers as [Model Context Protocol](https://modelcontextprotocol) tools, so Claude Code or Cursor can ship for you.
- **Frameworks**: Next.js, Vite, Node, FastAPI, Flask, Streamlit, Go, PHP, Rust and plain HTML sites are detected automatically; a `Dockerfile` in the project always wins.
- **Data**: one command creates a Postgres database per project and injects `DATABASE_URL`.
- **Accounts and teams**: a bundled Dex identity provider; create the first administrator from the dashboard, invite teammates, or enable "Sign in with GitHub" (optionally restricted to an organization) from the Team page. The CLI and MCP clients sign in with a device code; scripts can use personal tokens.
- **Per-project access**: new projects are visible to their creator and site administrators only; add members with admin or member roles on the project's Access page.
- **GitHub integration**: create a GitHub App in one click from the dashboard, then deploy your own (including private) repositories and redeploy on every push (needs an https server address).
- **HTTPS**: pass an email to the installer and every app gets a Let's Encrypt certificate.

## How it works

```
install script ─▶ k3s ─▶ KubeVela ─▶ Slipway addon (server + dashboard, Postgres, BuildKit with a registry sidecar)

CLI / dashboard / MCP ──HTTP + token──▶ server ──client-go──▶ Ingress, Secrets, KubeVela Application
                                              └──BuildKit──▶ image ──▶ in-cluster registry
```

The cluster is the source of truth for runtime state; the server keeps only the product record (projects, deployments, variables) in SQLite.

## Quick start

```bash
# on a fresh Ubuntu 22.04 / 24.04 server (2 vCPU, 4 GB)
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | sudo bash

# with your own domain and automatic HTTPS
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh \
  | sudo bash -s -- --domain slipway.example.com --email you@example.com

# in mainland China, add a Docker Hub mirror
  ... | sudo bash -s -- --mirror https://docker.1ms.run
```

The installer prints the dashboard URL (`http://slipway.<host>`) and the API address. Open the dashboard once to create the first administrator account, then drop a zip or paste a public Git URL into **Add Project**. The CLI signs in through the dashboard with a code:

```bash
slipway login http://api.<host>  # opens the dashboard to approve a code
cd my-app && slipway deploy      # uploads the folder, builds it in the cluster, prints the URL
slipway deploy --repo https://github.com/you/your-app   # or deploy a public Git repository
slipway env set OPENAI_API_KEY=sk-...   # injected on the next deploy
slipway db create                # Postgres for this project, DATABASE_URL injected
slipway rollback                 # back to the previous successful build
slipway delete my-app            # workload, history and database
```

Without a domain, apps answer at `http://<project>.<server-ip>.nip.io`, which is fine for trying it out.

## Use it from an AI agent

```bash
claude mcp add slipway -- slipway mcp
```

Tools: `list_projects`, `deploy`, `project_status`, `deployment_logs`, `database_create`, `env_set`, `rollback`. Ask your agent to "deploy this folder with Slipway" and it will ship, wait for the rollout and return the URL.

## Local development

With Docker, [k3d](https://k3d.io), `kubectl`, the `vela` CLI and Go installed:

```bash
DOCKER_MIRROR=docker.1ms.run hack/dev/up.sh   # k3d cluster, KubeVela, the addon, a locally built server
./bin/slipway login http://localhost:8080      # sign in with the browser and a code
cd examples/next-app && ../../bin/slipway deploy
open http://localhost:8080                       # the dashboard; create the first account there
```

Set `BASE_DOMAIN=<LAN-IP>.nip.io` to reach the apps from a phone on the same network. Scripts and CI can use `slipway login <url> --token <personal token>` (create one on the dashboard's Personal tokens page); the installer's `--automation-token` provisions an administrator-level static token. The dashboard lives in `web/` (Vite + React) and is embedded into the server binary; run `npm run build` in `web/` after changing it.

## Roadmap

- [ ] Multi-cluster delivery through KubeVela policies
- [ ] Packaged CLI releases for Linux and macOS

## License

Apache-2.0
