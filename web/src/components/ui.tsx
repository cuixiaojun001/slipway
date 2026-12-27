import { useEffect, useRef, useState, type ReactNode } from "react";
import { tr, errorText, languagePreference, locale, savePreference, setLanguage } from "../i18n";
import { api, relativeTime, type Deployment, type Status } from "../api";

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
  mail: (p: IconProps) => <Svg {...p}><rect x="2.5" y="4.5" width="19" height="15" rx="2" /><path d="m3 6 9 7 9-7" /></Svg>,
  light: (p: IconProps) => <Svg {...p}><circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M2 12h2M20 12h2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M19.1 4.9l-1.4 1.4M6.3 17.7l-1.4 1.4" /></Svg>,
  dark: (p: IconProps) => <Svg {...p}><path d="M20.5 14A9 9 0 0 1 10 3.5 9 9 0 1 0 20.5 14Z" /></Svg>,
  system: (p: IconProps) => <Svg {...p}><rect x="2.5" y="3.5" width="19" height="13.5" rx="2" /><path d="M8 21h8M12 17v4" /></Svg>,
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

export function statusLabel(status: Status) {
  return status === "empty" ? tr("No deployments") : tr(status);
}

export function StatusBadge({ status }: { status: Status }) {
  const label = statusLabel(status);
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

const themes = { light: "Light", dark: "Dark", system: "Follow system" } as const;

export function Preferences() {
  const root = document.documentElement;
  const [mode, setMode] = useState(root.style.colorScheme || "system");

  function select(choice: keyof typeof themes) {
    root.style.colorScheme = choice === "system" ? "" : choice;
    setMode(choice);
    savePreference("slipway_theme", choice);
  }

  return (
    <div className="preferences">
      <label className="language" title="Language / 语言">
        <Icon.globe size={16} />
        <span>{locale() === "zh-CN" ? "中文" : "EN"}</span>
        <select aria-label="Language / 语言" value={languagePreference()} onChange={(e) => setLanguage(e.target.value)}>
          <option value="auto">跟随浏览器 / Auto</option>
          <option value="zh-CN" lang="zh-CN">简体中文</option>
          <option value="en" lang="en">English</option>
        </select>
      </label>
      <div className="theme-switch" role="group" aria-label={tr("Appearance")}>
        {(Object.keys(themes) as (keyof typeof themes)[]).map((choice) => {
          const ModeIcon = Icon[choice];
          const label = tr(themes[choice]);
          return (
            <button type="button" key={choice} title={label} aria-label={label}
              aria-pressed={mode === choice} onClick={() => select(choice)}>
              <ModeIcon size={17} />
            </button>
          );
        })}
      </div>
    </div>
  );
}

export function LoginLayout({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="login">
      <header className="login-header">
        <div className="brand"><span className="brand-mark" />Slipway</div>
        <Preferences />
      </header>
      <main className="login-panel">
        <h1>{title}</h1>
        {children}
      </main>
    </div>
  );
}

/* ---------- widgets ---------- */

export function ErrorNote({ error }: { error: unknown }) {
  if (!error) return null;
  return (
    <div className="alert alert-error">
      <Icon.alert size={16} />
      <span>{errorText(error instanceof Error ? error.message : String(error))}</span>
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
  projectName: string;
  onClose: () => void;
  onDeployed: (name: string, deployment: Deployment) => void;
}) {
  const name = projectName;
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
    const onKey = (e: KeyboardEvent) => !busy && e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);

    return () => window.removeEventListener("keydown", onKey);
  }, [onClose, busy]);
  useEffect(() => { api.githubStatus().then(setGithub).catch(() => {}); }, []);

  const githubRepos = (github?.installations ?? []).flatMap((i) => i.repositories.map((r) => ({ ...r, account: i.account })));
  const repoOptions = github?.configured ? githubRepos : [];

  async function upload() {
    if (mode === "upload" && !file) return;
    if (mode === "git" && !/^https?:\/\//.test(repoUrl.trim())) {
      setError(tr("Enter a public Git repository URL starting with http(s)://"));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const target = name;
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
    <div className="overlay" onMouseDown={(e) => !busy && e.target === e.currentTarget && onClose()}>
      <div className="modal card">
        <h2>{tr("Deploy to {project}", { project: projectName })}</h2>
        <div className="segmented">
          <button className={mode === "upload" ? "active" : ""} onClick={() => setMode("upload")}><Icon.upload size={14} /> {tr("Upload a zip")}</button>
          <button className={mode === "git" ? "active" : ""} onClick={() => setMode("git")}><Icon.github size={14} /> {tr("Git repository")}</button>
        </div>
        <p className="muted">
          {mode === "upload"
            ? tr("Upload a ZIP from Bolt or Lovable, or a project containing index.html, package.json or requirements.txt.")
            : repoOptions.length > 0
              ? tr("Choose a public or private repository with the GitHub App installed. Link it on the project page to deploy on push.")
              : tr("Enter a public repository URL. For private repositories or automatic deployments, connect a GitHub App in the sidebar.")}
        </p>
        {mode === "git" && repoOptions.length > 0 && (
          <label className="field">
            <span>{tr("Repository")}</span>
            <select className="mono" value={repoUrl} onChange={(e) => { setRepoUrl(e.target.value); setBranch(repoOptions.find((r) => "https://github.com/" + r.fullName === e.target.value)?.defaultBranch ?? ""); }}>
              <option value="">{tr("Choose a repository you installed the app on")}</option>
              {repoOptions.map((r) => <option key={r.fullName} value={"https://github.com/" + r.fullName}>{r.fullName}{r.private ? ` · ${tr("private")}` : ""}</option>)}
            </select>
          </label>
        )}
        {mode === "git" && (
          <label className="field">
            <span>{tr("Repository URL")}</span>
            <input className="mono" value={repoUrl} onChange={(e) => setRepoUrl(e.target.value)} placeholder="https://github.com/you/your-app" />
          </label>
        )}
        {mode === "git" && (
          <label className="field">
            <span>{tr("Branch")} <span className="muted">{tr("(defaults to the repository default)")}</span></span>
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
                <div className="muted">{sizeLabel} {tr("— click to choose another")}</div>
              </div>
            </div>
          ) : (
            <div className="dropzone-file">
              <Icon.upload size={22} />
              <div>
                <strong>{tr("Drop your project here")}</strong>
                <div className="muted">{tr("or click to browse")}</div>
              </div>
            </div>
          )}
        </div>
        )}
        {error && <div className="alert alert-error"><Icon.alert size={16} /><span>{errorText(error)}</span></div>}
        <div className="modal-actions">
          <button className="btn btn-ghost" onClick={onClose} disabled={busy}>{tr("Cancel")}</button>
          <button className="btn btn-primary" onClick={upload} disabled={(mode === "upload" ? !file : !repoUrl.trim()) || busy}>
            <Icon.rocket size={14} /> {busy ? tr("Deploying…") : tr("Deploy")}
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
  if (!d.finishedAt) return d.status === "running" ? "" : tr("in progress");
  const ms = new Date(d.finishedAt).getTime() - new Date(d.createdAt).getTime();
  if (ms < 1000) return tr("<1s");
  if (ms < 60000) return tr("{seconds}s", { seconds: Math.round(ms / 1000) });
  return tr("{minutes}m {seconds}s", { minutes: Math.floor(ms / 60000), seconds: Math.floor((ms % 60000) / 1000) });
}

export { relativeTime };
