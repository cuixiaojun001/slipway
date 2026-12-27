import { useEffect, useRef, useState, type PointerEvent } from "react";
import { tr } from "../i18n";

const widthKey = "slipway.sidebar.width";
const hiddenKey = "slipway.sidebar.hidden";
const minWidth = 200;
const hideBelow = 136;
const clamp = (n: number, max: number) => Math.min(max, Math.max(minWidth, Math.round(n)));

function readLayout() {
  try {
    return { width: Number(localStorage.getItem(widthKey)) || 256, hidden: localStorage.getItem(hiddenKey) === "1" };
  } catch {
    return { width: 256, hidden: false };
  }
}

export function useSidebar() {
  const [viewport, setViewport] = useState(window.innerWidth);
  const [saved, setSaved] = useState(readLayout);
  const [drawer, setDrawer] = useState(false);
  const [dragWidth, setDragWidth] = useState<number | null>(null);
  const handle = useRef<HTMLDivElement>(null);
  const pointer = useRef<{ id: number; origin: number; width: number } | null>(null);
  const openButton = useRef<HTMLButtonElement>(null);
  const workspaceButton = useRef<HTMLButtonElement>(null);
  const mobile = viewport <= 860;
  const max = Math.floor(viewport / 3);
  const closed = mobile ? !drawer : dragWidth === null ? saved.hidden : dragWidth < hideBelow;
  const width = clamp(dragWidth ?? saved.width, max);
  const dragging = dragWidth !== null;

  function save(width: number, hidden: boolean) {
    setSaved({ width, hidden });
    try {
      localStorage.setItem(widthKey, String(width));
      localStorage.setItem(hiddenKey, hidden ? "1" : "0");
    } catch {
      /* Keep this layout in memory when storage is disabled. */
    }
  }

  function cancel() {
    const drag = pointer.current;
    if (!drag) return;
    pointer.current = null;
    if (handle.current?.hasPointerCapture(drag.id)) handle.current.releasePointerCapture(drag.id);
    setDragWidth(null);
  }

  useEffect(() => {
    const resize = () => {
      cancel();
      setViewport(window.innerWidth);
      if (window.innerWidth > 860) setDrawer(false);
    };
    const escape = (e: KeyboardEvent) => {
      if (e.key === "Escape") cancel();
    };
    window.addEventListener("resize", resize);
    window.addEventListener("blur", cancel);
    window.addEventListener("keydown", escape);
    return () => {
      window.removeEventListener("resize", resize);
      window.removeEventListener("blur", cancel);
      window.removeEventListener("keydown", escape);
    };
  }, []);

  function open() {
    if (mobile) setDrawer(true);
    else save(saved.width, false);
    requestAnimationFrame(() => workspaceButton.current?.focus({ preventScroll: true }));
  }
  function dismiss(focus = true) {
    setDrawer(false);
    if (focus && drawer) requestAnimationFrame(() => openButton.current?.focus({ preventScroll: true }));
  }
  function update(e: PointerEvent<HTMLDivElement>, finish = false) {
    const drag = pointer.current;
    if (!drag || e.pointerId !== drag.id) return;
    const next = drag.width + e.clientX - drag.origin;
    if (!finish) return setDragWidth(next);
    if (next < hideBelow) save(saved.width, true);
    else if (next !== drag.width) save(clamp(next, max), false);
    cancel();
  }
  const hint = tr("Drag to resize or drag left to hide. Use the arrow keys to resize or Home to collapse.");
  const grip = !mobile && (!closed || dragging) && (
    <div
      ref={handle}
      className="sidebar-grip"
      role="separator"
      tabIndex={0}
      aria-label={tr("Resize sidebar")}
      title={hint}
      aria-description={hint}
      aria-controls="sidebar"
      aria-orientation="vertical"
      aria-valuenow={closed ? 0 : width}
      aria-valuemin={0}
      aria-valuemax={max}
      onPointerDown={(e) => {
        if (e.button !== 0 || !e.isPrimary || pointer.current) return;
        e.preventDefault();
        e.currentTarget.setPointerCapture(e.pointerId);
        pointer.current = { id: e.pointerId, width, origin: e.clientX };
        setDragWidth(width);
      }}
      onPointerMove={(e) => update(e)}
      onPointerUp={(e) => update(e, true)}
      onPointerCancel={cancel}
      onLostPointerCapture={cancel}
      onKeyDown={(e) => {
        if (!["Home", "Enter", "End", "ArrowRight", "ArrowLeft"].includes(e.key) || dragging) return;
        e.preventDefault();
        if (e.key === "Home" || e.key === "Enter" || (e.key === "ArrowLeft" && width === minWidth)) {
          save(saved.width, true);
          requestAnimationFrame(() => openButton.current?.focus({ preventScroll: true }));
        } else {
          const step = (e.shiftKey ? 32 : 12) * (e.key === "ArrowRight" ? 1 : -1);
          save(e.key === "End" ? max : clamp(width + step, max), false);
        }
      }}
    />
  );
  return { grip, mobile, closed, width, open, dismiss, dragging, drawer, workspaceButton, openButton };
}
