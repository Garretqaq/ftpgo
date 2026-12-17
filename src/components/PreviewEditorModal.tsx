import React, { useEffect, useRef, useState } from "react";
import { EditorState } from "@codemirror/state";
import { EditorView, basicSetup } from "codemirror";
import { json } from "@codemirror/lang-json";
import { yaml } from "@codemirror/lang-yaml";
import { markdown } from "@codemirror/lang-markdown";
import { xml } from "@codemirror/lang-xml";
import { html } from "@codemirror/lang-html";
import { javascript } from "@codemirror/lang-javascript";
import { oneDark } from "@codemirror/theme-one-dark";
import { Edit3, Save, X } from "lucide-react";
import { EditorService, PreviewResult } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { formatBytes } from "../utils/format";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";

function detectLanguageExtension(fileName: string) {
  const lower = fileName.toLowerCase();
  if (lower.endsWith(".json")) return [json()];
  if (lower.endsWith(".yml") || lower.endsWith(".yaml")) return [yaml()];
  if (lower.endsWith(".md") || lower.endsWith(".markdown")) return [markdown()];
  if (lower.endsWith(".xml") || lower.endsWith(".svg")) return [xml()];
  if (lower.endsWith(".html") || lower.endsWith(".htm")) return [html()];
  if (
    lower.endsWith(".js") ||
    lower.endsWith(".ts") ||
    lower.endsWith(".tsx") ||
    lower.endsWith(".jsx")
  ) {
    return [javascript({ typescript: lower.includes("ts"), jsx: lower.includes("x") })];
  }
  return [];
}

export const PreviewEditorModal: React.FC = () => {
  const dict = useI18n();
  const { settings, previewTarget, setPreviewTarget, addToast } = useAppStore();
  const { activeTabId, refreshPane } = useTabsStore();

  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<PreviewResult | null>(null);
  const [draft, setDraft] = useState("");
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);

  const editorHostRef = useRef<HTMLDivElement>(null);
  const editorViewRef = useRef<EditorView | null>(null);

  useEffect(() => {
    if (!previewTarget) {
      setResult(null);
      setDirty(false);
      return;
    }
    let canceled = false;
    setLoading(true);
    EditorService.readRemotePreview(previewTarget.sessionId, previewTarget.remotePath)
      .then((res) => {
        if (canceled) return;
        setResult(res);
        setDraft(res.content ?? "");
        setDirty(false);
      })
      .catch((err) => {
        if (canceled) return;
        addToast("error", formatErrorMessage(err, settings.language));
        setPreviewTarget(null);
      })
      .finally(() => {
        if (!canceled) setLoading(false);
      });
    return () => {
      canceled = true;
    };
  }, [previewTarget, settings.language, addToast, setPreviewTarget]);

  const handleSaveText = async (force = false) => {
    if (!previewTarget || !result || result.kind !== "text") return;
    setSaving(true);
    try {
      await EditorService.saveRemoteText(
        previewTarget.sessionId,
        previewTarget.remotePath,
        draft,
        result.modTime,
        force
      );
      setDirty(false);
      addToast("success", dict.previewModal.saved);
      if (activeTabId) void refreshPane(activeTabId, "remote");
    } catch (err) {
      const raw = err instanceof Error ? err.message : String(err ?? "");
      if (!force && raw.includes("REMOTE_FILE_CHANGED")) {
        if (window.confirm(dict.previewModal.remoteChangedConfirm)) {
          await handleSaveText(true);
          return;
        }
      } else {
        addToast("error", formatErrorMessage(err, settings.language));
      }
    } finally {
      setSaving(false);
    }
  };

  useEffect(() => {
    if (!result || result.kind !== "text" || !editorHostRef.current) return;
    const isDark = document.documentElement.classList.contains("dark");
    const extensions = [
      basicSetup,
      ...detectLanguageExtension(result.fileName),
      EditorView.updateListener.of((update) => {
        if (update.docChanged) {
          setDraft(update.state.doc.toString());
          setDirty(true);
        }
      }),
    ];
    if (isDark) extensions.push(oneDark);

    const state = EditorState.create({
      doc: result.content ?? "",
      extensions,
    });
    const view = new EditorView({ state, parent: editorHostRef.current });
    editorViewRef.current = view;
    return () => {
      view.destroy();
      editorViewRef.current = null;
    };
  }, [result]);

  useEffect(() => {
    if (!previewTarget || result?.kind !== "text") return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
        e.preventDefault();
        void handleSaveText();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  useEffect(() => {
    if (!previewTarget) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !dirty) setPreviewTarget(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [previewTarget, dirty, setPreviewTarget]);

  if (!previewTarget) return null;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 backdrop-blur-[2px] p-6">
      <div
        className="ftpgo-modal-enter w-[90vw] max-w-6xl h-[86vh] rounded-2xl border flex flex-col overflow-hidden"
        style={{ backgroundColor: "var(--bg-elevated)", borderColor: "var(--border-color)" }}
      >
        <div
          className="flex items-center justify-between px-5 py-3.5 border-b text-sm"
          style={{ borderColor: "var(--border-color)" }}
        >
          <div className="flex items-center gap-2.5 min-w-0">
            <span className="font-semibold truncate">{previewTarget.remotePath}</span>
            {dirty && (
              <span className="px-2 py-0.5 rounded text-xs bg-amber-500/15 text-amber-600 dark:text-amber-400 font-medium">
                {dict.previewModal.unsaved}
              </span>
            )}
          </div>
          <div className="flex items-center gap-2.5">
            <button
              onClick={async () => {
                try {
                  await EditorService.openWithExternalEditor(
                    previewTarget.sessionId,
                    previewTarget.remotePath,
                    ""
                  );
                  setPreviewTarget(null);
                } catch (err) {
                  addToast("error", formatErrorMessage(err, settings.language));
                }
              }}
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg border text-sm cursor-pointer"
              style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
            >
              <Edit3 className="w-4 h-4" />
              <span>{dict.previewModal.openExternal}</span>
            </button>
            {result?.kind === "text" && (
              <button
                onClick={() => void handleSaveText()}
                disabled={saving || !dirty}
                className="flex items-center gap-1.5 px-4 py-1.5 rounded-lg text-white font-medium text-sm cursor-pointer disabled:opacity-50"
                style={{ backgroundColor: "var(--primary)" }}
              >
                <Save className="w-4 h-4" />
                <span>{saving ? dict.previewModal.saving : dict.previewModal.save}</span>
              </button>
            )}
            <button
              onClick={() => setPreviewTarget(null)}
              className="p-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        <div className="flex-1 overflow-auto relative">
          {loading ? (
            <div className="h-full flex items-center justify-center text-sm" style={{ color: "var(--text-muted)" }}>
              {dict.common.loading}
            </div>
          ) : result?.kind === "image" ? (
            <div className="h-full flex items-center justify-center p-6" style={{ backgroundColor: "var(--bg-app)" }}>
              <img src={result.content} alt={result.fileName} className="max-w-full max-h-full object-contain rounded shadow" />
            </div>
          ) : result?.kind === "text" ? (
            <div ref={editorHostRef} className="h-full text-sm selectable-text [&_.cm-editor]:h-full" />
          ) : (
            <div className="h-full flex flex-col items-center justify-center gap-3 p-6 text-sm text-center max-w-lg mx-auto">
              <p style={{ color: "var(--text-secondary)" }}>
                {result?.kind === "too_large"
                  ? dict.previewModal.tooLarge.replace("{size}", formatBytes(result.size))
                  : dict.previewModal.binary.replace("{size}", formatBytes(result?.size ?? 0))}
              </p>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
