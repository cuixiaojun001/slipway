import { useState } from "react";
import { Eye, EyeOff, LockKeyhole, Pencil, Plus, Trash2 } from "lucide-react";
import { api, type Project, type EnvVar } from "../api";
import { tr } from "../i18n";
import { Dialog } from "../components/Dialog";
import { ErrorNote, usePolling } from "../components/ui";

type Edit = { action: "create" } | { action: "edit" | "delete"; row: EnvVar };

export function Environment({ project, onChanged }: { project: Project; onChanged: (msg: string) => void }) {
  const data = usePolling(() => api.env(project.name), [project.name], 15000);
  const [edit, setEdit] = useState<Edit | null>(null);
  const admin = project.role === "admin";
  return (
    <section className="env-section">
      <div className="spread">
        <h2>{tr("Environment Variables")}</h2>
        {admin && (
          <button
            className="btn btn-primary btn-sm"
            disabled={!data.data}
            onClick={() => setEdit({ action: "create" })}
          >
            <Plus size={15} />
            {tr("Add variable")}
          </button>
        )}
      </div>
      <p className="muted">{tr("Values your app reads at runtime. Redeploy to apply changes.")}</p>
      <ErrorNote error={data.error} />
      <div className="env-list">
        {data.data?.length === 0 && <p className="muted">{tr("No environment variables yet.")}</p>}
        {data.data?.map((row) => (
          <EnvRow
            row={row}
            key={row.key}
            admin={admin}
            changed={project.pendingEnv?.includes(row.key) ?? false}
            onEdit={setEdit}
          />
        ))}
      </div>
      {edit && (
        <EnvEditor
          edit={edit}
          rows={data.data || []}
          name={project.name}
          close={() => setEdit(null)}
          saved={() => {
            setEdit(null);
            data.reload();
            onChanged(tr("Environment changes saved."));
          }}
        />
      )}
    </section>
  );
}

function EnvRow({
  row,
  changed,
  admin,
  onEdit,
}: {
  row: EnvVar;
  changed: boolean;
  admin: boolean;
  onEdit: (edit: Edit) => void;
}) {
  const [visible, show] = useState(false);
  const managed = row.source === "service";
  const label = (action: "Show {key}" | "Hide {key}" | "Edit {key}" | "Remove {key}") => tr(action, { key: row.key });
  return (
    <div className="env-row">
      <div className="env-key">
        {row.key}
        {changed && <i aria-label={tr("Pending changes")} />}
      </div>
      <div className="env-value">
        {managed ? (
          <span className="flex">
            <LockKeyhole size={13} />
            {tr("Managed by the database")}
          </span>
        ) : visible ? (
          row.value || tr("Empty value")
        ) : (
          "••••••••••"
        )}
      </div>
      {admin && !managed && (
        <div className="env-tools">
          <button
            className="icon-button"
            aria-pressed={visible}
            title={label(visible ? "Hide {key}" : "Show {key}")}
            aria-label={label(visible ? "Hide {key}" : "Show {key}")}
            onClick={() => show(!visible)}
          >
            {visible ? <EyeOff size={16} /> : <Eye size={16} />}
          </button>
          <button
            className="icon-button"
            title={label("Edit {key}")}
            aria-label={label("Edit {key}")}
            onClick={() => onEdit({ action: "edit", row })}
          >
            <Pencil size={15} />
          </button>
          <button
            className="icon-button"
            title={label("Remove {key}")}
            aria-label={label("Remove {key}")}
            onClick={() => onEdit({ action: "delete", row })}
          >
            <Trash2 size={15} />
          </button>
        </div>
      )}
    </div>
  );
}

function EnvEditor({
  name,
  rows,
  edit,
  close,
  saved,
}: {
  name: string;
  rows: EnvVar[];
  edit: Edit;
  close: () => void;
  saved: () => void;
}) {
  const original = edit.action === "create" ? undefined : edit.row;
  const [key, setKey] = useState(original?.key || "");
  const [value, setValue] = useState(original?.value ?? "");
  const [visible, setVisible] = useState(!original);
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const deleting = edit.action === "delete";
  async function save() {
    if (busy) return;
    const target = key.trim();
    if (!/^[A-Za-z_][A-Za-z_0-9]*$/.test(target))
      return setError(tr("Start with a letter or underscore. Use only letters, digits and underscores."));
    if (original?.key !== target && rows.some((row) => row.key === target))
      return setError(tr("Variable already exists."));
    setBusy(true);
    setError(null);
    try {
      if (edit.action === "delete") await api.deleteEnv(name, edit.row.key);
      else if (original) await api.editEnv(name, original.key, target, value);
      else await api.setEnv(name, target, value);
      saved();
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      title={deleting ? tr("Remove variable") : original ? tr("Edit variable") : tr("Add variable")}
      busy={busy}
      onClose={close}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        {deleting ? (
          <p>{tr("Remove {key} from {name} on the next deployment?", { key, name })}</p>
        ) : (
          <>
            <label className="field">
              {tr("Variable name")}
              <input
                autoComplete="off"
                spellCheck="false"
                value={key}
                placeholder="API_URL"
                onChange={(e) => setKey(e.target.value)}
                required
              />
            </label>
            <label className="field">
              {tr("Value")}
              {visible || CSS.supports("-webkit-text-security", "disc") ? (
                <textarea
                  className={visible ? "" : "masked-value"}
                  autoComplete="off"
                  spellCheck="false"
                  rows={4}
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                />
              ) : (
                <input
                  type="password"
                  autoComplete="new-password"
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                />
              )}
            </label>
            <label className="check">
              <input type="checkbox" checked={visible} onChange={(e) => setVisible(e.target.checked)} />
              {tr("Show value")}
            </label>
          </>
        )}
        <ErrorNote error={error} />
        <div className="modal-actions">
          <button type="button" className="btn" disabled={busy} onClick={close}>
            {tr("Cancel")}
          </button>
          <button className={deleting ? "btn btn-danger" : "btn btn-primary"} disabled={busy}>
            {deleting ? tr("Remove") : tr("Save")}
          </button>
        </div>
      </form>
    </Dialog>
  );
}
