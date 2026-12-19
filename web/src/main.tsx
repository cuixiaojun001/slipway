import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { clearToken, getToken, navigate, setToken } from "./api";
import { Icon } from "./components/ui";
import { Dashboard } from "./pages/Dashboard";
import { ProjectPage } from "./pages/ProjectPage";
import { GitHubSettings } from "./pages/GitHubSettings";
import "./styles.css";

type Route = { page: "home" } | { page: "github" } | { page: "project"; name: string; deployment?: string };

function parseRoute(): Route {
  const match = window.location.pathname.match(/^\/p\/([^/]+)\/?$/);
  if (match) {
    return { page: "project", name: decodeURIComponent(match[1]), deployment: new URLSearchParams(window.location.search).get("deployment") ?? undefined };
  }
  if (window.location.pathname.replace(/\/+$/, "") === "/settings/github") return { page: "github" };
  return { page: "home" };
}

function Login({ onDone }: { onDone: () => void }) {
  const [token, setLocal] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setToken(token);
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
          <label className="field">
            <span>Token</span>
            <input autoFocus type="password" value={token} onChange={(e) => setLocal(e.target.value)} placeholder="Paste your token" />
          </label>
          {error && <div className="alert alert-error">{error}</div>}
          <button className="btn btn-primary btn-block" disabled={busy || token.length < 8}>{busy ? "Checking…" : "Continue"}</button>
        </form>
      </div>
      <div className="login-aside">
        <div className="login-features">
          <div><Icon.rocket size={18} /><div><strong>Deploy anything</strong><span className="muted">Next.js, Vite, FastAPI, plain HTML or your own Dockerfile</span></div></div>
          <div><Icon.database size={18} /><div><strong>One-click Postgres</strong><span className="muted">DATABASE_URL injected on the next deploy</span></div></div>
          <div><Icon.github size={18} /><div><strong>Built for AI agents</strong><span className="muted">Ship from Claude Code or Cursor with slipway mcp</span></div></div>
        </div>
      </div>
    </div>
  );
}

function App() {
  const [route, setRoute] = useState<Route>(parseRoute());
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

  if (!authed) return <Login onDone={() => setAuthed(true)} />;

  if (route.page === "github") return <GitHubSettings />;
  if (route.page === "project") return <ProjectPage key={route.name + (route.deployment ?? "")} name={route.name} initialDeployment={route.deployment} />;
  return <Dashboard />;
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);

export { navigate };
