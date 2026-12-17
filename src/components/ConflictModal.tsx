import React, { useState } from "react";
import { AlertTriangle } from "lucide-react";
import { ConflictAction, TransferService } from "../mygo";
import { useI18n } from "../i18n";
import { formatBytes, formatDateTime } from "../utils/format";
import { useAppStore } from "../stores/useAppStore";

export const ConflictModal: React.FC = () => {
  const dict = useI18n();
  const { conflictQueue, shiftConflict } = useAppStore();
  const [applyAll, setApplyAll] = useState(false);

  const current = conflictQueue[0];
  if (!current) return null;

  const choose = async (action: ConflictAction) => {
    await TransferService.resolveConflict(current.conflictId, action, applyAll);
    shiftConflict(current.conflictId);
    setApplyAll(false);
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4">
      <div
        className="w-full max-w-md rounded-xl border shadow-2xl p-4 space-y-3 text-xs"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-center gap-2">
          <AlertTriangle className="w-5 h-5 text-amber-500 shrink-0" />
          <div>
            <h3 className="font-semibold text-sm">{dict.conflictModal.title}</h3>
            <p style={{ color: "var(--text-secondary)" }}>
              {dict.conflictModal.subtitle} <span className="font-medium">{current.fileName}</span>
            </p>
          </div>
        </div>

        <div className="grid grid-cols-2 gap-3">
          <div className="p-2.5 rounded-lg border space-y-1" style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}>
            <div className="font-semibold">{dict.conflictModal.source}</div>
            <div>
              {dict.conflictModal.size}: {formatBytes(current.sourceStat.size)}
            </div>
            <div>
              {dict.conflictModal.modified}: {formatDateTime(current.sourceStat.modTime)}
            </div>
          </div>
          <div className="p-2.5 rounded-lg border space-y-1" style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}>
            <div className="font-semibold">{dict.conflictModal.target}</div>
            <div>
              {dict.conflictModal.size}: {formatBytes(current.targetStat.size)}
            </div>
            <div>
              {dict.conflictModal.modified}: {formatDateTime(current.targetStat.modTime)}
            </div>
          </div>
        </div>

        <label className="flex items-center gap-2 cursor-pointer">
          <input
            type="checkbox"
            checked={applyAll}
            onChange={(e) => setApplyAll(e.target.checked)}
          />
          <span>{dict.conflictModal.applyAll}</span>
        </label>

        <div className="grid grid-cols-2 gap-2 pt-2">
          <button
            onClick={() => void choose("overwrite")}
            className="px-3 py-1.5 rounded text-white font-medium cursor-pointer"
            style={{ backgroundColor: "var(--primary)" }}
          >
            {dict.conflictModal.overwrite}
          </button>
          <button
            onClick={() => void choose("rename")}
            className="px-3 py-1.5 rounded border cursor-pointer"
            style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
          >
            {dict.conflictModal.rename}
          </button>
          <button
            onClick={() => void choose("overwrite_newer")}
            className="px-3 py-1.5 rounded border cursor-pointer"
            style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
          >
            {dict.conflictModal.overwriteNewer}
          </button>
          <button
            onClick={() => void choose("skip")}
            className="px-3 py-1.5 rounded border cursor-pointer"
            style={{ borderColor: "var(--border-color)" }}
          >
            {dict.conflictModal.skip}
          </button>
        </div>
      </div>
    </div>
  );
};
