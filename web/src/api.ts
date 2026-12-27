import { locale, tr } from "./i18n";

const TOKEN_KEY = "slipway.token";

export function getToken(): string {
  return localStorage.getItem(TOKEN_KEY) ?? "";
}
export function setToken(token: string) {
  localStorage.setItem(TOKEN_KEY, token);
}
export function clearToken() {
  localStorage.removeItem(TOKEN_KEY);
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

const API_BASE = import.meta.env.VITE_API_URL ?? "";

export type AuthStatus = { login: boolean; needsSetup: boolean; githubLogin: boolean; user: { email: string; admin: boolean } | null };
export type GitHubSource = { configured: boolean; clientId: string; org: string; redirectUri: string; available: boolean };

let authMode: "unknown" | "account" | "token" = "unknown";

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (authMode === "token") headers["Authorization"] = `Bearer ${getToken()}`;
  let payload: BodyInit | undefined;
  if (body instanceof FormData) {
    payload = body;
  } else if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    payload = JSON.stringify(body);
  }
  const res = await fetch(API_BASE + path, { method, headers, body: payload, credentials: "same-origin" });
  if (res.status === 401) {
    if (authMode === "token") clearToken();
    window.dispatchEvent(new Event("slipway:unauthorized"));
  }
  if (!res.ok) {
    let message = `${res.status} ${res.statusText}`;
    try {
      const data = await res.json();
      if (data?.error) message = data.error;
    } catch {
      /* not json */
    }
    throw new ApiError(res.status, message);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export type Project = {
  id: number;
  name: string;
  host: string;
  url: string;
  status: Status;
  tls: boolean;
  hasDatabase: boolean;
  personal: boolean;
  usage: { deployments: number; succeeded: number; failed: number; seconds: number };
  gitUrl?: string;
  pendingEnv?: string[];
  pendingRuntime?: string[];
  createdAt: string;
  framework?: string;
  deployedAt?: string;
  repo?: string;
  branch?: string;
  autoDeploy: boolean;
  role: "admin" | "member" | "";
};

export type GitHubStatus = {
  configured: boolean;
  appName?: string;
  publicUrl?: string;
  installUrl?: string;
  webhookUrl?: string;
  installations: { id: number; account: string; repositories: { fullName: string; private: boolean; defaultBranch: string }[] }[];
};

export type Deployment = {
  id: number;
  projectId: number;
  projectName?: string;
  status: Status;
  source: string;
  gitUrl?: string;
  image?: string;
  framework: string;
  error?: string;
  createdAt: string;
  finishedAt?: string;
  logsUrl: string;
};

export type Status = "empty" | "building" | "deploying" | "running" | "failed";

export type EnvVar = { key: string; source: string; value?: string };

export const api = {
  probe: () => request<Project[]>("GET", "/projects"),
  authStatus: async () => {
    const status = await request<AuthStatus>("GET", "/auth/status");
    authMode = status.login ? "account" : "token";
    return status;
  },
  setTokenMode: () => { authMode = "token"; },
  setAccountMode: () => { authMode = "account"; },
  logout: () => request<void>("POST", "/auth/logout"),
  setup: (email: string, password: string) => request<{ email: string }>("POST", "/auth/setup", { email, password }),
  deviceAuthorize: (userCode: string) => request<void>("POST", "/auth/device/authorize", { userCode }),

  tokens: () => request<{ id: number; name: string; createdAt: string; lastUsedAt: string }[]>("GET", "/tokens"),
  createToken: (name: string) => request<{ id: number; name: string; token: string }>("POST", "/tokens", { name }),
  deleteToken: (id: number) => request<void>("DELETE", `/tokens/${id}`),

  githubSource: () => request<GitHubSource>("GET", "/auth/sources/github"),
  setGitHubSource: (clientId: string, clientSecret: string, org: string) =>
    request<GitHubSource>("PUT", "/auth/sources/github", { clientId, clientSecret, org }),
  removeGitHubSource: () => request<void>("DELETE", "/auth/sources/github"),

  members: (name: string) => request<{ email: string; role: string; createdAt: string }[]>("GET", `/projects/${name}/members`),
  addMember: (name: string, email: string, role: string) => request<{ email: string; role: string }>("POST", `/projects/${name}/members`, { email, role }),
  updateMember: (name: string, email: string, role: string) => request<void>("PATCH", `/projects/${name}/members/${encodeURIComponent(email)}`, { role }),
  removeMember: (name: string, email: string) => request<void>("DELETE", `/projects/${name}/members/${encodeURIComponent(email)}`),
  users: () => request<{ email: string; role: string; createdAt: string }[]>("GET", "/users"),
  createUser: (email: string, password: string, role: string) => request<{ email: string; role: string }>("POST", "/users", { email, password, role }),
  updateUserRole: (email: string, role: string) => request<void>("PATCH", `/users/${encodeURIComponent(email)}`, { role }),
  deleteUser: (email: string) => request<void>("DELETE", `/users/${encodeURIComponent(email)}`),

  projects: () => request<Project[]>("GET", "/projects"),
  project: (name: string) => request<Project>("GET", `/projects/${name}`),
  createProject: (name: string, personal = false) => request<Project>("POST", "/projects", { name, personal }),
  deployments: (name: string) => request<Deployment[]>("GET", `/projects/${name}/deployments`),
  recentDeployments: (limit = 8) => request<Deployment[]>("GET", `/deployments?limit=${limit}`),
  deploy: (name: string, file: File) => {
    const form = new FormData();
    form.append("source", file);
    return request<Deployment>("POST", `/projects/${name}/deploy`, form);
  },
  deployRepo: (name: string, gitUrl: string, branch = "") =>
    request<Deployment>("POST", `/projects/${name}/deploy`, { gitUrl, branch }),
  githubStatus: () => request<GitHubStatus>("GET", "/github/status"),
  githubSetupStart: (name = "") =>
    request<{ postUrl: string; state: string; manifest: Record<string, unknown> }>("POST", "/github/setup/start", { name }),
  githubDisconnect: () => request<void>("DELETE", "/github/setup"),
  linkRepo: (name: string, repo: string, branch: string, autoDeploy: boolean, deploy = true) =>
    request<Deployment | { linked: string; error?: string }>("POST", `/projects/${name}/repo`, { repo, branch, autoDeploy, deploy }),
  unlinkRepo: (name: string) => request<void>("DELETE", `/projects/${name}/repo`),

  redeploy: (name: string, deploymentId: number) =>
    request<Deployment>("POST", `/projects/${name}/redeploy`, { toDeploymentId: deploymentId }),
  rollback: (name: string, toDeploymentId?: number) =>
    request<Deployment>("POST", `/projects/${name}/rollback`, toDeploymentId ? { toDeploymentId } : {}),
  deleteProject: (name: string) => request<void>("DELETE", `/projects/${name}?confirm=true`),

  env: (name: string) => request<EnvVar[]>("GET", `/projects/${name}/env`),
  setEnv: (name: string, key: string, value: string) =>
    request<void>("PUT", `/projects/${name}/env/${encodeURIComponent(key)}`, { value }),
  editEnv: (name: string, previous: string, key: string, value: string) =>
    request<void>("PATCH", `/projects/${name}/env/${encodeURIComponent(previous)}`, { key, value }),
  discardEnv: (name: string) => request<void>("DELETE", `/projects/${name}/env-changes`),
  deleteEnv: (name: string, key: string) =>
    request<void>("DELETE", `/projects/${name}/env/${encodeURIComponent(key)}`),

  createDatabase: (name: string) =>
    request<{ kind: string; database: string; user: string }>("POST", `/projects/${name}/db`),
};

// streamLogs follows a deployment's server-sent events until the log ends or abort is signalled.
export async function streamLogs(
  logsUrl: string,
  onLine: (line: string) => void,
  abort: AbortSignal,
): Promise<void> {
  const headers: Record<string, string> = {};
  if (authMode === "token") headers["Authorization"] = `Bearer ${getToken()}`;
  const res = await fetch(API_BASE + logsUrl, { headers, signal: abort, credentials: "same-origin" });
  if (!res.ok || !res.body) {
    throw new ApiError(res.status, tr("The server answered {status}.", { status: res.status }));
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) return;
      buffer += decoder.decode(value, { stream: true });
      let index: number;
      while ((index = buffer.indexOf("\n")) >= 0) {
        const line = buffer.slice(0, index).replace(/\r$/, "");
        buffer = buffer.slice(index + 1);
        if (line === "event: end") return;
        if (line.startsWith("data: ")) onLine(line.slice(6));
      }
    }
  } finally {
    reader.releaseLock();
  }
}

// navigate does client-side routing without a router library.
export function navigate(to: string, state?: unknown) {
  window.history.pushState(state ?? null, "", to);
  window.scrollTo(0, 0);
  window.dispatchEvent(new Event("popstate"));
}

export function relativeTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return tr("unknown");
  const diff = (date.getTime() - Date.now()) / 1000;
  const abs = Math.abs(diff);
  const units: [number, Intl.RelativeTimeFormatUnit][] = [
    [60, "second"],
    [3600, "minute"],
    [86400, "hour"],
    [604800, "day"],
    [2628000, "week"],
    [31536000, "month"],
  ];
  let unit: Intl.RelativeTimeFormatUnit = "year";
  let divisor = 31536000;
  for (const [limit, u] of units) {
    if (abs < limit) {
      unit = u;
      divisor = limit === 60 ? 1 : units[units.findIndex((x) => x[1] === u) - 1][0];
      break;
    }
  }
  return new Intl.RelativeTimeFormat(locale(), { numeric: "auto" }).format(Math.round(diff / divisor), unit);
}
