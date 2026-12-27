import { request, type Project } from "./api";

export type RuntimeSection = "domains" | "runtime" | "config" | "secret" | "pvc" | "traits" | "manifest";
type Mount = { name: string; path: string };
export type RuntimeConfig = {
  port: number;
  cpu: number;
  memory: number;
  replicas: number;
  domains?: string[];
  configMaps?: (Mount & { data: Record<string, string> })[];
  secrets?: (Mount & { keys: string[]; ref?: string })[];
  claims?: (Mount & { existing: boolean; singlePod?: boolean; sizeGi?: number; mode?: string; storageClass?: string })[];
  labels?: Record<string, string>;
  annotations?: Record<string, string>;
  startupProbe?: { path: string; periodSeconds: number; failureThreshold: number };
};
export type RuntimeView = {
  revision: number;
  config: RuntimeConfig;
  applied: RuntimeConfig;
  pending: string[];
  detectedPort: number;
  manifest: string;
};
export type SecretValues = Record<string, Record<string, string>>;

const path = (name: Project["name"]) => `/projects/${encodeURIComponent(name)}/runtime`;

export const runtimeApi = {
  get: (name: string) => request<RuntimeView>("GET", path(name)),
  save: (name: string, revision: number, config: RuntimeConfig, secretValues?: SecretValues) =>
    request<RuntimeView>("PUT", path(name), { revision, config, secretValues }),
  discard: (name: string) => request<RuntimeView>("DELETE", path(name) + "-changes"),
};
