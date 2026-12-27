import { useEffect, useRef, useState, type FormEvent } from "react";
import {
  ArrowLeft, ArrowRight, Check, ChevronRight, Copy, ExternalLink, GitBranch, Link2, Rocket,
  Search, Terminal, Upload,
} from "lucide-react";
import { ApiError, api, navigate, type GitHubStatus, type Project } from "../api";
import { ErrorNote, Icon } from "../components/ui";
import { locale, tr } from "../i18n";
import { sources } from "../routes";
import "./new-project.css";

type Mode = keyof typeof sources;
type Source =
  | { mode: "github"; repo: string; branch: string }
  | { mode: "public"; url: string }
  | { mode: "zip"; file: File };

type NewProjectProps = { mode: Mode; personal: boolean; projects: Project[] };
const methods = {
  github: { Icon: Icon.github, title: "Import GitHub repository" },
  public: { Icon: Link2, title: sources.public },
  zip: { Icon: Upload, title: sources.zip },
  cli: { Icon: Terminal, title: sources.cli },
} as const;

export function ProjectSources({ except }: { except?: Mode }) {
  return Object.entries(methods).map(([key, { Icon, title }]) => key === except ? null : (
    <a key={key} href={`/new/${key}`} className="np-mode">
      <span><Icon size={17} /></span>
      <span>{tr(title)}</span>
      <ChevronRight size={15} />
    </a>
  ));
}

export function NewProject(props: NewProjectProps) {
  return <CreationWizard key={`${props.mode}-${props.personal}`} {...props} />;
}

function CreationWizard({ mode, personal, projects }: NewProjectProps) {
  const [source, setSource] = useState<Source | null>(null);
  const [created, setCreated] = useState<Project | null>(null);
  const [busy, setBusy] = useState(false);

  return (
    <div className="np-page">
      <a className="np-link" href="/"><ArrowLeft size={15} />{tr("All Projects")}</a>
      <h1>{tr("New project")}</h1>
      <div className="np-grid">
        <section className="card np-pane">
          <h2>{source ? tr("Configure project") : tr(methods[mode].title)}</h2>
          <div hidden={!!source}>
            {mode === "github" && <GitHubImport projects={projects} choose={setSource} />}
            {mode === "public" && <PublicImport choose={setSource} />}
            {mode === "zip" && <ArchiveUpload choose={setSource} />}
            {mode === "cli" && <CliInstructions personal={personal} />}
          </div>
          {source && <ConfigureProject source={source} personal={personal} projects={projects}
            created={created} onCreate={setCreated} busy={busy} setBusy={setBusy} />}
        </section>
        <aside className="card np-pane np-side">
          {source ? (
            <>
              <h2>{tr("Project source")}</h2>
              <div className="np-source">
                {source.mode === "zip" ? (
                  <>
                    <Upload size={17} />
                    <strong>{source.file.name}</strong>
                    <small>{fileSize(source.file.size)}</small>
                  </>
                ) : (
                  <a href={source.mode === "github" ? `https://github.com/${source.repo}` : source.url} target="_blank" rel="noreferrer">
                    {source.mode === "github" ? <Icon.github size={18} /> : <Link2 size={17} />}
                    <strong>{source.mode === "github" ? source.repo : source.url}</strong>
                    <ExternalLink size={13} />
                  </a>
                )}
              </div>
              <button type="button" className="np-link" disabled={busy} onClick={() => setSource(null)}>
                <ArrowLeft size={14} />{tr("Change source")}
              </button>
            </>
          ) : (
            <>
              <h2>{tr("Other ways to create")}</h2>
              <ProjectSources except={mode} />
            </>
          )}
        </aside>
      </div>
    </div>
  );
}

type Choose = { choose: (source: Source) => void };

