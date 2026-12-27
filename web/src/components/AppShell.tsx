import { useEffect, useRef, useState, type CSSProperties, type MouseEvent, type ReactNode } from "react";
import {
  ArrowUpRight,
  Blocks,
  ChartNoAxesColumn,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronsUpDown,
  Ellipsis,
  KeyRound,
  Layers,
  LayoutGrid,
  Link2,
  LogOut,
  PanelLeft,
  Search,
  Settings,
  Terminal,
  Upload,
  UserRound,
  UsersRound,
  X,
} from "lucide-react";
import { api, clearToken, navigate, type AuthStatus, type Project } from "../api";
import { errorText, tr } from "../i18n";
import { pageName, projectPath, settings, sources, tabs, type Route, type Section, type Setting } from "../routes";
import { Icon } from "./ui";
import { ProjectSwitcher } from "./ProjectSwitcher";
import { useSidebar } from "./SidebarResize";
import "./shell.css";

type Menu = "workspace" | "projects" | "create" | "profile";
type Props = {
  route: Route;
  user: AuthStatus["user"];
  projects: Project[];
  personal: boolean;
  changeWorkspace: (personal: boolean) => void;
  children: ReactNode;
};

export function workspaceName(personal: boolean) {
  return personal ? tr("Personal workspace") : tr("Team workspace");
}

const createIcons = { github: Layers, public: Link2, zip: Upload, cli: Terminal };
function menuItems(user: AuthStatus["user"]) {
  return [
    { name: "projects", path: "/", label: tr("Projects"), icon: LayoutGrid },
    { name: "usage", path: "/settings/usage", label: tr("Workspace usage"), icon: ChartNoAxesColumn },
    ...(user ? [{ name: "team", path: "/settings/team", label: tr("Members"), icon: UsersRound }] : []),
    { name: "github", path: "/settings/github", label: tr("Integrations"), icon: Blocks },
    { name: "workspace", path: "/settings/workspace", label: tr("Workspace settings"), icon: Settings },
  ];
}

function QuickSearch({
  route,
  user,
  projects,
  close,
}: Pick<Props, "route" | "projects" | "user"> & { close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);
  const results = [
    ...projects.map((p) => ({ label: p.name, path: projectPath(p.name) })),
    ...menuItems(user),
    { label: tr("Personal settings"), path: "/settings/account" },
    { label: tr("New project"), path: "/new/github" },
  ];
  if (route.page === "project") {
    for (const key of Object.keys(tabs) as Section[]) {
      results.push({ label: route.name + " / " + tr(tabs[key]), path: projectPath(route.name, key) });
    }
    const aliases: Partial<Record<Setting, string>> = {
      config: "ConfigMap",
      secret: "Secret",
      pvc: "PVC",
      traits: "KubeVela Traits",
    };
    for (const key of Object.keys(settings) as Setting[]) {
      results.push({
        label: route.name + " / " + tr(settings[key]) + (aliases[key] ? " · " + aliases[key] : ""),
        path: projectPath(route.name, "settings", key),
      });
    }
  }
  const items = results.filter((item) => item.label.toLowerCase().includes(query.trim().toLowerCase()));
  return (
    <dialog
      className="quick-dialog"
      ref={dialog}
      aria-label={tr("Find…")}
      onCancel={close}
      onClick={(e) => {
        if (e.target === dialog.current) close();
      }}
    >
      <div>
        <div className="project-find">
          <Search size={19} />
          <input
            autoFocus
            value={query}
            aria-label={tr("Search projects or pages…")}
            placeholder={tr("Search projects or pages…")}
            onChange={(e) => {
              list.current?.scrollTo(0, 0);
              setActive(0);
              setQuery(e.target.value);
            }}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || !items.length) return;
              if (e.key === "Enter") {
                close();
                navigate(items[active]?.path ?? items[0].path);
              }
              if (["ArrowDown", "ArrowUp"].includes(e.key)) {
                e.preventDefault();
                const i = (active + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
                setActive(i);
                dialog.current?.querySelectorAll("a")[i]?.scrollIntoView({ block: "nearest" });
              }
            }}
          />
          <button aria-label={tr("Close")} onClick={close}>
            <X size={17} />
          </button>
        </div>
        <div className="quick-results" ref={list}>
          {items.map((item, i) => (
            <a
              href={item.path}
              key={item.path}
              className={active === i ? "popitem selected" : "popitem"}
              onMouseMove={() => setActive(i)}
            >
              <span className="cut fill">{item.label}</span>
              <ChevronRight size={15} />
            </a>
          ))}
          {!items.length && <div className="scope-empty">{tr("No results")}</div>}
        </div>
      </div>
    </dialog>
  );
}

