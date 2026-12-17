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
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 backdrop-blur-[2px] p-6">
      <div
        className="w-full max-w-xl rounded-2xl border shadow-2xl p-6 space-y-4 text-sm"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-start gap-3">
          <AlertTriangle className="w-6 h-6 text-amber-500 shrink-0 mt-0.5" />
          <div className="space-y-1">
            <h3 className="font-semibold text-base">{dict.conflictModal.title}</h3>
            <p style={{ color: "var(--text-secondary)" }}>
              {dict.conflictModal.subtitle}{" "}
              <span className="font-medium text-[var(--text-primary)]">{current.fileName}</span>
            </p>
          </div>
        </div>

        <div className="grid grid-cols-2 gap-4">
          <div
            className="p-3.5 rounded-xl border space-y-1.5"
            style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
          >
            <div className="font-semibold">{dict.conflictModal.source}</div>
            <div className="text-xs" style={{ color: "var(--text-secondary)" }}>
              {dict.conflictModal.size}: {formatBytes(current.sourceStat.size)}
            </div>
            <div className="text-xs" style={{ color: "var(--text-secondary)" }}>
              {dict.conflictModal.modified}: {formatDateTime(current.sourceStat.modTime)}
            </div>
          </div>
          <div
            className="p-3.5 rounded-xl border space-y-1.5"
            style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
          >
            <div className="font-semibold">{dict.conflictModal.target}</div>
            <div className="text-xs" style={{ color: "var(--text-secondary)" }}>
              {dict.conflictModal.size}: {formatBytes(current.targetStat.size)}
            </div>
            <div className="text-xs" style={{ color: "var(--text-secondary)" }}>
              {dict.conflictModal.modified}: {formatDateTime(current.targetStat.modTime)}
            </div>
          </div>
        </div>

        <label className="flex items-center gap-2.5 cursor-pointer">
          <input
            type="checkbox"
            checked={applyAll}
            onChange={(e) => setApplyAll(e.target.checked)}
            className="w-4 h-4"
          />
          <span>{dict.conflictModal.applyAll}</span>
        </label>

        <div className="grid grid-cols-2 gap-2.5 pt-2">
          <button
            onClick={() => void choose("overwrite")}
            className="px-4 py-2 rounded-lg text-white font-medium cursor-pointer"
            style={{ backgroundColor: "var(--primary)" }}
          >
            {dict.conflictModal.overwrite}
          </button>
          <button
            onClick={() => void choose("rename")}
            className="px-4 py-2 rounded-lg border font-medium cursor-pointer"
            style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
          >
            {dict.conflictModal.rename}
          </button>
          <button
            onClick={() => void choose("overwrite_newer")}
            className="px-4 py-2 rounded-lg border font-medium cursor-pointer"
            style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
          >
            {dict.conflictModal.overwriteNewer}
          </button>
          <button
            onClick={() => void choose("skip")}
            className="px-4 py-2 rounded-lg border font-medium cursor-pointer"
            style={{ borderColor: "var(--border-color)" }}
          >
            {dict.conflictModal.skip}
          </button>
        </div>
      </div>
    </div>
  );
};
