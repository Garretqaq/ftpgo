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

  useEffect(() => {
    if (!settingsOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setSettingsOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [settingsOpen, setSettingsOpen]);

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

  const inputCls =
    "w-full px-3 py-2 rounded-lg border outline-none text-sm transition-colors focus:border-[var(--primary)]";
  const inputStyle = { backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 backdrop-blur-[2px] p-6">
      <form
        onSubmit={handleSave}
        className="w-full max-w-2xl rounded-2xl border shadow-2xl flex flex-col max-h-[90vh] text-sm"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div
          className="flex items-center justify-between px-6 py-4 border-b"
          style={{ borderColor: "var(--border-color)" }}
        >
          <h3 className="font-semibold text-base">{dict.settingsModal.title}</h3>
          <button
            type="button"
            onClick={() => setSettingsOpen(false)}
            className="p-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-6 overflow-y-auto space-y-4">
          <div className="grid grid-cols-2 gap-4">
            <label className="space-y-1.5 block">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.settingsModal.theme}
              </span>
              <select
                value={form.theme}
                onChange={(e) => setForm({ ...form, theme: e.target.value })}
                className={inputCls}
                style={inputStyle}
              >
                <option value="system">{dict.topBar.themeSystem}</option>
                <option value="light">{dict.topBar.themeLight}</option>
                <option value="dark">{dict.topBar.themeDark}</option>
              </select>
            </label>
            <label className="space-y-1.5 block">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.settingsModal.language}
              </span>
              <select
                value={form.language}
                onChange={(e) => setForm({ ...form, language: e.target.value })}
                className={inputCls}
                style={inputStyle}
              >
                <option value="zh-CN">简体中文</option>
                <option value="en-US">English</option>
              </select>
            </label>
          </div>

          <div className="grid grid-cols-2 gap-4">
            <label className="space-y-1.5 block">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.settingsModal.maxConcurrency}
              </span>
              <input
                type="number"
                min={1}
                max={8}
                value={form.maxConcurrency}
                onChange={(e) => setForm({ ...form, maxConcurrency: Number(e.target.value) })}
                className={inputCls}
                style={inputStyle}
              />
            </label>
            <label className="space-y-1.5 block">
              <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
                {dict.settingsModal.keepAliveSeconds}
              </span>
              <input
                type="number"
                min={10}
                max={300}
                value={form.keepAliveSeconds}
                onChange={(e) => setForm({ ...form, keepAliveSeconds: Number(e.target.value) })}
                className={inputCls}
                style={inputStyle}
              />
            </label>
          </div>

          <label className="block space-y-1.5">
            <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
              {dict.settingsModal.defaultConflict}
            </span>
            <select
              value={form.defaultConflictAction}
              onChange={(e) => setForm({ ...form, defaultConflictAction: e.target.value as ConflictAction })}
              className={inputCls}
              style={inputStyle}
            >
              <option value="ask">{dict.settingsModal.conflictAsk}</option>
              <option value="overwrite">{dict.settingsModal.conflictOverwrite}</option>
              <option value="skip">{dict.settingsModal.conflictSkip}</option>
              <option value="rename">{dict.settingsModal.conflictRename}</option>
              <option value="overwrite_newer">{dict.settingsModal.conflictOverwriteNewer}</option>
            </select>
          </label>

          <div className="space-y-1.5">
            <span className="font-medium text-xs block" style={{ color: "var(--text-secondary)" }}>
              {dict.settingsModal.externalEditor}
            </span>
            <div className="flex gap-2">
              <input
                value={form.externalEditorPath}
                onChange={(e) => setForm({ ...form, externalEditorPath: e.target.value })}
                placeholder="/Applications/Visual Studio Code.app"
                className={inputCls}
                style={inputStyle}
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
                className="px-3.5 py-2 rounded-lg border text-sm shrink-0 cursor-pointer"
                style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
              >
                {dict.common.browse}
              </button>
            </div>
          </div>

          <div className="space-y-2.5 pt-1">
            <label className="flex items-center gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={form.autoUploadOnSave}
                onChange={(e) => setForm({ ...form, autoUploadOnSave: e.target.checked })}
                className="w-4 h-4"
              />
              <span>{dict.settingsModal.autoUploadOnSave}</span>
            </label>

            <label className="flex items-center gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={form.showHiddenFiles}
                onChange={(e) => setForm({ ...form, showHiddenFiles: e.target.checked })}
                className="w-4 h-4"
              />
              <span>{dict.settingsModal.showHiddenFiles}</span>
            </label>
          </div>

          {appInfo && (
            <div
              className="p-3.5 rounded-xl border text-xs space-y-1 selectable-text"
              style={{
                backgroundColor: "var(--bg-subtle)",
                borderColor: "var(--border-color)",
                color: "var(--text-secondary)",
              }}
            >
              <div className="font-semibold">
                {appInfo.name} v{appInfo.version} ({appInfo.os}/{appInfo.arch})
              </div>
              <div>{appInfo.goVersion}</div>
              <div className="truncate">Data: {appInfo.dataDir}</div>
            </div>
          )}
        </div>

        <div
          className="flex justify-end gap-2.5 px-6 py-4 border-t"
          style={{ borderColor: "var(--border-color)" }}
        >
          <button
            type="button"
            onClick={() => setSettingsOpen(false)}
            className="px-4 py-2 rounded-lg border font-medium cursor-pointer"
            style={{ borderColor: "var(--border-color)" }}
          >
            {dict.common.cancel}
          </button>
          <button
            type="submit"
            className="px-5 py-2 rounded-lg text-white font-medium cursor-pointer"
            style={{ backgroundColor: "var(--primary)" }}
          >
            {dict.common.save}
          </button>
        </div>
      </form>
    </div>
  );
};