export function AppShell({ route, user, projects, changeWorkspace, personal, children }: Props) {
  const side = useSidebar();
  const [menu, setMenu] = useState<Menu | null>(null);
  const [find, setFind] = useState(false);
  const [error, setError] = useState("");
  const name = user?.email.split("@")[0] || tr("Administrator");
  const title = pageName(route);
  const active = route.page === "project" ? "projects" : route.page;
  const owner = route.page === "project" ? route : undefined;
  const toggle = (key: Menu) => setMenu((prev) => (prev === key ? null : key));
  const search = () => {
    side.dismiss(false);
    setMenu(null);
    setFind(true);
  };

  useEffect(() => {
    document.title = title + " · Slipway";
    setFind(false);
    setMenu(null);
    side.dismiss(false);
  }, [route, title]);

  useEffect(() => {
    const outside = (e: PointerEvent | FocusEvent) => {
      if (menu && e.target instanceof Element && !e.target.closest(`[data-menu="${menu}"]`)) setMenu(null);
    };
    const keys = (e: KeyboardEvent) => {
      if (e.isComposing || e.defaultPrevented || document.querySelector("dialog[open],.overlay")) return;
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        search();
      } else if (e.key === "Escape") {
        if (menu) {
          setMenu(null);
          document.querySelector<HTMLButtonElement>(`[data-menu="${menu}"] > button`)?.focus();
        } else if (side.drawer) side.dismiss();
      } else if (menu && menu !== "projects" && ["ArrowDown", "ArrowUp"].includes(e.key)) {
        const links = [...document.querySelectorAll<HTMLElement>(`[data-menu="${menu}"] .popitem`)];
        const index = links.indexOf(document.activeElement as HTMLElement);
        e.preventDefault();
        links[
          index < 0
            ? e.key === "ArrowDown"
              ? 0
              : links.length - 1
            : (index + (e.key === "ArrowDown" ? 1 : -1) + links.length) % links.length
        ]?.focus();
      }
    };
    document.addEventListener("pointerdown", outside);
    document.addEventListener("focusin", outside);
    document.addEventListener("keydown", keys);
    return () => {
      document.removeEventListener("pointerdown", outside);
      document.removeEventListener("focusin", outside);
      document.removeEventListener("keydown", keys);
    };
  }, [menu, side.drawer]);

  function follow(e: MouseEvent) {
    if (e.defaultPrevented || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const link = (e.target as Element).closest<HTMLAnchorElement>("a[href]");
    if (
      !link ||
      link.target ||
      link.hasAttribute("download") ||
      link.origin !== location.origin ||
      !/^\/(?:$|p\/|settings\/|new\/)/.test(link.pathname)
    )
      return;
    e.preventDefault();
    navigate(link.pathname + link.search + link.hash);
  }

  async function logout() {
    try {
      if (user) await api.logout();
      clearToken();
      location.assign("/login");
    } catch (err) {
      setError(errorText(err instanceof Error ? err.message : String(err)));
    }
  }

  return (
    <div
      className={`console${side.closed ? " is-closed" : ""}${side.dragging ? " is-resizing" : ""}${side.drawer ? " drawer" : ""}`}
      style={{ "--rail-width": side.width + "px" } as CSSProperties}
      onClick={follow}
    >
      <aside className="console-side" id="sidebar" inert={side.closed}>
        <div className="side-head">
          <div data-menu="workspace">
            <button
              ref={side.workspaceButton}
              className="workspace-switch"
              aria-label={tr("Switch workspace")}
              aria-expanded={menu === "workspace"}
              onClick={() => toggle("workspace")}
            >
              <i className={personal ? "ws-color personal" : "ws-color"} />
              <span className="cut fill">{workspaceName(personal)}</span>
              <ChevronsUpDown size={16} />
            </button>
            {menu === "workspace" && (
              <div className="console-pop">
                {[...(user ? [true] : []), false].map((local) => (
                  <button
                    className="popitem"
                    key={String(local)}
                    onClick={() => {
                      setMenu(null);
                      changeWorkspace(local);
                    }}
                  >
                    <i className={local ? "ws-color personal" : "ws-color"} />
                    <span className="cut fill">{workspaceName(local)}</span>
                    {local === personal && <Check size={16} />}
                  </button>
                ))}
                <hr />
                <a className="popitem" href="/settings/workspace">
                  <Settings size={16} />
                  {tr("Workspace settings")}
                </a>
              </div>
            )}
          </div>
          <button className="quick-search" onClick={search}>
            <Search size={16} />
            <span className="fill">{tr("Find…")}</span>
            <kbd>⌘ K</kbd>
          </button>
        </div>
        <nav className="rail" aria-label={tr("Workspace navigation")}>
          {menuItems(user).map((item) => (
            <a
              className="rail-item"
              key={item.name}
              href={item.path}
              aria-current={item.name === active ? "page" : undefined}
            >
              <item.icon size={17} />
              <span className="cut">{item.label}</span>
            </a>
          ))}
        </nav>
        <div className="side-bottom" data-menu="profile">
          <button
            className="account-menu"
            aria-expanded={menu === "profile"}
            aria-label={tr("Account menu")}
            onClick={() => toggle("profile")}
          >
            <span className="account-avatar">{user ? name[0].toUpperCase() : <UserRound size={18} />}</span>
            <span className="fill">
              <span className="cut">{name}</span>
              <small className="cut">{user?.email ?? tr("Token")}</small>
            </span>
            <Ellipsis size={18} />
          </button>
          {menu === "profile" && (
            <div className="console-pop">
              <a className="popitem" href="/settings/account">
                <UserRound size={16} />
                {tr("Personal settings")}
              </a>
              {user && (
                <a className="popitem" href="/settings/tokens">
                  <KeyRound size={16} />
                  {tr("Personal tokens")}
                </a>
              )}
              <a className="popitem" href="/settings/github">
                <Icon.github />
                GitHub
              </a>
              <a className="popitem" href="https://github.com/cuixiaojun001/slipway" target="_blank" rel="noreferrer">
                <ArrowUpRight size={16} />
                {tr("Documentation")}
              </a>
              <hr />
              <button className="popitem" onClick={logout}>
                <LogOut size={16} />
                {tr("Sign out")}
              </button>
              {error && <p className="error-text">{error}</p>}
            </div>
          )}
        </div>
      </aside>
      {side.grip}
      {side.drawer && (
        <button className="sidebar-veil" aria-label={tr("Close sidebar")} onClick={() => side.dismiss()} />
      )}
      <div className="console-body" inert={side.drawer}>
        <header className="console-bar">
          <div className="barleft flex">
            {side.closed && (
              <>
                <button
                  ref={side.openButton}
                  className="icon-button"
                  aria-controls="sidebar"
                  aria-expanded="false"
                  title={tr("Open sidebar")}
                  aria-label={tr("Open sidebar")}
                  onClick={side.open}
                >
                  <PanelLeft size={17} />
                </button>
                <span className="side-divider" />
              </>
            )}
            <ProjectSwitcher
              route={owner}
              projects={projects}
              open={menu === "projects"}
              onOpen={(show) => setMenu((old) => (show ? "projects" : old === "projects" ? null : old))}
            />
          </div>
          {!owner && <div className="console-title cut">{title}</div>}
          <div className="create-action" data-menu="create">
            <button className="btn btn-primary" aria-expanded={menu === "create"} onClick={() => toggle("create")}>
              {tr("Create New")}
              <ChevronDown size={14} />
            </button>
            {menu === "create" && (
              <div className="console-pop">
                {(Object.keys(sources) as (keyof typeof sources)[]).map((mode) => {
                  const Glyph = createIcons[mode];
                  return (
                    <a className="popitem" key={mode} href={"/new/" + mode}>
                      <Glyph size={16} />
                      <span className="fill">{tr(sources[mode])}</span>
                      {mode === "github" && <ChevronRight size={14} />}
                    </a>
                  );
                })}
              </div>
            )}
          </div>
        </header>
        <main className={owner ? "project-main" : "console-main"}>{children}</main>
      </div>
      {find && <QuickSearch route={route} user={user} projects={projects} close={() => setFind(false)} />}
    </div>
  );
}