function GitHubImport({ projects, choose }: Choose & { projects: Project[] }) {
  const [github, setGithub] = useState<GitHubStatus | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [refresh, setRefresh] = useState(0);
  const [query, setQuery] = useState("");

  useEffect(() => {
    let active = true;
    setError(null);
    api.githubStatus()
      .then(result => { if (active) setGithub(result); })
      .catch(err => { if (active) setError(err); });
    return () => { active = false; };
  }, [refresh]);

  if (error) return (
    <div className="np-blank">
      <ErrorNote error={error} />
      <button className="btn" onClick={() => setRefresh(t => t + 1)}>{tr("Refresh")}</button>
      <a href="/settings/github" className="np-link">{tr("Manage access")}</a>
    </div>
  );
  if (!github) return <div className="np-blank" role="status">{tr("Loading repositories…")}</div>;
  const repos = github.configured ? github.installations.flatMap(i => i.repositories) : [];
  if (!repos.length) return (
    <div className="np-blank np-connect">
      <Icon.github size={32} />
      <strong>{tr("No repositories available")}</strong>
      <p>{tr("Grant GitHub App access to your repositories, or use a public Git URL.")}</p>
      <a href="/settings/github" className="btn btn-primary">{tr("Configure access")}</a>
    </div>
  );

  const imported = new Map(projects.filter(p => p.repo).map(p => [p.repo!.toLowerCase(), p]));
  const rows = repos.filter(r => `${r.fullName} ${r.defaultBranch}`.toLowerCase().includes(query.trim().toLowerCase()))
    .map(repo => ({ ...repo, project: imported.get(repo.fullName.toLowerCase()) }))
    .sort((a, b) => Number(!!a.project) - Number(!!b.project));

  return (
    <>
      <div className="np-summary">
        <Icon.github size={18} />
        <strong className="cut">{github.installations.map(i => i.account).join(", ")}</strong>
        <a className="np-link" href="/settings/github">{tr("Manage access")}</a>
      </div>
      <label className="np-search">
        <Search size={16} />
        <input type="search" placeholder={tr("Search repositories…")} aria-label={tr("Search repositories…")}
          autoComplete="off" spellCheck={false} value={query} onChange={e => setQuery(e.target.value)} />
      </label>
      <div className="np-lines">
        {rows.length === 0 && (
          <div className="np-blank">
            <Search size={20} />
            <span>{tr("No matching repositories")}</span>
            <button className="btn btn-sm" onClick={() => setQuery("")}>{tr("Clear search")}</button>
          </div>
        )}
        {rows.map(({ fullName, private: isPrivate, defaultBranch, project }) => (
          <div className="np-line" key={fullName}>
            <div className="np-item">
              <strong title={fullName}>{fullName}</strong>
              <div className="np-meta">
                {isPrivate ? tr("private") : tr("public")}
                {defaultBranch && <><GitBranch size={12} /><span className="cut">{defaultBranch}</span></>}
              </div>
            </div>
            {project ? (
              <a className="np-done" href={`/p/${project.name}`} aria-label={tr("Open project {name}", { name: project.name })}>
                <Check size={14} />{tr("Imported")}
              </a>
            ) : (
              <button type="button" className="btn btn-sm np-import" aria-label={tr("Import {repo}", { repo: fullName })}
                onClick={() => choose({ mode: "github", repo: fullName, branch: defaultBranch })}>{tr("Import")}</button>
            )}
          </div>
        ))}
      </div>
    </>
  );
}

function PublicImport({ choose }: Choose) {
  const [url, setUrl] = useState("");
  const [invalid, setInvalid] = useState(false);
  function submit(e: FormEvent) {
    e.preventDefault();
    try {
      const parsed = new URL(url.trim());
      const path = parsed.pathname.replace(/\/+$/, "");
      if (!/^https?:\/\//i.test(url.trim()) || !path || parsed.username || parsed.password ||
        parsed.search || parsed.hash || (parsed.hostname === "github.com" && !/^\/[^/]+\/[^/]+$/.test(path))) {
        setInvalid(true);
        return;
      }
      choose({ mode: "public", url: parsed.href });
    } catch {
      setInvalid(true);
    }
  }
  return (
    <form onSubmit={submit} noValidate>
      <label className="np-field">
        {tr("Repository URL")}
        <input type="url" placeholder="https://github.com/owner/repo" autoComplete="off" spellCheck={false}
          value={url} aria-invalid={invalid} onChange={e => { setInvalid(false); setUrl(e.target.value); }} />
      </label>
      <p role={invalid ? "alert" : undefined}>{tr("Use a public HTTP or HTTPS clone URL without credentials.")}</p>
      <div className="np-commands">
        <button className="btn btn-primary" type="submit">{tr("Continue")}<ArrowRight size={15} /></button>
      </div>
    </form>
  );
}

