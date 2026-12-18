import { useCallback, useEffect, useRef, useState } from "react";
import { api, navigate, relativeTime, streamLogs, type Deployment, type EnvVar, type Project } from "../api";
import { DeploymentRow, DeployModal, ErrorNote, Header, StatusBadge, usePolling } from "../components/ui";

type Tab = "deployments" | "logs" | "settings";

export function ProjectPage({ name, initialDeployment }: { name: string; initialDeployment?: string; onError: (e: unknown) => void }) {
  const project = usePolling(() => api.project(name), [name], 4000);
  const deployments = usePolling(() => api.deployments(name), [name], 4000);
  const [tab, setTab] = useState<Tab>("deployments");
  const [selected, setSelected] = useState<number | null>(initialDeployment ? Number(initialDeployment) : null);
  const [deploying, setDeploying] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const p = project.data;
  const ds = deployments.data ?? [];
  const activeDeployment = selected ?? ds[0]?.id ?? null;
  const latestRunningId = ds.find((d) => d.status === "running")?.id;

  const refresh = () => {
    project.reload();
    deployments.reload();
  };

  useEffect(() => {
    if (ds.some((d) => d.status === "building" || d.status === "deploying")) {
      const t = setTimeout(refresh, 3000);
      return () => clearTimeout(t);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [deployments.data]);

  const showLogs = (id: number) => {
    setSelected(id);
    setTab("logs");
  };

  const onDeployed = useCallback((_: string, d: Deployment) => {
    setDeploying(false);
    setSelected(d.id);
    setTab("logs");
    refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  if (project.error) {
    return (
      <div className="page">
        <Header />
        <main className="content">
          <ErrorNote error={project.error} />
          <button className="btn btn-ghost" onClick={() => navigate("/")}>← Back to projects</button>
        </main>
      </div>
    );
  }

  return (
    <div className="page">
      <Header />
      <main className="content">
        <a className="muted back" href="/" onClick={(e) => { e.preventDefault(); navigate("/"); }}>← All projects</a>
        <div className="page-head">
          <div className="title-row">
            <h1>{name}</h1>
            {p && <StatusBadge status={p.status} />}
          </div>
          <div className="head-actions">
            {p && p.status === "running" && (
              <a className="btn btn-ghost" href={p.url} target="_blank" rel="noreferrer">
                Visit ↗
              </a>
            )}
            <button className="btn btn-primary" onClick={() => setDeploying(true)}>
              Deploy
            </button>
          </div>
        </div>

        {notice && <div className="alert alert-info">{notice}</div>}
        {actionError && <div className="alert alert-error">{actionError}</div>}
        {!project.error && p && p.status === "failed" && ds[0]?.error && (
          <div className="alert alert-error">
            The latest deployment failed: <span className="mono">{ds[0].error}</span>
          </div>
        )}

        <div className="tabs">
          <button className={tab === "deployments" ? "tab active" : "tab"} onClick={() => setTab("deployments")}>
            Deployments <span className="count">{ds.length}</span>
          </button>
          <button className={tab === "logs" ? "tab active" : "tab"} onClick={() => setTab("logs")}>
            Logs
          </button>
          <button className={tab === "settings" ? "tab active" : "tab"} onClick={() => setTab("settings")}>
            Settings
          </button>
        </div>

        {tab === "deployments" && (
          <div className="card">
            {ds.length === 0 && !deployments.error && (
              <div className="empty small">
                <p className="muted">No deployments yet. Drop a zip with <strong>Deploy</strong>.</p>
              </div>
            )}
            {ds.map((d, i) => (
              <DeploymentRow
                key={d.id}
                deployment={d}
                latest={d.id === latestRunningId}
                active={d.id === activeDeployment}
                onShowLogs={showLogs}
                onRollback={async (id) => {
                  setActionError(null);
                  try {
                    const d2 = await api.rollback(name, id);
                    setNotice(`Rolling back to #${id} as deployment #${d2.id}.`);
                    setSelected(d2.id);
                    setTab("logs");
                    refresh();
                  } catch (e) {
                    setActionError(e instanceof Error ? e.message : String(e));
                  }
                }}
              />
            ))}
          </div>
        )}

        {tab === "logs" && (
          <LogPanel deploymentId={activeDeployment} deployments={ds} onSelect={showLogs} />
        )}

        {tab === "settings" && p && (
          <Settings
            project={p}
            onChanged={(msg) => { setNotice(msg); setActionError(null); refresh(); }}
            onError={setActionError}
          />
        )}
      </main>

      {deploying && <DeployModal projectName={name} onClose={() => setDeploying(false)} onDeployed={onDeployed} />}
    </div>
  );
}

function LogPanel({ deploymentId, deployments, onSelect }: { deploymentId: number | null; deployments: Deployment[]; onSelect: (id: number) => void }) {
  const [lines, setLines] = useState<string[]>([]);
  const boxRef = useRef<HTMLPreElement>(null);
  const current = deployments.find((d) => d.id === deploymentId);

  useEffect(() => {
    setLines([]);
    if (!deploymentId) return;
    const controller = new AbortController();
    streamLogs(`/deployments/${deploymentId}/logs`, (line) => setLines((prev) => [...prev, line]), controller.signal).catch(() => {});
    return () => controller.abort();
  }, [deploymentId]);

  useEffect(() => {
    const el = boxRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [lines]);

  if (!deploymentId) {
    return <div className="card empty small"><p className="muted">No deployment to show logs for.</p></div>;
  }

  return (
    <div className="card">
      <div className="log-head">
        <select value={deploymentId} onChange={(e) => onSelect(Number(e.target.value))}>
          {deployments.map((d) => (
            <option key={d.id} value={d.id}>
              #{d.id} · {d.status} · {relativeTime(d.createdAt)}
            </option>
          ))}
        </select>
        {current?.status === "running" && <span className="muted">complete</span>}
        {(current?.status === "building" || current?.status === "deploying") && <span className="muted">streaming…</span>}
        {current?.status === "failed" && <span className="badge badge-failed"><span className="dot" />failed</span>}
      </div>
      <pre ref={boxRef} className="terminal">
        {lines.length === 0 ? "Waiting for log output…" : lines.join("\n")}
      </pre>
    </div>
  );
}

function Settings({ project, onChanged, onError }: { project: Project; onChanged: (msg: string) => void; onError: (msg: string | null) => void }) {
  const env = usePolling(() => api.env(project.name), [project.name], 10000);
  const [key, setKey] = useState("");
  const [value, setValue] = useState("");
  const [confirmText, setConfirmText] = useState("");
  const [busy, setBusy] = useState(false);

  async function run(fn: () => Promise<unknown>, done: string) {
    setBusy(true);
    onError(null);
    try {
      await fn();
      onChanged(done);
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="settings">
      <section className="card section">
        <div className="section-head">
          <div>
            <h3>Environment Variables</h3>
            <p className="muted">Available to your app on its next deployment, e.g. <code>OPENAI_API_KEY</code>.</p>
          </div>
        </div>
        <table className="kv">
          <tbody>
            {(env.data ?? []).map((v: EnvVar) => (
              <tr key={v.key}>
                <td className="mono">{v.key}</td>
                <td className="muted">
                  {v.source === "literal" ? <span className="mono masked">{v.value}</span> : "injected from the project database"}
                </td>
                <td className="right">
                  {v.source === "literal" && (
                    <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => run(() => api.deleteEnv(project.name, v.key), `Removed ${v.key}. Redeploy to apply.`)}>
                      Remove
                    </button>
                  )}
                </td>
              </tr>
            ))}
            {env.data && env.data.length === 0 && (
              <tr><td colSpan={3} className="muted">None yet.</td></tr>
            )}
          </tbody>
        </table>
        <form
          className="inline-form"
          onSubmit={(e) => {
            e.preventDefault();
            if (!key) return;
            run(async () => {
              await api.setEnv(project.name, key, value);
              setKey("");
              setValue("");
            }, `Saved ${key}. Redeploy to apply.`);
          }}
        >
          <input className="mono" value={key} onChange={(e) => setKey(e.target.value)} placeholder="KEY" required />
          <input className="mono" value={value} onChange={(e) => setValue(e.target.value)} placeholder="value" />
          <button className="btn btn-ghost" disabled={busy || !key}>Add</button>
        </form>
      </section>

      <section className="card section">
        <div className="section-head">
          <div>
            <h3>Database</h3>
            <p className="muted">
              A Postgres database dedicated to this project. <code>DATABASE_URL</code> is injected into the app.
            </p>
          </div>
          {project.hasDatabase ? (
            <span className="badge badge-running"><span className="dot" />Provisioned</span>
          ) : (
            <button className="btn btn-ghost" disabled={busy} onClick={() => run(() => api.createDatabase(project.name), "Database created. Redeploy to connect.")}>
              Create Database
            </button>
          )}
        </div>
      </section>

      <section className="card section danger">
        <div className="section-head">
          <div>
            <h3>Delete project</h3>
            <p className="muted">Removes the deployment history, the running app and its database. This cannot be undone.</p>
          </div>
        </div>
        <form
          className="inline-form"
          onSubmit={(e) => {
            e.preventDefault();
            if (confirmText !== project.name) return;
            run(async () => {
              await api.deleteProject(project.name);
              navigate("/");
            }, "Deleted.");
          }}
        >
          <input value={confirmText} onChange={(e) => setConfirmText(e.target.value)} placeholder={`Type ${project.name} to confirm`} />
          <button className="btn btn-danger" disabled={busy || confirmText !== project.name}>Delete</button>
        </form>
      </section>
    </div>
  );
}
