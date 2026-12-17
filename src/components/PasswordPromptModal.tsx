import React, { useEffect, useState } from "react";
import { Eye, EyeOff, KeyRound, X } from "lucide-react";
import { SiteService } from "../mygo";
import { useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";

export const PasswordPromptModal: React.FC = () => {
  const dict = useI18n();
  const { passwordPromptSite, setPasswordPromptSite, refreshSites } = useAppStore();
  const { connectSiteInTab } = useTabsStore();
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [savePassword, setSavePassword] = useState(true);

  useEffect(() => {
    if (!passwordPromptSite) return;
    setShowPassword(false);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setPasswordPromptSite(null);
        setPassword("");
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [passwordPromptSite, setPasswordPromptSite]);

  if (!passwordPromptSite) return null;

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const site = passwordPromptSite;
    const pw = password;
    setPasswordPromptSite(null);
    setPassword("");
    if (savePassword && pw) {
      await SiteService.saveSite(site, { password: pw });
      await refreshSites();
    }
    await connectSiteInTab(site, { password: pw }, true);
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 backdrop-blur-[2px] p-6">
      <form
        onSubmit={handleSubmit}
        className="ftpgo-modal-enter w-full max-w-md rounded-2xl border p-6 space-y-4 text-sm"
        style={{ backgroundColor: "var(--bg-elevated)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2 font-semibold text-base">
            <KeyRound className="w-5 h-5" style={{ color: "var(--primary)" }} />
            <span>{dict.passwordPrompt.title}</span>
          </div>
          <button
            type="button"
            onClick={() => {
              setPasswordPromptSite(null);
              setPassword("");
            }}
            className="p-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        <p style={{ color: "var(--text-secondary)" }}>
          {dict.passwordPrompt.desc}{" "}
          <span className="font-medium text-[var(--text-primary)]">{passwordPromptSite.name}</span>
        </p>
        <div className="relative">
          <input
            autoFocus
            type={showPassword ? "text" : "password"}
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder={dict.siteModal.password}
            className="ftpgo-input w-full h-[38px] px-3 pr-9 rounded-lg outline-none text-sm"
          />
          <button
            type="button"
            onClick={() => setShowPassword((v) => !v)}
            className="absolute right-2.5 top-1/2 -translate-y-1/2 opacity-55 hover:opacity-100 cursor-pointer"
          >
            {showPassword ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
          </button>
        </div>
        <label className="flex items-center gap-2.5 cursor-pointer">
          <input
            type="checkbox"
            checked={savePassword}
            onChange={(e) => setSavePassword(e.target.checked)}
            className="w-4 h-4"
          />
          <span>{dict.passwordPrompt.savePassword}</span>
        </label>
        <div className="flex justify-end gap-2.5 pt-1">
          <button
            type="button"
            onClick={() => {
              setPasswordPromptSite(null);
              setPassword("");
            }}
            className="ftpgo-btn-secondary px-4 py-2 rounded-lg font-medium cursor-pointer"
          >
            {dict.common.cancel}
          </button>
          <button
            type="submit"
            className="ftpgo-btn-primary px-5 py-2 rounded-lg font-medium cursor-pointer"
          >
            {dict.topBar.connect}
          </button>
        </div>
      </form>
    </div>
  );
};
