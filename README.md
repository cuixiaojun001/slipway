[![CI](https://github.com/cuixiaojun001/slipway/actions/workflows/ci.yml/badge.svg)](https://github.com/cuixiaojun001/slipway/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/cuixiaojun001/slipway)](https://github.com/cuixiaojun001/slipway/releases/latest) [![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

English | [简体中文](README.zh-CN.md)

# Slipway

**Put an AI-written app online in minutes, on your own server.** Drop a zip (a Bolt or Lovable export) or a Git repository and Slipway builds it and serves it at a URL. Deploying needs nothing on your laptop except a browser or the 9 MB `slipway` CLI.

<img src="docs/images/dashboard.png" alt="Slipway dashboard: project cards with status, address and framework, and the list of recent deployments" width="100%">

## Try it in one command

You need Docker (Docker Desktop on macOS or Windows). Kubernetes runs inside the container, which is why it needs `--privileged`.

```bash
docker run -d --name slipway --hostname slipway --privileged -p 8080:80 -p 80:80 \
  -v slipway-data:/var/lib/rancher/k3s \
  ghcr.io/cuixiaojun001/slipway/all-in-one:latest
```

Open <http://localhost:8080> and create the first account. The first start downloads images, which takes a few minutes; the dashboard appears when it is ready (`docker logs -f slipway` shows progress). Then drag a zip into **Add Project**, or use the CLI:

```bash
slipway login http://localhost:8080   # prints a code and the page where you enter it
cd my-app && slipway deploy           # uploads the folder, builds it on the server, prints the URL
```

Apps answer at `http://<project>.localhost`. Everything you create is kept in the `slipway-data` volume. In mainland China, add `-e SLIPWAY_DOCKER_MIRROR=https://docker.1ms.run` to the `docker run` command.

## Run it on your server

This is the intended use: one machine that runs your team's apps. Start from a fresh Ubuntu 22.04 or 24.04 with at least 2 vCPU and 4 GB of RAM.

```bash
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | sudo bash

# with HTTPS on your own domain
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh \
  | sudo bash -s -- --domain apps.example.com --email you@example.com

# in mainland China, add --mirror https://docker.1ms.run to either command
```

The installer prints the dashboard address: `http://slipway.<ip>.nip.io`, or `https://slipway.<domain>` when you pass `--domain`. Open it once to create the first administrator account, invite teammates on the **Team** page, and optionally turn on **GitHub sign-in**.

The installer also puts the `slipway` CLI on the server. For your laptop, download it from the [releases page](https://github.com/cuixiaojun001/slipway/releases/latest) (Linux and macOS, amd64 and arm64).

```bash
slipway login https://api.apps.example.com      # prints a code; enter it in the dashboard
cd my-app && slipway deploy
slipway deploy --repo https://github.com/you/your-app   # or deploy a public Git repository
slipway db create                 # a Postgres database for this project; DATABASE_URL is injected on the next deploy
slipway env set OPENAI_API_KEY=sk-...
slipway rollback                  # back to the previous successful build
slipway status                    # your projects and their addresses
slipway logs <deployment-id>
slipway delete my-app
```

Scripts and CI can sign in with a personal token instead of a code: `slipway login <url> --token <token>`.

## What it does

| Area | What you get |
|---|---|
| Frameworks | Next.js, Vite, Node, FastAPI, Flask, Streamlit, Go, PHP, Rust and plain HTML are detected automatically. A `Dockerfile` in the project is used as is. |
| Deploy | Drag a zip into the dashboard, run `slipway deploy`, or give a public Git URL. Build logs stream live; a failed build ends with the relevant log lines and a hint in plain language. |
| Data | `slipway db create` gives each project its own Postgres database and injects `DATABASE_URL`. |
| Config | Environment variables per project, applied on the next deploy. |
| History | Every build is kept. `slipway rollback` brings an earlier one back; `slipway delete` removes the app, its history and its database. |
| Accounts and teams | Email and password, or "Sign in with GitHub", through a bundled Dex identity provider. Administrators manage accounts; members work on projects. |
| Access control | Projects are private by default. The creator administers a project; add people on its **Access** page. |
| HTTPS | Let's Encrypt certificates for the dashboard and every app, on a server with a domain. |
| GitHub | A GitHub App created in one click from the dashboard deploys private repositories and redeploys on every push. Needs a public https address; see [docs/GITHUB.md](docs/GITHUB.md). |

## How it works

<img src="docs/images/architecture.svg" alt="Architecture: a browser, the CLI and an AI agent talk to the Slipway server, which runs with Dex, BuildKit, an image registry, Postgres, KubeVela and the app containers in one k3s cluster behind Traefik" width="100%">

Everything runs as one k3s cluster (lightweight Kubernetes) on your server. The `slipway server` (Go) serves the dashboard and the API and keeps a small SQLite ledger. For each deploy it builds an image with BuildKit, writes a KubeVela `Application`, and lets Traefik route `<project>.<domain>` to the result. KubeVela is the application delivery layer: it turns the declaration into running containers and keeps them running. [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) has the details.

## Use it from an AI assistant

```bash
claude mcp add slipway -- slipway mcp
```

`slipway mcp` is a Model Context Protocol server. Ask Claude Code or Cursor to "deploy this folder with Slipway": it uploads the folder, waits for the rollout and returns the URL. Tools: `list_projects`, `deploy`, `project_status`, `deployment_logs`, `database_create`, `env_set`, `rollback`.

## Status

Early preview. Verified in CI: the installer on a fresh Ubuntu machine (run twice), then a CLI deploy, a database, a rollback and a delete. CLI binaries for Linux and macOS are published on the releases page (v0.1.0). Not exercised in CI: Let's Encrypt issuance, which needs a real domain. Not available: a hosted version. GitHub deploy-on-push needs a public https address, so it works on a server with a domain, not on localhost.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md). `make dev-up` starts a development cluster; the dashboard is then at <http://localhost:8080>.

## License

[Apache-2.0](LICENSE)
