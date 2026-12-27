import { useEffect, useState } from "react";
import { tr } from "../i18n";
import { api, navigate, type Deployment, type GitHubStatus, type Project } from "../api";
import { Card, ErrorNote, Icon, usePolling } from "../components/ui";

export function GitSection({
  project,
  onLinked,
  onChanged,
  onError,
}: {
  project: Project;
  onLinked: (d: Deployment) => void;
  onChanged: (msg: string) => void;
  onError: (msg: string | null) => void;
}) {
  const [status, setStatus] = useState<GitHubStatus | null>(null);
  const [repo, setRepo] = useState("");
  const [branch, setBranch] = useState("");
  const [autoDeploy, setAutoDeploy] = useState(true);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api
      .githubStatus()
      .then(setStatus)
      .catch((e) => onError(e instanceof Error ? e.message : String(e)));
  }, [onError]);
  const repos = (status?.installations ?? []).flatMap((i) => i.repositories.map((r) => ({ ...r, account: i.account })));

  async function run(fn: () => Promise<void>, done?: string) {
    setBusy(true);
    onError(null);
    try {
      await fn();
      if (done) onChanged(done);
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  if (!project.repo) {
    return (
      <Card
        title={tr("Git repository")}
        description={tr("Link a repository to deploy from it and to redeploy automatically on every push.")}
      >
        {status && !status.configured && (
          <p className="muted">
            {tr("The GitHub App is not configured on this server yet. See")}{" "}
            <a
              className="link"
              href="/settings/github"
              onClick={(e) => {
                e.preventDefault();
                navigate("/settings/github");
              }}
            >
              {tr("GitHub settings")}
            </a>{" "}
            {tr("for the five-minute setup, or deploy a public repository with")}{" "}
            <strong>{tr("Deploy → Git repository")}</strong>.
          </p>
        )}
        {status?.configured && (
          <form
            className="inline-form"
            onSubmit={(e) => {
              e.preventDefault();
              if (!repo) return;
              run(async () => {
                const r = await api.linkRepo(project.name, repo.replace("https://github.com/", ""), branch, autoDeploy);
                if ("id" in r) onLinked(r);
                else onError(r.error || tr("The repository was linked but the deployment did not start."));
              });
            }}
          >
            <select
              className="mono"
              value={repo}
              onChange={(e) => {
                setRepo(e.target.value);
                setBranch(
                  repos.find((r) => "https://github.com/" + r.fullName === e.target.value)?.defaultBranch ?? "",
                );
              }}
              required
            >
              <option value="">{tr("Choose a repository")}</option>
              {repos.map((r) => (
                <option key={r.fullName} value={"https://github.com/" + r.fullName}>
                  {r.fullName}
                  {r.private ? ` · ${tr("private")}` : ""}
                </option>
              ))}
            </select>
            <input
              className="mono"
              value={branch}
              onChange={(e) => setBranch(e.target.value)}
              placeholder={tr("branch (default)")}
            />
            <label className="check">
              <input type="checkbox" checked={autoDeploy} onChange={(e) => setAutoDeploy(e.target.checked)} />{" "}
              {tr("Deploy on push")}
            </label>
            <button className="btn btn-primary" disabled={busy || !repo}>
              {tr("Link & deploy")}
            </button>
          </form>
        )}
      </Card>
    );
  }

  return (
    <Card
      title={tr("Git repository")}
      description={
        project.autoDeploy
          ? tr("Every push to the tracked branch redeploys this project.")
          : tr("Automatic deployment is off. Deploy manually when needed.")
      }
      actions={
        <>
          <button
            className="btn btn-ghost btn-sm"
            disabled={busy}
            onClick={() =>
              run(
                async () => {
                  await api.linkRepo(
                    project.name,
                    project.repo ?? "",
                    project.branch ?? "",
                    !project.autoDeploy,
                    false,
                  );
                },
                project.autoDeploy ? tr("Deploy on push disabled.") : tr("Deploy on push enabled."),
              )
            }
          >
            {project.autoDeploy ? tr("Disable deploy on push") : tr("Enable deploy on push")}
          </button>
          <button
            className="btn btn-primary btn-sm"
            disabled={busy}
            onClick={() =>
              run(async () => {
                const d = await api.deployRepo(
                  project.name,
                  `https://github.com/${project.repo}`,
                  project.branch ?? "",
                );
                onLinked(d);
              })
            }
          >
            <Icon.rocket size={13} /> {tr("Deploy now")}
          </button>
        </>
      }
    >
      <div className="kv-list">
        <div>
          <span>{tr("Repository")}</span>
          <span>
            <Icon.github size={14} className="muted" />{" "}
            <a className="link mono" href={`https://github.com/${project.repo}`} target="_blank" rel="noreferrer">
              {project.repo}
            </a>
          </span>
        </div>
        <div>
          <span>{tr("Branch")}</span>
          <span className="mono">{project.branch || tr("default branch")}</span>
        </div>
        <div>
          <span>{tr("Deploy on push")}</span>
          <span>
            <span className={`badge badge-${project.autoDeploy ? "running" : "empty"} badge-sm`}>
              {project.autoDeploy ? tr("enabled") : tr("disabled")}
            </span>
          </span>
        </div>
      </div>
      <div className="inline-form">
        <button
          className="btn btn-ghost"
          disabled={busy}
          onClick={() =>
            run(async () => {
              await api.unlinkRepo(project.name);
            }, tr("Repository unlinked. Pushes no longer deploy."))
          }
        >
          <Icon.trash size={14} /> {tr("Unlink repository")}
        </button>
      </div>
    </Card>
  );
}

export function AccessSettings({
  project,
  siteAdmin,
  onChanged,
  onError,
}: {
  project: Project;
  siteAdmin: boolean;
  onChanged: (msg: string) => void;
  onError: (msg: string | null) => void;
}) {
  const members = usePolling(() => api.members(project.name), [project.name], 10000);
  const team = usePolling(() => (siteAdmin ? api.users() : Promise.resolve([])), [], 15000);
  const [email, setEmail] = useState("");
  const [role, setRole] = useState("member");
  const [busy, setBusy] = useState(false);
  const memberEmails = new Set((members.data ?? []).map((m) => m.email));
  const candidates = (team.data ?? []).filter((u) => !memberEmails.has(u.email));

  async function run(fn: () => Promise<unknown>, done: string) {
    setBusy(true);
    onError(null);
    try {
      await fn();
      onChanged(done);
      members.reload();
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card
      title={tr("Access")}
      description={tr(
        "Only these people and site administrators can see this project. Administrators can also change settings, members and delete it.",
      )}
    >
      <ErrorNote error={members.error || team.error} />
      <table className="kv-table">
        <tbody>
          {(members.data ?? []).map((m) => (
            <tr key={m.email}>
              <td className="strong">{m.email}</td>
              <td>
                <select
                  className="select-sm"
                  value={m.role}
                  disabled={busy}
                  onChange={(e) =>
                    run(
                      () => api.updateMember(project.name, m.email, e.target.value),
                      tr("Updated the role for {email} to {role}.", {
                        email: m.email,
                        role: tr(e.target.value === "admin" ? "admin" : "member"),
                      }),
                    )
                  }
                >
                  <option value="member">{tr("member")}</option>
                  <option value="admin">{tr("admin")}</option>
                </select>
              </td>
              <td className="right">
                <button
                  className="btn btn-ghost btn-sm"
                  disabled={busy}
                  onClick={() =>
                    run(
                      () => api.removeMember(project.name, m.email),
                      tr("Removed {email} from the project.", { email: m.email }),
                    )
                  }
                >
                  <Icon.trash size={13} /> {tr("Remove")}
                </button>
              </td>
            </tr>
          ))}
          {members.data && members.data.length === 0 && (
            <tr>
              <td colSpan={3} className="muted">
                {tr("Only site administrators can see this project until you add members.")}
              </td>
            </tr>
          )}
        </tbody>
      </table>
      <form
        className="inline-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (!email) return;
          run(
            async () => {
              await api.addMember(project.name, email, role);
              setEmail("");
            },
            tr("Added {email}.", { email }),
          );
        }}
      >
        {siteAdmin ? (
          <select value={email} onChange={(e) => setEmail(e.target.value)} required>
            <option value="">{tr("Add a team member…")}</option>
            {candidates.map((u) => (
              <option key={u.email} value={u.email}>
                {u.email}
              </option>
            ))}
          </select>
        ) : (
          <input
            required
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder={tr("Email address")}
          />
        )}
        <select className="select-sm" value={role} onChange={(e) => setRole(e.target.value)}>
          <option value="member">{tr("member")}</option>
          <option value="admin">{tr("admin")}</option>
        </select>
        <button className="btn btn-primary" disabled={busy || !email}>
          {tr("Add")}
        </button>
      </form>
      <p className="muted" style={{ marginTop: 10 }}>
        {tr("Team members are invited on the")}{" "}
        <a
          className="link"
          href="/settings/team"
          onClick={(e) => {
            e.preventDefault();
            navigate("/settings/team");
          }}
        >
          {tr("Team page")}
        </a>
        .
      </p>
    </Card>
  );
}

export function DeleteForm({
  project,
  onDeleted,
  onError,
}: {
  project: Project;
  onDeleted: () => void;
  onError: (msg: string | null) => void;
}) {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  return (
    <form
      className="inline-form"
      onSubmit={async (e) => {
        e.preventDefault();
        if (text !== project.name) return;
        setBusy(true);
        onError(null);
        try {
          await api.deleteProject(project.name);
          onDeleted();
        } catch (err) {
          onError(err instanceof Error ? err.message : String(err));
        } finally {
          setBusy(false);
        }
      }}
    >
      <input
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder={tr("Type {name} to confirm", { name: project.name })}
      />
      <button className="btn btn-danger" disabled={busy || text !== project.name}>
        <Icon.trash size={14} /> {tr("Delete")}
      </button>
    </form>
  );
}
