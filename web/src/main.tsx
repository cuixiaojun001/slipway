import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { api, clearToken, getToken, navigate, setToken } from "./api";
import { AppShell, Crumb, ErrorNote } from "./components/ui";
import { Dashboard } from "./pages/Dashboard";
import { ProjectPage } from "./pages/ProjectPage";
import { GitHubSettings } from "./pages/GitHubSettings";
import { AccountLogin, DeviceAuthorize, Setup, Team, Tokens, useAuth } from "./pages/Account";
import "./styles.css";

type Route =
  | { page: "home" }
  | { page: "github" }
  | { page: "tokens" }
  | { page: "team" }
  | { page: "device" }
  | { page: "login" }
  | { page: "project"; name: string; deployment?: string };

function parseRoute(): Route {
  const path = window.location.pathname.replace(/\/+$/, "");
  const match = path.match(/^\/p\/([^/]+)$/);
  if (match) {
    return { page: "project", name: decodeURIComponent(match[1]), deployment: new URLSearchParams(window.location.search).get("deployment") ?? undefined };
  }
  switch (path) {
    case "/settings/github": return { page: "github" };
    case "/settings/tokens": return { page: "tokens" };
    case "/settings/team": return { page: "team" };
    case "/device": return { page: "device" };
    case "/login": return { page: "login" };
  }
  return { page: "home" };
}

function App() {
  const [route, setRoute] = useState<Route>(parseRoute());
  const status = useAuth();
  const [authed, setAuthed] = useState(getToken() !== "");

  useEffect(() => {
    const update = () => setRoute(parseRoute());
    window.addEventListener("popstate", update);
    return () => window.removeEventListener("popstate", update);
  }, []);

  useEffect(() => {
    const unauthorized = () => setAuthed(false);
    window.addEventListener("slipway:unauthorized", unauthorized);
    return () => window.removeEventListener("slipway:unauthorized", unauthorized);
  }, []);

  if (!status) return null;

  if (status.login) {
    api.setAccountMode();
    if (status.needsSetup) return <Setup />;
    if (!status.user) return <AccountLogin status={status} />;
    const me = status.user;
    if (route.page === "device") return <DeviceAuthorize email={me.email} />;
    if (route.page === "tokens") return <Tokens email={me.email} />;
    if (route.page === "team") return me.admin ? <Team me={me.email} /> : <AppShell breadcrumb={<Crumb items={[{ label: "Team" }]} />}><ErrorNote error="Only administrators can manage accounts." /></AppShell>;
    if (route.page === "project") return <ProjectPage key={route.name + (route.deployment ?? "")} name={route.name} initialDeployment={route.deployment} />;
    if (route.page === "github") return <GitHubSettings />;
    return <Dashboard />;
  }

  // Token mode: the installation has no accounts configured.
  if (!authed) return <TokenLogin onDone={() => setAuthed(true)} />;
  if (route.page === "project") return <ProjectPage key={route.name + (route.deployment ?? "")} name={route.name} initialDeployment={route.deployment} />;
  if (route.page === "github") return <GitHubSettings />;
  return <Dashboard />;
}

function TokenLogin({ onDone }: { onDone: () => void }) {
  const [token, setLocal] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setToken(token);
    api.setTokenMode();
    try {
      const res = await fetch(`${import.meta.env.VITE_API_URL ?? ""}/projects`, { headers: { Authorization: `Bearer ${token}` } });
      if (!res.ok) throw new Error(res.status === 401 ? "That token was rejected." : `The server answered ${res.status}.`);
      onDone();
    } catch (err) {
      clearToken();
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="login">
      <div className="login-panel">
        <div className="brand login-brand"><span className="brand-mark" /><span>Slipway</span></div>
        <h1>Ship your AI-coded apps</h1>
        <p className="muted">Sign in with the token printed by the installer. Find it with <code>slipway status</code>.</p>
        <form className="card login-card" onSubmit={submit}>
          <label className="field"><span>Token</span><input autoFocus type="password" value={token} onChange={(e) => setLocal(e.target.value)} placeholder="Paste your token" /></label>
          {error && <div className="alert alert-error">{error}</div>}
          <button className="btn btn-primary btn-block" disabled={busy || token.length < 8}>{busy ? "Checking…" : "Continue"}</button>
        </form>
      </div>
      <div className="login-aside" />
    </div>
  );
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);

export { navigate };
