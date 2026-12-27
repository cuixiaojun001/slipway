[![CI](https://github.com/cuixiaojun001/slipway/actions/workflows/ci.yml/badge.svg)](https://github.com/cuixiaojun001/slipway/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/cuixiaojun001/slipway)](https://github.com/cuixiaojun001/slipway/releases/latest) [![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

English | [简体中文](README.zh-CN.md)

# Slipway

**Run web apps, APIs and static sites on your own server.** Give Slipway a folder, a ZIP or a Git repository. It builds the container, deploys it and returns a URL. Use the dashboard, the CLI or an MCP client.

<img src="docs/images/dashboard.png" alt="Team workspace showing project status, addresses and recent deployments" width="100%">

[Sign-in](docs/images/login.png) · [Project overview](docs/images/project-overview.png) · [Variables](docs/images/project-env.png) · [Logs](docs/images/project-logs.png) · [Mobile](docs/images/mobile.png)

## Try it in one command

You need Docker (Docker Desktop on macOS or Windows). Kubernetes runs inside the container, which is why it needs `--privileged`.

```bash
docker run -d --name slipway --hostname slipway --privileged \
  -p 127.0.0.1:8080:80 -p 127.0.0.1:80:80 \
  -v slipway-data:/var/lib/rancher/k3s \
  ghcr.io/cuixiaojun001/slipway/all-in-one:latest
```

The first start needs internet access to download images. You can run locally without a public IP or domain. Follow `docker logs -f slipway` until you see `Slipway is ready`, then open <http://localhost:8080> to create the administrator account. Use `docker start slipway` to start the same container again.

Select a workspace at the top left, then choose **Create New → Upload ZIP**. For English or Simplified Chinese and light, dark or system mode, open the bottom-left account menu and choose **Personal settings → Language and appearance**.

Install the [CLI](https://github.com/cuixiaojun001/slipway/releases/latest) on your PATH. Run `slipway version` and check for v0.1.1 or later. Approve the device code in the browser, then deploy a static site.

```bash
slipway login http://localhost:8080
mkdir hello-world && (cd hello-world && printf '<h1>Hello World</h1>\n' > index.html && slipway deploy)
```

Apps answer at `http://<project>.localhost`. Everything you create is kept in the `slipway-data` volume. In mainland China, add `-e SLIPWAY_DOCKER_MIRROR=https://docker.1ms.run` to the `docker run` command.

## Run it on your server

Start with a fresh Ubuntu 22.04 or 24.04 host with at least 2 vCPUs and 4 GB of RAM.

```bash
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | sudo bash

# with HTTPS on your own domain
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh \
  | sudo bash -s -- --domain apps.example.com --email you@example.com

# in mainland China, add --mirror https://docker.1ms.run to either command
```

The installer prints `http://slipway.<ip>.nip.io` or, with the HTTPS options, `https://slipway.<domain>`. Create the first administrator account there. Invite people under **Members** and configure GitHub sign-in under **Integrations**.

## Deploy with the CLI

The server installer tries to download the latest CLI if it is missing. [Release binaries](https://github.com/cuixiaojun001/slipway/releases/latest) support Linux and macOS on amd64 and arm64. From an existing application directory, run the following commands with your server address.

```bash
slipway login https://api.apps.example.com
slipway deploy
slipway env set LOG_LEVEL=info
slipway db create                 # optional Postgres database
slipway deploy                    # applies variables and DATABASE_URL
slipway status
```

Use `slipway logs <deployment-id>` for the build log and `slipway rollback` to restore the previous successful image.

### Choose a workspace

CLI v0.1.0 requires `login <url> --token <token>`. Upgrade for browser sign-in and workspace selection. The installer leaves an existing CLI in place, so replace the old binary or build `./bin/slipway` with `make cli`.

```bash
slipway deploy ./my-app --workspace personal
slipway deploy --repo https://github.com/you/your-app --workspace team
slipway status --workspace team
```

The CLI derives the project name from the supplied directory or repository. Override it with `--name`. Names are unique across the server. An explicit workspace mismatch stops the upload.

For a new project, the CLI prompts signed-in users to choose Personal or Team. Scripts can sign in with `slipway login <url> --token <token>`. Without a prompt, user accounts default to Personal and the server automation token defaults to Team. Existing projects keep their workspace.

## What it does

| Task | Where to start |
|---|---|
| Build | Slipway detects Next.js, Vite, Node, FastAPI, Flask, Streamlit, Go, PHP, Rust and plain HTML. A project `Dockerfile` takes precedence. |
| Inspect a deployment | Open a project for its status and recent deployments. Select a deployment for details. **Logs** separates build output from running container logs. |
| Configure a project | Edit **Variables** and **Domains**. Under **Settings**, manage replicas, CPU, memory, port, configuration files, mounted Secrets, persistent volumes, labels, annotations and an HTTP startup probe. |
| Apply changes | Review pending edits and choose **Redeploy** to reuse the running image. A rollback restores an earlier image and keeps pending edits separate. |
| Share access | Projects start private, including in Team. The creator and site administrators can grant access under **Members → Project access**. |
| Connect GitHub | Configure [GitHub sign-in and repository access](docs/GITHUB.md) independently. Public Git URLs work without a GitHub App. A GitHub App enables private repositories and deployment on push. |
| Enable HTTPS | Install with `--domain` and `--email` for Let's Encrypt certificates on the dashboard and default project addresses. |

## How it works

<img src="docs/images/architecture.svg" alt="Architecture: a browser, the CLI and an AI agent talk to the Slipway server, which runs with Dex, BuildKit, an image registry, Postgres, KubeVela and the app containers in one k3s cluster behind Traefik" width="100%">

One k3s cluster runs the Go server, dashboard and application workloads. BuildKit creates the image, KubeVela reconciles the `Application`, and Traefik routes `<project>.<domain>` to the running containers. See the [architecture guide](docs/ARCHITECTURE.md) for storage, rollout checks and access control.

## Use it from an AI assistant

```bash
claude mcp add slipway -- slipway mcp
```

Sign in with the CLI first. `slipway mcp` exposes `list_projects`, `deploy`, `project_status`, `deployment_logs`, `database_create`, `env_set` and `rollback`. The `deploy` tool accepts `workspace` set to `personal` or `team`.

## Status

Early preview for a single self-hosted server. [Releases](https://github.com/cuixiaojun001/slipway/releases) from v0.1.1 include the CLI, checksums and matching Docker tags. Pin `ghcr.io/cuixiaojun001/slipway/all-in-one:v0.1.1` for Docker or pass `--image ghcr.io/cuixiaojun001/slipway/server:v0.1.1` to the installer. The rolling tags `all-in-one:latest` and `server:dev` follow builds from `main`.

The [installer workflow](.github/workflows/installer.yml) covers repeat installation and CLI deployments. Live certificate issuance and GitHub webhooks need separate checks on a public host.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) and the [examples](examples/README.md). Run `make check` locally. The `make dev-up` cluster uses the same ports as the all-in-one container.

## License

[Apache-2.0](LICENSE)
