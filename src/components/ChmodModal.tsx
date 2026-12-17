import React, { useEffect, useState } from "react";
import { X } from "lucide-react";
import { SessionService } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";

export const ChmodModal: React.FC = () => {
  const dict = useI18n();
  const { settings, chmodTarget, setChmodTarget, addToast } = useAppStore();
  const { activeTabId, refreshPane } = useTabsStore();
  const [octal, setOctal] = useState("0644");

  useEffect(() => {
    if (!chmodTarget) return;
    const raw = chmodTarget.initialMode.replace(/^0+/, "");
    setOctal(raw.padStart(3, "0").slice(-3));
  }, [chmodTarget]);

  if (!chmodTarget) return null;

  const num = Number.parseInt(octal || "0", 8) || 0;

  const toggleBit = (bit: number) => {
    const next = num ^ bit;
    setOctal(next.toString(8).padStart(3, "0"));
  };

  const handleApply = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await SessionService.chmod(chmodTarget.sessionId, chmodTarget.paths, octal);
      setChmodTarget(null);
      if (activeTabId) await refreshPane(activeTabId, "remote");
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const rows = [
    { label: dict.chmodModal.owner, shift: 6 },
    { label: dict.chmodModal.group, shift: 3 },
    { label: dict.chmodModal.other, shift: 0 },
  ];

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-4">
      <form
        onSubmit={handleApply}
        className="w-full max-w-sm rounded-xl border shadow-2xl text-xs"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-center justify-between px-4 py-3 border-b" style={{ borderColor: "var(--border-color)" }}>
          <h3 className="font-semibold text-sm">{dict.chmodModal.title}</h3>
          <button type="button" onClick={() => setChmodTarget(null)} className="p-1 cursor-pointer">
            <X className="w-4 h-4" />
          </button>
        </div>
        <div className="p-4 space-y-3">
          <div className="truncate" style={{ color: "var(--text-secondary)" }}>
            {dict.chmodModal.target}: {chmodTarget.paths.length > 1 ? `${chmodTarget.paths.length} items` : chmodTarget.paths[0]}
          </div>
          <div className="grid grid-cols-4 gap-2 text-center font-medium">
            <div />
            <div>{dict.chmodModal.read}</div>
            <div>{dict.chmodModal.write}</div>
            <div>{dict.chmodModal.exec}</div>
            {rows.map((r) => (
              <React.Fragment key={r.label}>
                <div className="text-left font-normal">{r.label}</div>
                {[4, 2, 1].map((bit) => (
                  <label key={bit} className="flex justify-center cursor-pointer">
                    <input
                      type="checkbox"
                      checked={(num & (bit << r.shift)) !== 0}
                      onChange={() => toggleBit(bit << r.shift)}
                    />
                  </label>
                ))}
              </React.Fragment>
            ))}
          </div>
          <label className="flex items-center justify-between pt-2 border-t" style={{ borderColor: "var(--border-color)" }}>
            <span className="font-medium">{dict.chmodModal.octal}</span>
            <input
              value={octal}
              maxLength={4}
              onChange={(e) => {
                const v = e.target.value.replace(/[^0-7]/g, "");
                setOctal(v);
              }}
              className="w-24 px-2 py-1 rounded border font-mono text-center outline-none"
              style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
            />
          </label>
        </div>
        <div className="flex justify-end gap-2 px-4 py-3 border-t" style={{ borderColor: "var(--border-color)" }}>
          <button
            type="button"
            onClick={() => setChmodTarget(null)}
            className="px-3 py-1.5 rounded border cursor-pointer"
            style={{ borderColor: "var(--border-color)" }}
          >
            {dict.common.cancel}
          </button>
          <button
            type="submit"
            className="px-4 py-1.5 rounded text-white font-medium cursor-pointer"
            style={{ backgroundColor: "var(--primary)" }}
          >
            {dict.chmodModal.apply}
          </button>
        </div>
      </form>
    </div>
  );
};
