import { StrictMode, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import { tr, errorText, useLanguage } from "./i18n";
import { api, clearToken, getToken, navigate, setToken, type AuthStatus } from "./api";
import { ErrorNote, LoginLayout, usePolling } from "./components/ui";
import { AppShell } from "./components/AppShell";
import { Dashboard } from "./pages/Dashboard";
import { NewProject } from "./pages/NewProject";
import { ProjectPage } from "./pages/ProjectPage";
import { WorkspaceSettings } from "./pages/WorkspaceSettings";
import { AccountLogin, Setup, useAuth } from "./pages/Account";
import { parseRoute } from "./routes";

function App() {
  const language = useLanguage();
  useEffect(() => {
    document.documentElement.lang = language;
  }, [language]);
  const status = useAuth();
  const [authed, setAuthed] = useState(getToken() !== "");

  useEffect(() => {
    const unauthorized = () => {
      if (status?.login && status.user) location.assign("/login");
      else setAuthed(false);
    };
    window.addEventListener("slipway:unauthorized", unauthorized);
    return () => window.removeEventListener("slipway:unauthorized", unauthorized);
  }, [status]);

  if (!status) return null;
  if (status.login) {
    if (status.needsSetup) return <Setup />;
    if (!status.user) return <AccountLogin status={status} />;
  } else if (!authed) {
    return <TokenLogin onDone={() => setAuthed(true)} />;
  }
  return <Console user={status.user} />;
}

function Console({ user }: { user: AuthStatus["user"] }) {
  const [route, setRoute] = useState(() => parseRoute());
  const projectName = route.page === "project" ? route.name : "";
  const all = usePolling(api.projects, [projectName], 8000);
  const projects = all.data ?? [];
  const workspaceKey = "slipway.workspace." + (user?.email ?? "");
  const [chosen, setChosen] = useState(() => {
    try {
      return !!user && localStorage.getItem(workspaceKey) === "personal";
    } catch {
      return false;
    }
  });
  const current = projects.find((p) => p.name === projectName);
  const personal = current?.personal ?? chosen;
  const visible = projects.filter((p) => !!p.personal === personal);

  useEffect(() => {
    const update = () => setRoute(parseRoute());
    window.addEventListener("popstate", update);
    return () => window.removeEventListener("popstate", update);
  }, []);
  useEffect(() => {
    if (current) setChosen(current.personal);
  }, [current?.personal]);
  useEffect(() => {
    try {
      localStorage.setItem(workspaceKey, chosen ? "personal" : "team");
    } catch {
      /* Preferences stay in memory. */
    }
  }, [workspaceKey, chosen]);

  return (
    <AppShell
      route={route}
      user={user}
      projects={visible}
      personal={personal}
      changeWorkspace={(value) => {
        setChosen(value);
        navigate("/");
      }}
    >
      <ErrorNote error={all.error} />
      {route.page === "project" ? (
        <ProjectPage key={route.name} route={route} />
      ) : !all.data && !all.error ? (
        <p role="status" className="muted">
          {tr("Loading…")}
        </p>
      ) : route.page === "projects" ? (
        all.data && <Dashboard key={String(personal)} projects={visible} />
      ) : route.page === "new" ? (
        <NewProject mode={route.mode} personal={personal} projects={projects} />
      ) : (
        <WorkspaceSettings key={route.page} page={route.page} user={user} projects={visible} personal={personal} />
      )}
    </AppShell>
  );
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
      const res = await fetch(`${import.meta.env.VITE_API_URL ?? ""}/projects`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      if (!res.ok)
        throw new Error(
          res.status === 401
            ? tr("That token was rejected.")
            : tr("The server answered {status}.", { status: res.status }),
        );
      onDone();
    } catch (err) {
      clearToken();
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <LoginLayout title={tr("Log in to Slipway")}>
      <p className="muted">{tr("Use the automation token configured for this server.")}</p>
      <form onSubmit={submit}>
        <label className="field">
          {tr("Token")}
          <input
            autoFocus
            type="password"
            value={token}
            onChange={(e) => setLocal(e.target.value)}
            placeholder={tr("Paste your token")}
          />
        </label>
        {error && (
          <div role="alert" className="alert alert-error">
            {errorText(error)}
          </div>
        )}
        <button className="btn btn-primary" disabled={busy || token.length < 8}>
          {busy ? tr("Checking…") : tr("Continue")}
        </button>
      </form>
    </LoginLayout>
  );
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);

export { navigate };
