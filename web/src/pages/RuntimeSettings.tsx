import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Copy, Pencil, Plus, Trash2, X } from "lucide-react";
import type { Project } from "../api";
import { errorText, tr } from "../i18n";
import { runtimeApi, type RuntimeConfig, type RuntimeSection, type RuntimeView, type SecretValues } from "../runtime";
import "./runtime.css";

export type { RuntimeSection } from "../runtime";

type Props = { project: Project; section: RuntimeSection; onChanged: (message: string) => void };
type Trait = "labels" | "annotations" | "startupProbe";
type Edit = {
  section: Exclude<RuntimeSection, "manifest">;
  name?: string;
  trait?: Trait;
  remove?: boolean;
};
const pages = {
  domains: ["Domains", "Manage the addresses used to reach this app.", "Add domain", "Edit domain"],
  runtime: ["Runtime settings", "Set the port, replica count and resources per replica.", "Edit", "Runtime settings"],
  config: ["Configuration files", "Mount files from a ConfigMap in your container.", "Add ConfigMap", "Edit ConfigMap"],
  secret: ["Secret files", "Mount a Secret as read-only files. Saved values are never displayed.", "Add Secret", "Edit Secret"],
  pvc: ["Persistent storage", "Mount a PVC to keep data across deployments.", "Add PVC", "Edit PVC"],
  traits: ["KubeVela traits", "Configure replicas, annotations, labels and startup checks.", "Add trait", "Edit trait"],
  manifest: ["Configuration manifest", "Preview the KubeVela Application for the next deployment. Secret values are omitted.", null, null],
} as const;
const limits = [
  ["port", "Port", 65535, " / TCP"],
  ["replicas", "Replicas", 100, ""],
  ["cpu", "CPU", 64000, "m"],
  ["memory", "Memory", 262144, " MiB"],
] as const;

export function RuntimeSettings(props: Props) {
  if (props.project.role !== "admin") return <p className="muted">{tr("Project administrators can manage runtime settings.")}</p>;
  return <RuntimePanel key={props.project.id + props.section} {...props} />;
}

