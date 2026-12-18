import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { ApiError, clearToken, getToken, navigate, setToken } from "./api";
import { Dashboard } from "./pages/Dashboard";
import { ProjectPage } from "./pages/ProjectPage";
import "./styles.css";

type Route = { page: "home" } | { page: "project"; name: string; deployment?: string };

function parseRoute(): Route {
  const path = window.location.pathname;
  const params = new URLSearchParams(window.location.search);
  const match = path.match(/^\/p\/([^/]+)\/?$/);
  if (match) return { page: "project", name: decodeURIComponent(match[1]), deployment: params.get("deployment") ?? undefined };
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
      const res = await fetch(`${import.meta.env.VITE_API_URL ?? ""}/projects`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      if (!res.ok) throw new Error(res.status === 401 ? "That token was rejected." : `Server answered ${res.status}`);
      onDone();
    } catch (err) {
      clearToken();
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="login-wrap">
      <form className="card login-card" onSubmit={submit}>
        <div className="brand brand-lg">
          <span className="brand-mark" /> Slipway
        </div>
        <p className="muted">Sign in with the token printed by the installer, or run:</p>
        <pre className="code">slipway status</pre>
        <label className="field">
          <span>Token</span>
          <input autoFocus type="password" value={token} onChange={(e) => setLocal(e.target.value)} placeholder="48 hex characters" />
        </label>
        {error && <div className="alert alert-error">{error}</div>}
        <button className="btn btn-primary btn-block" disabled={busy || token.length < 8}>
          {busy ? "Checking…" : "Continue"}
        </button>
      </form>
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

  if (route.page === "project") {
    return (
      <ProjectPage
        name={route.name}
        initialDeployment={route.deployment}
        onError={(err) => {
          if (err instanceof ApiError && err.status === 401) setAuthed(false);
        }}
      />
    );
  }
  return <Dashboard />;
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
