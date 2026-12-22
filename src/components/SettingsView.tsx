import React, { useEffect, useMemo, useState } from "react";
import { Info, Minus, Palette, Plus, RefreshCw, RotateCcw, Search, Settings2, SlidersHorizontal } from "lucide-react";
import { AppService, AppSettings, ConflictAction, LocalFSService } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";
import { Select } from "./Select";
import { Switch } from "./Switch";
import { SegmentedControl } from "./SegmentedControl";
import { UpdatePanel } from "./UpdatePanel";

type SettingsCat = "general" | "appearance" | "transfer" | "updates" | "about";

export const SettingsView: React.FC = () => {
  const dict = useI18n();
  const { settings, appInfo, viewMode, setViewMode, updateSettings, addToast } = useAppStore();
  const [cat, setCat] = useState<SettingsCat>("appearance");
  const [search, setSearch] = useState("");
  const [downloadDirDraft, setDownloadDirDraft] = useState(settings.defaultDownloadDir);
  const [systemDownloadsDir, setSystemDownloadsDir] = useState("~/Downloads");

  useEffect(() => {
    setDownloadDirDraft(settings.defaultDownloadDir);
  }, [settings.defaultDownloadDir]);

  useEffect(() => {
    LocalFSService.getDownloadsDir()
      .then((dir) => {
        if (dir) setSystemDownloadsDir(dir);
      })
      .catch(() => {
        // keep fallback placeholder
      });
  }, []);

  const patchSettings = async (patch: Partial<AppSettings>) => {
    try {
      await updateSettings({ ...settings, ...patch });
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const saveDownloadDir = async (nextRaw: string) => {
    const next = nextRaw.trim();
    setDownloadDirDraft(next);
    if (next === settings.defaultDownloadDir) return;
    await patchSettings({ defaultDownloadDir: next });
    await useTabsStore.getState().syncDefaultLocalDir(next);
  };

  const handleReset = async () => {
    await patchSettings({
      theme: "system",
      language: "zh-CN",
      maxConcurrency: 3,
      defaultConflictAction: "ask",
      defaultDownloadDir: "",
      showHiddenFiles: false,
      keepAliveSeconds: 30,
    });
    setDownloadDirDraft("");
    await useTabsStore.getState().syncDefaultLocalDir("");
    addToast("success", dict.common.save);
  };

  const categories: { id: SettingsCat; label: string; icon: React.ReactNode }[] = [
    { id: "general", label: dict.settingsModal.catGeneral, icon: <Settings2 className="w-4 h-4" /> },
    { id: "appearance", label: dict.settingsModal.catAppearance, icon: <Palette className="w-4 h-4" /> },
    { id: "transfer", label: dict.settingsModal.catTransfer, icon: <SlidersHorizontal className="w-4 h-4" /> },
    { id: "updates", label: dict.updates.title, icon: <RefreshCw className="w-4 h-4" /> },
    { id: "about", label: dict.settingsModal.catAbout, icon: <Info className="w-4 h-4" /> },
  ];

  const activeCategory = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return cat;
    if (q.includes("主题") || q.includes("theme") || q.includes("布局") || q.includes("layout")) {
      return "appearance";
    }
    if (q.includes("语言") || q.includes("lang") || q.includes("隐藏") || q.includes("冲突")) {
      return "general";
    }
    if (
      q.includes("并发") ||
      q.includes("心跳") ||
      q.includes("下载") ||
      q.includes("download") ||
      q.includes("目录") ||
      q.includes("dir")
    ) {
      return "transfer";
    }
    if (
      q.includes("更新") ||
      q.includes("update") ||
      q.includes("版本") ||
      q.includes("version")
    ) {
      return "updates";
    }
    if (q.includes("关于") || q.includes("about")) {
      return "about";
    }
    return cat;
  }, [search, cat]);

  const sectionTitle = categories.find((c) => c.id === activeCategory)?.label ?? "";

  return (
    <div className="flex-1 flex min-w-0 h-full overflow-hidden" style={{ backgroundColor: "var(--bg-app)" }}>
      {/* Secondary Settings Navigation (Motty-style) */}
      <div
        className="w-56 shrink-0 border-r flex flex-col p-3 space-y-3"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div className="px-2 pt-1 text-base font-bold">{dict.settingsModal.title}</div>
        <div className="ftpgo-input flex items-center gap-2 px-2.5 h-8 rounded-lg">
          <Search className="w-3.5 h-3.5 opacity-45 shrink-0" />
          <input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={dict.settingsModal.searchPlaceholder}
            className="w-full bg-transparent outline-none text-xs"
          />
        </div>

        <div className="flex-1 space-y-0.5">
          {categories.map((item) => {
            const active = activeCategory === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => {
                  setSearch("");
                  setCat(item.id);
                }}
                className="w-full flex items-center gap-2.5 px-3 h-9 rounded-lg text-[13px] transition-colors cursor-pointer"
                style={{
                  backgroundColor: active ? "var(--bg-hover)" : "transparent",
                  color: active ? "var(--text-primary)" : "var(--text-secondary)",
                  fontWeight: active ? 600 : 500,
                }}
              >
                <span className={active ? "opacity-100" : "opacity-70"}>{item.icon}</span>
                <span>{item.label}</span>
              </button>
            );
          })}
        </div>
      </div>

      {/* Right Grouped Settings Cards */}
      <div className="flex-1 overflow-y-auto px-10 py-8">
        <div className="max-w-3xl mx-auto space-y-6">
          <div className="flex items-center justify-between">
            <h1 className="text-2xl font-bold tracking-tight">{sectionTitle}</h1>
            <button
              type="button"
              onClick={() => void handleReset()}
              className="ftpgo-btn-secondary px-3.5 h-8 rounded-lg text-xs font-medium cursor-pointer"
            >
              {dict.settingsModal.resetDefault}
            </button>
          </div>

          {activeCategory === "appearance" && (
            <div
              className="rounded-xl border divide-y divide-[var(--border-color)] overflow-hidden"
              style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
            >
              <div className="flex items-center justify-between px-5 py-3 gap-4">
                <div className="font-medium text-[13.5px]">{dict.settingsModal.theme}</div>
                <SegmentedControl
                  size="sm"
                  value={settings.theme}
                  onChange={(val) => void patchSettings({ theme: val })}
                  options={[
                    { value: "system", label: dict.topBar.themeSystem },
                    { value: "dark", label: dict.topBar.themeDark },
                    { value: "light", label: dict.topBar.themeLight },
                  ]}
                />
              </div>
              <div className="flex items-center justify-between px-5 py-3 gap-4">
                <div className="font-medium text-[13.5px]">{dict.settingsModal.workspaceLayout}</div>
                <SegmentedControl
                  size="sm"
                  value={viewMode}
                  onChange={(val) => setViewMode(val as "dual" | "single")}
                  options={[
                    { value: "dual", label: dict.topBar.dualPane },
                    { value: "single", label: dict.topBar.singlePane },
                  ]}
                />
              </div>
            </div>
          )}

          {activeCategory === "general" && (
            <>
              <div
                className="rounded-xl border divide-y divide-[var(--border-color)] overflow-hidden"
                style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
              >
                <div className="flex items-center justify-between px-5 py-3 gap-4">
                  <div className="font-medium text-[13.5px]">{dict.settingsModal.language}</div>
                  <SegmentedControl
                    size="sm"
                    value={settings.language}
                    onChange={(val) => void patchSettings({ language: val })}
                    options={[
                      { value: "zh-CN", label: "简体中文" },
                      { value: "en-US", label: "English" },
                    ]}
                  />
                </div>
                <div className="flex items-center justify-between px-5 py-3 gap-4">
                  <div className="space-y-0.5">
                    <div className="font-medium text-[13.5px]">{dict.settingsModal.showHiddenFiles}</div>
                    <div className="text-xs" style={{ color: "var(--text-muted)" }}>
                      {dict.settingsModal.showHiddenDesc}
                    </div>
                  </div>
                  <Switch
                    checked={settings.showHiddenFiles}
                    onChange={(v) => void patchSettings({ showHiddenFiles: v })}
                  />
                </div>
              </div>

              <div
                className="rounded-xl border overflow-hidden"
                style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
              >
                <div className="flex items-center justify-between px-5 py-3 gap-4">
                  <div className="font-medium text-[13.5px]">{dict.settingsModal.defaultConflict}</div>
                  <div className="w-48">
                    <Select
                      size="md"
                      value={settings.defaultConflictAction}
                      onChange={(val) =>
                        void patchSettings({ defaultConflictAction: val as ConflictAction })
                      }
                      options={[
                        { value: "ask", label: dict.settingsModal.conflictAsk },
                        { value: "overwrite", label: dict.settingsModal.conflictOverwrite },
                        { value: "skip", label: dict.settingsModal.conflictSkip },
                        { value: "rename", label: dict.settingsModal.conflictRename },
                        { value: "overwrite_newer", label: dict.settingsModal.conflictOverwriteNewer },
                      ]}
                    />
                  </div>
                </div>
              </div>

              <div
                className="rounded-xl border overflow-hidden"
                style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
              >
                <div className="px-5 py-3.5 space-y-2">
                  <div className="space-y-0.5">
                    <div className="font-medium text-[13.5px]">{dict.settingsModal.defaultDownloadDir}</div>
                    <div className="text-xs" style={{ color: "var(--text-muted)" }}>
                      {dict.settingsModal.defaultDownloadDirDesc}
                    </div>
                  </div>
                  <div className="flex gap-2">
                    <input
                      value={downloadDirDraft}
                      onChange={(e) => setDownloadDirDraft(e.target.value)}
                      onBlur={() => void saveDownloadDir(downloadDirDraft)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.currentTarget.blur();
                        }
                      }}
                      placeholder={systemDownloadsDir}
                      className="ftpgo-input flex-1 h-8 px-3 rounded-lg outline-none text-[13px] font-mono"
                    />
                    <button
                      type="button"
                      onClick={async () => {
                        const dir = await AppService.pickDirectory(dict.settingsModal.defaultDownloadDir);
                        if (dir) {
                          await saveDownloadDir(dir);
                        }
                      }}
                      className="ftpgo-btn-secondary h-8 px-3.5 rounded-lg text-[13px] shrink-0 cursor-pointer"
                    >
                      {dict.common.browse}
                    </button>
                    {settings.defaultDownloadDir && (
                      <button
                        type="button"
                        onClick={() => void saveDownloadDir("")}
                        title={dict.settingsModal.resetDownloadDir}
                        className="ftpgo-btn-secondary h-8 px-2.5 rounded-lg text-xs shrink-0 cursor-pointer flex items-center gap-1"
                      >
                        <RotateCcw className="w-3.5 h-3.5" />
                        <span>{dict.settingsModal.resetDownloadDir}</span>
                      </button>
                    )}
                  </div>
                </div>
              </div>
            </>
          )}

          {activeCategory === "transfer" && (
            <>
              <div
                className="rounded-xl border divide-y divide-[var(--border-color)] overflow-hidden"
                style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
              >
                <div className="flex items-center justify-between px-5 py-3 gap-4">
                  <div className="font-medium text-[13.5px]">{dict.settingsModal.maxConcurrency}</div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() =>
                        void patchSettings({
                          maxConcurrency: Math.max(1, settings.maxConcurrency - 1),
                        })
                      }
                      className="ftpgo-btn-secondary w-7 h-7 rounded-lg flex items-center justify-center cursor-pointer"
                    >
                      <Minus className="w-3.5 h-3.5" />
                    </button>
                    <span className="w-10 text-center text-[13px] font-semibold tabular-nums">
                      {settings.maxConcurrency}
                    </span>
                    <button
                      type="button"
                      onClick={() =>
                        void patchSettings({
                          maxConcurrency: Math.min(8, settings.maxConcurrency + 1),
                        })
                      }
                      className="ftpgo-btn-secondary w-7 h-7 rounded-lg flex items-center justify-center cursor-pointer"
                    >
                      <Plus className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>

                <div className="flex items-center justify-between px-5 py-3 gap-4">
                  <div className="font-medium text-[13.5px]">{dict.settingsModal.keepAliveSeconds}</div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() =>
                        void patchSettings({
                          keepAliveSeconds: Math.max(10, settings.keepAliveSeconds - 5),
                        })
                      }
                      className="ftpgo-btn-secondary w-7 h-7 rounded-lg flex items-center justify-center cursor-pointer"
                    >
                      <Minus className="w-3.5 h-3.5" />
                    </button>
                    <span className="w-14 text-center text-[13px] font-semibold tabular-nums">
                      {settings.keepAliveSeconds} s
                    </span>
                    <button
                      type="button"
                      onClick={() =>
                        void patchSettings({
                          keepAliveSeconds: Math.min(300, settings.keepAliveSeconds + 5),
                        })
                      }
                      className="ftpgo-btn-secondary w-7 h-7 rounded-lg flex items-center justify-center cursor-pointer"
                    >
                      <Plus className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
              </div>

              <div
                className="rounded-xl border overflow-hidden"
                style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
              >
                <div className="px-5 py-3.5 space-y-2">
                  <div className="space-y-0.5">
                    <div className="font-medium text-[13.5px]">{dict.settingsModal.defaultDownloadDir}</div>
                    <div className="text-xs" style={{ color: "var(--text-muted)" }}>
                      {dict.settingsModal.defaultDownloadDirDesc}
                    </div>
                  </div>
                  <div className="flex gap-2">
                    <input
                      value={downloadDirDraft}
                      onChange={(e) => setDownloadDirDraft(e.target.value)}
                      onBlur={() => void saveDownloadDir(downloadDirDraft)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.currentTarget.blur();
                        }
                      }}
                      placeholder={systemDownloadsDir}
                      className="ftpgo-input flex-1 h-8 px-3 rounded-lg outline-none text-[13px] font-mono"
                    />
                    <button
                      type="button"
                      onClick={async () => {
                        const dir = await AppService.pickDirectory(dict.settingsModal.defaultDownloadDir);
                        if (dir) {
                          await saveDownloadDir(dir);
                        }
                      }}
                      className="ftpgo-btn-secondary h-8 px-3.5 rounded-lg text-[13px] shrink-0 cursor-pointer"
                    >
                      {dict.common.browse}
                    </button>
                    {settings.defaultDownloadDir && (
                      <button
                        type="button"
                        onClick={() => void saveDownloadDir("")}
                        title={dict.settingsModal.resetDownloadDir}
                        className="ftpgo-btn-secondary h-8 px-2.5 rounded-lg text-xs shrink-0 cursor-pointer flex items-center gap-1"
                      >
                        <RotateCcw className="w-3.5 h-3.5" />
                        <span>{dict.settingsModal.resetDownloadDir}</span>
                      </button>
                    )}
                  </div>
                </div>
              </div>
            </>
          )}

          {activeCategory === "updates" && <UpdatePanel />}

          {activeCategory === "about" && (
            <div
              className="rounded-2xl border p-6 flex items-center gap-5"
              style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
            >
              <img src="/icon.png" alt="FtpGo" className="w-16 h-16 rounded-2xl object-cover shadow-sm" />
              <div className="space-y-1 text-sm selectable-text">
                <div className="text-lg font-bold">
                  {appInfo?.name ?? "FtpGo"} v{appInfo?.version ?? "dev"}
                </div>
                <div className="text-xs" style={{ color: "var(--text-secondary)" }}>
                  {appInfo ? `${appInfo.os} / ${appInfo.arch} · ${appInfo.goVersion}` : "MyGo Desktop"}
                </div>
                {appInfo?.dataDir && (
                  <div className="text-xs font-mono break-all" style={{ color: "var(--text-muted)" }}>
                    {appInfo.dataDir}
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
