import { useEffect, useState } from "react";
import { tr, errorText } from "../i18n";
import { api, navigate, relativeTime, type AuthStatus } from "../api";
import { ErrorNote, Icon, LoginLayout, usePolling } from "../components/ui";

export function AccountLogin({ status }: { status: AuthStatus }) {
  const error = new URLSearchParams(window.location.search).get("error");
  return (
    <LoginLayout title={tr("Log in to Slipway")}>
      {error && <div role="alert" className="alert alert-error"><Icon.alert size={16} /><span>{tr("Login failed")} · {errorText(error)}</span></div>}
      <a className="btn btn-primary" href={status.githubLogin ? "/auth/login?connector=local" : "/auth/login"}>
        <Icon.mail size={17} /> {tr("Continue with Email")}
      </a>
      {status.githubLogin && (
        <>
          <hr />
          <a className="btn" href="/auth/login?connector=github"><Icon.github size={20} /> {tr("Continue with GitHub")}</a>
        </>
      )}
      <p className="login-help">{tr("Need an account? Ask your admin.")}</p>
    </LoginLayout>
  );
}

export function Setup() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await api.setup(email, password);
      window.location.href = "/auth/login";
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setBusy(false);
    }
  }

  return (
    <LoginLayout title={tr("Create your account")}>
      <p className="muted">{tr("The first account administers this server and can invite teammates.")}</p>
      <form onSubmit={submit}>
        <label className="field">{tr("Email address")}<input autoFocus type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} required /></label>
        <label className="field">{tr("Password (at least 8 characters)")}<input type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={8} /></label>
        {error && <div role="alert" className="alert alert-error">{errorText(error)}</div>}
        <button className="btn btn-primary" disabled={busy}>{busy ? tr("Preparing login…") : tr("Create administrator account")}</button>
      </form>
    </LoginLayout>
  );
}

export function DeviceAuthorize({ email }: { email: string }) {
  const [code, setCode] = useState(() => new URLSearchParams(window.location.search).get("code") ?? "");
  const [state, setState] = useState<"idle" | "busy" | "done" | "error">("idle");
  const [error, setError] = useState("");

  async function approve(value: string) {
    setState("busy");
    setError("");
    try {
      await api.deviceAuthorize(value);
      setState("done");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setState("error");
    }
  }

  return (
    <>
      <div className="section-head"><div><h1>{tr("Sign in from the command line")}</h1><p className="muted">{tr("Enter the code shown by slipway login to authorize the CLI as {email}.", { email })}</p></div></div>
      {state === "done" ? (
        <div className="card empty small"><span className="status-icon ok"><svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5"><path d="M5 12l5 5L19 7" /></svg></span><h2>{tr("Approved")}</h2><p className="muted">{tr("You can close this window and return to the terminal.")}</p></div>
      ) : (
        <div className="card">
          <div className="card-body">
            <form className="inline-form" onSubmit={(e) => { e.preventDefault(); approve(code); }}>
              <input className="mono" value={code} onChange={(e) => setCode(e.target.value)} placeholder="XXXX-XXXX" autoFocus />
              <button className="btn btn-primary" disabled={state === "busy" || code.replace(/\s/g, "").length < 8}>{state === "busy" ? tr("Approving…") : tr("Approve")}</button>
            </form>
            {state === "error" && <div className="alert alert-error"><Icon.alert size={16} /><span>{errorText(error)}</span></div>}
          </div>
        </div>
      )}
    </>
  );
}

