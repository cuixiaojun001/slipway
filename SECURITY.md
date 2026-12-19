# Security policy

## Reporting a vulnerability

Please do not open a public issue for a security problem.

Use GitHub's private vulnerability reporting instead: open the **Security** tab of the repository and choose **Report a vulnerability** (https://github.com/cuixiaojun001/slipway/security/advisories/new). The report is only visible to the maintainers, and you can use the same thread to agree on a fix and on a coordinated disclosure date. You will get an initial reply within a few days.

Include what you found, the version or commit you tested, the steps to reproduce it and, if you have one, a suggested fix. If a report turns out to be a usage question we will say so and point you to a regular issue.

## Scope

Slipway is a self-hosted platform that runs on a server you control. In scope are the components in this repository:

- the server (`cmd/server`, `internal/*`), including its HTTP API, authentication, source intake and GitHub integration;
- the CLI (`cmd/cli`) and the dashboard (`web/`);
- the installer (`install/install.sh`) and the addon manifests (`addon/`).

Out of scope:

- Vulnerabilities in upstream components that Slipway deploys (k3s, KubeVela, BuildKit, Dex, Postgres, Traefik, cert-manager, container base images). Report those to the projects themselves; a report that shows how an upstream issue is reachable through Slipway is still welcome.
- The applications you deploy with Slipway. They are your code; Slipway deliberately runs them with the environment variables you set.
- A development environment created by `hack/dev/up.sh` with its default tokens (`devtoken`, `devpgpass`) being reachable from an untrusted network. Those defaults are public by design; do not expose a dev cluster.

## Secrets to protect

Treat all of the following as secrets. Anyone who obtains one of them can deploy code, read project environment variables or administer the installation.

| Secret | Where it lives | What it grants |
|---|---|---|
| Static token (`SLIPWAY_TOKEN`, set by the installer's `--automation-token`) | `slipway-secrets` Secret in the `slipway` namespace, or the server environment | Administrator access to the API without signing in. |
| Personal tokens (`slw_...`) | Only a hash in `slipway.db`; shown once when created on the dashboard's Tokens page or issued by `slipway login` | The permissions of the account that created them. |
| Browser session cookie | A hash in `slipway.db` | The signed-in account. |
| Dex configuration | ConfigMap `slipway-dex` in the `slipway` namespace | Contains bcrypt password hashes of every account, the OAuth client secret and the GitHub connector's client secret. Note that ConfigMaps are readable by anyone allowed to read ConfigMaps in that namespace. |
| OIDC client secret, Postgres admin password | `slipway-secrets` Secret | Ability to act as the server against Dex or as the database administrator. |
| GitHub App private key and webhook secret | `SLIPWAY_GITHUB_PRIVATE_KEY` / `SLIPWAY_GITHUB_WEBHOOK_SECRET`, or the `settings` table of `slipway.db` after the one-click setup | Access to every repository the GitHub App is installed on. |
| Project environment variables and database credentials | Literal values in `slipway.db`; Kubernetes Secrets `prj-<id>-env` and `prj-<id>-db` | Whatever the project's variables contain, for example API keys. |

If one of these leaks: revoke personal tokens on the dashboard's Tokens page; rotate the static token by changing `SLIPWAY_TOKEN` in the `slipway-secrets` Secret and restarting `deploy/slipway-server`; rotate the Dex OAuth client secret the same way (`SLIPWAY_OIDC_CLIENT_SECRET`; the server re-applies the Dex configuration when it starts); change the Postgres password inside Postgres as well as in the Secret; regenerate a GitHub App's credentials from its settings page. Before sharing logs, check them for secrets: the server redacts GitHub installation tokens from `git clone` output, but nothing redacts the values of your own environment variables.

## Supported versions

Security fixes are made on the default branch (`main`) and ship with the next server image build. There are no maintenance branches or backports, so keep your installation on the latest `main` by re-running the installer. `v*` tags only publish CLI binaries and do not mark separately patched releases.
