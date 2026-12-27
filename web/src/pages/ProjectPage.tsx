import { useEffect, useState } from "react";
import {
  ArrowLeft,
  BarChart3,
  Blocks,
  ChevronRight,
  Clock,
  Copy,
  Cpu,
  Database,
  FileCode2,
  FileText,
  GitBranch,
  HardDrive,
  LockKeyhole,
  RefreshCw,
  Rocket,
  Settings,
  Trash2,
} from "lucide-react";
import { tr } from "../i18n";
import { api, navigate, type Deployment, type Project } from "../api";
import { projectPath, tabs, settings, type ProjectRoute, type Section, type Setting } from "../routes";
import { runtimeApi } from "../runtime";
import { Card, DeployModal, ErrorNote, Icon, StatusIcon, statusLabel, usePolling } from "../components/ui";
import { Dialog } from "../components/Dialog";
import { ProjectIcon, RepoLink, repoIdentity } from "../components/ProjectIdentity";
import { DeploymentViews } from "./DeploymentViews";
import { Environment } from "./Environment";
import { RuntimeSettings } from "./RuntimeSettings";
import { DeleteForm, GitSection } from "./ProjectActions";
import { Usage } from "./WorkspaceSettings";
import "./project.css";

type Action = "deploy" | "review" | "discard" | "upload" | "database" | "rollback";

