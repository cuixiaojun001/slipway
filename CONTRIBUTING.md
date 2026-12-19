# Contributing to Slipway

Thanks for helping out. Slipway is a self-hosted platform that turns a folder of AI-written code into a running app with a URL; it is a Go server with an embedded web dashboard, a CLI, and a KubeVela addon. Read [README.md](README.md) for the product and [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) (Chinese, illustrated) for how a deploy works before changing anything.

## Local development

You need Docker Desktop (running), [k3d](https://k3d.io), `kubectl`, the [vela](https://kubevela.io) CLI, Go (see `go.mod`) and Node.js 22 for the dashboard.

```bash
DOCKER_MIRROR=https://docker.1ms.run make dev-up   # same as DOCKER_MIRROR=... hack/dev/up.sh
```

That creates a k3d cluster, installs KubeVela and the Slipway addon, builds the server image from your working tree and waits for everything to be ready. It is safe to re-run; re-running it after changing Go code is how you redeploy the server. `DOCKER_MIRROR` points BuildKit at a Docker Hub mirror for base images; skip it if Docker Hub is fast for you.

Then:

1. Open <http://localhost:8080> and create the first administrator account.
2. Sign the CLI in with a device code: `./bin/slipway login http://localhost:8080` prints a code and a URL; approve it in the dashboard.
   Scripts and CI can use a token instead: `./bin/slipway login http://localhost:8080 --token devtoken` (`devtoken` is the dev static token; create personal tokens on the dashboard's Tokens page).
3. Deploy an example: `cd examples/next-app && ../../bin/slipway deploy`, then open <http://next-app.127.0.0.1.nip.io>.

Apps answer at `http://<project>.<BASE_DOMAIN>`; set `BASE_DOMAIN=<LAN-IP>.nip.io` when running `make dev-up` to reach them from a phone on the same network. The dashboard also answers at <http://slipway.localhost> in Chrome. Useful while iterating:

```bash
kubectl -n slipway logs deploy/slipway-server -f      # server log: why a deploy failed
kubectl -n prj-1 get application,deploy,svc,ingress    # what a project looks like in the cluster
cd web && npm run dev                                  # Vite dev server on :5173 proxying the API
```

## Tests and checks

```bash
go test ./...                 # Go unit tests (CI runs them with -race)
cd web && npm run build       # type-checks the dashboard (tsc --noEmit) and writes web/dist
make check                    # gofmt check + go vet + go test -race + dashboard build
```

The dashboard's build output is embedded into the server binary, so run `npm run build` in `web/` after changing the dashboard and before building the server. Only `web/dist/.gitkeep` is tracked; never commit the build output.

## Repository map

| Path | What lives there |
|---|---|
| `cmd/server/` | Server entry point: reads environment variables and wires the store, deployer, provisioner and identity provider. |
| `cmd/cli/` | The `slipway` CLI: `login`, `deploy`, `status`, `logs`, `db`, `env`, `rollback`, `delete`, `mcp`, `version`. |
| `internal/api/` | HTTP API: authentication, projects, deployments, SSE build logs, env, rollback, deletion, GitHub integration. |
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
- The dashboard is TypeScript with `strict: true`; `npm run build` is the type check. Keep server calls in `web/src/api.ts`.
- Code comments are in English. User documentation has an English and a Chinese README.
- `web/dist/.gitkeep` must stay tracked: the Go embed needs at least one file in `web/dist`.

## Reporting bugs

Open an issue with the **Bug report** template. The more of this you include, the faster we can help:

- `slipway version` and `slipway status` output, plus the server OS (Ubuntu 22.04/24.04 via the installer, macOS with k3d, ...) and your local OS.
- The framework of the app (or "has its own Dockerfile") and whether one of the `examples/` projects shows the same problem.
- The steps, what you expected and what happened.
- The build log (`slipway logs <deployment-id>` or the project's Logs page in the dashboard) and, for deploy failures, `kubectl -n slipway logs deploy/slipway-server`.

Remove tokens, passwords and private repository URLs before posting.

## Pull requests

- For anything larger than a fix, open an issue first so we can agree on the approach.
- Keep PRs small and about one thing; describe what changed, why and how you tested it with the **Pull request** template. Add screenshots for dashboard changes.
- Run `make check` before pushing; CI must pass on every PR. It runs `go vet`, `go test -race ./...` and the dashboard build. After a merge to `main`, the installer workflow repeats the full install on a fresh Ubuntu runner and deploys an example through the CLI.
- By contributing you agree that your contributions are licensed under the Apache-2.0 license that covers the project.
