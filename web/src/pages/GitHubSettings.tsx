import { useState } from "react";
import { api, type GitHubStatus } from "../api";
import { AppShell, Crumb, ErrorNote, Icon, usePolling } from "../components/ui";

export function GitHubSettings() {
  const status = usePolling(() => api.githubStatus(), [], 30000);
  const s = status.data;

  return (
    <AppShell breadcrumb={<Crumb items={[{ label: "GitHub" }]} />}>
      <div className="section-head">
        <div>
          <h1>GitHub</h1>
          <p className="muted">Connect a GitHub App to deploy private repositories and to redeploy on every push.</p>
        </div>
        {s?.configured && s.installUrl && (
          <a className="btn btn-primary" href={s.installUrl} target="_blank" rel="noreferrer"><Icon.github size={14} /> Install on more repositories</a>
        )}
      </div>
      <ErrorNote error={status.error} />

      {!s && <p className="muted">Checking configuration…</p>}

      {s && !s.configured && (
        <div className="stack">
          <SetupGuide />
        </div>
      )}

      {s?.configured && (
        <div className="stack">
          <div className="card">
            <div className="card-head">
              <div>
                <h3>App connected</h3>
                <p className="muted">Pushes to linked repositories with deploy-on-push redeploy automatically.</p>
              </div>
            </div>
            <div className="card-body">
              <div className="kv-list">
                <div><span>Webhook URL</span><span className="mono">{s.webhookUrl}</span></div>
                <div><span>Install URL</span><span><a className="link mono" href={s.installUrl} target="_blank" rel="noreferrer">{s.installUrl}</a></span></div>
              </div>
            </div>
          </div>

          {s.installations.length === 0 && (
            <div className="card empty small">
              <p className="muted">The app is configured but not installed on any account yet. Open the install URL to grant access to your repositories.</p>
            </div>
          )}

          {s.installations.map((inst) => (
            <div className="card" key={inst.id}>
              <div className="card-head">
                <div>
                  <h3>{inst.account}</h3>
                  <p className="muted">{inst.repositories.length} accessible repository{inst.repositories.length === 1 ? "" : "s"}</p>
                </div>
              </div>
              <div className="card-body">
                <table className="kv-table">
                  <tbody>
                    {inst.repositories.map((r) => (
                      <tr key={r.fullName}>
                        <td className="mono">{r.fullName}</td>
                        <td className="muted">{r.private ? "private" : "public"} · default branch {r.defaultBranch}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          ))}
        </div>
      )}
    </AppShell>
  );
}

function SetupGuide() {
  const [slug, setSlug] = useState("your-app-slug");
  return (
    <div className="card">
      <div className="card-head">
        <div>
          <h3>Set up a GitHub App (about five minutes)</h3>
          <p className="muted">Slipway authenticates as this app, so you never paste personal access tokens.</p>
        </div>
      </div>
      <div className="card-body">
        <ol className="steps">
          <li>
            Open <a className="link" href="https://github.com/settings/apps/new" target="_blank" rel="noreferrer">github.com/settings/apps/new</a> and create an app:
            <ul>
              <li><strong>GitHub App name</strong>: anything unique, e.g. <span className="mono">slipway-yourname</span></li>
              <li><strong>Homepage URL</strong>: your dashboard address</li>
              <li><strong>Webhook URL</strong>: <span className="mono">https://api.&lt;your-domain&gt;/webhooks/github</span>, content type <span className="mono">application/json</span>, and set a webhook secret</li>
              <li><strong>Permissions</strong> → Repository: <span className="mono">Contents: Read-only</span> (Metadata is mandatory and preselected)</li>
              <li><strong>Subscribe to events</strong>: <span className="mono">Push</span></li>
              <li><strong>Where can this app be installed</strong>: “Only on this account” is fine</li>
            </ul>
          </li>
          <li>After creating it, note the <strong>App ID</strong> and generate a <strong>private key</strong> (a <span className="mono">.pem</span> file).</li>
          <li>
            Re-run the installer with the app details:
            <pre className="code">{`sudo bash install.sh --github-app-id 123456 \\
  --github-app-key ~/slipway.2026-01-01.private-key.pem \\
  --github-app-slug ${slug} \\
  --github-webhook-secret "your-webhook-secret"`}</pre>
          </li>
          <li>Open <span className="mono">https://github.com/apps/{slug}/installations/new</span> and select the repositories Slipway may deploy.</li>
        </ol>
      </div>
    </div>
  );
}
