import React from "react";
import { ShieldAlert, ShieldCheck } from "lucide-react";
import { SessionService } from "../mygo";
import { useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";

export const HostKeyModal: React.FC = () => {
  const dict = useI18n();
  const { hostKeyQueue, shiftHostKey } = useAppStore();
  const current = hostKeyQueue[0];
  if (!current) return null;

  const respond = async (trust: boolean) => {
    await SessionService.respondHostKey(current.promptId, trust);
    shiftHostKey(current.promptId);
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4">
      <div
        className="w-full max-w-md rounded-xl border shadow-2xl p-4 space-y-3 text-xs"
        style={{
          backgroundColor: "var(--bg-surface)",
          borderColor: current.isChanged ? "var(--danger)" : "var(--border-color)",
        }}
      >
        <div className="flex items-start gap-2.5">
          {current.isChanged ? (
            <ShieldAlert className="w-5 h-5 text-red-500 shrink-0 mt-0.5" />
          ) : (
            <ShieldCheck className="w-5 h-5 shrink-0 mt-0.5" style={{ color: "var(--primary)" }} />
          )}
          <div className="space-y-1">
            <h3 className={`font-semibold text-sm ${current.isChanged ? "text-red-500" : ""}`}>
              {current.isChanged ? dict.hostKeyModal.titleMismatch : dict.hostKeyModal.titleTrust}
            </h3>
            <p style={{ color: "var(--text-secondary)" }}>
              {current.isChanged ? dict.hostKeyModal.descMismatch : dict.hostKeyModal.descTrust}
            </p>
          </div>
        </div>

        <div
          className="p-3 rounded-lg border space-y-1.5 font-mono text-[11px] selectable-text"
          style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
        >
          <div>
            {dict.hostKeyModal.host}: {current.host}:{current.port}
          </div>
          <div>
            {dict.hostKeyModal.algorithm}: {current.algorithm}
          </div>
          <div className="break-all">
            {dict.hostKeyModal.fingerprint}: {current.fingerprint}
          </div>
        </div>

        <div className="flex justify-end gap-2 pt-1">
          {current.isChanged ? (
            <button
              onClick={() => shiftHostKey(current.promptId)}
              className="px-4 py-1.5 rounded text-white font-medium bg-red-600 cursor-pointer"
            >
              {dict.hostKeyModal.closeBlock}
            </button>
          ) : (
            <>
              <button
                onClick={() => void respond(false)}
                className="px-3 py-1.5 rounded border cursor-pointer"
                style={{ borderColor: "var(--border-color)" }}
              >
                {dict.hostKeyModal.reject}
              </button>
              <button
                onClick={() => void respond(true)}
                className="px-4 py-1.5 rounded text-white font-medium cursor-pointer"
                style={{ backgroundColor: "var(--primary)" }}
              >
                {dict.hostKeyModal.trust}
              </button>
            </>
          )}
        </div>
      </div>
    </div>
  );
};
