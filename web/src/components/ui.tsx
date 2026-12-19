import { useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError, api, navigate, relativeTime, type Deployment, type Status } from "../api";

/* ---------- icons ---------- */

type IconProps = { size?: number; className?: string };
function Svg({ size = 16, className, children }: IconProps & { children: ReactNode }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8}
      strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
      {children}
    </svg>
  );
}
export const Icon = {
  grid: (p: IconProps) => <Svg {...p}><rect x="3" y="3" width="7" height="7" rx="1.5" /><rect x="14" y="3" width="7" height="7" rx="1.5" /><rect x="3" y="14" width="7" height="7" rx="1.5" /><rect x="14" y="14" width="7" height="7" rx="1.5" /></Svg>,
  box: (p: IconProps) => <Svg {...p}><path d="M12 2 3 7v10l9 5 9-5V7z" /><path d="M3 7l9 5 9-5M12 12v10" /></Svg>,
  rocket: (p: IconProps) => <Svg {...p}><path d="M5 15c-1.5 1.5-2 5-2 5s3.5-.5 5-2" /><path d="M9 15l-2-2c1-4 4-8 10-10 1.5-.4 2.4.5 2 2-2 6-6 9-10 10z" /><circle cx="15" cy="9" r="1.2" /></Svg>,
  book: (p: IconProps) => <Svg {...p}><path d="M4 4h7a3 3 0 0 1 3 3v13a2 2 0 0 0-2-2H4z" /><path d="M20 4h-3a3 3 0 0 0-3 3v13a2 2 0 0 1 2-2h4z" /></Svg>,
  github: (p: IconProps) => <Svg {...p}><path d="M12 2a10 10 0 0 0-3.2 19.5c.5.1.7-.2.7-.5v-1.8c-2.8.6-3.4-1.2-3.4-1.2-.4-1.2-1.1-1.5-1.1-1.5-.9-.6.1-.6.1-.6 1 .1 1.6 1.1 1.6 1.1.9 1.6 2.4 1.1 3 .9.1-.7.4-1.1.6-1.4-2.2-.3-4.6-1.1-4.6-5 0-1.1.4-2 1-2.7-.1-.3-.4-1.3.1-2.7 0 0 .8-.3 2.8 1a9.6 9.6 0 0 1 5 0c1.9-1.3 2.8-1 2.8-1 .5 1.4.2 2.4.1 2.7.6.7 1 1.6 1 2.7 0 3.9-2.4 4.7-4.6 5 .4.3.7.9.7 1.9v2.8c0 .3.2.6.7.5A10 10 0 0 0 12 2z" /></Svg>,
  logout: (p: IconProps) => <Svg {...p}><path d="M10 4H5a1 1 0 0 0-1 1v14a1 1 0 0 0 1 1h5" /><path d="M15 8l4 4-4 4M19 12H9" /></Svg>,
  external: (p: IconProps) => <Svg {...p}><path d="M14 4h6v6" /><path d="M20 4l-9 9" /><path d="M19 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h5" /></Svg>,
  chevron: (p: IconProps) => <Svg {...p}><path d="M9 6l6 6-6 6" /></Svg>,
  terminal: (p: IconProps) => <Svg {...p}><path d="M4 5h16a1 1 0 0 1 1 1v12a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z" /><path d="M7 9l3 3-3 3M13 15h4" /></Svg>,
  list: (p: IconProps) => <Svg {...p}><path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01" /></Svg>,
  key: (p: IconProps) => <Svg {...p}><circle cx="8" cy="15" r="4" /><path d="M10.8 12.2 20 3M15 8l3 3" /></Svg>,
  database: (p: IconProps) => <Svg {...p}><ellipse cx="12" cy="6" rx="8" ry="3" /><path d="M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6" /><path d="M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6" /></Svg>,
  trash: (p: IconProps) => <Svg {...p}><path d="M4 7h16M10 11v6M14 11v6" /><path d="M6 7l1 13a1 1 0 0 0 1 1h8a1 1 0 0 0 1-1l1-13" /><path d="M9 7V4h6v3" /></Svg>,
  clock: (p: IconProps) => <Svg {...p}><circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 2" /></Svg>,
  alert: (p: IconProps) => <Svg {...p}><path d="M12 3 2 20h20z" /><path d="M12 10v4M12 17h.01" /></Svg>,
  globe: (p: IconProps) => <Svg {...p}><circle cx="12" cy="12" r="9" /><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18" /></Svg>,
  upload: (p: IconProps) => <Svg {...p}><path d="M12 16V4M6 10l6-6 6 6" /><path d="M4 20h16" /></Svg>,
  user: (p: IconProps) => <Svg {...p}><circle cx="12" cy="8" r="4" /><path d="M4 21a8 8 0 0 1 16 0" /></Svg>,
  users: (p: IconProps) => <Svg {...p}><circle cx="9" cy="8" r="3.5" /><path d="M2 20a7 7 0 0 1 14 0" /><circle cx="17" cy="9" r="2.5" /><path d="M16 15a5 5 0 0 1 6 5" /></Svg>,
};

