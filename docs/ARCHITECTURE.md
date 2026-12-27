# Slipway architecture

Slipway builds and runs apps on a single k3s host. The Go server serves the React dashboard, accepts API requests and coordinates deployments. The [README](../README.md) covers installation and first use.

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
4. **Provision the runtime.** In namespace `prj-<id>` the server writes the environment Secret, the default Ingress and any requested persistent volume claims. It submits the KubeVela `Application` with the selected settings.
5. **Check the rollout.** The server waits for the Application to run and checks the Deployment's pod template for `slipway.io/deployment-id`. The controller must observe the new generation, update all requested replicas and make them available. Once the Service has a ready EndpointSlice endpoint, Slipway reconciles custom domains and records the successful deployment. Only one deployment can run per project at a time.

Build logs stream over SSE from an in-memory buffer. Deployment records and failure summaries survive a server restart, but the full build output does not. For runtime logs, `GET /projects/{name}/runtime-logs` reads the last 200 lines (up to 128 KiB) from a pod serving the project. The dashboard lets you switch pods.

## Building container images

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

Slipway manages Ingress objects directly with client-go. KubeVela handles the web service and its traits. The example above omits traits for brevity.

## Editing a running project

- **Save a draft.** Project admins read `GET /projects/{name}/runtime`, then send the config and its revision with `PUT` to the same URL. A stale revision returns HTTP 409. The response includes the applied settings, pending changes and a manifest preview. Environment edits track their original values separately.
- **Apply or discard.** A new build uses pending changes. `POST /projects/{name}/redeploy` applies them to the current image without a build. Pass its deployment ID as `toDeploymentId`. Slipway rejects a stale target. Use `DELETE /projects/{name}/runtime-changes` or `DELETE /projects/{name}/env-changes` to discard edits.
- **Roll back.** `POST /projects/{name}/rollback` deploys an earlier image with the last applied configuration. Pending edits remain available for review. A rollback does not restore database or volume contents.

`internal/deploy/runtime.go` maps CPU, memory and port to component properties. Traits control replicas, labels, annotations, an HTTP startup probe and storage. The deployment ID changes the pod template even when the image stays the same.

The `storage` trait creates ConfigMaps and mounts versioned Secrets and separately managed PVCs with `mountOnly`. Removing a mount keeps the claim. A `ReadWriteOncePod` claim requires a single replica and a `Recreate` rollout, which interrupts service briefly. Deleting a project removes its namespace, including the claims, and drops its database.

## Accounts and access

<img src="images/accounts-and-access.svg" alt="Accounts and access: accounts live in Dex, roles in Slipway's SQLite; the browser signs in through OpenID Connect, the CLI and MCP through a device code or a personal token; projects are private until members are added" width="100%">

- **Dex holds the accounts** as bcrypt hashes in the `slipway-dex` ConfigMap (`staticPasswords`). **Slipway's SQLite holds the roles** (`users.role`: admin or member). Creating or inviting an account from the dashboard edits that ConfigMap and restarts Dex.
- **The first account is an administrator.** With no accounts, the dashboard shows only the setup page.
- **Browser sessions** use an OpenID Connect code flow with PKCE (`/auth/login`, Dex, `/auth/callback`). The cookie holds a token whose hash is stored in `sessions`.
- **CLI and MCP** use personal tokens. Run `slipway login <url>` and approve the device code at `/device`, or use `--token` with a token created under **Personal tokens**. The server stores token hashes. The CLI saves the token locally.
- **Workspaces** group the projects a caller can already access. A project appears in Personal when `projects.personal_owner` matches the caller's email. Other accessible projects appear in Team. Project names are unique across the server.
- **Project access** starts private. The creator and site admins can manage access under **Members → Project access**. The `project_members` table assigns admin or member rights. Project members can deploy, roll back and read logs. Site admins can administer every project. Unauthorized project lookups return 404.
- **GitHub sign-in** uses an OAuth App configured under **Integrations**. Repository access uses a separate GitHub App. See the [GitHub guide](GITHUB.md).

## Data model

SQLite on the `slipway-data` volume (`internal/store/schema.sql`). The cluster is the source of truth for what runs; the database is the ledger.

| Table | Holds |
|---|---|
| `projects` | unique DNS name, personal owner, linked repository, branch and auto-deploy flag |
| `deployments` | status (`building`, `deploying`, `running`, `failed`), source (`tarball`, `git`), image, framework, port, error summary |
| `domains` | default host and TLS flag per project |
| `project_runtime` | revision, draft, applied settings and pending changes |
| `runtime_hosts` | custom hostnames reserved by the draft and applied configurations |
| `env_changes` | original values for pending environment edits |
| `services` | the project's Postgres database name, user and Secret reference |
| `env_bindings` | key with a `literal` value or a `service` reference |
| `project_members`, `users`, `sessions`, `personal_tokens`, `device_codes` | access control and sign-in state |
| `settings` | GitHub App credentials created through the dashboard |

## Code map

```
cmd/server          wires the store, deployer, provisioner and identity provider
cmd/cli             slipway: login, deploy, status, logs, db, env, rollback, delete, mcp, version
internal/api        HTTP API, auth, runtime validation, build and runtime logs, GitHub integration
internal/auth       OIDC sign-in, sessions, personal tokens, device flow
internal/dex        edits to the Dex ConfigMap: accounts, GitHub connector
internal/detect     framework detection
internal/build      Dockerfile generation, nginx config for static sites
internal/deploy     KubeVela Application and runtime traits
internal/deployer   BuildKit build, Kubernetes apply and waits, Postgres provisioning
internal/github     GitHub App client: installation tokens, repository listing, webhook check
internal/intake     tar.gz and zip extraction, git clone
internal/store      SQLite schema and access layer
internal/ui, web    embedded React dashboard, project routes, workspace navigation and locales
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
6. Enables the addon, selects the server image and waits for rollouts. On a server it checks the login API and verifies the Dex issuer through the ingress before reporting success. The addon's `apply-once` policy protects the Dex ConfigMap data on upgrades. `EnsureConfig` reconciles issuer and client settings while preserving accounts and connectors.
7. Tries to download the latest CLI release when `slipway` is missing, unless `--skip-cli` is set.

For local Docker installs, the supervisor checks the dashboard and Dex discovery endpoint before reporting readiness. The named volume holds the k3s state across restarts.

## Verification

- `make check` runs formatting checks, vet, Go race tests and the TypeScript and Vite build.
- [Installer CI](../.github/workflows/installer.yml) runs twice on Ubuntu. It checks that an account and test connector survive the second install, verifies Dex discovery, then exercises Next.js and FastAPI deployments, environment variables, Postgres, rollback and deletion through the CLI.
- `bash hack/test/all-in-one.sh <local-image>` checks setup, Dex sign-in, CLI device login and deployment to a personal workspace. It verifies the Hello World response before and after a restart. Use a trusted image. The test requires privileged Docker access.

Real certificate issuance and delivery of GitHub webhooks need a public host. The installer test uses a simulated connector and does not sign in to GitHub.
