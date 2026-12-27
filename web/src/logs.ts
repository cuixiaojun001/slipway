import { request } from "./api";

export type RuntimeSnapshot = { pod: string; pods: string[]; text: string };

export function runtimeLogs(project: string, pod: string) {
  const query = pod ? "?pod=" + encodeURIComponent(pod) : "";
  return request<RuntimeSnapshot>("GET", `/projects/${encodeURIComponent(project)}/runtime-logs${query}`);
}