export function ProjectPage({ route }: { route: ProjectRoute }) {
  const { name, section, setting, deployment } = route;
  const project = usePolling(() => api.project(name), [name], 5000);
  const deployments = usePolling(() => api.deployments(name), [name], 4000);
  const [action, setAction] = useState<Action>();
  const [target, setTarget] = useState<number>();
  const [notice, setNotice] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [working, setWorking] = useState(false);
  const [reset, setReset] = useState(0);
  const p = project.data;
  const ds = deployments.data ?? [];
  const live = ds.find((d) => d.status === "running" && d.image);
  const busy = ds.some((d) => d.status === "building" || d.status === "deploying");
  const pending = [...(p?.pendingRuntime ?? []), ...(p?.pendingEnv || []).map((key) => tr("Variables") + " · " + key)];
  const admin = p?.role === "admin";
  const refresh = () => {
    project.reload();
    deployments.reload();
  };
  const changed = (msg: string) => {
    setNotice(msg);
    setError(null);
    refresh();
  };
  const close = () => {
    setAction(undefined);
    setError(null);
  };
  const start = (mode: Action, id?: number) => {
    setError(null);
    setNotice("");
    setTarget(id);
    setAction(mode);
  };
  const deploy = () => (live ? start("deploy", live.id) : start("upload"));
  function deployed(_: string, d: Deployment) {
    close();
    refresh();
    navigate(projectPath(name, "deployments") + "/" + d.id);
  }

  useEffect(() => {
    close();
    setNotice("");
  }, [route]);
  useEffect(() => {
    if (!notice) return;
    const timeout = window.setTimeout(() => setNotice(""), 3500);
    return () => clearTimeout(timeout);
  }, [notice]);

  async function confirmAction() {
    if (working || !p) return;
    setWorking(true);
    setError(null);
    try {
      if (action === "rollback" && target) deployed(name, await api.rollback(name, target));
      else if (action === "deploy" && target) deployed(name, await api.redeploy(name, target));
      else if (action === "database") {
        await api.createDatabase(name);
        close();
        changed(tr("Database created. Redeploy to connect."));
      } else if (action === "discard") {
        if (p.pendingRuntime?.length) await runtimeApi.discard(name);
        if (p.pendingEnv?.length) await api.discardEnv(name);
        close();
        changed(tr("Changes discarded."));
      }
    } catch (err) {
      setError(err);
    } finally {
      if (action === "discard") {
        setReset((n) => n + 1);
        refresh();
      }
      setWorking(false);
    }
  }

  if (!p || !deployments.data) {
    const problem = project.error || deployments.error;
    return problem ? (
      <>
        <ErrorNote error={problem} />
        <a href="/">{tr("← Back to projects")}</a>
      </>
    ) : (
      <p role="status">{tr("Loading…")}</p>
    );
  }

  const deployText = pending.length ? tr("Deploy changes") : live ? tr("Redeploy") : tr("Deploy");
  const currentAction =
    action && action !== "upload"
      ? {
          deploy: deployText,
          review: tr("Review changes"),
          discard: tr("Discard changes"),
          database: tr("Create Database"),
          rollback: tr("Rollback to #{id}", { id: target || "" }),
        }[action]
      : "";
  const appSetting = setting && settings[setting];
  return (
    <div className="application-view">
      <div className="app-hero">
        <div className="app-identity">
          <ProjectIcon project={p} size={46} />
          <div className="fill">
            <div className="title-line">
              <h1 className="cut" title={name}>
                {name}
              </h1>
              <span className={`health health-${p.status}`}>
                <i />
                {p.status === "running" ? tr("Healthy") : statusLabel(p.status)}
              </span>
            </div>
            <div className="app-link flex">
              <a href={p.url} target="_blank" rel="noreferrer" className="cut" title={tr("Visit")}>
                {p.host}
              </a>
              <button
                className="icon-button"
                title={tr("Copy URL")}
                aria-label={tr("Copy URL")}
                onClick={async () => {
                  try {
                    await navigator.clipboard.writeText(p.url);
                    setNotice(tr("Copied URL"));
                  } catch {
                    setError(tr("Copy failed. Select the address to copy it."));
                  }
                }}
              >
                <Copy size={13} />
              </button>
            </div>
          </div>
        </div>
        <div className="app-actions flex">
          <RepoLink project={p} />
          <button className="btn btn-primary" onClick={deploy} disabled={working || busy} aria-label={deployText}>
            {live && !pending.length ? <RefreshCw size={15} /> : <Rocket size={15} />}
            <span className="wide-only">{deployText}</span>
            <span className="small-only">{tr("Deploy")}</span>
          </button>
        </div>
      </div>
      <nav className="app-tabs" aria-label={tr("Application navigation")}>
        {(Object.keys(tabs) as Section[]).map((key) => (
          <a
            href={projectPath(name, key)}
            key={key}
            aria-label={tr(tabs[key])}
            aria-current={section === key ? "page" : undefined}
          >
            <span className="wide-only">{tr(tabs[key])}</span>
            <span className="small-only">
              {key === "settings" ? <Settings size={17} /> : key === "deployments" ? tr("Deploys") : tr(tabs[key])}
            </span>
          </a>
        ))}
      </nav>
      {notice && (
        <div className="app-notice" role="status">
          {notice}
        </div>
      )}
      <ErrorNote error={project.error || deployments.error || (!action && error)} />
      {!!pending.length && (
        <div className="app-pending flex">
          <Clock size={15} />
          <span className="fill">{tr("{count} pending changes", { count: pending.length })}</span>
          <button onClick={() => start("review")} className="flex">
            {tr("Review changes")}
            <ChevronRight size={14} />
          </button>
        </div>
      )}
      {(section === "overview" || section === "deployments" || section === "logs") && (
        <DeploymentViews
          project={p}
          deployments={ds}
          section={section}
          deployment={deployment}
          reload={refresh}
          onRollback={(id) => start("rollback", id)}
        />
      )}
      {section === "env" && <Environment key={reset} project={p} onChanged={changed} />}
      {section === "domains" &&
        (admin ? (
          <RuntimeSettings key={"domains-" + reset} section="domains" project={p} onChanged={changed} />
        ) : (
          <Card title={tr("Domains")}>
            <a href={p.url} target="_blank" rel="noreferrer">
              {p.host}
            </a>
          </Card>
        ))}
      {section === "settings" && !setting && <SettingsList project={p} />}
      {section === "settings" && setting && appSetting && (
        <>
          <a className="back-page" href={projectPath(name, "settings")}>
            <ArrowLeft size={15} />
            {tr("Application settings")}
          </a>
          {setting === "usage" ? (
            <Usage projects={[p]} />
          ) : !admin ? (
            <p>{tr("Project administrator access required.")}</p>
          ) : setting === "source" ? (
            <div className="stack">
              <GitSection project={p} onLinked={(d) => deployed(name, d)} onChanged={changed} onError={setError} />
              <Card
                title={tr("Deploy another source")}
                actions={
                  <button className="btn" onClick={() => start("upload")} disabled={busy}>
                    <Icon.upload size={15} />
                    {tr("Deploy")}
                  </button>
                }
              >
                <p className="muted">{tr("Upload a ZIP or deploy a public Git repository.")}</p>
              </Card>
            </div>
          ) : setting === "db" ? (
            <Card
              title={tr("Postgres database")}
              description={tr(
                "A database dedicated to this project. DATABASE_URL is injected into the app on its next deployment.",
              )}
              actions={
                !p.hasDatabase && (
                  <button className="btn btn-primary" onClick={() => start("database")} disabled={busy}>
                    {tr("Create Database")}
                  </button>
                )
              }
            >
              {p.hasDatabase ? (
                <div className="kv-list">
                  <div>
                    <span>{tr("Status")}</span>
                    <span>
                      <StatusIcon status="running" />
                      {tr("Provisioned")}
                    </span>
                  </div>
                  <div>
                    <span>{tr("Injected as")}</span>
                    <span className="mono">DATABASE_URL</span>
                  </div>
                  <div>
                    <span>{tr("Reachable from")}</span>
                    <span>{tr("inside the cluster only")}</span>
                  </div>
                </div>
              ) : (
                <p>{tr("The database connection string is stored as a secret and added on the next deployment.")}</p>
              )}
            </Card>
          ) : setting === "danger" ? (
            <Card
              title={tr("Delete project")}
              description={tr(
                "Removes the deployment history, the running app and its database. This cannot be undone.",
              )}
            >
              <DeleteForm project={p} onDeleted={() => navigate("/")} onError={setError} />
            </Card>
          ) : (
            <RuntimeSettings key={setting + reset} section={setting} project={p} onChanged={changed} />
          )}
        </>
      )}
      {action === "upload" && <DeployModal projectName={name} onClose={close} onDeployed={deployed} />}
      {action && action !== "upload" && (
        <Dialog title={currentAction} onClose={close} busy={working}>
          <div className="flex dialog-project">
            <ProjectIcon project={p} size={22} />
            <strong className="cut">{p.name}</strong>
          </div>
          {action === "rollback" && (
            <p>{tr("Restore the selected image. Keep the live configuration and all pending changes.")}</p>
          )}
          {action === "database" && (
            <p>
              {tr(
                "A database dedicated to this project. DATABASE_URL is injected into the app on its next deployment.",
              )}
            </p>
          )}
          {action === "deploy" && (
            <p>{tr("Redeploy the current image from #{id} with the saved configuration.", { id: target! })}</p>
          )}
          {action === "discard" && <p>{tr("Discard all pending changes for this project?")}</p>}
          {["review", "deploy", "discard"].includes(action) && pending.length > 0 && (
            <ul className="change-list">
              {pending.map((item) => (
                <li key={item}>{item}</li>
              ))}
            </ul>
          )}
          <ErrorNote error={error} />
          <div className="modal-actions">
            {action === "review" ? (
              <>
                <button className="btn" disabled={busy} onClick={() => start("discard")}>
                  {tr("Discard changes")}
                </button>
                <button className="btn btn-primary" disabled={busy} onClick={deploy}>
                  {deployText}
                </button>
              </>
            ) : (
              <>
                {action === "deploy" && (
                  <button className="btn btn-ghost" disabled={working} onClick={() => start("upload")}>
                    {tr("Change source")}
                  </button>
                )}
                <button className="btn" disabled={working} onClick={close}>
                  {tr("Cancel")}
                </button>
                <button
                  className={action === "discard" ? "btn btn-danger" : "btn btn-primary"}
                  disabled={busy || working}
                  onClick={confirmAction}
                >
                  {currentAction}
                </button>
              </>
            )}
          </div>
        </Dialog>
      )}
    </div>
  );
}

