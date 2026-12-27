import { useEffect, useRef, useState } from "react";
import {
  ChevronDown, ChevronRight, Ellipsis, FileText, GitBranch, LayoutGrid, List, RefreshCw,
  Rocket, Search, Settings, SlidersHorizontal, Upload,
} from "lucide-react";
import { api, relativeTime, type Deployment, type Project, type Status } from "../api";
import { ProjectIcon, RepoLink } from "../components/ProjectIdentity";
import { ErrorNote, statusLabel, usePolling } from "../components/ui";
import { tr } from "../i18n";
import { ProjectSources } from "./NewProject";
import "./dashboard.css";

const statuses: Status[] = ["running", "building", "deploying", "failed", "empty"];

export function Dashboard({ projects }: { projects: Project[] }) {
  if (!projects.length) {
    return (
      <section className="card dash-empty">
        <Rocket size={26} />
        <h1>{tr("Ship your first app")}</h1>
        <ProjectSources />
      </section>
    );
  }
  return <ProjectBoard projects={projects} />;
}

function ProjectBoard({ projects }: { projects: Project[] }) {
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Status | "all">("all");
  const [sort, setSort] = useState("latest");
  const [list, setList] = useState(false);
  const search = useRef<HTMLInputElement>(null);
  const recent = usePolling(() => api.recentDeployments(50), [], 6000);

  useEffect(() => {
    function focusSearch(event: KeyboardEvent) {
      if (event.key !== "/" || event.ctrlKey || event.altKey || event.metaKey || event.isComposing ||
        event.defaultPrevented || document.querySelector("dialog[open]") ||
        (event.target instanceof Element && event.target.closest("input, textarea, select, [contenteditable]"))) return;
      event.preventDefault();
      search.current?.select();
    }
    window.addEventListener("keydown", focusSearch);
    return () => window.removeEventListener("keydown", focusSearch);
  }, []);

  const scope = new Map(projects.map(p => [p.id, p]));
  const deployments = (recent.data ?? []).filter(d => scope.has(d.projectId));
  const latest = new Map<number, Deployment>();
  for (const d of deployments) {
    if (!latest.has(d.projectId)) latest.set(d.projectId, d);
  }
  const needle = query.trim().toLowerCase();
  const shown = projects.filter(p => (filter === "all" || filter === p.status) &&
    [p.name, p.host, p.repo, p.gitUrl, p.branch, p.framework].join(" ").toLowerCase().includes(needle)
  ).sort((a, b) => sort === "latest"
    ? Date.parse(b.deployedAt || b.createdAt) - Date.parse(a.deployedAt || a.createdAt) ||
      (latest.get(b.id)?.id ?? 0) - (latest.get(a.id)?.id ?? 0) || b.id - a.id
    : a.name.localeCompare(b.name));

  return (
    <div className="dash">
      <div className="flex dash-tools">
        <label className="flex fill dash-search">
          <Search size={16} />
          <input type="search" ref={search} value={query} onChange={e => setQuery(e.target.value)}
            aria-label={tr("Search projects…")} placeholder={tr("Search projects…")} autoComplete="off" />
          <kbd>/</kbd>
        </label>
        <label className="btn dash-select" data-active={filter !== "all"}>
          <SlidersHorizontal size={16} />
          <span>{filter === "all" ? tr("Filter") : statusLabel(filter)}</span>
          <select value={filter} onChange={e => setFilter(e.target.value as typeof filter)} aria-label={tr("Filter projects")}>
            <option value="all">{tr("All statuses")}</option>
            {statuses.map(s => <option key={s} value={s}>{statusLabel(s)}</option>)}
          </select>
        </label>
        <div className="flex dash-style">
          <button aria-label={tr("Grid view")} title={tr("Grid view")} aria-pressed={!list} onClick={() => setList(false)}><LayoutGrid size={16} /></button>
          <button aria-label={tr("List view")} title={tr("List view")} aria-pressed={list} onClick={() => setList(true)}><List size={17} /></button>
        </div>
      </div>
      <div className="dash-board">
        <aside className="dash-aside">
          <section>
            <h2 className="flex dash-caption">
              <a className="flex" href="/settings/usage">{tr("Workspace usage")}<ChevronRight size={14} /></a>
            </h2>
            <div className="card dash-usage">
              {statuses.map(s => {
                const count = projects.filter(p => p.status === s).length;
                return (
                  <div key={s} className="flex dash-count">
                    <svg width="18" height="18" viewBox="0 0 20 20" fill="none" strokeWidth="2.6" aria-hidden="true">
                      <circle cx="10" cy="10" r="8" stroke="var(--soft)" />
                      <circle cx="10" cy="10" r="8" className={`dash-${s}`} stroke="currentColor"
                        transform="rotate(-90 10 10)" pathLength="100" strokeDasharray={`${100 * count / projects.length} 100`} />
                    </svg>
                    <span className="fill">{statusLabel(s)}</span>
                    <small><strong>{count}</strong> / {projects.length}</small>
                  </div>
                );
              })}
            </div>
          </section>
          {(deployments.length > 0 || !!recent.error) && (
            <section>
              <h2 className="spread dash-caption">
                {tr("Recent deployments")}
                <button type="button" aria-label={tr("Refresh")} title={tr("Refresh")} onClick={recent.reload}><RefreshCw size={14} /></button>
              </h2>
              <ErrorNote error={recent.error} />
              {deployments.length > 0 && (
                <div className="card dash-recent">
                  {deployments.slice(0, 8).map(d => {
                    const name = scope.get(d.projectId)!.name;
                    return (
                      <a key={d.id} className="flex" href={`/p/${name}/deployments/${d.id}`}>
                        <span className={`dash-dot dash-${d.status}`} role="img" aria-label={statusLabel(d.status)} title={statusLabel(d.status)} />
                        <span className="fill cut">{name}</span>
                        <span className="mono">#{d.id}</span>
                        <time dateTime={d.createdAt}>{relativeTime(d.createdAt)}</time>
                      </a>
                    );
                  })}
                </div>
              )}
            </section>
          )}
        </aside>
        <section>
          <div className="spread dash-caption">
            <h1>{tr("Projects")}</h1>
            <label className="flex dash-select">
              {sort === "latest" ? tr("Last updated") : tr("Name")}
              <ChevronDown size={14} />
              <select aria-label={tr("Sort projects")} value={sort} onChange={e => setSort(e.target.value)}>
                <option value="latest">{tr("Last updated")}</option>
                <option value="name">{tr("Name")}</option>
              </select>
            </label>
          </div>
          {shown.length ? (
            <div className={list ? "dash-list" : "dash-grid"}>
              {shown.map(p => <ProjectCard key={p.id} project={p} latest={latest.get(p.id)} />)}
            </div>
          ) : (
            <div className="card dash-empty">
              <Search size={22} />
              <h3>{tr("No matching projects")}</h3>
              <button className="btn btn-sm" onClick={() => { setQuery(""); setFilter("all"); search.current?.focus(); }}>
                {tr("Reset filters")}
              </button>
            </div>
          )}
        </section>
      </div>
    </div>
  );
}

