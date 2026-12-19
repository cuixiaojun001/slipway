import { useEffect, useState } from "react";
import { api, navigate, relativeTime, type AuthStatus } from "../api";
import { AppShell, Crumb, ErrorNote, Icon, usePolling } from "../components/ui";

export function AccountLogin({ status }: { status: AuthStatus }) {
  const error = new URLSearchParams(window.location.search).get("error");
  return (
    <div className="login">
      <div className="login-panel">
        <div className="brand login-brand"><span className="brand-mark" /><span>Slipway</span></div>
        <h1>Ship your AI-coded apps</h1>
        <p className="muted">Sign in with your Slipway account.</p>
        <div className="card login-card">
          {error && <div className="alert alert-error"><Icon.alert size={16} /><span>Sign-in failed: {error.replace(/\+/g, " ")}</span></div>}
          {status.githubLogin && (
            <>
              <a className="btn btn-primary btn-block" href="/auth/login?connector=github"><Icon.github size={14} /> Continue with GitHub</a>
              <div className="divider"><span>or</span></div>
            </>
          )}
          <a className={`btn ${status.githubLogin ? "" : "btn-primary"} btn-block`} href={status.githubLogin ? "/auth/login?connector=local" : "/auth/login"}><Icon.key size={14} /> Sign in with email</a>
        </div>
      </div>
      <div className="login-aside">
        <div className="login-features">
          <div><Icon.rocket size={18} /><div><strong>Deploy anything</strong><span className="muted">Next.js, Vite, FastAPI, Go, PHP, Rust, plain HTML or your own Dockerfile</span></div></div>
          <div><Icon.database size={18} /><div><strong>One-click Postgres</strong><span className="muted">DATABASE_URL injected on the next deploy</span></div></div>
          <div><Icon.github size={18} /><div><strong>Built for AI agents</strong><span className="muted">Ship from Claude Code or Cursor with slipway mcp</span></div></div>
        </div>
      </div>
    </div>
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
    <div className="login">
      <div className="login-panel">
        <div className="brand login-brand"><span className="brand-mark" /><span>Slipway</span></div>
        <h1>Create the first account</h1>
        <p className="muted">This Slipway installation has no accounts yet. The first account is an administrator and can invite the rest of the team.</p>
        <form className="card login-card" onSubmit={submit}>
          <label className="field"><span>Email</span><input autoFocus type="email" value={email} onChange={(e) => setEmail(e.target.value)} required /></label>
          <label className="field"><span>Password <span className="muted">(at least 8 characters)</span></span><input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={8} /></label>
          {error && <div className="alert alert-error"><Icon.alert size={16} /><span>{error}</span></div>}
          <button className="btn btn-primary btn-block" disabled={busy}>{busy ? "Creating…" : "Create administrator account"}</button>
        </form>
      </div>
      <div className="login-aside" />
    </div>
  );
}

export function DeviceAuthorize({ email }: { email: string }) {
  const [code, setCode] = useState("");
  const [state, setState] = useState<"idle" | "busy" | "done" | "error">("idle");
  const [error, setError] = useState("");
  const preset = new URLSearchParams(window.location.search).get("code") ?? "";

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
    <AppShell breadcrumb={<Crumb items={[{ label: "CLI sign-in" }]} />}>
      <div className="section-head"><div><h1>Sign in from the command line</h1><p className="muted">Enter the code shown by <code>slipway login</code> to let that CLI act as {email}.</p></div></div>
      {state === "done" ? (
        <div className="card empty small"><span className="status-icon ok"><svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5"><path d="M5 12l5 5L19 7" /></svg></span><h2>Approved</h2><p className="muted">You can close this window and return to the terminal.</p></div>
      ) : (
        <div className="card">
          <div className="card-body">
            <form className="inline-form" onSubmit={(e) => { e.preventDefault(); approve(code); }}>
              <input className="mono" value={code} onChange={(e) => setCode(e.target.value)} placeholder="XXXX-XXXX" autoFocus defaultValue={preset} />
              <button className="btn btn-primary" disabled={state === "busy" || code.replace(/\s/g, "").length < 8}>{state === "busy" ? "Approving…" : "Approve"}</button>
            </form>
            {state === "error" && <div className="alert alert-error"><Icon.alert size={16} /><span>{error}</span></div>}
          </div>
        </div>
      )}
    </AppShell>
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
    <AppShell breadcrumb={<Crumb items={[{ label: "Personal access tokens" }]} />}>
      <div className="section-head"><div><h1>Personal access tokens</h1><p className="muted">Tokens let scripts and MCP clients call Slipway as {email}. People sign in with <code>slipway login</code> instead.</p></div></div>
      <ErrorNote error={tokens.error || error} />
      {created && (
        <div className="card">
          <div className="card-body">
            <h3>Copy your token now</h3>
            <p className="muted">It is shown only once.</p>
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
                  <td className="muted">created {relativeTime(t.createdAt)}{t.lastUsedAt ? ` · last used ${relativeTime(t.lastUsedAt)}` : " · never used"}</td>
                  <td className="right"><button className="btn btn-ghost btn-sm" onClick={async () => { await api.deleteToken(t.id); tokens.reload(); }}><Icon.trash size={13} /> Revoke</button></td>
                </tr>
              ))}
              {tokens.data && tokens.data.length === 0 && <tr><td colSpan={3} className="muted">No tokens yet.</td></tr>}
            </tbody>
          </table>
          <form className="inline-form" onSubmit={create}>
            <input value={name} onChange={(e) => setName(e.target.value)} placeholder="Token name, e.g. laptop-mcp" required />
            <button className="btn btn-primary">Create token</button>
          </form>
        </div>
      </div>
    </AppShell>
  );
}

