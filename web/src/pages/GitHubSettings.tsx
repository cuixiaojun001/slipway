import { useState } from "react";
import { api, type GitHubStatus } from "../api";
import { AppShell, Crumb, ErrorNote, Icon, usePolling } from "../components/ui";

export function GitHubSettings() {
  const status = usePolling(() => api.githubStatus(), [], 30000);
  const s = status.data;
  const params = new URLSearchParams(window.location.search);
  const [notice, setNotice] = useState<string | null>(params.get("connected") ? "GitHub App connected. Pick the repositories it may deploy below." : null);
  const [error, setError] = useState<string | null>(params.get("error") ? `GitHub setup failed: ${params.get("error")}` : null);

  return (
    <AppShell breadcrumb={<Crumb items={[{ label: "GitHub" }]} />}>
      <div className="section-head">
        <div>
          <h1>GitHub</h1>
          <p className="muted">Connect a GitHub App to deploy private repositories and to redeploy on every push.</p>
        </div>
        {s?.configured && s.installUrl && (
          <div className="head-actions">
            <a className="btn btn-primary" href={s.installUrl} target="_blank" rel="noreferrer"><Icon.github size={14} /> Install on more repositories</a>
            <button className="btn btn-ghost" onClick={async () => { if (!confirm("Forget the connected GitHub App? Linked repositories stop deploying on push.")) return; await api.githubDisconnect(); window.location.href = "/settings/github"; }}>Disconnect</button>
          </div>
        )}
      </div>
      <ErrorNote error={status.error} />
      {notice && <div className="alert alert-info">{notice}</div>}
      {error && <div className="alert alert-error">{error}</div>}

      {!s && <p className="muted">Checking configuration…</p>}

      {s && !s.configured && (
        <div className="stack">
          {s.publicUrl?.startsWith("http://") && (
            <div className="alert alert-info">
              This server reaches the internet at <span className="mono">{s.publicUrl}</span>, which is not public https. GitHub only accepts an https public address for the app callback and for push events, so the one-click setup works once Slipway runs on a server with a domain (the installer configures that automatically) or once <span className="mono">SLIPWAY_PUBLIC_API_URL</span> points at an https tunnel.
            </div>
          )}
          <CreateAppCard />
        </div>
      )}

      {s?.configured && (
        <div className="stack">
          <div className="card">
            <div className="card-head">
              <div>
                <h3>{s.appName ? `${s.appName} connected` : "App connected"}</h3>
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

// CreateAppCard posts a prefilled manifest to GitHub; the user only confirms there.
function CreateAppCard() {
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function start() {
    setBusy(true);
    setError(null);
    try {
      const out = await api.githubSetupStart(name.trim());
      const form = document.createElement("form");
      form.method = "POST";
      form.action = out.postUrl;
      const field = document.createElement("input");
      field.type = "hidden";
      field.name = "manifest";
      field.value = JSON.stringify(out.manifest);
      form.appendChild(field);
      document.body.appendChild(form);
      form.submit();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  }

  return (
    <div className="card">
      <div className="card-head">
        <div>
          <h3>Connect GitHub in one click</h3>
          <p className="muted">Slipway prepares a GitHub App with exactly the permissions it needs (read repository contents, push events) and the webhook pointing at this server. You confirm on GitHub, pick repositories, done. No copying of keys or IDs.</p>
        </div>
      </div>
      <div className="card-body">
        <label className="field">
          <span>App name <span className="muted">(must be unique on GitHub; editable on the next page)</span></span>
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder="slipway-yourname" />
        </label>
        {error && <div className="alert alert-error">{error}</div>}
        <button className="btn btn-primary" onClick={start} disabled={busy}><Icon.github size={14} /> {busy ? "Preparing…" : "Create GitHub App"}</button>
        <p className="muted" style={{ marginTop: 14 }}>The app is yours: it belongs to your GitHub account and only this server uses it. <a className="link" href="https://docs.github.com/apps/sharing-github-apps/registering-a-github-app/registering-a-github-app-via-a-manifest" target="_blank" rel="noreferrer">How this works ↗</a></p>
      </div>
    </div>
  );
}
