import { useState } from "react";
import { tr, errorText } from "../i18n";
import { api, type GitHubStatus } from "../api";
import { ErrorNote, Icon, usePolling } from "../components/ui";

export function GitHubSettings() {
  const status = usePolling(() => api.githubStatus(), [], 30000);
  const s = status.data;
  const params = new URLSearchParams(window.location.search);
  const [notice, setNotice] = useState<string | null>(params.get("connected") ? tr("GitHub App connected. Pick the repositories it may deploy below.") : null);
  const [error, setError] = useState<string | null>(params.get("error") ? tr("GitHub setup failed: {error}", { error: params.get("error") ?? "" }) : null);

  return (
    <>
      <div className="section-head">
        <div>
          <h1>GitHub</h1>
          <p className="muted">{tr("Connect a GitHub App to deploy private repositories and to redeploy on every push.")}</p>
        </div>
        {s?.configured && s.installUrl && (
          <div className="head-actions">
            <a className="btn btn-primary" href={s.installUrl} target="_blank" rel="noreferrer"><Icon.github size={14} /> {tr("Install on more repositories")}</a>
            <button className="btn btn-ghost" onClick={async () => { if (!confirm(tr("Forget the connected GitHub App? Linked repositories stop deploying on push."))) return; await api.githubDisconnect(); window.location.href = "/settings/github"; }}>{tr("Disconnect")}</button>
          </div>
        )}
      </div>
      <ErrorNote error={status.error} />
      {notice && <div className="alert alert-info">{notice}</div>}
      {error && <div className="alert alert-error">{errorText(error)}</div>}

      {!s && <p className="muted">{tr("Checking configuration…")}</p>}

      {s && !s.configured && (
        <div className="stack">
          {s.publicUrl?.startsWith("http://") && (
            <div className="alert alert-info">
              {tr("Deploying on push requires a public HTTPS URL. To use a tunnel, set SLIPWAY_PUBLIC_API_URL to its HTTPS address. The current address is {url}.", { url: s.publicUrl })}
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
                <h3>{s.appName ? tr("{app} connected", { app: s.appName }) : tr("App connected")}</h3>
                <p className="muted">{tr("Pushes to linked repositories with deploy-on-push redeploy automatically.")}</p>
              </div>
            </div>
            <div className="card-body">
              <div className="kv-list">
                <div><span>{tr("Webhook URL")}</span><span className="mono">{s.webhookUrl}</span></div>
                <div><span>{tr("Install URL")}</span><span><a className="link mono" href={s.installUrl} target="_blank" rel="noreferrer">{s.installUrl}</a></span></div>
              </div>
            </div>
          </div>

          {s.installations.length === 0 && (
            <div className="card empty small">
              <p className="muted">{tr("The app is configured but not installed on any account yet. Open the install URL to grant access to your repositories.")}</p>
            </div>
          )}

          {s.installations.map((inst) => (
            <div className="card" key={inst.id}>
              <div className="card-head">
                <div>
                  <h3>{inst.account}</h3>
                  <p className="muted">{tr("Accessible repositories: {count}", { count: inst.repositories.length })}</p>
                </div>
              </div>
              <div className="card-body">
                <table className="kv-table">
                  <tbody>
                    {inst.repositories.map((r) => (
                      <tr key={r.fullName}>
                        <td className="mono">{r.fullName}</td>
                        <td className="muted">{r.private ? tr("private") : tr("public")} {tr("· default branch")} {r.defaultBranch}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          ))}
        </div>
      )}
    </>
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
          <h3>{tr("Connect GitHub in one click")}</h3>
          <p className="muted">{tr("Slipway requests read access to repository contents and push events, and sets up the webhook. Confirm on GitHub and choose repositories.")}</p>
        </div>
      </div>
      <div className="card-body">
        <label className="field">
          <span>{tr("App name")} <span className="muted">{tr("(must be unique on GitHub, editable on the next page)")}</span></span>
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder="slipway-yourname" />
        </label>
        {error && <div className="alert alert-error">{errorText(error)}</div>}
        <button className="btn btn-primary" onClick={start} disabled={busy}><Icon.github size={14} /> {busy ? tr("Preparing…") : tr("Create GitHub App")}</button>
        <p className="muted" style={{ marginTop: 14 }}>{tr("This app belongs to your GitHub account and is used only by this server.")} <a className="link" href="https://docs.github.com/apps/sharing-github-apps/registering-a-github-app/registering-a-github-app-via-a-manifest" target="_blank" rel="noreferrer">{tr("How this works ↗")}</a></p>
      </div>
    </div>
  );
}
