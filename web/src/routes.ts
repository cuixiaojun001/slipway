import { tr } from "./i18n";

export const tabs = {
  overview: "Overview",
  deployments: "Deployments",
  logs: "Logs",
  env: "Variables",
  domains: "Domains",
  settings: "Settings",
} as const;
export const settings = {
  runtime: "Runtime",
  source: "Source",
  db: "Database",
  usage: "Usage",
  config: "Configuration files",
  secret: "Secrets",
  pvc: "Storage",
  traits: "Extensions",
  manifest: "View manifest",
  danger: "Danger Zone",
} as const;
export const sources = {
  github: "Project",
  public: "Public Git repository",
  zip: "Upload ZIP",
  cli: "Deploy with CLI",
} as const;

export type Section = keyof typeof tabs;
export type Setting = keyof typeof settings;
export type ProjectRoute = {
  page: "project";
  name: string;
  section: Section;
  setting?: Setting;
  deployment?: string;
};
export type Route =
  | ProjectRoute
  | { page: "new"; mode: keyof typeof sources }
  | { page: "projects" | "github" | "account" | "team" | "tokens" | "device" | "usage" | "workspace" };

function keyOf<T extends object>(options: T, key?: string): key is keyof T & string {
  return key !== undefined && Object.hasOwn(options, key);
}

export function parseRoute(url = new URL(location.href)): Route {
  const path = url.pathname.replace(/\/+$/, "");
  const [, root, id, tab, sub] = path.split("/");
  if (root === "p" && /^[a-z0-9-]{1,40}$/.test(id || "")) {
    const legacy = url.searchParams.get("deployment");
    const section = legacy ? "deployments" : keyOf(tabs, tab) ? tab : "overview";
    return {
      page: "project",
      name: id,
      section,
      deployment: section === "deployments" ? legacy || sub : undefined,
      setting: section === "settings" && keyOf(settings, sub) ? sub : undefined,
    };
  }
  if (root === "new") return { page: "new", mode: keyOf(sources, id) ? id : "github" };
  switch (path) {
    case "/settings/github":
      return { page: "github" };
    case "/settings/tokens":
      return { page: "tokens" };
    case "/settings/team":
      return { page: "team" };
    case "/settings/account":
      return { page: "account" };
    case "/settings/usage":
      return { page: "usage" };
    case "/settings/workspace":
      return { page: "workspace" };
    case "/device":
      return { page: "device" };
    default:
      return { page: "projects" };
  }
}

export function pageName(route: Route) {
  switch (route.page) {
    case "project":
      return route.name;
    case "new":
      return tr("New project");
    case "projects":
      return tr("Overview");
    case "team":
      return tr("Members");
    case "account":
      return tr("Personal settings");
    case "usage":
      return tr("Workspace usage");
    case "workspace":
      return tr("Workspace settings");
    case "tokens":
      return tr("Personal tokens");
    case "github":
      return tr("Integrations");
    case "device":
      return tr("CLI sign-in");
  }
}

export function projectPath(name: string, section: Section = "overview", setting?: Setting) {
  return (
    "/p/" +
    encodeURIComponent(name) +
    (section === "overview" ? "" : "/" + section) +
    (section === "settings" && setting ? "/" + setting : "")
  );
}