export function Team({ me }: { me: string }) {
  const users = usePolling(() => api.users(), [], 10000);
  const github = usePolling(() => api.githubSource(), [], 30000);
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
      setNotice(`Invited ${email.trim()}. Share the password with them privately; they sign in on the dashboard.`);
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
    <AppShell breadcrumb={<Crumb items={[{ label: "Team" }]} />}>
      <div className="section-head"><div><h1>Team</h1><p className="muted">Everyone on the team can see every project. Administrators manage accounts.</p></div></div>
      {notice && <div className="alert alert-info">{notice}</div>}
      <ErrorNote error={users.error || error} />
      <div className="card">
        <div className="card-body">
          <table className="kv-table">
            <tbody>
              {(users.data ?? []).map((u) => (
                <tr key={u.email}>
                  <td><span className="strong">{u.email}</span>{u.email === me && <span className="badge badge-empty badge-sm" style={{ marginLeft: 8 }}>you</span>}</td>
                  <td>
                    <select className="select-sm" value={u.role} disabled={u.email === me} onChange={(e) => run(() => api.updateUserRole(u.email, e.target.value), `${u.email} is now ${e.target.value === "admin" ? "an administrator" : "a member"}.`)}>
                      <option value="member">member</option>
                      <option value="admin">admin</option>
                    </select>
                  </td>
                  <td className="right muted">joined {relativeTime(u.createdAt)}</td>
                  <td className="right"><button className="btn btn-ghost btn-sm" disabled={u.email === me} onClick={() => run(() => api.deleteUser(u.email), `Removed ${u.email}.`)}><Icon.trash size={13} /> Remove</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
      <GitHubSignIn source={github.data ?? undefined} onChanged={() => github.reload()} />
      <div className="card section">
        <div className="card-head"><div><h3>Invite a member</h3><p className="muted">They sign in to the dashboard with this email and password. Share the password privately.</p></div></div>
        <div className="card-body">
          <form className="inline-form" onSubmit={invite}>
            <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="teammate@example.com" required />
            <input value={password} onChange={(e) => setPassword(e.target.value)} placeholder="temporary password" required minLength={8} />
            <select className="select-sm" value={role} onChange={(e) => setRole(e.target.value)}><option value="member">member</option><option value="admin">admin</option></select>
            <button className="btn btn-primary">Invite</button>
          </form>
        </div>
      </div>
    </AppShell>
  );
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
      setNotice("GitHub sign-in saved. Dex restarts; the login page offers GitHub within a few seconds.");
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
          <h3>GitHub sign-in</h3>
          <p className="muted">
            {source.configured
              ? `Configured${source.org ? ` for the ${source.org} organization` : " for any GitHub account"} (client ${source.clientId}). Members sign in with GitHub; new sign-ups join as members.`
              : "Let people sign in with their GitHub account instead of a password."}
          </p>
        </div>
        {source.configured && <button className="btn btn-ghost btn-sm" onClick={async () => { await api.removeGitHubSource(); onChanged(); }}><Icon.trash size={13} /> Remove</button>}
      </div>
      <div className="card-body">
        <ol className="steps">
          <li>Create an OAuth App at <a className="link" href="https://github.com/settings/developers" target="_blank" rel="noreferrer">github.com/settings/developers</a> with authorization callback URL <span className="mono">{source.redirectUri || "<dex address>/callback"}</span>.</li>
          <li>Paste its Client ID and Client Secret below. Set an organization to restrict sign-in to its members.</li>
        </ol>
        {notice && <div className="alert alert-info">{notice}</div>}
        {error && <div className="alert alert-error"><Icon.alert size={16} /><span>{error}</span></div>}
        <form className="inline-form" onSubmit={save}>
          <input className="mono" value={clientId} onChange={(e) => setClientId(e.target.value)} placeholder="Client ID" required />
          <input className="mono" type="password" value={secret} onChange={(e) => setSecret(e.target.value)} placeholder="Client secret" required />
          <input value={org} onChange={(e) => setOrg(e.target.value)} placeholder="GitHub organization (optional)" />
          <button className="btn btn-primary" disabled={busy}>{busy ? "Saving…" : "Save"}</button>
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
