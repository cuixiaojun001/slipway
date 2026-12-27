import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { Check, ChevronsUpDown, Layers, Plus, Search, X } from "lucide-react";
import { navigate, type Project } from "../api";
import { tr } from "../i18n";
import { projectPath, type ProjectRoute } from "../routes";
import { ProjectIcon } from "./ProjectIdentity";

type Props = {
  route?: ProjectRoute;
  projects: Project[];
  open: boolean;
  onOpen: (show: boolean) => void;
};

export function ProjectSwitcher({ route, projects, open, onOpen }: Props) {
  const trigger = useRef<HTMLButtonElement>(null);
  const search = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [query, setQuery] = useState("");
  const [highlight, setHighlight] = useState(0);
  const current = projects.find((p) => p.name === route?.name);
  const results = projects.filter((p) => p.name.toLowerCase().includes(query.trim().toLowerCase()));
  const name = route?.name || tr("All Projects");
  const active = results[highlight];
  const close = () => {
    onOpen(false);
    trigger.current?.focus({ preventScroll: true });
  };
  useEffect(() => {
    if (open) search.current?.focus({ preventScroll: true });
    else {
      setQuery("");
      setHighlight(0);
    }
  }, [open]);
  function select(p: Project) {
    close();
    if (p.name !== route?.name) navigate(projectPath(p.name, route?.section, route?.setting));
  }
  function key(e: KeyboardEvent) {
    if (e.nativeEvent.isComposing) return;
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      close();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      search.current?.focus();
      const count = results.length;
      if (!count) return;
      const next = (highlight + (e.key === "ArrowDown" ? 1 : -1) + count) % count;
      list.current?.children[next]?.scrollIntoView({ block: "nearest" });
      setHighlight(next);
    } else if (e.key === "Enter" && e.target === search.current && active) {
      e.preventDefault();
      select(active);
    }
  }
  const back = tr("Back to all projects");
  return (
    <div
      className="scope-group"
      data-menu="projects"
      onBlur={(e) => {
        if (e.relatedTarget && !e.currentTarget.contains(e.relatedTarget)) onOpen(false);
      }}
    >
      <button
        ref={trigger}
        className="scope"
        aria-expanded={open}
        aria-haspopup="listbox"
        aria-label={tr("Switch project") + " · " + name}
        aria-controls={open ? "project-options" : undefined}
        onClick={() => onOpen(!open)}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown") {
            e.preventDefault();
            onOpen(true);
          }
        }}
      >
        {current ? <ProjectIcon project={current} size={16} /> : <Layers size={16} />}
        <span className="cut">{name}</span>
        <span className="scope-arrows">
          <ChevronsUpDown size={16} />
        </span>
      </button>
      {route && (
        <span className="scope-return">
          <a href="/" className="scope-exit" title={back} aria-label={back}>
            <X size={14} />
          </a>
        </span>
      )}
      {open && (
        <div className="project-menu" onKeyDown={key}>
          <div className="project-find">
            <Search size={19} />
            <input
              ref={search}
              id="filter-project"
              type="text"
              role="combobox"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              aria-expanded="true"
              aria-autocomplete="list"
              aria-controls="project-options"
              aria-activedescendant={active ? "project-option-" + active.id : undefined}
              value={query}
              placeholder={tr("Find Project…")}
              aria-label={tr("Find Project…")}
              onChange={(e) => {
                setQuery(e.target.value);
                setHighlight(0);
                if (list.current) list.current.scrollTop = 0;
              }}
            />
            <button
              className="scope-esc"
              type="button"
              tabIndex={-1}
              aria-label={tr("Close project list")}
              onClick={close}
            >
              <kbd>Esc</kbd>
            </button>
          </div>
          <div id="project-options" role="listbox" ref={list} aria-label={tr("Projects")}>
            {results.map((p, i) => {
              const tail = p.name.length > 22 ? p.name.slice(-8) : "";
              return (
                <button
                  key={p.id}
                  type="button"
                  role="option"
                  tabIndex={-1}
                  aria-label={p.name}
                  id={"project-option-" + p.id}
                  aria-selected={current?.id === p.id}
                  className={i === highlight ? "project-option highlight" : "project-option"}
                  onMouseDown={(e) => e.preventDefault()}
                  onMouseMove={() => setHighlight(i)}
                  onClick={() => select(p)}
                >
                  <ProjectIcon project={p} size={16} />
                  <span className="option-name fill">
                    <span className="cut">{tail ? p.name.slice(0, -8) : p.name}</span>
                    {tail && <span>{tail}</span>}
                  </span>
                  {current?.id === p.id && <Check size={17} />}
                </button>
              );
            })}
          </div>
          {!results.length && (
            <div className="scope-empty" role="status">
              {tr("No matching projects")}
            </div>
          )}
          <div className="scope-footer">
            <a href="/new/github" className="popitem">
              <Plus size={20} />
              {tr("Create Project")}
            </a>
          </div>
        </div>
      )}
    </div>
  );
}
