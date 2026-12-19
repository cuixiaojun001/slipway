import { useCallback, useEffect, useRef, useState } from "react";
import { api, navigate, streamLogs, type Deployment, type EnvVar, type GitHubStatus, type Project } from "../api";
import { AppShell, Card, Crumb, DeployModal, ErrorNote, Icon, ProjectNav, StatusBadge, StatusIcon, duration, relativeTime, usePolling, type Section } from "../components/ui";

export function ProjectPage({ name, initialDeployment }: { name: string; initialDeployment?: string }) {
  const project = usePolling(() => api.project(name), [name], 4000);
  const deployments = usePolling(() => api.deployments(name), [name], 4000);
  const [section, setSection] = useState<Section>("overview");
  const [selected, setSelected] = useState<number | null>(initialDeployment ? Number(initialDeployment) : null);
  const [deploying, setDeploying] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const p = project.data;
  const ds = deployments.data ?? [];
  const latest = ds[0];
  const latestRunning = ds.find((d) => d.status === "running");
  const activeDeployment = selected ?? latest?.id ?? null;

  const refresh = () => { project.reload(); deployments.reload(); };
  const busy = ds.some((d) => d.status === "building" || d.status === "deploying");

  useEffect(() => {
    if (!busy) return;
    const t = setTimeout(refresh, 3000);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [deployments.data]);

  useEffect(() => {
    if (initialDeployment) {
      setSelected(Number(initialDeployment));
      setSection("logs");
    }
  }, [initialDeployment]);

  const showLogs = (id: number) => { setSelected(id); setSection("logs"); };
  const onDeployed = useCallback((_: string, d: Deployment) => {
    setDeploying(false); setSelected(d.id); setSection("logs"); refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function act(fn: () => Promise<unknown>, done: string) {
    setActionError(null);
    try { await fn(); setNotice(done); refresh(); } catch (e) { setActionError(e instanceof Error ? e.message : String(e)); }
  }

  if (project.error) {
    return (
      <AppShell breadcrumb={<Crumb items={[{ label: "Projects", onClick: () => navigate("/") }, { label: name }]} />}>
        <ErrorNote error={project.error} />
        <button className="btn btn-ghost" onClick={() => navigate("/")}>← Back to projects</button>
      </AppShell>
    );
  }

  return (
    <AppShell
      breadcrumb={<Crumb items={[{ label: "Projects", onClick: () => navigate("/") }, { label: name }]} />}
      actions={
        <>
          {p && p.status === "running" && <a className="btn btn-ghost" href={p.url} target="_blank" rel="noreferrer"><Icon.external size={14} /> Visit</a>}
          <button className="btn btn-primary" onClick={() => setDeploying(true)}><Icon.rocket size={14} /> Deploy</button>
        </>
      }
    >
      <div className="project-layout">
        <ProjectNav active={section} onSelect={setSection} hasDeployments={ds.length > 0} isAdmin={p?.role === "admin"} />
        <div className="project-content">
          {notice && <div className="alert alert-info">{notice}</div>}
          {actionError && <ErrorNote error={actionError} />}
          {p && latest?.status === "failed" && section !== "logs" && (
            <div className="alert alert-error"><Icon.alert size={16} /><span>The latest deployment failed: <span className="mono">{latest.error}</span></span></div>
          )}

          {section === "overview" && p && (
            <Overview
              project={p} deployments={ds} latest={latest} latestRunning={latestRunning}
              onDeploy={() => setDeploying(true)}
              onShowLogs={(id) => showLogs(id)}
              onRollback={(id) => act(() => api.rollback(name, id), `Rolling back to deployment #${id}.`)}
              onSection={setSection}
            />
          )}
          {section === "deployments" && (
            <Card title="Deployments" description={`${ds.length} deployment${ds.length === 1 ? "" : "s"} for ${name}`}>
              {ds.length === 0 && <p className="muted">No deployments yet. Click <strong>Deploy</strong> to drop a zip.</p>}
              {ds.map((d) => (
                <div key={d.id} className={`row ${d.id === activeDeployment ? "row-active" : ""}`}>
                  <div className="row-main" onClick={() => showLogs(d.id)} role="button" tabIndex={0}>
                    <StatusIcon status={d.status} />
                    <span className="mono">#{d.id}</span>
                    <span className={`badge badge-${d.status} badge-sm`}>{d.status}</span>
                    <span className="muted">{d.framework || d.source}</span>
                    <span className="muted">{relativeTime(d.createdAt)}</span>
                    <span className="muted">{duration(d)}</span>
                  </div>
                  <div className="row-actions">
                    {d.status === "running" && d.image && d.image !== latestRunning?.image && (
                      <button className="btn btn-ghost btn-sm" onClick={() => act(() => api.rollback(name, d.id), `Rolling back to deployment #${d.id}.`)}>Rollback to this</button>
                    )}
                    <button className="btn btn-ghost btn-sm" onClick={() => showLogs(d.id)}><Icon.terminal size={13} /> Logs</button>
                  </div>
                </div>
              ))}
            </Card>
          )}
          {section === "logs" && <LogPanel deploymentId={activeDeployment} deployments={ds} onSelect={showLogs} onEnded={refresh} />}
          {section === "git" && p && (
            <GitSection project={p} onLinked={(d) => { setSelected(d.id); setSection("logs"); refresh(); }} onChanged={(msg) => { setNotice(msg); refresh(); }} onError={setActionError} />
          )}
          {section === "env" && p && p.role === "admin" && <EnvSettings project={p} onChanged={(msg) => { setNotice(msg); setActionError(null); }} onError={setActionError} />}
          {section === "database" && p && p.role === "admin" && (
            <Card title="Postgres database" description="A database dedicated to this project. DATABASE_URL is injected into the app on its next deployment."
              actions={!p.hasDatabase ? <button className="btn btn-primary" onClick={() => act(() => api.createDatabase(name), "Database created. Redeploy to connect.")}><Icon.database size={14} /> Create Database</button> : undefined}>
              {p.hasDatabase ? (
                <div className="kv-list">
                  <div><span>Status</span><span className="badge badge-running"><StatusIcon status="running" />Provisioned</span></div>
                  <div><span>Injected as</span><span className="mono">DATABASE_URL</span></div>
                  <div><span>Reachable from</span><span className="muted">inside the cluster only</span></div>
                </div>
              ) : (
                <p className="muted">No database yet. Creating one takes a few seconds; the connection string is stored as a secret and injected on the next deploy.</p>
              )}
            </Card>
          )}
          {section === "access" && p && p.role === "admin" && (
            <AccessSettings project={p} onChanged={(msg) => { setNotice(msg); }} onError={setActionError} />
          )}
          {section === "danger" && p && p.role === "admin" && (
            <Card title="Delete project" description="Removes the deployment history, the running app and its database. This cannot be undone.">
              <DeleteForm project={p} onDeleted={() => navigate("/")} onError={setActionError} />
            </Card>
          )}
        </div>
      </div>

      {deploying && <DeployModal projectName={name} onClose={() => setDeploying(false)} onDeployed={onDeployed} />}
    </AppShell>
  );
}

function Overview({ project, deployments, latest, latestRunning, onDeploy, onShowLogs, onRollback, onSection }: {
  project: Project; deployments: Deployment[]; latest?: Deployment; latestRunning?: Deployment;
  onDeploy: () => void; onShowLogs: (id: number) => void; onRollback: (id: number) => void; onSection: (s: Section) => void;
}) {
  if (deployments.length === 0) {
    return (
      <div className="card empty">
        <div className="empty-icon"><Icon.rocket size={28} /></div>
        <h2>Deploy {project.name}</h2>
        <p className="muted">Drop a zip of your app, or deploy a folder from your laptop with the CLI:</p>
        <pre className="code">{`slipway login <server-url> --token <token>\ncd my-app && slipway deploy`}</pre>
        <div className="empty-actions">
          <button className="btn btn-primary" onClick={onDeploy}><Icon.upload size={14} /> Drop a zip</button>
          <button className="btn" disabled title="Coming soon">Connect Git repository</button>
        </div>
      </div>
    );
  }
  return (
    <div className="stack">
      <Card
        title={<span className="title-row"><span className="project-icon"><Icon.box size={16} /></span>{project.name}</span>}
        actions={
          <>
            <a className="btn btn-ghost btn-sm" href={project.url} target="_blank" rel="noreferrer"><Icon.external size={13} /> Visit</a>
            {latestRunning && latest && latestRunning.id !== latest.id && (
              <button className="btn btn-ghost btn-sm" onClick={() => onRollback(latestRunning.id)}>Rollback to #{latestRunning.id}</button>
            )}
            <button className="btn btn-primary btn-sm" onClick={onDeploy}><Icon.rocket size={13} /> Deploy</button>
          </>
        }
      >
        <div className="kv-list">
          <div><span>Status</span><span><StatusBadge status={project.status} /></span></div>
          <div><span>Domain</span><span><Icon.globe size={13} className="muted" /> <a className="link" href={project.url} target="_blank" rel="noreferrer">{project.host}</a> {project.tls && <span className="badge badge-running badge-sm">HTTPS</span>}</span></div>
          <div><span>Framework</span><span>{latest?.framework ?? "—"}</span></div>
          <div><span>Created</span><span className="muted">{relativeTime(project.createdAt)}</span></div>
        </div>
      </Card>

      <Card title="Latest deployment" actions={latest && <button className="btn btn-ghost btn-sm" onClick={() => onShowLogs(latest.id)}><Icon.terminal size={13} /> View logs</button>}>
        {latest && (
          <div className="kv-list">
            <div><span>Deployment</span><span><StatusIcon status={latest.status} /> <span className="mono">#{latest.id}</span> <span className={`badge badge-${latest.status} badge-sm`}>{latest.status}</span></span></div>
            <div><span>When</span><span className="muted">{relativeTime(latest.createdAt)}{latest.finishedAt ? ` · took ${duration(latest)}` : ""}</span></div>
            <div><span>Image</span><span className="mono muted">{latest.image?.split("/").pop() ?? "—"}</span></div>
            {latest.error && <div><span>Error</span><span className="error-text">{latest.error}</span></div>}
          </div>
        )}
      </Card>

      <div className="resource-grid">
        <a className="resource-card" href="#" onClick={(e) => { e.preventDefault(); onSection("env"); }}>
          <Icon.key size={18} />
          <div><strong>Environment Variables</strong><div className="muted">API keys and secrets for your app</div></div>
          <Icon.chevron size={16} className="muted" />
        </a>
        <a className="resource-card" href="#" onClick={(e) => { e.preventDefault(); onSection("database"); }}>
          <Icon.database size={18} />
          <div><strong>Database</strong><div className="muted">{project.hasDatabase ? "Postgres provisioned" : "Create a Postgres database"}</div></div>
          <Icon.chevron size={16} className="muted" />
        </a>
        <a className="resource-card" href="#" onClick={(e) => { e.preventDefault(); onSection("deployments"); }}>
          <Icon.list size={18} />
          <div><strong>Deployments</strong><div className="muted">{deployments.length} total · roll back anytime</div></div>
          <Icon.chevron size={16} className="muted" />
        </a>
      </div>
    </div>
  );
}

function LogPanel({ deploymentId, deployments, onSelect, onEnded }: { deploymentId: number | null; deployments: Deployment[]; onSelect: (id: number) => void; onEnded: () => void }) {
  const [lines, setLines] = useState<string[]>([]);
  const boxRef = useRef<HTMLPreElement>(null);
  const current = deployments.find((d) => d.id === deploymentId);

  useEffect(() => {
    setLines([]);
    if (!deploymentId) return;
    const controller = new AbortController();
    streamLogs(`/deployments/${deploymentId}/logs`, (line) => setLines((prev) => [...prev, line]), controller.signal)
      .then(() => onEnded())
      .catch(() => {});
    return () => controller.abort();
  }, [deploymentId]);

  useEffect(() => {
    const el = boxRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [lines]);

  return (
    <Card
      title="Build and deploy log"
      actions={
        <select className="select-sm" value={deploymentId ?? ""} onChange={(e) => onSelect(Number(e.target.value))}>
          {deployments.map((d) => <option key={d.id} value={d.id}>#{d.id} · {d.status} · {relativeTime(d.createdAt)}</option>)}
        </select>
      }
    >
      <div className="log-status">
        {current && <StatusIcon status={current.status} />}
        <span className="muted">{current?.status === "running" ? "Completed" : current?.status === "failed" ? "Failed" : "Streaming…"}</span>
      </div>
      <pre ref={boxRef} className="terminal">
        {lines.length === 0 ? "Waiting for log output…" : lines.join("\n")}
      </pre>
    </Card>
  );
}

function EnvSettings({ project, onChanged, onError }: { project: Project; onChanged: (msg: string) => void; onError: (msg: string | null) => void }) {
  const env = usePolling(() => api.env(project.name), [project.name], 10000);
  const [key, setKey] = useState("");
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);

  async function run(fn: () => Promise<unknown>, done: string) {
    setBusy(true); onError(null);
    try { await fn(); onChanged(done); env.reload(); } catch (e) { onError(e instanceof Error ? e.message : String(e)); } finally { setBusy(false); }
  }

  return (
    <Card title="Environment Variables" description="Available to your app on its next deployment, for example OPENAI_API_KEY.">
      <table className="kv-table">
        <tbody>
          {(env.data ?? []).map((v: EnvVar) => (
            <tr key={v.key}>
              <td className="mono">{v.key}</td>
              <td className="muted">{v.source === "literal" ? <span className="mono">{v.value}</span> : "injected from the project database"}</td>
              <td className="right">
                {v.source === "literal" && (
                  <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => run(() => api.deleteEnv(project.name, v.key), `Removed ${v.key}. Redeploy to apply.`)}>
                    <Icon.trash size={13} /> Remove
                  </button>
                )}
              </td>
            </tr>
          ))}
          {env.data && env.data.length === 0 && <tr><td colSpan={3} className="muted">No variables yet.</td></tr>}
        </tbody>
      </table>
      <form className="inline-form" onSubmit={(e) => { e.preventDefault(); if (!key) return; run(async () => { await api.setEnv(project.name, key, value); setKey(""); setValue(""); }, `Saved ${key}. Redeploy to apply.`); }}>
        <input className="mono" value={key} onChange={(e) => setKey(e.target.value)} placeholder="KEY" required />
        <input className="mono" value={value} onChange={(e) => setValue(e.target.value)} placeholder="value" />
        <button className="btn btn-ghost" disabled={busy || !key}>Add</button>
      </form>
    </Card>
  );
}

function GitSection({ project, onLinked, onChanged, onError }: { project: Project; onLinked: (d: Deployment) => void; onChanged: (msg: string) => void; onError: (msg: string | null) => void }) {
  const [status, setStatus] = useState<GitHubStatus | null>(null);
  const [repo, setRepo] = useState("");
  const [branch, setBranch] = useState("");
  const [autoDeploy, setAutoDeploy] = useState(true);
  const [busy, setBusy] = useState(false);

  useEffect(() => { api.githubStatus().then(setStatus).catch((e) => onError(e instanceof Error ? e.message : String(e))); }, [onError]);
  const repos = (status?.installations ?? []).flatMap((i) => i.repositories.map((r) => ({ ...r, account: i.account })));

  async function run(fn: () => Promise<void>, done?: string) {
    setBusy(true); onError(null);
    try { await fn(); if (done) onChanged(done); } catch (e) { onError(e instanceof Error ? e.message : String(e)); } finally { setBusy(false); }
  }

  if (!project.repo) {
    return (
      <Card title="Git repository" description="Link a repository to deploy from it and to redeploy automatically on every push.">
        {status && !status.configured && (
          <p className="muted">The GitHub App is not configured on this server yet. See <a className="link" href="/settings/github" onClick={(e) => { e.preventDefault(); navigate("/settings/github"); }}>GitHub settings</a> for the five-minute setup, or deploy a public repository with <strong>Deploy → Git repository</strong>.</p>
        )}
        {status?.configured && (
          <form className="inline-form" onSubmit={(e) => { e.preventDefault(); if (!repo) return; run(async () => { const r = await api.linkRepo(project.name, repo.replace("https://github.com/", ""), branch, autoDeploy); if ("id" in r) onLinked(r); else onChanged(`Linked ${repo}.`); }); }}>
            <select className="mono" value={repo} onChange={(e) => { setRepo(e.target.value); setBranch(repos.find((r) => "https://github.com/" + r.fullName === e.target.value)?.defaultBranch ?? ""); }} required>
              <option value="">Choose a repository</option>
              {repos.map((r) => <option key={r.fullName} value={"https://github.com/" + r.fullName}>{r.account}/{r.fullName}{r.private ? " · private" : ""}</option>)}
            </select>
            <input className="mono" value={branch} onChange={(e) => setBranch(e.target.value)} placeholder="branch (default)" />
            <label className="check"><input type="checkbox" checked={autoDeploy} onChange={(e) => setAutoDeploy(e.target.checked)} /> Deploy on push</label>
            <button className="btn btn-primary" disabled={busy || !repo}>Link & deploy</button>
          </form>
        )}
      </Card>
    );
  }

  return (
    <Card title="Git repository" description={project.autoDeploy ? "Every push to the tracked branch redeploys this project." : "Deploy-on-push is off; deploy manually when you want."}
      actions={
        <>
          <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => run(async () => { await api.linkRepo(project.name, project.repo ?? "", project.branch ?? "", !project.autoDeploy, false); }, project.autoDeploy ? "Deploy on push disabled." : "Deploy on push enabled.")}>
            {project.autoDeploy ? "Disable deploy on push" : "Enable deploy on push"}
          </button>
          <button className="btn btn-primary btn-sm" disabled={busy} onClick={() => run(async () => { const d = await api.deployRepo(project.name, `https://github.com/${project.repo}`, project.branch ?? ""); onLinked(d); })}>
            <Icon.rocket size={13} /> Deploy now
          </button>
        </>
      }
    >
      <div className="kv-list">
        <div><span>Repository</span><span><Icon.github size={14} className="muted" /> <a className="link mono" href={`https://github.com/${project.repo}`} target="_blank" rel="noreferrer">{project.repo}</a></span></div>
        <div><span>Branch</span><span className="mono">{project.branch || "default branch"}</span></div>
        <div><span>Deploy on push</span><span><span className={`badge badge-${project.autoDeploy ? "running" : "empty"} badge-sm`}>{project.autoDeploy ? "enabled" : "disabled"}</span></span></div>
      </div>
      <div className="inline-form">
        <button className="btn btn-ghost" disabled={busy} onClick={() => run(async () => { await api.unlinkRepo(project.name); }, "Repository unlinked. Pushes no longer deploy.")}><Icon.trash size={14} /> Unlink repository</button>
      </div>
    </Card>
  );
}

function AccessSettings({ project, onChanged, onError }: { project: Project; onChanged: (msg: string) => void; onError: (msg: string | null) => void }) {
  const members = usePolling(() => api.members(project.name), [project.name], 10000);
  const team = usePolling(() => api.users(), [], 15000);
  const [email, setEmail] = useState("");
  const [role, setRole] = useState("member");
  const [busy, setBusy] = useState(false);
  const memberEmails = new Set((members.data ?? []).map((m) => m.email));
  const candidates = (team.data ?? []).filter((u) => !memberEmails.has(u.email));

  async function run(fn: () => Promise<unknown>, done: string) {
    setBusy(true);
    onError(null);
    try { await fn(); onChanged(done); members.reload(); } catch (e) { onError(e instanceof Error ? e.message : String(e)); } finally { setBusy(false); }
  }

  return (
    <Card title="Access" description="Only these people and site administrators can see this project. Administrators can also change settings, members and delete it.">
      <table className="kv-table">
        <tbody>
          {(members.data ?? []).map((m) => (
            <tr key={m.email}>
              <td className="strong">{m.email}</td>
              <td>
                <select className="select-sm" value={m.role} disabled={busy} onChange={(e) => run(() => api.updateMember(project.name, m.email, e.target.value), `${m.email} is now a project ${e.target.value}.`)}>
                  <option value="member">member</option>
                  <option value="admin">admin</option>
                </select>
              </td>
              <td className="right"><button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => run(() => api.removeMember(project.name, m.email), `Removed ${m.email} from the project.`)}><Icon.trash size={13} /> Remove</button></td>
            </tr>
          ))}
          {members.data && members.data.length === 0 && <tr><td colSpan={3} className="muted">No members yet; only site administrators can see this project.</td></tr>}
        </tbody>
      </table>
      <form className="inline-form" onSubmit={(e) => { e.preventDefault(); if (!email) return; run(async () => { await api.addMember(project.name, email, role); setEmail(""); }, `Added ${email}.`); }}>
        <select value={email} onChange={(e) => setEmail(e.target.value)} required>
          <option value="">Add a team member…</option>
          {candidates.map((u) => <option key={u.email} value={u.email}>{u.email}</option>)}
        </select>
        <select className="select-sm" value={role} onChange={(e) => setRole(e.target.value)}><option value="member">member</option><option value="admin">admin</option></select>
        <button className="btn btn-primary" disabled={busy || !email}>Add</button>
      </form>
      <p className="muted" style={{ marginTop: 10 }}>Team members are invited on the <a className="link" href="/settings/team" onClick={(e) => { e.preventDefault(); navigate("/settings/team"); }}>Team page</a>.</p>
    </Card>
  );
}

function DeleteForm({ project, onDeleted, onError }: { project: Project; onDeleted: () => void; onError: (msg: string | null) => void }) {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  return (
    <form className="inline-form" onSubmit={async (e) => { e.preventDefault(); if (text !== project.name) return; setBusy(true); onError(null); try { await api.deleteProject(project.name); onDeleted(); } catch (err) { onError(err instanceof Error ? err.message : String(err)); } finally { setBusy(false); } }}>
      <input value={text} onChange={(e) => setText(e.target.value)} placeholder={`Type ${project.name} to confirm`} />
      <button className="btn btn-danger" disabled={busy || text !== project.name}><Icon.trash size={14} /> Delete</button>
    </form>
  );
}