function RuntimePanel({ project, section, onChanged }: Props) {
  const [state, setState] = useState<RuntimeView>();
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [editing, setEditing] = useState<Edit>();
  const pending = JSON.stringify(project.pendingRuntime);
  useEffect(() => {
    let active = true;
    setError("");
    runtimeApi.get(project.name)
      .then(data => {
        if (active) setState(previous => previous && previous.revision > data.revision ? previous : data);
      })
      .catch(e => { if (active) setError(e.message); });
    return () => { active = false; };
  }, [project.name, project.deployedAt, pending, reload]);

  if (error) return <div role="alert"><p className="error-text">{errorText(error)}</p>
    <button className="btn" onClick={() => setReload(reload + 1)}>{tr("Retry")}</button></div>;
  if (!state) return <p className="muted">{tr("Loading configuration…")}</p>;

  const { config: cfg, applied, detectedPort } = state;
  const [title, description, action] = pages[section];
  const copy = (label: string, value: string) => (
    <button className="rt-icon" title={tr("Copy")} aria-label={tr("Copy") + " " + label}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value);
          onChanged(tr("Copied"));
        } catch {
          onChanged(tr("Copy failed. Select and copy the text manually."));
        }
      }}><Copy size={15} /></button>
  );
  function row(name: string, info: string, edit?: Edit, extra?: ReactNode) {
    const label = edit?.trait ? name + " " + edit.name : name;
    return <div className="rt-row" key={label}>
      <div><strong>{name}</strong><div className="muted">{info}</div></div>
      <div className="rt-tools">
        {extra}
        {edit && <button className="rt-icon" aria-label={tr("Edit") + " " + label} title={tr("Edit")} onClick={() => setEditing(edit)}>
          <Pencil size={15} /></button>}
        {edit && edit.section !== "runtime" && <button className="rt-icon rt-remove" aria-label={tr("Remove") + " " + label}
          title={tr("Remove")} onClick={() => setEditing({ ...edit, remove: true })}><Trash2 size={15} /></button>}
      </div>
    </div>;
  }
  function body() {
    switch (section) {
      case "runtime":
        return <div className="rt-pairs">
          <span>{tr("Build preset")}</span><strong>{project.framework || tr("Automatic")}</strong>
          {limits.map(([key, label, , unit]) => {
            const format = (v: number) => v ? v + unit : key === "port" ?
              tr("Automatic") + (detectedPort ? " (" + detectedPort + ")" : "") : tr("Default");
            return <div className="rt-pair" key={key}>
              <span>{key === "cpu" ? "CPU" : tr(label)}</span>
              <strong>{cfg[key] !== applied[key] && <span className="muted">{format(applied[key])} → </span>}{format(cfg[key])}</strong>
            </div>;
          })}
        </div>;
      case "domains":
        return <>
          {row(project.host, tr("Default address"), undefined, copy(project.host, project.url))}
          {cfg.domains?.map(name => row(name, tr("Custom domain"), { section, name },
            copy(name, (project.tls ? "https://" : "http://") + name)))}
        </>;
      case "config":
        return cfg.configMaps?.length ? cfg.configMaps.map(({ name, path, data }) =>
          row(name, Object.keys(data).join(", ") + " → " + path, { section, name })) :
          <div className="rt-empty">{tr("No ConfigMaps mounted")}</div>;
      case "secret":
        return cfg.secrets?.length ? cfg.secrets.map(({ name, path, keys }) =>
          row(name, keys.join(", ") + " → " + path, { section, name })) :
          <div className="rt-empty">{tr("No Secrets mounted")}</div>;
      case "pvc":
        return cfg.claims?.length ? cfg.claims.map(v => row(v.name,
          (v.existing ? tr("Existing claim") + (v.singlePod ? " · ReadWriteOncePod" : "") : v.sizeGi + " GiB · " + v.mode) + " → " + v.path, { section, name: v.name })) :
          <div className="rt-empty">{tr("No volumes mounted")}</div>;
      case "traits":
        return <>
          {row("scaler", tr("Replicas") + " · " + cfg.replicas, { section: "runtime" })}
          {(["annotations", "labels"] as const).map(trait => Object.entries(cfg[trait] ?? {}).map(([name, value]) =>
            row(trait, name + " = " + value, { section, trait, name })))}
          {cfg.startupProbe && row("startup-probe", "GET " + cfg.startupProbe.path + " · " + cfg.startupProbe.periodSeconds +
            "s × " + cfg.startupProbe.failureThreshold, { section, name: "startup-probe", trait: "startupProbe" })}
        </>;
      case "manifest":
        return state?.manifest ? <pre className="rt-code" tabIndex={0}>{state.manifest}</pre> :
          <div className="rt-empty">{tr("Deploy once to preview the manifest with a real image.")}</div>;
    }
  }
  return <section className="rt-settings">
    <div className="rt-head"><h2>{tr(title)}</h2>
      {section !== "manifest" && action && <button className="btn btn-sm btn-primary" onClick={() => setEditing({ section })}>
        {section === "runtime" ? <Pencil size={14} /> : <Plus size={15} />}{tr(action)}
      </button>}
      {section === "manifest" && state.manifest && copy("YAML", state.manifest)}
    </div>
    <p className="muted">{tr(description)}</p>
    <div className="rt-sheet">{body()}</div>
    {editing && <RuntimeDialog edit={editing} view={state} project={project.name} close={() => setEditing(undefined)}
      saved={result => {
        setState(result);
        setEditing(undefined);
        onChanged(result.pending.length ? tr("Changes saved. Redeploy to apply them.") : tr("Configuration saved."));
      }} />}
  </section>;
}

