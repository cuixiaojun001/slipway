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

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { Authorization: `Bearer ${getToken()}` };
  let payload: BodyInit | undefined;
  if (body instanceof FormData) {
    payload = body;
  } else if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    payload = JSON.stringify(body);
  }
  const res = await fetch(API_BASE + path, { method, headers, body: payload });
  if (res.status === 401) {
    clearToken();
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
  createdAt: string;
  framework?: string;
  deployedAt?: string;
  repo?: string;
  branch?: string;
  autoDeploy: boolean;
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

  projects: () => request<Project[]>("GET", "/projects"),
  project: (name: string) => request<Project>("GET", `/projects/${name}`),
  createProject: (name: string) => request<Project>("POST", "/projects", { name }),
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
    request<Deployment | { linked: string }>("POST", `/projects/${name}/repo`, { repo, branch, autoDeploy, deploy }),
  unlinkRepo: (name: string) => request<void>("DELETE", `/projects/${name}/repo`),

  rollback: (name: string, toDeploymentId?: number) =>
    request<Deployment>("POST", `/projects/${name}/rollback`, toDeploymentId ? { toDeploymentId } : {}),
  deleteProject: (name: string) => request<void>("DELETE", `/projects/${name}?confirm=true`),

  env: (name: string) => request<EnvVar[]>("GET", `/projects/${name}/env`),
  setEnv: (name: string, key: string, value: string) =>
    request<void>("PUT", `/projects/${name}/env/${encodeURIComponent(key)}`, { value }),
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
  const res = await fetch(API_BASE + logsUrl, {
    headers: { Authorization: `Bearer ${getToken()}` },
    signal: abort,
  });
  if (!res.ok || !res.body) {
    throw new ApiError(res.status, `cannot read logs (${res.status})`);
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
export function navigate(to: string) {
  window.history.pushState(null, "", to);
  window.dispatchEvent(new Event("popstate"));
}

export function relativeTime(iso: string): string {
  const date = new Date(iso);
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
  return new Intl.RelativeTimeFormat(undefined, { numeric: "auto" }).format(Math.round(diff / divisor), unit);
}
