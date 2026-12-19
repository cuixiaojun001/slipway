# Slipway architecture

Slipway is one k3s cluster (single-node Kubernetes) that builds source code into images and runs them behind a reverse proxy. The `slipway server` is the only piece with product logic; the rest are stock components with small configurations. The [README](../README.md) covers usage; this page is the reference for how the pieces fit.

<img src="images/architecture.svg" alt="Architecture: a browser, the CLI and an AI agent talk to the Slipway server, which runs with Dex, BuildKit, an image registry, Postgres, KubeVela and the app containers in one k3s cluster behind Traefik" width="100%">

## Components

Everything in the table runs in namespace `slipway`, except KubeVela (`vela-system`), Traefik (k3s system) and the app containers (`prj-<id>`).

| Component | Image | Role | Port |
|---|---|---|---|
| `slipway-server` | `ghcr.io/cuixiaojun001/slipway/server` (Go, dashboard embedded) | HTTP API, dashboard, SQLite ledger; detects frameworks, generates Dockerfiles, drives BuildKit, writes Kubernetes objects, provisions databases | 8080 |
| `slipway-dex` | `dexidp/dex:v2.39.1` | OpenID Connect identity provider: email/password accounts and the optional GitHub connector | 5556 |
| `slipway-buildkit` | `moby/buildkit:v0.16.0` | Builds images; reached over gRPC | 1234 |
| registry sidecar | `registry:2` | Stores built images. Same pod as BuildKit, so pushes go to `localhost:5000`; `hostPort` 5000 lets the node pull from `127.0.0.1:5000` | 5000 |
| `slipway-postgres` | `postgres:16-alpine` | One database and one login per project | 5432 |
| KubeVela | installed by the installer (`vela install`) | Renders each `Application` into a Deployment and a Service and keeps them reconciled | |
| Traefik | k3s built-in | Routes `<project>.<base-domain>` to the project's Service; terminates TLS when enabled | 80, 443 |

Clients: the dashboard (session cookie), the CLI and the MCP server (personal tokens, from the device-code flow or `--token`). All of them talk to `slipway-server` only.

## A deploy, step by step

<img src="images/deploy-flow.svg" alt="Deploy flow: the client uploads source, the server detects the framework and generates a Dockerfile, BuildKit builds and pushes the image while logs stream back, the server writes the namespace, Secret, Ingress and Application, KubeVela starts the container, the server waits for readiness and reports the URL" width="100%">

1. **Source arrives.** The CLI uploads a tar.gz of the folder, skipping `node_modules`, `.git`, `.next`, `dist`, `build` and virtualenvs. The dashboard uploads a zip. A Git URL is cloned on the server (default branch, or the branch linked to the project). `internal/intake` extracts archives with path-traversal checks and unwraps a single top-level folder.
2. **Detect and generate.** `internal/detect` picks the framework and port; a project `Dockerfile` always wins. `internal/build` writes a Dockerfile: multi-stage, cache mounts for dependencies, non-root user, the detected port exposed.
3. **Build.** `internal/deployer` streams the context to BuildKit over gRPC and exports the result as `localhost:5000/slipway/prj-<id>:d<deployment>`. Progress goes to the deployment's log buffer and reaches the CLI and dashboard as Server-Sent Events.
4. **Provision the runtime.** In namespace `prj-<id>` the server writes the Secret `prj-<id>-env` (literal variables plus the keys of `prj-<id>-db`), the Ingress for `<project>.<base-domain>` and the KubeVela `Application`.
5. **Roll out.** KubeVela renders the Application. The server waits for the Application status, the new Deployment generation and a populated EndpointSlice, then records `running` and the URL. One deployment runs per project at a time.

On failure the server stores a summary built from the relevant log lines; the CLI adds a plain-language hint.

## Builds: generated Dockerfiles, not Cloud Native Buildpacks

Cloud Native Buildpacks (CNB, the `pack` CLI) also turns source into images without a Dockerfile, but it expects a Docker daemon. Slipway hosts run k3s with containerd only, so CNB would need a custom platform that orchestrates lifecycle, buildpacks and cache mounts as containers. For the frameworks Slipway supports, one readable Dockerfile per framework plus BuildKit is enough, and a project can always bring its own.

The registry is a BuildKit sidecar because BuildKit's `mirrors` setting only affects pulls; pushes go to the host named in the image reference. Pushing to `localhost:5000` needs no registry configuration (BuildKit treats localhost as plain HTTP), and the node's containerd reaches the same port through `hostPort` and the `registries.yaml` the installer writes (`localhost:5000` to `http://127.0.0.1:5000`).

## Runtime objects per project

```yaml
apiVersion: core.oam.dev/v1beta1
kind: Application
metadata:
  name: app-<project>            # in namespace prj-<id>
spec:
  components:
    - name: main                 # also the name of the Service
      type: webservice
      properties:
        image: localhost:5000/slipway/prj-<id>:d<deployment>
        ports: [{ port: 3000, expose: true }]   # expose: true creates the Service
        exposeType: ClusterIP
        env:
          - name: DATABASE_URL
            valueFrom:
              secretKeyRef: { name: prj-<id>-env, key: DATABASE_URL }
```

