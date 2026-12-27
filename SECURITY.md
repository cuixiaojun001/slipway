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
| Personal tokens (`slw_...`) | The server stores a hash in `slipway.db`. The CLI stores the token in `slipway/config.json` under the user configuration directory or at `$SLIPWAY_CONFIG`. | The permissions of the account that created them. |
| Browser session cookie | A hash in `slipway.db` | The signed-in account. |
| Dex configuration | ConfigMap `slipway-dex` in the `slipway` namespace | Contains bcrypt password hashes of every account, the OAuth client secret and the GitHub connector's client secret. Note that ConfigMaps are readable by anyone allowed to read ConfigMaps in that namespace. |
| OIDC client secret, Postgres admin password | `slipway-secrets` Secret | Ability to act as the server against Dex or as the database administrator. |
| GitHub App private key and webhook secret | `SLIPWAY_GITHUB_PRIVATE_KEY` / `SLIPWAY_GITHUB_WEBHOOK_SECRET`, or the `settings` table of `slipway.db` after the one-click setup | Access to every repository the GitHub App is installed on. |
| Project variables and database credentials | SQLite stores literal values in `env_bindings` and originals of pending edits in `env_changes`. Kubernetes Secrets `prj-<id>-env` and `prj-<id>-db` supply credentials at runtime. | Access to resources used by the application. |
| Mounted Secret files | Versioned Kubernetes Secrets (`sw-secret-*`) in the project namespace. The runtime API returns references and key names only. | Access to the credentials in the mounted files. |

Configuration file contents are visible in the runtime configuration and manifest. SQLite stores both draft and applied configurations in `project_runtime`. Use mounted Secrets for sensitive files. Protect database backups and the Docker data volume.

Grant **Members → Project access** only to trusted collaborators. Anyone who can deploy code can use it to read the project's environment and mounted files. The workspace selector groups projects and does not grant access.

### If a credential leaks

- Revoke personal tokens under **Personal tokens** in the account menu. For the automation token, change `SLIPWAY_TOKEN` in `slipway-secrets` and restart `deploy/slipway-server`.
- Rotate `SLIPWAY_OIDC_CLIENT_SECRET` in the same Secret and restart the server to refresh Dex. Change the Postgres password in Postgres and in the Secret. Regenerate GitHub credentials in the corresponding app's settings.
- Rotate exposed application credentials at their source. Update the variables or mounted Secrets and redeploy. Review logs before sharing them. The server redacts GitHub installation tokens in clone output, but an application can print arbitrary values.

## Supported versions

Security fixes are made on the default branch (`main`) and ship with the next server image build. There are no maintenance branches or backports. Starting with v0.1.1, release tags identify CLI binaries and matching server and all-in-one images. If you pin a version, update it explicitly to receive later fixes.
