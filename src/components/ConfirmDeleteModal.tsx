import React, { useEffect, useState } from "react";
import { AlertOctagon } from "lucide-react";
import { LocalFSService, SessionService } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";

export const ConfirmDeleteModal: React.FC = () => {
  const dict = useI18n();
  const { settings, deleteTarget, setDeleteTarget, addToast } = useAppStore();
  const { activeTabId, refreshPane, reloadRemoteView, updatePane } = useTabsStore();
  const [deleting, setDeleting] = useState(false);

  useEffect(() => {
    if (!deleteTarget) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setDeleteTarget(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [deleteTarget, setDeleteTarget]);

  if (!deleteTarget) return null;

  const handleConfirm = async () => {
    setDeleting(true);
    try {
      if (deleteTarget.scope === "remote") {
        if (!deleteTarget.sessionId) return;
        await SessionService.delete(deleteTarget.sessionId, deleteTarget.paths);
        if (activeTabId) {
          updatePane(activeTabId, "remote", {
            selected: [],
            selectAllMode: false,
            excludedPaths: [],
          });
          await reloadRemoteView(activeTabId, false);
        }
      } else {
        await LocalFSService.delete(deleteTarget.paths);
        if (activeTabId) await refreshPane(activeTabId, "local");
      }
      setDeleteTarget(null);
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    } finally {
      setDeleting(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 backdrop-blur-[2px] p-6">
      <div
        className="ftpgo-modal-enter w-full max-w-lg rounded-2xl border p-6 space-y-4 text-sm"
        style={{
          backgroundColor: "var(--bg-elevated)",
          borderColor: deleteTarget.isProd ? "var(--danger)" : "var(--border-color)",
        }}
      >
        <div className="flex items-start gap-3">
          <AlertOctagon className="w-6 h-6 text-red-500 shrink-0 mt-0.5" />
          <div className="space-y-1.5">
            <h3 className="font-semibold text-base">{dict.confirmDelete.title}</h3>
            {deleteTarget.isProd && (
              <div className="p-2.5 rounded-lg bg-red-500/15 text-red-600 dark:text-red-400 font-semibold text-xs">
                {dict.confirmDelete.prodWarning}
              </div>
            )}
            <p style={{ color: "var(--text-secondary)" }}>
              {(deleteTarget.scope === "remote"
                ? dict.confirmDelete.remoteDesc
                : dict.confirmDelete.localDesc
              ).replace("{count}", String(deleteTarget.paths.length))}
            </p>
          </div>
        </div>

        <div
          className="max-h-36 overflow-y-auto p-3 rounded-xl border font-mono text-xs space-y-1"
          style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
        >
          {deleteTarget.paths.slice(0, 50).map((p) => (
            <div key={p} className="truncate">
              {p}
            </div>
          ))}
          {deleteTarget.paths.length > 50 && (
            <div className="pt-1 font-sans" style={{ color: "var(--text-muted)" }}>
              {dict.confirmDelete.moreItems.replace(
                "{count}",
                String(deleteTarget.paths.length - 50)
              )}
            </div>
          )}
        </div>

        <div className="flex justify-end gap-2.5">
          <button
            onClick={() => setDeleteTarget(null)}
            className="ftpgo-btn-secondary px-4 py-2 rounded-lg font-medium cursor-pointer"
          >
            {dict.common.cancel}
          </button>
          <button
            onClick={() => void handleConfirm()}
            disabled={deleting}
            className="px-5 py-2 rounded-lg text-white font-medium bg-red-600 hover:bg-red-700 cursor-pointer disabled:opacity-60"
          >
            {dict.common.delete}
          </button>
        </div>
      </div>
    </div>
  );
};
