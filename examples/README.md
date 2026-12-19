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

With Slipway running (see the README, or CONTRIBUTING.md for the dev cluster) and the CLI signed in (`slipway login <server-url>`; `./bin/slipway` after `make dev-up`):

```bash
cd examples/next-app
slipway deploy                                    # uploads the folder, builds it in the cluster, prints the URL
open http://next-app.127.0.0.1.nip.io             # on a server: http://next-app.<your-domain>
```

From the repository root, pass the name explicitly: `slipway deploy` otherwise names the project after the current directory.

```bash
slipway deploy examples/vite-app --name vite-app
```

To try a database:

```bash
cd examples/fastapi-app
slipway deploy && slipway db create && slipway deploy   # DATABASE_URL is injected on the next deploy
curl http://fastapi-app.127.0.0.1.nip.io/api/db         # {"database": "PostgreSQL 16.x ..."}
```

`slipway status` lists the deployed projects and `slipway delete <name>` removes one together with its database.
