# GitHub integration

Open **Integrations** (`/settings/github`) as a site administrator. GitHub sign-in and repository access are independent. Choose the integration for the task at hand.

| Goal | Setup | Works on localhost |
|---|---|---|
| Deploy a public Git URL | **Create New → Public Git repository** | Yes |
| Sign in with GitHub | OAuth App under **Integrations → GitHub sign-in** | Yes |
| Import private repositories or deploy on push | GitHub App under **Integrations** | Requires public HTTPS |

## GitHub sign-in

1. Copy the callback URL shown under **GitHub sign-in**. It is `http://localhost/dex/callback` for the local Docker and k3d setups, or `https://dex.<domain>/callback` on an HTTPS server.
2. [Register an OAuth App](https://github.com/settings/developers) with that exact authorization callback URL. Enter the client ID and client secret in Slipway. Set an organization to restrict access to its members.
3. Save and wait for Dex to restart. In a private browser window open Slipway, choose **Continue with GitHub** and complete the GitHub sign-in flow. New accounts join as members. Grant project access under **Members → Project access**.

### Missing button or incorrect redirect

Run `curl -fsS http://localhost:8080/auth/status` against the active instance. If `githubLogin` is false, check the connector under **Integrations**. If GitHub reports a callback mismatch, compare its registered URL with the Dex callback above. The dashboard's `/auth/callback` is for the return trip from Dex to Slipway.

The k3d cluster and all-in-one container store separate accounts and connectors even when they use the same ports. Reuse the `slipway-data` volume when replacing the container. When moving to another cluster, configure the connector there and check the organization restriction.

## Private repositories and deployment on push

Install Slipway with `--domain` and `--email` on a server where GitHub can reach `https://api.<domain>`.

1. In **Integrations**, enter a unique app name and choose **Create GitHub App**. Confirm the prefilled manifest on GitHub.
2. Install the app on your account or organization. Select only the repositories Slipway should read.
3. Return to Slipway. Choose **Create New → Project** to import a repository, or open an existing project's **Settings → Source** to link it.
4. Choose a branch and enable **Deploy on push** to redeploy when that branch changes. Check **Deployments** after pushing a commit.

The app requests read access to repository contents and subscribes to push events. Slipway uses short-lived installation tokens to list and clone repositories and checks each webhook signature with the shared secret.

### Manual setup

[Register a GitHub App](https://github.com/settings/apps/new) with read-only Contents permission and the Push event. Set the active webhook URL to `https://api.<domain>/webhooks/github`. Generate a webhook secret, set `GITHUB_WEBHOOK_SECRET` to that value in your shell and download the app's private key.

```bash
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | sudo bash -s -- \
  --domain apps.example.com --email you@example.com \
  --github-app-id 123456 --github-app-key /path/to/app.pem \
  --github-app-slug slipway-yourname --github-webhook-secret "$GITHUB_WEBHOOK_SECRET"
```

The installer stores these credentials in the `slipway-github` Secret. An app configured in the dashboard takes precedence. Install the app on the desired repositories, then link them in Slipway.
