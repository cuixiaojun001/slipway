import { GitBranch, Layers, ArrowUpRight } from "lucide-react";
import { type Project } from "../api";
import { tr } from "../i18n";
import { Icon } from "./ui";

export function ProjectIcon({ project, size = 32 }: { project: Project; size?: number }) {
  const color = ["#5448c6", "#037d68", "#b04c23", "#254e94"][(project.id - 1) % 4];
  return (
    <span
      className="project-symbol"
      style={{ width: size, height: size, borderRadius: size * 0.26, background: color }}
    >
      <Layers size={Math.round(size * 0.68)} strokeWidth={2.2} aria-hidden />
    </span>
  );
}

export function repoIdentity(project: Pick<Project, "repo" | "gitUrl">) {
  const source = project.repo ? "https://github.com/" + project.repo : project.gitUrl;
  if (!source) return null;
  try {
    const url = new URL(source);
    if (!["https:", "http:"].includes(url.protocol) || url.username || url.password) return null;
    const path = url.pathname.replace(/\/+$/, "").replace(/\.git$/i, "");
    if (path.split("/").length < 3) return null;
    return { href: url.origin + path, name: path.slice(1), github: /^(www\.)?github\.com$/.test(url.hostname) };
  } catch {
    return null;
  }
}

export function RepoLink({
  project,
  mode = "icon",
}: {
  project: Pick<Project, "repo" | "gitUrl">;
  mode?: "icon" | "badge" | "menu";
}) {
  const repo = repoIdentity(project);
  if (!repo) return null;
  const label = tr("Open {repo} in a new tab", { repo: repo.name });
  const Glyph = repo.github ? Icon.github : GitBranch;
  return (
    <a
      className={`repo-link repo-${mode}${mode === "icon" ? " btn" : ""}`}
      target="_blank"
      rel="noopener noreferrer"
      href={repo.href}
      title={label}
      aria-label={label}
    >
      <Glyph size={mode === "icon" ? 19 : 15} />
      {mode !== "icon" && <span className="cut">{repo.name}</span>}
      {mode === "menu" && <ArrowUpRight size={15} />}
    </a>
  );
}
