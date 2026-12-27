# Contributing to Slipway

Slipway runs applications on a self-hosted k3s cluster. Start with the [README](README.md) and the [illustrated deployment flow](docs/ARCHITECTURE.md).

## Local development

Use Go (see `go.mod`) and Node.js 22. The tests and dashboard build run without a cluster. For a full development environment, start Docker and install [k3d](https://k3d.io), `kubectl` and the [vela](https://kubevela.io) CLI.

```bash
make dev-up
```

This builds the server and CLI, starts or updates a k3d cluster and installs the addon. Rerun it after server changes. Set `DOCKER_MIRROR` if BuildKit needs a Docker Hub mirror. The development cluster and the all-in-one container both bind ports 80 and 8080. To test only the CLI against an existing instance, use `make cli` and skip `make dev-up`.

Open <http://localhost:8080> and complete first-time setup if prompted. Run these commands from the repository root. Approve the device code in the dashboard. The temporary config keeps your usual CLI login intact.

```bash
export SLIPWAY_CONFIG="$(mktemp -d)/config.json"
./bin/slipway login http://localhost:8080
./bin/slipway deploy ./examples/static-site --workspace personal
./bin/slipway status --workspace personal
```

Open the URL printed by the CLI. The default app domain is `127.0.0.1.nip.io` for k3d and `localhost` for Docker. The k3d setup uses public development credentials. Keep it on a trusted machine.

```bash
kubectl -n slipway logs deploy/slipway-server -f      # server logs
kubectl -n prj-1 get application,deploy,svc,ingress    # substitute the project namespace
npm --prefix web run dev                              # Vite on port 5173 with API proxying
```

## Tests and checks

```bash
go test ./...                 # Go unit tests (CI runs them with -race)
make web                      # install dependencies, type-check and build the dashboard
make check                    # gofmt check + go vet + go test -race + dashboard build
```

The dashboard's build output is embedded into the server binary, so run `npm run build` in `web/` after changing the dashboard and before building the server. Only `web/dist/.gitkeep` is tracked; never commit the build output.

For dashboard copy, use `tr()` and add Simplified Chinese translations to the matching module in `web/src/locales/`. Dex renders its own templates in `addon/resources/06-dex-ui.yaml`. Check both languages and light, dark and system modes across the sign-in redirect.

For runtime changes, test saving, discarding and applying an edit to a sample project. Verify that a redeploy uses the current image and a rollback leaves pending edits intact. For CLI changes, run `go test ./cmd/cli` and check both directory and repository name selection.

Run `bash hack/test/all-in-one.sh <local-image>` with a trusted all-in-one image to test first setup, Dex sign-in, CLI device login and a Hello World deployment across a restart. Set `SLIPWAY_CLI` to test a specific binary. By default the script builds a temporary CLI from source. The script starts a privileged disposable container on a random loopback port and removes it on exit. The cluster needs access to its dependency images.

## Repository map

| Path | What lives there |
|---|---|
| `cmd/server/` | Server entry point: reads environment variables and wires the store, deployer, provisioner and identity provider. |
| `cmd/cli/` | The `slipway` CLI: `login`, `deploy`, `status`, `logs`, `db`, `env`, `rollback`, `delete`, `mcp`, `version`. |
| `internal/api/` | HTTP API for authentication, deployments, project access, runtime settings, logs and GitHub integration. |
| `internal/auth/` | Sign-in through OpenID Connect (Dex), browser sessions and personal tokens. |
| `internal/dex/` | Edits the Dex ConfigMap: accounts created in the dashboard and the GitHub sign-in connector. |
| `internal/detect/` | Framework detection from the source tree. |
| `internal/build/` | Dockerfile generation per framework (plus the nginx config for static sites). |
| `internal/deploy/` | The KubeVela `Application` manifest for a project. |
| `internal/deployer/` | Executes a deploy: BuildKit build, Kubernetes apply and rollout waiting, Postgres provisioning. |
| `internal/github/` | GitHub App client: installation tokens, repository listing, webhook verification. |
| `internal/intake/` | Source intake: tar.gz and zip extraction with path-traversal protection, git clone. |
| `internal/naming/` | Project names and the Kubernetes names derived from them. |
| `internal/store/` | SQLite schema and access layer. |
| `internal/ui/`, `web/` | The dashboard (Vite + React, TypeScript strict) and the handler that serves the embedded build. |
| `addon/` | KubeVela addon: server, Postgres, BuildKit with a registry sidecar, Dex. |
| `install/` | The one-command installer for a fresh Ubuntu server. |
| `hack/dev/` | The k3d development environment. |
| `examples/` | Sample projects for every framework; see [examples/README.md](examples/README.md). |
| `.github/workflows/` | CI (vet, tests, dashboard build), the installer end-to-end job, image and CLI releases. |

## Adding support for a new framework

1. **Detect it** in `internal/detect/detect.go`: add a `Framework` constant, a rule in `Detect` (rules are checked in order; a project `Dockerfile` always wins) and a port in `DefaultPort`. Add a case to `detect_test.go`.
2. **Build it** in `internal/build/dockerfile.go`: add a recipe function and a `case` in `Dockerfile`. Recipes are multi-stage, use `--mount=type=cache` for dependencies, run as a non-root user and `EXPOSE` the detected port. Add a case to `dockerfile_test.go`.
3. **Ship extra files** if the image needs one (the way static sites get `NginxConf`): write it into the build context in `prepareContext` in `internal/deployer/deployer.go`.
4. **Prove it** with an example under `examples/` deployed on the dev cluster, and list it in `examples/README.md` and the framework list in `README.md`.

## Conventions

- Go code is `gofmt`'d and passes `go vet`. New behaviour comes with a test next to the code; tests are table-driven where that reads well. Wrap errors with context (`fmt.Errorf("apply application: %w", err)`) and log with `log/slog`.
- Keep `internal/api` free of direct Kubernetes calls: the deployer, provisioner and `dexUsers` interfaces keep its tests runnable without a cluster.
- The dashboard is TypeScript with `strict: true`; `npm run build` is the type check. Use the request helper in `web/src/api.ts`. Runtime and log requests live in `runtime.ts` and `logs.ts`.
- Code comments are in English. User documentation has an English and a Chinese README.
- `web/dist/.gitkeep` must stay tracked: the Go embed needs at least one file in `web/dist`.

## Reporting bugs

Open an issue with the **Bug report** template. The more of this you include, the faster we can help:

- `slipway version` and `slipway status` output, plus the server OS (Ubuntu 22.04/24.04 via the installer, macOS with k3d, ...) and your local OS.
- The framework of the app (or "has its own Dockerfile") and whether one of the `examples/` projects shows the same problem.
- The steps, what you expected and what happened.
- The build log (`slipway logs <deployment-id>` or **Logs → Build log** in the project) and, for deploy failures, `kubectl -n slipway logs deploy/slipway-server`.

Remove tokens, passwords and private repository URLs before posting.

## Pull requests

- For anything larger than a fix, open an issue first so we can agree on the approach.
- Keep PRs small and about one thing; describe what changed, why and how you tested it with the **Pull request** template. Add screenshots for dashboard changes.
- Run `make check` before pushing; CI must pass on every PR. It runs `go vet`, `go test -race ./...` and the dashboard build. After a merge to `main`, the installer workflow repeats the full install on a fresh Ubuntu runner and deploys an example through the CLI.
- By contributing you agree that your contributions are licensed under the Apache-2.0 license that covers the project.