const archiveSuffix = /\.(zip|tar\.gz|tgz)$/i;

function fileSize(bytes: number) {
  const mib = bytes >= 1024 * 1024;
  const size = new Intl.NumberFormat(locale(), { maximumFractionDigits: 1 }).format(
    mib ? bytes / (1024 * 1024) : Math.max(1, bytes / 1024)
  );
  return size + (mib ? " MiB" : " KiB");
}

function ArchiveUpload({ choose }: Choose) {
  const input = useRef<HTMLInputElement>(null);
  const [dragging, setDragging] = useState(false);
  const [invalid, setInvalid] = useState(false);
  function select(files: FileList | null) {
    if (!files?.length) return;
    const file = files[0];
    if (files.length !== 1 || !archiveSuffix.test(file.name) || !file.size || file.size >= 200 * 1024 * 1024) {
      setInvalid(true);
      return;
    }
    setInvalid(false);
    choose({ mode: "zip", file });
  }
  return (
    <>
      <input type="file" hidden ref={input} accept=".zip,.tar.gz,.tgz"
        onChange={e => { select(e.target.files); e.target.value = ""; }} />
      <button type="button" className={dragging ? "np-drop np-over" : "np-drop"}
        aria-label={tr("Select file")}
        onClick={() => input.current?.click()}
        onDragOver={e => { e.preventDefault(); setDragging(true); }}
        onDragLeave={() => setDragging(false)}
        onDrop={e => { e.preventDefault(); setDragging(false); select(e.dataTransfer.files); }}>
        <Upload size={27} />
        <strong>{tr("Drop your archive here")}</strong>
        <span>{tr("ZIP, TAR.GZ or TGZ under 200 MiB.")}</span>
        <span className="btn">{tr("Select file")}</span>
      </button>
      {invalid && <p role="alert">{tr("Choose a non-empty ZIP, TAR.GZ or TGZ file under 200 MiB.")}</p>}
    </>
  );
}

function CliInstructions({ personal }: { personal: boolean }) {
  const pre = useRef<HTMLPreElement>(null);
  const [result, setResult] = useState<"copied" | "selected" | null>(null);
  const commands = `slipway login ${import.meta.env.VITE_API_URL || window.location.origin}\nslipway deploy --workspace ${personal ? "personal" : "team"}`;
  async function copy() {
    try {
      await navigator.clipboard.writeText(commands);
      setResult("copied");
    } catch {
      if (!pre.current) return;
      const range = document.createRange();
      range.selectNodeContents(pre.current);
      const selection = window.getSelection();
      selection?.removeAllRanges();
      selection?.addRange(range);
      setResult("selected");
    }
  }
  return (
    <>
      <p>{tr("Install the Slipway CLI and run these commands in your project directory.")}</p>
      <pre ref={pre}>{commands}</pre>
      <div className="np-commands">
        <a className="np-link" href="https://github.com/cuixiaojun001/slipway/releases/latest" target="_blank" rel="noreferrer">
          {tr("CLI setup")}<ExternalLink size={13} />
        </a>
        <button className="btn btn-sm" onClick={copy}><Copy size={14} />{tr("Copy commands")}</button>
      </div>
      {result && <p role="status">{result === "copied" ? tr("Commands copied") : tr("Commands selected. Copy them with your keyboard.")}</p>}
    </>
  );
}

function suggestedName(source: Source, projects: Project[]) {
  const raw = source.mode === "zip" ? source.file.name.replace(archiveSuffix, "")
    : source.mode === "github" ? source.repo.split("/").pop()!
    : new URL(source.url).pathname.replace(/\/+$/, "").split("/").pop()!.replace(/\.git$/i, "");
  const base = raw.toLowerCase().replace(/[^a-z0-9-]+/g, "-").slice(0, 40).replace(/^-+|-+$/g, "") || "my-app";
  const taken = new Set(projects.map(p => p.name));
  let name = base;
  for (let i = 2; taken.has(name); i++) name = base.slice(0, 39 - String(i).length).replace(/-+$/, "") + "-" + i;
  return name;
}

