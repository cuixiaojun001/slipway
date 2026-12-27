# Repository Guidelines

## Project Structure

- `cmd/server/` and `cmd/cli/` contain Slipway’s Go entry points. Under `internal/`, `api/` handles HTTP, `store/` manages SQLite, and `detect/` and `build/` select frameworks and generate Dockerfiles. `deploy/` defines KubeVela manifests and `deployer/` applies them.
- `web/src/` contains the React dashboard. `web/embed.go` embeds the built assets, and `internal/ui/` serves them.
- `addon/` contains the KubeVela addon, `hack/dev/` sets up local development, and `examples/` holds deployable sample apps. See [the architecture guide](docs/ARCHITECTURE.md) for the deployment flow.

## Build and Local Development

Use Go 1.26 and Node.js 22 from the repository root.

- `make web` installs dependencies, type-checks TypeScript, and builds `web/dist/`. Track only `web/dist/.gitkeep` so fresh checkouts support Go embedding.
- `make server` builds `bin/server` with the current dashboard. Run `make web` first after UI changes. `make cli` builds `bin/slipway`.
- `make dev-up` creates or refreshes a local k3d cluster and serves the dashboard at <http://localhost:8080>. Start Docker and install `k3d`, `kubectl`, and `vela` first. Rerun after server changes.
- `npm --prefix web run dev` starts Vite on port 5173 after dependencies are installed.

## Coding Style and Naming

Format Go with `gofmt` (tabs). Wrap errors with context using `%w` and log with `log/slog`. Keep Kubernetes calls behind interfaces so `internal/api/` tests run without a cluster.

Use strict TypeScript, two-space indentation, PascalCase components, and camelCase functions. Use the request helper in `web/src/api.ts`. Localize copy with `tr()` and the matching module in `web/src/locales/`. Write code comments in English.

Share a local HTML preview before implementing new interfaces.

## Testing

Use Go’s `testing` package. Cover new behavior in adjacent `*_test.go` files with `TestXxx` functions. Prefer table-driven cases for related inputs. Run `go test ./cmd/cli` for CLI changes or `make test` for all Go tests. CI enforces no minimum coverage threshold.

Run `make check` before pushing for formatting, `go vet`, race tests, and the dashboard build. Before handoff, verify changed workflows end to end in the running app.

## Commits and Pull Requests

Use `area: imperative summary`, e.g. `cli: add a version command`. For work larger than a fix, open an issue first as described in [CONTRIBUTING.md](CONTRIBUTING.md#pull-requests).

Keep each PR focused. Use the [PR template](.github/PULL_REQUEST_TEMPLATE.md) to explain what changed, why, and how you tested it. Link resolved issues with `Fixes #123`. Update relevant docs or examples. Include before-and-after dashboard screenshots and a phone-width view for layout changes.
