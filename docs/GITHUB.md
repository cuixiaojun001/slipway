# GitHub integration

Slipway has two independent GitHub features. They use different GitHub app types and can be enabled separately.

| Feature | For | GitHub side | Set up in |
|---|---|---|---|
| GitHub App | Deploy private repositories; redeploy on push | GitHub App, created for you | Dashboard, **GitHub** page |
| GitHub sign-in | Let people log in with their GitHub account | OAuth App, you create it | Dashboard, **Team** page |

## GitHub App: private repositories and deploy on push

Once connected, the **Git Repository** section of a project lists the repositories the app can access. Pick one, choose a branch and tick **Deploy on push**: Slipway deploys it at once and again after every push to that branch. Without the app, public repositories still deploy by URL.

The app gets one permission, `contents: read`, and subscribes to the `push` event. Slipway stores its credentials in its database and exchanges them for short-lived installation tokens when it clones or lists repositories. Each webhook request is verified with the shared secret (HMAC-SHA256).

### Requirement: a public https address

GitHub must reach `https://api.<your-domain>` for the setup callback and for push events. `http://localhost` is rejected. The integration therefore works on a server installed with `--domain` and `--email`, and not with the Docker image on a laptop. The GitHub page says so when the server's public address is not https.

### One-click setup

1. Sign in as an administrator and open **GitHub** in the sidebar.
2. Type an app name (unique on GitHub) and click **Create GitHub App**. Slipway opens GitHub with a prefilled manifest: name, permissions, webhook URL and callback.
3. Confirm on GitHub, install the app on your account or organization, and select the repositories it may read.
4. Back in Slipway, the GitHub page lists the installations and their repositories. Open a project, go to **Git Repository**, and link one.

### Manual setup with installer flags

Create the app yourself at <https://github.com/settings/apps/new>:

- Webhook URL `https://api.<domain>/webhooks/github`, active, with a secret you generate.
- Permissions: Repository, Contents, read-only. Events: Push.

Then pass the values to the installer:

```bash
curl -fsSL https://raw.githubusercontent.com/cuixiaojun001/slipway/main/install/install.sh | sudo bash -s -- \
  --domain apps.example.com --email you@example.com \
  --github-app-id 123456 --github-app-key /path/to/app.pem \
  --github-app-slug slipway-yourname --github-webhook-secret <secret>
```

The flags store the credentials in the `slipway-github` Secret. An app created through the dashboard takes precedence over them.

## GitHub sign-in

This is a Dex connector for logging in. It does not need the GitHub App, and the GitHub App does not need it.

1. Create an OAuth App at <https://github.com/settings/developers>. Set its authorization callback URL to the one shown on the **Team** page (`https://dex.<domain>/callback` on a server).
2. On the **Team** page, under **GitHub sign-in**, paste the Client ID and Client Secret. Optionally name an organization to limit sign-in to its members.
3. Save. Dex restarts within seconds and the login page shows **Continue with GitHub**.

People signing in with GitHub for the first time join as members. Administrators can remove the connector from the same page.