/* ---------- status ---------- */

export function StatusBadge({ status }: { status: Status }) {
  const label = status === "empty" ? "No deployments" : status;
  return (
    <span className={`badge badge-${status}`}>
      <StatusIcon status={status} />
      {label}
    </span>
  );
}

export function StatusIcon({ status }: { status: Status }) {
  if (status === "running") return <span className="status-icon ok"><Svg size={12}><path d="M5 12l5 5L19 7" /></Svg></span>;
  if (status === "failed") return <span className="status-icon bad"><Svg size={12}><path d="M7 7l10 10M17 7 7 17" /></Svg></span>;
  if (status === "building" || status === "deploying") return <span className="status-icon busy"><span className="spin" /></span>;
  return <span className="status-icon idle"><span className="dot" /></span>;
}

/* ---------- layout ---------- */

export function AppShell({ breadcrumb, actions, children }: { breadcrumb: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <div className="shell">
      <Sidebar />
      <div className="main">
        <Topbar breadcrumb={breadcrumb} actions={actions} />
        <main className="content">{children}</main>
      </div>
    </div>
  );
}

function Crumb({ items }: { items: { label: string; onClick?: () => void }[] }) {
  return (
    <nav className="crumbs">
      {items.map((it, i) => (
        <span key={i} className="crumb-item">
          {i > 0 && <Icon.chevron size={14} className="crumb-sep" />}
          {it.onClick ? <a href="#" onClick={(e) => { e.preventDefault(); it.onClick?.(); }}>{it.label}</a> : <span>{it.label}</span>}
        </span>
      ))}
    </nav>
  );
}

export function Topbar({ breadcrumb, actions }: { breadcrumb: ReactNode; actions?: ReactNode }) {
  return (
    <header className="topbar">
      <div className="topbar-inner">
        {breadcrumb}
        <div className="topbar-actions">{actions}</div>
      </div>
    </header>
  );
}

export { Crumb };

export function Sidebar() {
  const [user, setUser] = useState<{ email: string; admin: boolean } | null>(null);
  useEffect(() => { api.authStatus().then((s) => setUser(s.user)).catch(() => {}); }, []);
  return (
    <aside className="sidebar">
      <a className="brand" href="/" onClick={(e) => { e.preventDefault(); navigate("/"); }}>
        <span className="brand-mark" />
        <span>Slipway</span>
        <span className="brand-version">v0.1</span>
      </a>
      <nav className="sidenav">
        <a className="sidenav-item" href="/" onClick={(e) => { e.preventDefault(); navigate("/"); }}>
          <Icon.grid /> Dashboard
        </a>
        <a className="sidenav-item" href="/" onClick={(e) => { e.preventDefault(); navigate("/"); }}>
          <Icon.box /> Projects
        </a>
      </nav>
      <div className="sidenav-group">Resources</div>
      <nav className="sidenav">
        <a className="sidenav-item" href="https://github.com/cuixiaojun001/slipway" target="_blank" rel="noreferrer">
          <Icon.book /> Documentation <Icon.external size={12} className="muted" />
        </a>
        <a className="sidenav-item" href="/settings/github" onClick={(e) => { e.preventDefault(); navigate("/settings/github"); }}>
          <Icon.github /> GitHub
        </a>
      </nav>
      {user && (
        <>
          <div className="sidenav-group">Account</div>
          <nav className="sidenav">
            <a className="sidenav-item" href="/settings/tokens" onClick={(e) => { e.preventDefault(); navigate("/settings/tokens"); }}><Icon.key /> Personal tokens</a>
            {user.admin && <a className="sidenav-item" href="/settings/team" onClick={(e) => { e.preventDefault(); navigate("/settings/team"); }}><Icon.users /> Team</a>}
          </nav>
        </>
      )}
      <div className="sidebar-bottom">
        {user && <div className="server-pill user-pill" title={user.email}><Icon.user size={13} /> <span>{user.email}</span></div>}
        <div className="server-pill"><span className="status-icon ok"><Svg size={12}><path d="M5 12l5 5L19 7" /></Svg></span> Server connected</div>
        <button className="btn btn-ghost btn-sm btn-block" onClick={async () => { if (user) { await api.logout(); window.location.href = "/login"; } else { localStorage.removeItem("slipway.token"); window.location.reload(); } }}>
          <Icon.logout size={14} /> Sign out
        </button>
      </div>
    </aside>
  );
}