The Ingress is created directly with client-go; `k8s-objects` is not a built-in KubeVela trait. A rollback re-applies an earlier image through the same steps. Deleting a project removes the Application and the namespace, which cascades everything in it, and drops its database.

## Accounts and access

<img src="images/accounts-and-access.svg" alt="Accounts and access: accounts live in Dex, roles in Slipway's SQLite; the browser signs in through OpenID Connect, the CLI and MCP through a device code or a personal token; projects are private until members are added" width="100%">

- **Dex holds the accounts** as bcrypt hashes in the `slipway-dex` ConfigMap (`staticPasswords`). **Slipway's SQLite holds the roles** (`users.role`: admin or member). Creating or inviting an account from the dashboard edits that ConfigMap and restarts Dex.
- **The first account is an administrator.** With no accounts, the dashboard shows only the setup page.
- **Browser sessions** use an OpenID Connect code flow with PKCE (`/auth/login`, Dex, `/auth/callback`). The cookie holds a token whose hash is stored in `sessions`.
- **CLI and MCP** use personal tokens. `slipway login` starts a device flow: the server creates a code (`POST /auth/device/start`), you approve it at `/device` in the dashboard, the CLI polls `POST /auth/device/token`. `slipway login --token` saves a token created on the Personal tokens page. Only hashes are stored.
- **Projects are private by default.** `project_members` gives a user the admin or member role on one project; site administrators act as admins everywhere; non-members get a 404. Project admins change settings, members and deletion; members deploy, roll back and read logs.
- **GitHub sign-in** is a Dex connector configured from the Team page (an OAuth App, optionally limited to one organization). People signing in with GitHub for the first time join as members. See [GITHUB.md](GITHUB.md).

## Data model

SQLite on the `slipway-data` volume (`internal/store/schema.sql`). The cluster is the source of truth for what runs; the database is the ledger.

| Table | Holds |
|---|---|
| `projects` | name (a DNS label, used in the URL), linked repository, branch, auto-deploy flag |
| `deployments` | status (`building`, `deploying`, `running`, `failed`), source (`tarball`, `git`), image, framework, port, error summary |
| `domains` | host and TLS flag per project |
| `services` | the project's Postgres database name, user and Secret reference |
| `env_bindings` | key with a `literal` value or a `service` reference |
| `project_members`, `users`, `sessions`, `personal_tokens`, `device_codes` | access control and sign-in state |
| `settings` | GitHub App credentials created through the dashboard |

## Code map

```
cmd/server          wires the store, deployer, provisioner and identity provider
cmd/cli             slipway: login, deploy, status, logs, db, env, rollback, delete, mcp, version
internal/api        HTTP API, auth middleware, SSE logs, GitHub integration
internal/auth       OIDC sign-in, sessions, personal tokens, device flow
internal/dex        edits to the Dex ConfigMap: accounts, GitHub connector
internal/detect     framework detection
internal/build      Dockerfile generation, nginx config for static sites
internal/deploy     the KubeVela Application manifest
internal/deployer   BuildKit build, Kubernetes apply and waits, Postgres provisioning
internal/github     GitHub App client: installation tokens, repository listing, webhook check
internal/intake     tar.gz and zip extraction, git clone
internal/store      SQLite schema and access layer
internal/ui, web    dashboard (Vite + React) and its embedding into the server binary
addon/              KubeVela addon: server, Postgres, BuildKit with registry sidecar, Dex
install/            installer for a fresh Ubuntu server; --local mode for the Docker image
docker/             all-in-one image: k3s and the installer in one container
hack/dev/           k3d development environment
examples/           one sample project per framework
```

## What the installer does

1. Writes `/etc/rancher/k3s/registries.yaml` (`localhost:5000` to `http://127.0.0.1:5000`, plus the Docker Hub mirror when `--mirror` is given) and installs k3s.
2. Installs the `vela` CLI and KubeVela core.
3. Creates namespace `slipway`, the Secret `slipway-secrets` (Postgres password, OIDC client secret, optional automation token) and the ConfigMap `slipway-config` (base domain, registry, BuildKit address, Dex URLs).
4. With `--email`: enables cert-manager, creates a Let's Encrypt `ClusterIssuer`, and adds TLS for `api.<domain>`, `slipway.<domain>` and `dex.<domain>` to the API Ingress.
5. Creates the Ingress that sends `api.<base-domain>` and `slipway.<base-domain>` to `slipway-server:8080`.
6. Enables the addon, points the server Deployment at the chosen image, writes the real Dex configuration and waits for the rollouts.
7. Installs the CLI from the latest GitHub release unless `--skip-cli` is given.

Re-running is safe: existing secrets and Dex accounts are kept.

## Verified, and not

`.github/workflows/installer.yml` runs the installer twice on a fresh Ubuntu runner, deploys the Next.js example through the CLI, checks that the app answers, then exercises environment variables, database, rollback and delete; a FastAPI example confirms the app reaches Postgres. `ci.yml` runs `go vet`, `go test -race` and the dashboard build.

Not covered by CI: Let's Encrypt issuance (needs a domain), the GitHub App flow (needs a public https address), browsers other than Chrome. Single node by design: the registry `hostPort` and the SQLite file assume one host.
