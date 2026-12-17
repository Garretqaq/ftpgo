import React from "react";
import { AlertCircle, CheckCircle2, Info, X } from "lucide-react";
import { useAppStore } from "../stores/useAppStore";

export const ToastContainer: React.FC = () => {
  const { toasts, removeToast } = useAppStore();
  if (toasts.length === 0) return null;

  return (
    <div className="fixed bottom-12 right-4 z-[60] flex flex-col gap-2 max-w-sm">
      {toasts.map((t) => (
        <div
          key={t.id}
          className="ftpgo-menu-enter flex items-center gap-2.5 px-3.5 py-2.5 rounded-xl border text-xs"
          style={{
            backgroundColor: "var(--bg-elevated)",
            borderColor:
              t.kind === "error"
                ? "var(--danger)"
                : t.kind === "success"
                ? "var(--upload)"
                : "var(--border-color)",
          }}
        >
          {t.kind === "error" ? (
            <AlertCircle className="w-4 h-4 shrink-0 text-red-500" />
          ) : t.kind === "success" ? (
            <CheckCircle2 className="w-4 h-4 shrink-0 text-green-500" />
          ) : (
            <Info className="w-4 h-4 shrink-0" style={{ color: "var(--primary)" }} />
          )}
          <span className="flex-1 break-words selectable-text">{t.message}</span>
          {t.actionLabel && t.onAction && (
            <button
              onClick={() => {
                t.onAction?.();
                removeToast(t.id);
              }}
              className="px-2 py-0.5 rounded font-medium text-white cursor-pointer"
              style={{ backgroundColor: "var(--primary)" }}
            >
              {t.actionLabel}
            </button>
          )}
          <button onClick={() => removeToast(t.id)} className="opacity-60 hover:opacity-100 cursor-pointer">
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      ))}
    </div>
  );
};