export type Section = "overview" | "deployments" | "logs" | "git" | "env" | "database" | "access" | "danger";

export function ProjectNav({ active, onSelect, hasDeployments, isAdmin }: { active: Section; onSelect: (s: Section) => void; hasDeployments: boolean; isAdmin: boolean }) {
  const items: { id: Section; label: string; icon: ReactNode; disabled?: boolean }[] = [
    { id: "overview", label: "Overview", icon: <Icon.grid /> },
    { id: "deployments", label: "Deployments", icon: <Icon.list /> },
    { id: "logs", label: "Logs", icon: <Icon.terminal />, disabled: !hasDeployments },
    { id: "git", label: "Git Repository", icon: <Icon.github /> },
    ...(isAdmin ? [
      { id: "env" as Section, label: "Environment Variables", icon: <Icon.key /> },
      { id: "database" as Section, label: "Database", icon: <Icon.database /> },
      { id: "access" as Section, label: "Access", icon: <Icon.users /> },
      { id: "danger" as Section, label: "Danger Zone", icon: <Icon.trash /> },
    ] : []),
  ];
  return (
    <nav className="project-nav">
      {items.map((it) => (
        <button key={it.id} className={`project-nav-item ${active === it.id ? "active" : ""} ${it.disabled ? "disabled" : ""}`}
          onClick={() => !it.disabled && onSelect(it.id)} disabled={it.disabled}>
          {it.icon}
          <span>{it.label}</span>
        </button>
      ))}
    </nav>
  );
}

/* ---------- widgets ---------- */

export function ErrorNote({ error }: { error: unknown }) {
  if (!error) return null;
  return (
    <div className="alert alert-error">
      <Icon.alert size={16} />
      <span>{error instanceof Error ? error.message : String(error)}</span>
    </div>
  );
}

export function Card({ title, description, actions, children, className }: { title?: ReactNode; description?: ReactNode; actions?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={`card ${className ?? ""}`}>
      {(title || actions) && (
        <div className="card-head">
          <div>
            {title && <h3>{title}</h3>}
            {description && <p className="muted">{description}</p>}
          </div>
          {actions && <div className="card-actions">{actions}</div>}
        </div>
      )}
      <div className="card-body">{children}</div>
    </section>
  );
}