// Use the revision from when the dialog opened, even when a deployment finishes in the background.
function RuntimeDialog({ edit, view, project, close, saved }: {
  edit: Edit; view: RuntimeView; project: string; close: () => void; saved: (view: RuntimeView) => void;
}) {
  const { section, name, remove } = edit;
  const [snapshot] = useState(view);
  const { config, applied } = snapshot;
  const cm = config.configMaps?.find(v => v.name === name);
  const secret = config.secrets?.find(v => v.name === name);
  const claim = config.claims?.find(v => v.name === name);
  const fixedClaim = applied.claims?.some(v => v.name === name);
  const [existing, setExisting] = useState(claim?.existing ?? false);
  const [mode, setMode] = useState(claim?.mode || "ReadWriteOnce");
  const [trait, setTrait] = useState<Trait>(edit.trait ?? "annotations");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const nextId = useRef(0);
  const [files, setFiles] = useState(() => {
    const entries = cm ? Object.keys(cm.data) : secret?.keys ?? [""];
    return entries.map(key => ({ key, id: nextId.current++ }));
  });

  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    el.querySelector<HTMLElement>("input:not([readonly]), select:not([disabled])")?.focus();
    return () => el.close();
  }, []);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const data = new FormData(event.currentTarget);
    const text = (key: string) => String(data.get(key) ?? "").trim();
    const value = (key: string) => String(data.get(key) ?? "");
    const draft = structuredClone(config);
    const mount = { name: text("name"), path: text("path") };
    let values: SecretValues | undefined;
    switch (section) {
      case "runtime":
        for (const [key] of limits) draft[key] = Number(text(key));
        break;
      case "domains":
        draft.domains = (draft.domains ?? []).filter(host => host !== name);
        if (!remove) draft.domains.push(text("domain"));
        break;
      case "config":
      case "secret": {
        const keys = files.map(f => text("key-" + f.id));
        if (!remove && new Set(keys).size !== keys.length) {
          setError(tr("File names must be unique."));
          return;
        }
        if (section === "config") {
          draft.configMaps = (draft.configMaps ?? []).filter(v => v.name !== name);
          if (!remove) draft.configMaps.push({ ...mount,
            data: Object.fromEntries(files.map((f, i) => [keys[i], value("content-" + f.id)])) });
        } else {
          draft.secrets = (draft.secrets ?? []).filter(v => v.name !== name);
          if (!remove) {
            draft.secrets.push({ ...mount, keys });
            const entries = files.map((f, i) => [keys[i], value("content-" + f.id)]).filter(([, content]) => content !== "");
            values = { [mount.name]: Object.fromEntries(entries) };
          }
        }
        break;
      }
      case "pvc":
        draft.claims = (draft.claims ?? []).filter(v => v.name !== name);
        if (!remove) draft.claims.push({ ...mount, existing,
          ...(!existing && { sizeGi: Number(text("size")), storageClass: text("storageClass"), mode: text("mode") }) });
        break;
      case "traits":
        if (trait === "startupProbe") {
          if (remove) delete draft.startupProbe;
          else draft.startupProbe = { path: text("path"), periodSeconds: Number(text("period")), failureThreshold: Number(text("failures")) };
        } else {
          const labels = { ...draft[trait] };
          if (name) delete labels[name];
          if (!remove && Object.hasOwn(labels, text("key"))) {
            setError(tr("This key already exists."));
            return;
          }
          draft[trait] = remove ? labels : { ...labels, [text("key")]: value("value") };
        }
        break;
    }
    setBusy(true);
    setError("");
    try {
      saved(await runtimeApi.save(project, snapshot.revision, draft, values));
    } catch (e) {
      setError(errorText((e as Error).message));
      setBusy(false);
    }
  }

  const title = remove ? tr("Remove {name}?", { name: name! }) :
    tr(pages[section][name || section === "runtime" ? 3 : 2]);
  return <dialog className="rt-dialog" ref={dialog} aria-labelledby="rt-dialog-title"
    onCancel={e => { e.preventDefault(); if (!busy) close(); }}
    onClick={e => { if (!busy && e.target === dialog.current) close(); }}>
    <form onSubmit={submit} autoComplete="off">
      <div className="rt-head">
        <h2 id="rt-dialog-title">{title}</h2>
        <button type="button" className="rt-icon" aria-label={tr("Close")} disabled={busy} onClick={close}><X size={17} /></button>
      </div>
      <fieldset className="rt-fields" disabled={busy}>
        {!remove && section === "runtime" && <>
          <div className="rt-grid">{limits.map(([key, label, max]) => (
            <label key={key}>{key === "cpu" ? "CPU (m)" : key === "memory" ? tr("Memory") + " (MiB)" : tr(label)}
              <input type="number" min={1} max={max} required={key === "replicas"} name={key} defaultValue={config[key] || ""}
                placeholder={key === "port" ? String(snapshot.detectedPort || tr("Automatic")) : tr("Default")} />
            </label>
          ))}</div>
          <small>{tr("Leave the port, CPU or memory blank to use the defaults.")}</small>
        </>}
        {!remove && section === "domains" && <label>{tr("Domain name")}
          <input required name="domain" maxLength={249} placeholder="api.example.com" defaultValue={name} />
          <small>{tr("Enter a hostname without a scheme or path. Point its DNS record at this server.")}</small>
        </label>}
        {!remove && section === "pvc" && <label>{tr("Volume source")}
          <select value={existing ? "existing" : "new"} disabled={fixedClaim}
            onChange={event => setExisting(event.target.value === "existing")}>
            <option value="new">{tr("New claim")}</option><option value="existing">{tr("Existing claim")}</option>
          </select>
          {existing && <small>{tr("The claim must exist in this project's namespace.")}</small>}
        </label>}
        {!remove && ["config", "secret", "pvc"].includes(section) && <div className="rt-grid">
          <label>{tr("Name")}<input name="name" required readOnly={!!name} maxLength={53} pattern="[a-z0-9][a-z0-9\-]*"
            defaultValue={name} placeholder={section === "pvc" ? "data" : section === "config" ? "app-config" : "credentials"} /></label>
          <label>{tr("Mount directory")}<input required name="path" defaultValue={(cm ?? secret ?? claim)?.path} maxLength={512}
            placeholder={section === "pvc" ? "/data" : section === "config" ? "/etc/app" : "/run/secrets"} /></label>
        </div>}
        {!remove && section === "pvc" && !existing && <>
          <div className="rt-grid">
            <label>{tr("Size (GiB)")}<input name="size" type="number" min={1} max={1024} defaultValue={claim?.sizeGi ?? 1} required readOnly={fixedClaim} /></label>
            <label>{tr("Access mode")}<select name="mode" value={mode} onChange={e => setMode(e.target.value)}>
              {(fixedClaim && claim?.mode ? [claim.mode] : ["ReadWriteOnce", "ReadWriteMany", "ReadOnlyMany", "ReadWriteOncePod"])
                .map(mode => <option key={mode}>{mode}</option>)}
            </select></label>
          </div>
          <label>{tr("Storage class")}<input name="storageClass" defaultValue={claim?.storageClass} placeholder={tr("Default")} readOnly={fixedClaim} /></label>
        </>}
        {!remove && section === "pvc" && (existing ? claim?.singlePod : mode === "ReadWriteOncePod") &&
          <small>{tr("ReadWriteOncePod requires one replica. Redeploying briefly interrupts service while the volume moves to the new pod.")}</small>}
        {!remove && (section === "config" || section === "secret") && <>
          {section === "config" && <small>{tr("Use a Secret for sensitive values. ConfigMap files are visible in the manifest.")}</small>}
          {files.map(file => <div className="rt-file" key={file.id}>
            <div className="rt-head">
              <label>{section === "config" ? tr("File name") : tr("Secret key")}
                <input name={"key-" + file.id} defaultValue={file.key} readOnly={!!secret && !!file.key} maxLength={253}
                  required placeholder={section === "config" ? "app.yaml" : "API_KEY"} />
              </label>
              {files.length > 1 && <button type="button" title={tr("Remove")} className="rt-icon rt-remove"
                aria-label={tr("Remove") + " " + file.key} onClick={() => setFiles(files.filter(f => f.id !== file.id))}><Trash2 size={15} /></button>}
            </div>
            {section === "config" ?
              <label>{tr("File contents")}<textarea rows={4} name={"content-" + file.id} defaultValue={cm?.data[file.key]} spellCheck={false} /></label> :
              <label>{tr("Secret value")}<input type="password" autoComplete="new-password" name={"content-" + file.id}
                placeholder={file.key ? tr("Leave blank to keep the current value") : ""} required={!file.key} /></label>}
          </div>)}
          <button type="button" className="btn btn-sm" onClick={() => setFiles([...files, { key: "", id: nextId.current++ }])}>
            <Plus size={14} />{section === "config" ? tr("Add file") : tr("Add key")}</button>
        </>}
        {!remove && section === "traits" && <>
          <label>{tr("Trait type")}
            <select value={trait} disabled={!!edit.trait} onChange={event => setTrait(event.target.value as Trait)}>
              <option value="annotations">{tr("Annotation")} · annotations</option>
              <option value="labels">{tr("Label")} · labels</option>
              {(!config.startupProbe || edit.trait === "startupProbe") && <option value="startupProbe">{tr("Startup probe")} · startup-probe</option>}
            </select>
          </label>
          {trait === "startupProbe" ? <>
            <label>{tr("HTTP path")}<input name="path" required maxLength={256} defaultValue={config.startupProbe?.path ?? "/health"} /></label>
            <div className="rt-grid">
              <label>{tr("Interval (seconds)")}<input required type="number" name="period" min={1} max={300} defaultValue={config.startupProbe?.periodSeconds ?? 5} /></label>
              <label>{tr("Failure threshold")}<input required type="number" name="failures" min={1} max={100} defaultValue={config.startupProbe?.failureThreshold ?? 12} /></label>
            </div>
          </> : <>
            <label>{tr("Key")}<input name="key" required defaultValue={name} placeholder="team" />
              <small>{tr("Use an unprefixed key or the user.slipway.io/ prefix.")}</small></label>
            <label>{tr("Value")}<input name="value" defaultValue={name ? config[trait]?.[name] : ""} maxLength={trait === "labels" ? 63 : 1024} /></label>
          </>}
        </>}
        <small>{remove && section === "pvc" ? tr("Remove this mount on the next deployment. The volume and its data will be kept.") :
          tr("The change takes effect on the next deployment.")}</small>
      </fieldset>
      <div className="rt-footer">
        {error && <p className="error-text" role="alert">{error}</p>}
        <div className="rt-tools">
          <button type="button" className="btn" disabled={busy} onClick={close}>{tr("Cancel")}</button>
          <button type="submit" className={remove ? "btn btn-danger" : "btn btn-primary"} disabled={busy}>
            {remove ? tr("Remove") : tr("Save")}</button>
        </div>
      </div>
    </form>
  </dialog>;
}
