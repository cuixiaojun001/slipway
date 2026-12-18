import { useEffect, useRef, useState } from "react";
import { ApiError, api, navigate, relativeTime, type Deployment, type Project, type Status } from "../api";

export function StatusBadge({ status }: { status: Status }) {
  const label = status === "empty" ? "No deployments" : status;
  return (
    <span className={`badge badge-${status}`}>
      <span className="dot" />
      {label}
    </span>
  );
}

export function Header() {
  return (
    <header className="topbar">
      <div className="topbar-inner">
        <a className="brand" href="/" onClick={(e) => { e.preventDefault(); navigate("/"); }}>
          <span className="brand-mark" />
          Slipway
        </a>
        <nav className="topnav">
          <a href="/" onClick={(e) => { e.preventDefault(); navigate("/"); }}>Projects</a>
        </nav>
        <div className="topbar-right">
          <a className="muted" href="https://github.com/cuixiaojun001/slipway" target="_blank" rel="noreferrer">
            Docs ↗
          </a>
          <button
            className="btn btn-ghost btn-sm"
            onClick={() => {
              localStorage.removeItem("slipway.token");
              window.location.reload();
            }}
          >
            Sign out
          </button>
        </div>
      </div>
    </header>
  );
}

export function ErrorNote({ error }: { error: unknown }) {
  if (!error) return null;
  return <div className="alert alert-error">{error instanceof Error ? error.message : String(error)}</div>;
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
  const [file, setFile] = useState<File | null>(null);
  const [dragging, setDragging] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  async function upload() {
    if (!file) return;
    setBusy(true);
    setError(null);
    try {
      const target = (name || file.name.replace(/\.(zip|tar\.gz|tgz)$/i, ""))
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
      const deployment = await api.deploy(target, file);
      onDeployed(target, deployment);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="card modal">
        <h2>{projectName ? `Deploy to ${projectName}` : "Add a project"}</h2>
        <p className="muted">
          Drop a zip of your app, for example an export from Bolt or Lovable, or anything with an{" "}
          <code>index.html</code>, <code>package.json</code> or <code>requirements.txt</code>.
        </p>
        {!projectName && (
          <label className="field">
            <span>Project name</span>
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder="my-app (defaults to the file name)" />
          </label>
        )}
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
            <>
              <strong>{file.name}</strong>
              <span className="muted"> {(file.size / 1024 / 1024).toFixed(1)} MB — click to choose another</span>
            </>
          ) : (
            <>
              <strong>Drop your project here</strong>
              <span className="muted"> or click to browse</span>
            </>
          )}
        </div>
        {error && <div className="alert alert-error">{error}</div>}
        <div className="modal-actions">
          <button className="btn btn-ghost" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button className="btn btn-primary" onClick={upload} disabled={!file || busy}>
            {busy ? "Uploading…" : "Deploy"}
          </button>
        </div>
      </div>
    </div>
  );
}

export function DeploymentRow({
  deployment,
  latest,
  active,
  onShowLogs,
  onRollback,
}: {
  deployment: Deployment;
  latest: boolean;
  active: boolean;
  onShowLogs: (id: number) => void;
  onRollback: (id: number) => void;
}) {
  return (
    <div className={`row ${active ? "row-active" : ""}`}>
      <div className="row-main" onClick={() => onShowLogs(deployment.id)} role="button" tabIndex={0}>
        <StatusBadge status={deployment.status} />
        <span className="mono">#{deployment.id}</span>
        <span className="muted">{deployment.framework || deployment.source}</span>
        <span className="muted" title={deployment.error}>{deployment.error ?? relativeTime(deployment.createdAt)}</span>
      </div>
      <div className="row-actions">
        {!latest && deployment.status === "running" && (
          <button className="btn btn-ghost btn-sm" onClick={() => onRollback(deployment.id)}>
            Rollback to this
          </button>
        )}
        <button className="btn btn-ghost btn-sm" onClick={() => onShowLogs(deployment.id)}>
          Logs
        </button>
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
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);
  useEffect(() => {
    const id = setInterval(() => setTick((t) => t + 1), intervalMs);
    return () => clearInterval(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, intervalMs]);
  return { data, error, reload: () => setTick((t) => t + 1) };
}

export type { Project };
