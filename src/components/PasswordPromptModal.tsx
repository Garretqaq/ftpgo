import React, { useState } from "react";
import { KeyRound, X } from "lucide-react";
import { SiteService } from "../mygo";
import { useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";

export const PasswordPromptModal: React.FC = () => {
  const dict = useI18n();
  const { passwordPromptSite, setPasswordPromptSite, refreshSites } = useAppStore();
  const { connectSiteInTab } = useTabsStore();
  const [password, setPassword] = useState("");
  const [saveToKeychain, setSaveToKeychain] = useState(true);

  if (!passwordPromptSite) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const site = passwordPromptSite;
    const pw = password;
    setPasswordPromptSite(null);
    setPassword("");
    if (saveToKeychain && pw) {
      await SiteService.saveSite(site, { password: pw });
      await refreshSites();
    }
    await connectSiteInTab(site, { password: pw }, true);
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4">
      <form
        onSubmit={handleSubmit}
        className="w-full max-w-sm rounded-xl border shadow-2xl p-4 space-y-3 text-xs"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2 font-semibold text-sm">
            <KeyRound className="w-4 h-4" style={{ color: "var(--primary)" }} />
            <span>{dict.passwordPrompt.title}</span>
          </div>
          <button
            type="button"
            onClick={() => {
              setPasswordPromptSite(null);
              setPassword("");
            }}
            className="p-1 cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        <p style={{ color: "var(--text-secondary)" }}>
          {dict.passwordPrompt.desc} <span className="font-medium">{passwordPromptSite.name}</span>
        </p>
        <input
          autoFocus
          type="password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder={dict.siteModal.password}
          className="w-full px-2.5 py-1.5 rounded border outline-none"
          style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
        />
        <label className="flex items-center gap-2 cursor-pointer">
          <input
            type="checkbox"
            checked={saveToKeychain}
            onChange={(e) => setSaveToKeychain(e.target.checked)}
          />
          <span>{dict.passwordPrompt.saveToKeychain}</span>
        </label>
        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={() => {
              setPasswordPromptSite(null);
              setPassword("");
            }}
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
            {dict.topBar.connect}
          </button>
        </div>
      </form>
    </div>
  );
};
