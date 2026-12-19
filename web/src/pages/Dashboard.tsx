import { useState } from "react";
import { api, navigate, type Deployment, type Project, type Status } from "../api";
import { AppShell, Crumb, DeployModal, ErrorNote, Icon, StatusBadge, StatusIcon, relativeTime, usePolling } from "../components/ui";

export function Dashboard() {
  const projects = usePolling(() => api.projects(), []);
  const recent = usePolling(() => api.recentDeployments(8), [], 6000);
  const [adding, setAdding] = useState(false);

  return (
    <AppShell
      breadcrumb={<Crumb items={[{ label: "Dashboard" }]} />}
      actions={<button className="btn btn-primary" onClick={() => setAdding(true)}><Icon.rocket size={14} /> Add Project…</button>}
    >
      <div className="section-head">
        <div>
          <h1>Projects</h1>
          <p className="muted">Each project is live at <code>&lt;name&gt;.&lt;your-domain&gt;</code> after its first deployment.</p>
        </div>
      </div>
      <ErrorNote error={projects.error} />

      {projects.data && projects.data.length === 0 && (
        <div className="card empty">
          <div className="empty-icon"><Icon.rocket size={28} /></div>
          <h2>Ship your first app</h2>
          <p className="muted">Export your project from Bolt or Lovable as a zip and drop it here,<br />or deploy a folder from your laptop with the CLI.</p>
          <div className="empty-actions">
            <button className="btn btn-primary" onClick={() => setAdding(true)}><Icon.upload size={14} /> Drop a zip</button>
            <a className="btn btn-ghost" href="https://github.com/cuixiaojun001/slipway#quick-start" target="_blank" rel="noreferrer"><Icon.book size={14} /> Use the CLI</a>
          </div>
        </div>
      )}

      {projects.data && projects.data.length > 0 && (
        <div className="project-grid">
          {projects.data.map((p) => (
            <ProjectCard key={p.id} project={p} />
          ))}
          <button className="project-card project-card-add" onClick={() => setAdding(true)}>
            <Icon.box size={20} />
            <span>Add Project</span>
          </button>
        </div>
      )}

      {recent.data && recent.data.length > 0 && (
        <div className="section-head spaced">
          <h2>Recent deployments</h2>
          <a className="link muted" href="#" onClick={(e) => e.preventDefault()}>Refresh</a>
        </div>
      )}
      {recent.data && recent.data.length > 0 && (
        <div className="card recent">
          {recent.data.map((d) => (
            <div key={d.id} className="recent-row" onClick={() => navigate(`/p/${d.projectName}?deployment=${d.id}`)} role="button" tabIndex={0}>
              <StatusIcon status={d.status} />
              <span className="strong">{d.projectName}</span>
              <span className="muted mono">#{d.id}</span>
              <span className={`badge badge-${d.status} badge-sm`}>{d.status}</span>
              <span className="muted recent-time"><Icon.clock size={13} /> {relativeTime(d.createdAt)}</span>
            </div>
          ))}
        </div>
      )}

      {adding && (
        <DeployModal onClose={() => setAdding(false)} onDeployed={(name, d) => navigate(`/p/${name}?deployment=${d.id}`)} />
      )}
    </AppShell>
  );
}

function ProjectCard({ project }: { project: Project }) {
  const framework = project.framework || "—";
  return (
    <a className="project-card" href={`/p/${project.name}`} onClick={(e) => { e.preventDefault(); navigate(`/p/${project.name}`); }}>
      <div className="project-card-top">
        <span className="project-icon">{framework === "static" ? <Icon.globe size={18} /> : <Icon.box size={18} />}</span>
        <StatusBadge status={project.status as Status} />
      </div>
      <div className="project-card-name">{project.name}</div>
      <div className="project-card-url muted"><Icon.external size={12} /> {project.host}</div>
      <div className="project-card-foot muted">
        <span>{framework !== "—" ? `Framework: ${framework}` : "No deployments yet"}</span>
        <span>{project.deployedAt ? relativeTime(project.deployedAt) : relativeTime(project.createdAt)}</span>
      </div>
    </a>
  );
}
