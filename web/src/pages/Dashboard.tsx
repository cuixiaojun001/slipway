import { useState } from "react";
import { api, navigate, relativeTime, type Deployment } from "../api";
import { DeployModal, ErrorNote, Header, StatusBadge, usePolling } from "../components/ui";

export function Dashboard() {
  const { data: projects, error, reload } = usePolling(() => api.projects(), []);
  const [adding, setAdding] = useState(false);

  return (
    <div className="page">
      <Header />
      <main className="content">
        <div className="page-head">
          <div>
            <h1>Projects</h1>
            <p className="muted">Every project is live at{" "}
              <code>&lt;name&gt;.&lt;your-domain&gt;</code> after its first deployment.
            </p>
          </div>
          <button className="btn btn-primary" onClick={() => setAdding(true)}>
            Add Project…
          </button>
        </div>

        <ErrorNote error={error} />

        {projects && projects.length === 0 && (
          <div className="card empty">
            <h2>Ship your first app</h2>
            <p className="muted">
              Export your project from Bolt or Lovable as a zip and drop it here, or deploy a
              folder from your laptop with the CLI:
            </p>
            <pre className="code">{`slipway login <server-url> --token <token>
cd my-app && slipway deploy`}</pre>
            <button className="btn btn-primary" onClick={() => setAdding(true)}>
              Add Project…
            </button>
          </div>
        )}

        {projects && projects.length > 0 && (
          <div className="card">
            <div className="table-head">
              <span>Name</span>
              <span>Status</span>
              <span>URL</span>
              <span>Created</span>
            </div>
            {projects.map((p) => (
              <div
                key={p.id}
                className="table-row"
                onClick={() => navigate(`/p/${p.name}`)}
                role="button"
                tabIndex={0}
              >
                <span className="strong">{p.name}</span>
                <span><StatusBadge status={p.status} /></span>
                <a className="muted link" href={p.url} target="_blank" rel="noreferrer" onClick={(e) => e.stopPropagation()}>
                  {p.host} ↗
                </a>
                <span className="muted">{relativeTime(p.createdAt)}</span>
              </div>
            ))}
            <button className="btn btn-ghost add-row" onClick={() => setAdding(true)}>
              + Add Project
            </button>
          </div>
        )}
      </main>

      {adding && (
        <DeployModal
          onClose={() => setAdding(false)}
          onDeployed={(name, d: Deployment) => navigate(`/p/${name}?deployment=${d.id}`)}
        />
      )}
      {error === null && projects !== null && (
        <span className="hidden-refresh" onClick={reload} />
      )}
    </div>
  );
}
