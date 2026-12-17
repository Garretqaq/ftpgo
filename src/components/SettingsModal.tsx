import React, { useEffect, useState } from "react";
import { X } from "lucide-react";
import { AppService, AppSettings, ConflictAction } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";

export const SettingsModal: React.FC = () => {
  const dict = useI18n();
  const { settings, appInfo, settingsOpen, setSettingsOpen, updateSettings, addToast } = useAppStore();
  const [form, setForm] = useState<AppSettings>(settings);

  useEffect(() => {
    if (settingsOpen) setForm(settings);
  }, [settingsOpen, settings]);

  if (!settingsOpen) return null;

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await updateSettings(form);
      setSettingsOpen(false);
      addToast("success", dict.common.save);
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-4">
      <form
        onSubmit={handleSave}
        className="w-full max-w-lg rounded-xl border shadow-2xl text-xs"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-center justify-between px-4 py-3 border-b" style={{ borderColor: "var(--border-color)" }}>
          <h3 className="font-semibold text-sm">{dict.settingsModal.title}</h3>
          <button type="button" onClick={() => setSettingsOpen(false)} className="p-1 cursor-pointer">
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-4 space-y-3">
          <div className="grid grid-cols-2 gap-3">
            <label className="space-y-1">
              <span className="font-medium">{dict.settingsModal.theme}</span>
              <select
                value={form.theme}
                onChange={(e) => setForm({ ...form, theme: e.target.value })}
                className="w-full px-2.5 py-1.5 rounded border outline-none"
                style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
              >
                <option value="system">{dict.topBar.themeSystem}</option>
                <option value="light">{dict.topBar.themeLight}</option>
                <option value="dark">{dict.topBar.themeDark}</option>
              </select>
            </label>
            <label className="space-y-1">
              <span className="font-medium">{dict.settingsModal.language}</span>
              <select
                value={form.language}
                onChange={(e) => setForm({ ...form, language: e.target.value })}
                className="w-full px-2.5 py-1.5 rounded border outline-none"
                style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
              >
                <option value="zh-CN">简体中文</option>
                <option value="en-US">English</option>
              </select>
            </label>
          </div>

          <div className="grid grid-cols-2 gap-3">
            <label className="space-y-1">
              <span className="font-medium">{dict.settingsModal.maxConcurrency}</span>
              <input
                type="number"
                min={1}
                max={8}
                value={form.maxConcurrency}
                onChange={(e) => setForm({ ...form, maxConcurrency: Number(e.target.value) })}
                className="w-full px-2.5 py-1.5 rounded border outline-none"
                style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
              />
            </label>
            <label className="space-y-1">
              <span className="font-medium">{dict.settingsModal.keepAliveSeconds}</span>
              <input
                type="number"
                min={10}
                max={300}
                value={form.keepAliveSeconds}
                onChange={(e) => setForm({ ...form, keepAliveSeconds: Number(e.target.value) })}
                className="w-full px-2.5 py-1.5 rounded border outline-none"
                style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
              />
            </label>
          </div>

          <label className="block space-y-1">
            <span className="font-medium">{dict.settingsModal.defaultConflict}</span>
            <select
              value={form.defaultConflictAction}
              onChange={(e) => setForm({ ...form, defaultConflictAction: e.target.value as ConflictAction })}
              className="w-full px-2.5 py-1.5 rounded border outline-none"
              style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
            >
              <option value="ask">{dict.settingsModal.conflictAsk}</option>
              <option value="overwrite">{dict.settingsModal.conflictOverwrite}</option>
              <option value="skip">{dict.settingsModal.conflictSkip}</option>
              <option value="rename">{dict.settingsModal.conflictRename}</option>
              <option value="overwrite_newer">{dict.settingsModal.conflictOverwriteNewer}</option>
            </select>
          </label>

          <div className="space-y-1">
            <span className="font-medium block">{dict.settingsModal.externalEditor}</span>
            <div className="flex gap-2">
              <input
                value={form.externalEditorPath}
                onChange={(e) => setForm({ ...form, externalEditorPath: e.target.value })}
                placeholder="/Applications/Visual Studio Code.app"
                className="flex-1 px-2.5 py-1.5 rounded border outline-none"
                style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
              />
              <button
                type="button"
                onClick={async () => {
                  const files = await AppService.pickFiles({
                    title: dict.settingsModal.externalEditor,
                    multiple: false,
                    directories: false,
                    extensions: [],
                    filterName: "App",
                  });
                  if (files?.[0]) setForm({ ...form, externalEditorPath: files[0] });
                }}
                className="px-2.5 py-1.5 rounded border cursor-pointer"
                style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
              >
                {dict.common.browse}
              </button>
            </div>
          </div>

          <label className="flex items-center gap-2 cursor-pointer">
            <input
              type="checkbox"
              checked={form.autoUploadOnSave}
              onChange={(e) => setForm({ ...form, autoUploadOnSave: e.target.checked })}
            />
            <span>{dict.settingsModal.autoUploadOnSave}</span>
          </label>

          <label className="flex items-center gap-2 cursor-pointer">
            <input
              type="checkbox"
              checked={form.showHiddenFiles}
              onChange={(e) => setForm({ ...form, showHiddenFiles: e.target.checked })}
            />
            <span>{dict.settingsModal.showHiddenFiles}</span>
          </label>

          {appInfo && (
            <div
              className="p-2.5 rounded border text-[11px] space-y-0.5 selectable-text"
              style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)", color: "var(--text-secondary)" }}
            >
              <div className="font-semibold">
                {appInfo.name} v{appInfo.version} ({appInfo.os}/{appInfo.arch})
              </div>
              <div>{appInfo.goVersion}</div>
              <div className="truncate">Data: {appInfo.dataDir}</div>
            </div>
          )}
        </div>

        <div className="flex justify-end gap-2 px-4 py-3 border-t" style={{ borderColor: "var(--border-color)" }}>
          <button
            type="button"
            onClick={() => setSettingsOpen(false)}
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
            {dict.common.save}
          </button>
        </div>
      </form>
    </div>
  );
};
