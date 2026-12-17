import React, { useState } from "react";
import { AlertOctagon } from "lucide-react";
import { LocalFSService, SessionService } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";

export const ConfirmDeleteModal: React.FC = () => {
  const dict = useI18n();
  const { settings, deleteTarget, setDeleteTarget, addToast } = useAppStore();
  const { activeTabId, refreshPane } = useTabsStore();
  const [deleting, setDeleting] = useState(false);

  if (!deleteTarget) return null;

  const handleConfirm = async () => {
    setDeleting(true);
    try {
      if (deleteTarget.scope === "remote") {
        if (!deleteTarget.sessionId) return;
        await SessionService.delete(deleteTarget.sessionId, deleteTarget.paths);
        if (activeTabId) await refreshPane(activeTabId, "remote");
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
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4">
      <div
        className="w-full max-w-md rounded-xl border shadow-2xl p-4 space-y-3 text-xs"
        style={{
          backgroundColor: "var(--bg-surface)",
          borderColor: deleteTarget.isProd ? "var(--danger)" : "var(--border-color)",
        }}
      >
        <div className="flex items-start gap-2.5">
          <AlertOctagon className="w-5 h-5 text-red-500 shrink-0 mt-0.5" />
          <div className="space-y-1">
            <h3 className="font-semibold text-sm">{dict.confirmDelete.title}</h3>
            {deleteTarget.isProd && (
              <div className="p-2 rounded bg-red-500/15 text-red-600 dark:text-red-400 font-semibold">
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
          className="max-h-28 overflow-y-auto p-2 rounded border font-mono text-[11px] space-y-0.5"
          style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
        >
          {deleteTarget.paths.map((p) => (
            <div key={p} className="truncate">
              {p}
            </div>
          ))}
        </div>

        <div className="flex justify-end gap-2">
          <button
            onClick={() => setDeleteTarget(null)}
            className="px-3 py-1.5 rounded border cursor-pointer"
            style={{ borderColor: "var(--border-color)" }}
          >
            {dict.common.cancel}
          </button>
          <button
            onClick={() => void handleConfirm()}
            disabled={deleting}
            className="px-4 py-1.5 rounded text-white font-medium bg-red-600 hover:bg-red-700 cursor-pointer disabled:opacity-60"
          >
            {dict.common.delete}
          </button>
        </div>
      </div>
    </div>
  );
};