function ConfigureProject({ source, personal, projects, created, onCreate, busy, setBusy }: {
  source: Source;
  personal: boolean;
  projects: Project[];
  created: Project | null;
  onCreate: (project: Project) => void;
  busy: boolean;
  setBusy: (busy: boolean) => void;
}) {
  const [name, setName] = useState(() => created?.name ?? suggestedName(source, projects));
  const [branch, setBranch] = useState(source.mode === "github" ? source.branch : "");
  const [autoDeploy, setAutoDeploy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const active = useRef(false);
  const sample = projects.find(p => p.host.startsWith(p.name + "."));
  const domain = sample?.host.slice(sample.name.length);

  useEffect(() => {
    active.current = true;
    return () => { active.current = false; };
  }, []);

  async function deploy(e: FormEvent) {
    e.preventDefault();
    if (busy) return;
    const target = name.trim();
    const ref = branch.trim();
    if (!/^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$/.test(target)) {
      setError(tr("Use 1–40 lowercase letters, digits or hyphens. Start and end with a letter or digit."));
      return;
    }
    if ((autoDeploy && !ref) ||
      (ref && /(^-|^@$|\.\.|@\{|[\s~^:?*\[\\]|(^|\/)\.|\/\/|\.lock(\/|$)|[./]$)/.test(ref))) {
      setError(tr("Enter a valid branch name such as main."));
      return;
    }
    setBusy(true);
    setError(null);
    let project = created;
    try {
      if (!project) {
        project = await api.createProject(target, personal);
        onCreate(project);
      }
      const result = source.mode === "zip" ? await api.deploy(target, source.file)
        : source.mode === "public" ? await api.deployRepo(target, source.url, ref)
        : await api.linkRepo(target, source.repo, ref, autoDeploy);
      // A failed initial build can return HTTP 201 for the saved GitHub link.
      if ("linked" in result) {
        setError(result.error || tr("The repository was linked but the deployment did not start."));
        return;
      }
      if (active.current) navigate(`/p/${target}/deployments/${result.id}`);
    } catch (err) {
      setError(!project && err instanceof ApiError && err.status === 409
        ? tr("This name is already in use. Choose a different one.") : err);
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={deploy} aria-busy={busy}>
      <label className="np-field">
        {tr("Project name")}
        <input autoFocus aria-label={tr("Project name")} value={name} maxLength={40} autoComplete="off" spellCheck={false}
          disabled={busy || !!created} onChange={e => { setName(e.target.value); setError(null); }} />
        {(created || domain) && <small className="mono">{created?.host ?? (name.trim() || "…") + domain}</small>}
      </label>
      {source.mode !== "zip" && (
        <label className="np-field">
          {tr("Production branch")}
          <input value={branch} placeholder={tr("Repository default")} autoComplete="off" spellCheck={false}
            disabled={busy} onChange={e => { setBranch(e.target.value); setError(null); }} />
        </label>
      )}
      <div className="spread np-build">{tr("Build preset")}<span>{tr("Auto-detect")}</span></div>
      {source.mode === "github" && (
        <label className="flex np-auto">
          <input type="checkbox" checked={autoDeploy} disabled={busy} onChange={e => setAutoDeploy(e.target.checked)} />
          {tr("Deploy on push")}
        </label>
      )}
      {!!error && <div role="alert"><ErrorNote error={error} /></div>}
      {created && !busy && (
        <p>{tr("Project created. Retry deployment or open the project.")}{" "}
          <a href={`/p/${created.name}`}>{tr("Open project")}</a>
        </p>
      )}
      <button className="btn btn-primary np-go" disabled={busy} type="submit">
        <Rocket size={15} />{busy ? tr("Deploying…") : created ? tr("Retry deployment") : tr("Deploy")}
      </button>
    </form>
  );
}