export function Tokens({ email }: { email: string }) {
  const tokens = usePolling(() => api.tokens(), [], 10000);
  const [name, setName] = useState("");
  const [created, setCreated] = useState("");
  const [error, setError] = useState<string | null>(null);

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setError(null);
    try {
      const out = await api.createToken(name.trim());
      setCreated(out.token);
      setName("");
      tokens.reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  return (
    <>
      <div className="section-head"><div><h1>{tr("Personal access tokens")}</h1><p className="muted">{tr("Scripts and MCP clients can use a token to act as {email}. To sign in from a terminal, run slipway login.", { email })}</p></div></div>
      <ErrorNote error={tokens.error || error} />
      {created && (
        <div className="card">
          <div className="card-body">
            <h3>{tr("Copy your token now")}</h3>
            <p className="muted">{tr("It is shown only once.")}</p>
            <pre className="code">{created}</pre>
          </div>
        </div>
      )}
      <div className="card">
        <div className="card-body">
          <table className="kv-table">
            <tbody>
              {(tokens.data ?? []).map((t) => (
                <tr key={t.id}>
                  <td className="strong">{t.name}</td>
                  <td className="muted">{tr("Created {time}", { time: relativeTime(t.createdAt) })} · {t.lastUsedAt ? tr("Last used {time}", { time: relativeTime(t.lastUsedAt) }) : tr("Never used")}</td>
                  <td className="right"><button className="btn btn-ghost btn-sm" onClick={async () => { await api.deleteToken(t.id); tokens.reload(); }}><Icon.trash size={13} /> {tr("Revoke")}</button></td>
                </tr>
              ))}
              {tokens.data && tokens.data.length === 0 && <tr><td colSpan={3} className="muted">{tr("No tokens yet.")}</td></tr>}
            </tbody>
          </table>
          <form className="inline-form" onSubmit={create}>
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder={tr("Token name, e.g. laptop-mcp")} required />
            <button className="btn btn-primary">{tr("Create token")}</button>
          </form>
        </div>
      </div>
    </>
  );
}

export function Team({ me }: { me: string }) {
  const users = usePolling(() => api.users(), [], 10000);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState("member");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  async function invite(e: React.FormEvent) {
    e.preventDefault();
    setError(null);
    setNotice(null);
    try {
      await api.createUser(email.trim(), password, role);
      setNotice(tr("Invited {email}. Share the password privately.", { email: email.trim() }));
      setEmail("");
      setPassword("");
      users.reload();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  async function run(fn: () => Promise<unknown>, done: string) {
    setError(null);
    try { await fn(); setNotice(done); users.reload(); } catch (err) { setError(err instanceof Error ? err.message : String(err)); }
  }

  return (
    <>
      <div className="section-head"><div><h1>{tr("Team")}</h1><p className="muted">{tr("Administrators manage accounts. Project access is assigned separately.")}</p></div></div>
      {notice && <div className="alert alert-info">{notice}</div>}
      <ErrorNote error={users.error || error} />
      <div className="card">
        <div className="card-body">
          <table className="kv-table">
            <tbody>
              {(users.data ?? []).map((u) => (
                <tr key={u.email}>
                  <td><span className="strong">{u.email}</span>{u.email === me && <span className="badge badge-empty badge-sm" style={{ marginLeft: 8 }}>{tr("you")}</span>}</td>
                  <td>
                    <select className="select-sm" value={u.role} disabled={u.email === me} onChange={(e) => run(() => api.updateUserRole(u.email, e.target.value), tr("Updated the role for {email} to {role}.", { email: u.email, role: tr(e.target.value === "admin" ? "admin" : "member") }))}>
                      <option value="member">{tr("member")}</option>
                      <option value="admin">{tr("admin")}</option>
                    </select>
                  </td>
                  <td className="right muted">{tr("Joined {time}", { time: relativeTime(u.createdAt) })}</td>
                  <td className="right"><button className="btn btn-ghost btn-sm" disabled={u.email === me} onClick={() => run(() => api.deleteUser(u.email), tr("Removed {email}.", { email: u.email }))}><Icon.trash size={13} /> {tr("Remove")}</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
      <div className="card section">
        <div className="card-head"><div><h3>{tr("Invite a member")}</h3><p className="muted">{tr("They sign in to the dashboard with this email and password. Share the password privately.")}</p></div></div>
        <div className="card-body">
          <form className="inline-form" onSubmit={invite}>
            <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="teammate@example.com" required />
            <input type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} placeholder={tr("temporary password")} required minLength={8} />
            <select className="select-sm" value={role} onChange={(e) => setRole(e.target.value)}><option value="member">{tr("member")}</option><option value="admin">{tr("admin")}</option></select>
            <button className="btn btn-primary">{tr("Invite")}</button>
          </form>
        </div>
      </div>
    </>
  );
}

export function GitHubLoginSettings() {
  const github = usePolling(() => api.githubSource(), [], 30000);
  return <><ErrorNote error={github.error} /><GitHubSignIn source={github.data ?? undefined} onChanged={github.reload} /></>;
}

function GitHubSignIn({ source, onChanged }: { source?: import("../api").GitHubSource; onChanged: () => void }) {
  const [clientId, setClientId] = useState("");
  const [secret, setSecret] = useState("");
  const [org, setOrg] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  if (!source?.available) return null;

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await api.setGitHubSource(clientId.trim(), secret.trim(), org.trim());
      setNotice(tr("GitHub sign-in saved. It will be available once Dex restarts."));
      setSecret("");
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="card section">
      <div className="card-head">
        <div>
          <h3>{tr("GitHub sign-in")}</h3>
          <p className="muted">
            {source.configured
              ? source.org
                ? tr("Open to members of {org} (client {client}). New accounts join as members.", { org: source.org, client: source.clientId })
                : tr("Open to any GitHub account (client {client}). New accounts join as members.", { client: source.clientId })
              : tr("Let people sign in with their GitHub account instead of a password.")}
          </p>
        </div>
        {source.configured && <button className="btn btn-ghost btn-sm" onClick={async () => { await api.removeGitHubSource(); onChanged(); }}><Icon.trash size={13} /> {tr("Remove")}</button>}
      </div>
      <div className="card-body">
        <ol className="steps">
          <li>{tr("Create an OAuth App at")} <a className="link" href="https://github.com/settings/developers" target="_blank" rel="noreferrer">github.com/settings/developers</a> {tr("with authorization callback URL")} <span className="mono">{source.redirectUri || "<dex address>/callback"}</span>.</li>
          <li>{tr("Paste its Client ID and Client Secret below. Set an organization to restrict sign-in to its members.")}</li>
        </ol>
        {notice && <div className="alert alert-info">{notice}</div>}
        {error && <div className="alert alert-error"><Icon.alert size={16} /><span>{errorText(error)}</span></div>}
        <form className="inline-form" onSubmit={save}>
          <input className="mono" value={clientId} onChange={(e) => setClientId(e.target.value)} placeholder="Client ID" required />
          <input className="mono" type="password" value={secret} onChange={(e) => setSecret(e.target.value)} placeholder="Client secret" required />
          <input value={org} onChange={(e) => setOrg(e.target.value)} placeholder={tr("GitHub organization (optional)")} />
          <button className="btn btn-primary" disabled={busy}>{busy ? tr("Saving…") : tr("Save")}</button>
        </form>
      </div>
    </div>
  );
}

export function useAuth() {
  const [status, setStatus] = useState<AuthStatus | null>(null);
  useEffect(() => { api.authStatus().then(setStatus).catch(() => setStatus({ login: false, needsSetup: false, githubLogin: false, user: null })); }, []);
  return status;
}

export { navigate };