function ProjectCard({ project: p, latest }: { project: Project; latest?: Deployment }) {
  const date = p.deployedAt || p.createdAt;
  return (
    <article className="card dash-project">
      <div className="flex dash-title">
        <ProjectIcon project={p} size={32} />
        <div className="fill">
          <a className="cut dash-hit" href={`/p/${p.name}`} title={p.name}>{p.name}</a>
          <div className="cut" title={p.host}>{p.host}</div>
        </div>
        <span className={`dash-dot dash-${p.status}`} title={statusLabel(p.status)} />
        <ProjectActions project={p} />
      </div>
      <div className="dash-meta">
        <div className="cut">
          {!!p.pendingEnv?.length && <span className="dash-pending">{tr("Pending deployment")} · </span>}
          <span>{statusLabel(p.status)}</span>{p.framework && ` · ${p.framework}`}
        </div>
        <div className="flex">
          <time dateTime={date}>{relativeTime(date)}</time>
          {p.branch && <><span>·</span><GitBranch size={13} /><span className="cut mono" title={p.branch}>{p.branch}</span></>}
        </div>
      </div>
      {p.repo || p.gitUrl ? <RepoLink project={p} mode="badge" /> : latest?.source === "tarball" ? (
        <span className="flex dash-source"><Upload size={13} />{tr("Archive upload")}</span>
      ) : latest?.source === "git" ? (
        <span className="flex dash-source"><GitBranch size={13} />{tr("Git repository")}</span>
      ) : null}
    </article>
  );
}

function ProjectActions({ project }: { project: Project }) {
  const menu = useRef<HTMLDetailsElement>(null);
  const base = `/p/${project.name}`;
  const label = tr("Project actions for {name}", { name: project.name });
  return (
    <details ref={menu} className="dash-actions"
      onToggle={e => {
        const details = e.currentTarget;
        if (!details.open) return;
        const rect = details.getBoundingClientRect();
        const height = details.querySelector("div")!.offsetHeight + 8;
        details.dataset.above = String(rect.bottom + height > window.innerHeight && rect.top > height);
      }}
      onBlur={e => { if (!e.currentTarget.contains(e.relatedTarget)) e.currentTarget.open = false; }}
      onKeyDown={e => {
        if (e.key === "Escape") {
          e.currentTarget.open = false;
          e.currentTarget.querySelector("summary")?.focus();
        }
      }}>
      <summary aria-label={label} title={label}><Ellipsis size={18} /></summary>
      <div onClick={() => { if (menu.current) menu.current.open = false; }}>
        <a href={base}><LayoutGrid size={15} />{tr("Project details")}</a>
        <RepoLink project={project} mode="menu" />
        <a href={`${base}/deployments`}><Rocket size={15} />{tr("Deployments")}</a>
        <a href={`${base}/logs`}><FileText size={15} />{tr("Logs")}</a>
        <a href={`${base}/settings`}><Settings size={15} />{tr("Application settings")}</a>
      </div>
    </details>
  );
}
