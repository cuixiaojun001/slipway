import { useEffect, useId, useRef, type ReactNode } from "react";
import { X } from "lucide-react";
import { tr } from "../i18n";

export function Dialog({
  title,
  children,
  onClose,
  busy,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
  busy?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const heading = useId();
  useEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    dialog.querySelector<HTMLInputElement>("input,textarea")?.focus();
    return () => dialog.close();
  }, []);
  return (
    <dialog
      className="console-dialog"
      ref={ref}
      aria-labelledby={heading}
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) onClose();
      }}
      onClick={(e) => {
        if (!busy && e.target === ref.current) onClose();
      }}
    >
      <div>
        <div className="spread">
          <h2 id={heading}>{title}</h2>
          <button
            type="button"
            className="icon-button"
            disabled={busy}
            title={tr("Close")}
            aria-label={tr("Close")}
            onClick={onClose}
          >
            <X size={17} />
          </button>
        </div>
        {children}
      </div>
    </dialog>
  );
}