const settingIcons = {
  runtime: Cpu,
  source: GitBranch,
  db: Database,
  usage: BarChart3,
  config: FileText,
  secret: LockKeyhole,
  pvc: HardDrive,
  traits: Blocks,
  danger: Trash2,
  manifest: FileCode2,
};
function SettingsList({ project: p }: { project: Project }) {
  const admin = p.role === "admin";
  const notes: Partial<Record<Setting, string>> = {
    runtime: p.framework || tr("Automatic"),
    source: repoIdentity(p)?.name || (p.deployedAt ? "ZIP" : tr("Not connected")),
    db: p.hasDatabase ? "PostgreSQL" : tr("Not connected"),
    usage: tr("Last 30 days"),
    config: "ConfigMap",
    secret: "Secret",
    pvc: "PVC",
    traits: "KubeVela Traits",
  };
  function group(title: string, items: Setting[]) {
    return (
      <section className="settings-group">
        <h3>{title}</h3>
        {items.map((key) => {
          const Glyph = settingIcons[key];
          return (
            <a key={key} className="setting-link" href={projectPath(p.name, "settings", key)}>
              <Glyph size={17} />
              <span className="fill">{tr(settings[key])}</span>
              <span className="muted cut">{notes[key]}</span>
              <ChevronRight size={16} />
            </a>
          );
        })}
      </section>
    );
  }
  return (
    <>
      {group(tr("Application settings"), admin ? ["runtime", "source", "db", "usage"] : ["usage"])}
      {admin && (
        <>
          {group(tr("Advanced"), ["config", "secret", "pvc", "traits"])}
          <div className="spread settings-end">
            <a className="link muted" href={projectPath(p.name, "settings", "danger")}>
              {tr("Danger Zone")}
            </a>
            <a className="btn btn-sm" href={projectPath(p.name, "settings", "manifest")}>
              <FileCode2 size={15} />
              {tr("View manifest")}
            </a>
          </div>
        </>
      )}
    </>
  );
}
