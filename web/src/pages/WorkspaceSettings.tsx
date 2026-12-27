import { useState } from "react";
import { ChevronRight, BarChart3, UsersRound, Blocks } from "lucide-react";
import { type AuthStatus, type Project } from "../api";
import { tr } from "../i18n";
import { workspaceName } from "../components/AppShell";
import { Card, ErrorNote, Preferences } from "../components/ui";
import { AccessSettings } from "./ProjectActions";
import { Team, GitHubLoginSettings, Tokens, DeviceAuthorize } from "./Account";
import { GitHubSettings } from "./GitHubSettings";

type Props = {
  page: "team" | "account" | "device" | "github" | "tokens" | "usage" | "workspace";
  user: AuthStatus["user"];
  projects: Project[];
  personal: boolean;
};

export function WorkspaceSettings({ page, user, projects, personal }: Props) {
  return (
    <div className="settings-page stack">
      <a className="back-page" href="/">
        {tr("← Back to projects")}
      </a>
      {page === "team" && user && (
        <>
          {user.admin ? <Team me={user.email} /> : <h1>{tr("Members")}</h1>}
          <ProjectAccess projects={projects} siteAdmin={user.admin} />
        </>
      )}
      {page === "account" && (
        <>
          <h1>{tr("Personal settings")}</h1>
          <Card title={tr("Account")}>
            <p>{user?.email ?? tr("Token")}</p>
            {user && (
              <a className="link" href="/settings/tokens">
                {tr("Personal access tokens")} →
              </a>
            )}
          </Card>
          <Card title={tr("Language and appearance")}>
            <Preferences />
          </Card>
        </>
      )}
      {page === "github" && (
        <>
          <GitHubSettings />
          {user?.admin && <GitHubLoginSettings />}
        </>
      )}
      {page === "device" && user && <DeviceAuthorize email={user.email} />}
      {page === "tokens" && user && <Tokens email={user.email} />}
      {page === "usage" && (
        <>
          <h1>{tr("Workspace usage")}</h1>
          <Card title={workspaceName(personal)}>
            <div className="kv-list">
              <div>
                <span>{tr("Projects")}</span>
                {projects.length}
              </div>
              <div>
                <span>{tr("running")}</span>
                {projects.filter((p) => p.status === "running").length}
              </div>
              <div>
                <span>{tr("Database")}</span>
                {projects.filter((p) => p.hasDatabase).length}
              </div>
            </div>
          </Card>
          <Usage projects={projects} />
        </>
      )}
      {page === "workspace" && (
        <>
          <h1>{tr("Workspace settings")}</h1>
          <Card
            title={workspaceName(personal)}
            description={tr("Project access follows membership and server administrator permissions.")}
          >
            {user && (
              <a className="setting-link" href="/settings/team">
                <UsersRound size={17} />
                <span className="fill">{tr("Members")}</span>
                <ChevronRight size={16} />
              </a>
            )}
            <a className="setting-link" href="/settings/github">
              <Blocks size={17} />
              <span className="fill">{tr("Integrations")}</span>
              <ChevronRight size={16} />
            </a>
            <a className="setting-link" href="/settings/usage">
              <BarChart3 size={17} />
              <span className="fill">{tr("Workspace usage")}</span>
              <ChevronRight size={16} />
            </a>
          </Card>
        </>
      )}
    </div>
  );
}

function ProjectAccess({ projects, siteAdmin }: { projects: Project[]; siteAdmin: boolean }) {
  const editable = projects.filter((p) => p.role === "admin");
  const [selected, setSelected] = useState("");
  const project = editable.find((p) => p.name === selected) || editable[0];
  const [notice, setNotice] = useState("");
  const [error, setError] = useState<string | null>(null);
  if (!project) return <p className="muted">{tr("No projects to manage in this workspace.")}</p>;
  return (
    <>
      <label className="field">
        {tr("Project access")}
        <select
          value={project.name}
          onChange={(e) => {
            setSelected(e.target.value);
            setNotice("");
            setError(null);
          }}
        >
          {editable.map((p) => (
            <option key={p.id} value={p.name}>
              {p.name}
            </option>
          ))}
        </select>
      </label>
      {notice && <p role="status">{notice}</p>}
      <ErrorNote error={error} />
      <AccessSettings
        key={project.id}
        siteAdmin={siteAdmin}
        project={project}
        onChanged={setNotice}
        onError={setError}
      />
    </>
  );
}

export function Usage({ projects }: { projects: Project[] }) {
  const totals = { deployments: 0, succeeded: 0, failed: 0, seconds: 0 };
  for (const { usage } of projects) {
    totals.deployments += usage.deployments;
    totals.succeeded += usage.succeeded;
    totals.failed += usage.failed;
    totals.seconds += usage.seconds;
  }
  return (
    <Card title={tr("Last 30 days")}>
      <div className="kv-list">
        <div>
          <span>{tr("Deployments")}</span>
          {totals.deployments}
        </div>
        <div>
          <span>{tr("Successful")}</span>
          {totals.succeeded}
        </div>
        <div>
          <span>{tr("failed")}</span>
          {totals.failed}
        </div>
        <div>
          <span>{tr("Total deployment time")}</span>
          {tr("{minutes}m {seconds}s", { minutes: Math.floor(totals.seconds / 60), seconds: totals.seconds % 60 })}
        </div>
      </div>
    </Card>
  );
}