export function DeployModal({
  projectName,
  onClose,
  onDeployed,
}: {
  projectName?: string;
  onClose: () => void;
  onDeployed: (name: string, deployment: Deployment) => void;
}) {
  const [name, setName] = useState(projectName ?? "");
  const [mode, setMode] = useState<"upload" | "git">("upload");
  const [repoUrl, setRepoUrl] = useState("");
  const [github, setGithub] = useState<import("../api").GitHubStatus | null>(null);
  const [branch, setBranch] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [dragging, setDragging] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    api.githubStatus().then(setGithub).catch(() => {});
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const githubRepos = (github?.installations ?? []).flatMap((i) => i.repositories.map((r) => ({ ...r, account: i.account })));
  const repoOptions = github?.configured ? githubRepos : [];

  const repoName = repoUrl.replace(/\/+$/, "").split(/[/:]/).pop()?.replace(/\.git$/i, "") ?? "";

  async function upload() {
    if (mode === "upload" && !file) return;
    if (mode === "git" && !/^https?:\/\//.test(repoUrl.trim())) {
      setError("Enter a public Git repository URL starting with http(s)://");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const base = mode === "git" ? repoName : file!.name.replace(/\.(zip|tar\.gz|tgz)$/i, "");
      const target = (name || base)
        .toLowerCase()
        .replace(/[^a-z0-9-]+/g, "-")
        .replace(/^-+|-+$/g, "")
        .slice(0, 40);
      if (!target) throw new Error("Give the project a name.");
      try {
        await api.createProject(target);
      } catch (err) {
        if (!(err instanceof ApiError && err.status === 409)) throw err;
      }
      const deployment = mode === "git" ? await api.deployRepo(target, repoUrl.trim(), branch.trim()) : await api.deploy(target, file!);
      onDeployed(target, deployment);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  const sizeLabel = file ? (file.size < 1024 * 1024 ? `${Math.max(1, Math.round(file.size / 1024))} KB` : `${(file.size / 1024 / 1024).toFixed(1)} MB`) : "";

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal card">
        <h2>{projectName ? `Deploy to ${projectName}` : "Add a project"}</h2>
        <div className="segmented">
          <button className={mode === "upload" ? "active" : ""} onClick={() => setMode("upload")}><Icon.upload size={14} /> Upload a zip</button>
          <button className={mode === "git" ? "active" : ""} onClick={() => setMode("git")}><Icon.github size={14} /> Git repository</button>
        </div>
        <p className="muted">
          {mode === "upload"
            ? "Drop a zip of your app, for example an export from Bolt or Lovable, or anything with an index.html, package.json or requirements.txt."
            : repoOptions.length > 0
              ? "Pick a repository the Slipway GitHub App is installed on. Private repositories work; link it on the project page to enable deploy on push."
              : "Public repository for now: Slipway clones it and builds it like an upload. Connect the GitHub App under GitHub in the sidebar to deploy private repositories and enable deploy on push."}
        </p>
        {!projectName && (
          <label className="field">
            <span>Project name</span>
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder={mode === "git" ? "my-app (defaults to the repository name)" : "my-app (defaults to the file name)"} />
          </label>
        )}
        {mode === "git" && repoOptions.length > 0 && (
          <label className="field">
            <span>Repository</span>
            <select className="mono" value={repoUrl} onChange={(e) => { setRepoUrl(e.target.value); setBranch(repoOptions.find((r) => "https://github.com/" + r.fullName === e.target.value)?.defaultBranch ?? ""); }}>
              <option value="">Choose a repository you installed the app on</option>
              {repoOptions.map((r) => <option key={r.fullName} value={"https://github.com/" + r.fullName}>{r.account}/{r.fullName}{r.private ? " · private" : ""}</option>)}
            </select>
          </label>
        )}
        {mode === "git" && repoOptions.length === 0 && (
          <label className="field">
            <span>Repository URL</span>
            <input className="mono" value={repoUrl} onChange={(e) => setRepoUrl(e.target.value)} placeholder="https://github.com/you/your-app" />
          </label>
        )}
        {mode === "git" && repoOptions.length > 0 && (
          <label className="field">
            <span>Branch <span className="muted">(defaults to the repository default)</span></span>
            <input className="mono" value={branch} onChange={(e) => setBranch(e.target.value)} placeholder="main" />
          </label>
        )}
        {mode === "upload" && (
        <div
          className={`dropzone ${dragging ? "dragging" : ""} ${file ? "has-file" : ""}`}
          onClick={() => inputRef.current?.click()}
          onDragOver={(e) => { e.preventDefault(); setDragging(true); }}
          onDragLeave={() => setDragging(false)}
          onDrop={(e) => {
            e.preventDefault();
            setDragging(false);
            const f = e.dataTransfer.files?.[0];
            if (f) setFile(f);
          }}
        >
          <input
            ref={inputRef}
            type="file"
            accept=".zip,.tar.gz,.tgz"
            hidden
            onChange={(e) => e.target.files?.[0] && setFile(e.target.files[0])}
          />
          {file ? (
            <div className="dropzone-file">
              <Icon.box size={20} />
              <div>
                <strong>{file.name}</strong>
                <div className="muted">{sizeLabel} — click to choose another</div>
              </div>
            </div>
          ) : (
            <div className="dropzone-file">
              <Icon.upload size={22} />
              <div>
                <strong>Drop your project here</strong>
                <div className="muted">or click to browse</div>
              </div>
            </div>
          )}
        </div>
        )}
        {error && <div className="alert alert-error"><Icon.alert size={16} /><span>{error}</span></div>}
        <div className="modal-actions">
          <button className="btn btn-ghost" onClick={onClose} disabled={busy}>Cancel</button>
          <button className="btn btn-primary" onClick={upload} disabled={(mode === "upload" ? !file : !repoUrl.trim()) || busy}>
            <Icon.rocket size={14} /> {busy ? "Deploying…" : "Deploy"}
          </button>
        </div>
      </div>
    </div>
  );
}

export function usePolling<T>(load: () => Promise<T>, deps: unknown[], intervalMs = 5000): { data: T | null; error: unknown; reload: () => void } {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    let cancelled = false;
    load()
      .then((d) => !cancelled && (setData(d), setError(null)))
      .catch((e) => !cancelled && setError(e));
    return () => { cancelled = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);
  useEffect(() => {
    const id = setInterval(() => setTick((t) => t + 1), intervalMs);
    return () => clearInterval(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, intervalMs]);
  return { data, error, reload: () => setTick((t) => t + 1) };
}

export function duration(d: Deployment): string {
  if (!d.finishedAt) return d.status === "running" ? "" : "in progress";
  const ms = new Date(d.finishedAt).getTime() - new Date(d.createdAt).getTime();
  if (ms < 1000) return "<1s";
  if (ms < 60000) return `${Math.round(ms / 1000)}s`;
  return `${Math.floor(ms / 60000)}m ${Math.round((ms % 60000) / 1000)}s`;
}

export { relativeTime };
