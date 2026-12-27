# Examples

One small project per framework, for trying Slipway or checking that a change still deploys. Each directory name becomes the project name, so the app answers at `http://<name>.<BASE_DOMAIN>` (`127.0.0.1.nip.io` on the k3d dev cluster; your server's address or domain when installed).

| Example | Framework | What it exercises |
|---|---|---|
| [`next-app/`](next-app/) | Next.js | The `next build` / `next start` recipe on Node 22. The installer workflow deploys this one. |
| [`vite-app/`](vite-app/) | Vite + React | A Vite build served by nginx as a static site on port 80. |
| [`fastapi-app/`](fastapi-app/) | FastAPI | The Python recipe with uvicorn; `/api/db` connects to Postgres once `slipway db create` has run. |
| [`static-site/`](static-site/) | Plain HTML, CSS and JavaScript | nginx with a history-mode fallback so deep links work; the page's script shows that JavaScript runs. |
| [`go-app/`](go-app/) | Go with `net/http` | A multi-stage Go build running as a non-root user on a small Alpine image; the page says whether `DATABASE_URL` is set. |

## Deploy one

Start Slipway using the [Docker quick start](../README.md) or the [development setup](../CONTRIBUTING.md). From the repository root, build the current CLI and approve its login code in the browser.

```bash
make cli
./bin/slipway login http://localhost:8080
./bin/slipway deploy ./examples/next-app --workspace personal
./bin/slipway status --workspace personal
```

Open the URL printed by the CLI. The project name defaults to `next-app`. Use `--name` to override it. With the [released CLI](https://github.com/cuixiaojun001/slipway/releases/latest) v0.1.1 or later on your PATH, skip `make cli` and use `slipway` in place of `./bin/slipway`.

## Try a database

```bash
./bin/slipway deploy ./examples/fastapi-app --workspace personal
./bin/slipway db create fastapi-app
./bin/slipway deploy ./examples/fastapi-app
curl http://fastapi-app.127.0.0.1.nip.io/api/db  # k3d
# For the all-in-one container use http://fastapi-app.localhost/api/db
```

The second deploy injects `DATABASE_URL`. The endpoint returns the Postgres version. To remove an example and its database, run `./bin/slipway delete <name>`.
