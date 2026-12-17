import React, { useCallback, useEffect, useRef, useState } from "react";
import { Compartment, EditorState, Extension } from "@codemirror/state";
import { EditorView, keymap } from "@codemirror/view";
import { basicSetup } from "codemirror";
import { indentWithTab, redo, redoDepth, undo, undoDepth } from "@codemirror/commands";
import { gotoLine, openSearchPanel, searchPanelOpen } from "@codemirror/search";
import { indentUnit } from "@codemirror/language";
import { css } from "@codemirror/lang-css";
import { html } from "@codemirror/lang-html";
import { javascript } from "@codemirror/lang-javascript";
import { json } from "@codemirror/lang-json";
import { markdown } from "@codemirror/lang-markdown";
import { xml } from "@codemirror/lang-xml";
import { yaml } from "@codemirror/lang-yaml";
import { oneDark } from "@codemirror/theme-one-dark";
import {
  AlertTriangle,
  Braces,
  Copy,
  ListOrdered,
  Maximize2,
  Minimize2,
  Minus,
  Plus,
  Redo2,
  RefreshCw,
  Save,
  Search,
  Undo2,
  WrapText,
  X,
} from "lucide-react";
import { EditorService, PreviewResult } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { formatBytes } from "../utils/format";
import { PreviewTarget, useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";

type EditorLang =
  | "plain"
  | "json"
  | "yaml"
  | "markdown"
  | "html"
  | "xml"
  | "css"
  | "javascript"
  | "jsx"
  | "typescript"
  | "tsx";

type EolType = "LF" | "CRLF";

type BannerState = "conflict" | "close_unsaved" | "reload_unsaved" | null;

interface EditorPrefs {
  fontSize: number;
  wordWrap: boolean;
  tabSize: 2 | 4;
}

const PREFS_KEY = "ftpgo:editor-prefs";

const DEFAULT_PREFS: EditorPrefs = {
  fontSize: 13,
  wordWrap: false,
  tabSize: 2,
};

function loadPrefs(): EditorPrefs {
  try {
    const raw = localStorage.getItem(PREFS_KEY);
    if (!raw) return DEFAULT_PREFS;
    const parsed = JSON.parse(raw) as Partial<EditorPrefs>;
    const fontSize =
      typeof parsed.fontSize === "number" && parsed.fontSize >= 11 && parsed.fontSize <= 22
        ? Math.round(parsed.fontSize)
        : DEFAULT_PREFS.fontSize;
    const wordWrap = typeof parsed.wordWrap === "boolean" ? parsed.wordWrap : DEFAULT_PREFS.wordWrap;
    const tabSize = parsed.tabSize === 4 ? 4 : 2;
    return { fontSize, wordWrap, tabSize };
  } catch {
    return DEFAULT_PREFS;
  }
}

function savePrefs(prefs: EditorPrefs) {
  try {
    localStorage.setItem(PREFS_KEY, JSON.stringify(prefs));
  } catch {
    // ignore storage quota errors
  }
}

function detectLanguage(fileName: string): EditorLang {
  const lower = fileName.toLowerCase();
  if (lower.endsWith(".json") || lower.endsWith(".jsonc")) return "json";
  if (lower.endsWith(".yml") || lower.endsWith(".yaml")) return "yaml";
  if (lower.endsWith(".md") || lower.endsWith(".markdown")) return "markdown";
  if (lower.endsWith(".html") || lower.endsWith(".htm") || lower.endsWith(".vue") || lower.endsWith(".svelte")) {
    return "html";
  }
  if (lower.endsWith(".xml") || lower.endsWith(".svg") || lower.endsWith(".plist") || lower.endsWith(".xhtml")) {
    return "xml";
  }
  if (lower.endsWith(".css") || lower.endsWith(".scss") || lower.endsWith(".less")) return "css";
  if (lower.endsWith(".tsx")) return "tsx";
  if (lower.endsWith(".jsx")) return "jsx";
  if (lower.endsWith(".ts") || lower.endsWith(".mts") || lower.endsWith(".cts")) return "typescript";
  if (lower.endsWith(".js") || lower.endsWith(".mjs") || lower.endsWith(".cjs")) return "javascript";
  return "plain";
}

function getLanguageExtension(lang: EditorLang): Extension {
  switch (lang) {
    case "json":
      return json();
    case "yaml":
      return yaml();
    case "markdown":
      return markdown();
    case "html":
      return html();
    case "xml":
      return xml();
    case "css":
      return css();
    case "javascript":
      return javascript();
    case "jsx":
      return javascript({ jsx: true });
    case "typescript":
      return javascript({ typescript: true });
    case "tsx":
      return javascript({ typescript: true, jsx: true });
    default:
      return [];
  }
}

function buildStyleAndIndentExtension(fontSize: number, tabSize: 2 | 4): Extension {
  return [
    EditorState.tabSize.of(tabSize),
    indentUnit.of(" ".repeat(tabSize)),
    EditorView.theme({
      "&": {
        height: "100%",
        fontSize: `${fontSize}px`,
      },
      ".cm-scroller": {
        overflow: "auto",
        fontFamily:
          'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", "Courier New", monospace',
        lineHeight: "1.55",
      },
      ".cm-content": {
        paddingTop: "10px",
        paddingBottom: "24px",
      },
      ".cm-gutters": {
        borderRight: "1px solid var(--border-color)",
      },
    }),
  ];
}

function detectEol(text: string): EolType {
  return /\r\n/.test(text) ? "CRLF" : "LF";
}

function normalizeLf(text: string): string {
  return text.replace(/\r\n/g, "\n");
}

function applyEol(lfText: string, eol: EolType): string {
  return eol === "CRLF" ? lfText.replace(/\n/g, "\r\n") : lfText;
}

export const PreviewEditorModal: React.FC = () => {
  const dict = useI18n();
  const { settings, previewTarget, setPreviewTarget, addToast } = useAppStore();
  const { activeTabId, refreshPane } = useTabsStore();

  const [prefs, setPrefs] = useState<EditorPrefs>(loadPrefs);
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<PreviewResult | null>(null);
  const [docVersion, setDocVersion] = useState(0);
  const [lang, setLang] = useState<EditorLang>("plain");
  const [eol, setEol] = useState<EolType>("LF");
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  const [banner, setBanner] = useState<BannerState>(null);
  const [isDark, setIsDark] = useState(() => document.documentElement.classList.contains("dark"));
  const [cursorInfo, setCursorInfo] = useState({ line: 1, col: 1, selected: 0, lines: 1 });
  const [historyDepth, setHistoryDepth] = useState({ undo: 0, redo: 0 });

  const editorHostRef = useRef<HTMLDivElement>(null);
  const editorViewRef = useRef<EditorView | null>(null);
  const savedContentRef = useRef("");
  const savedEolRef = useRef<EolType>("LF");
  const eolRef = useRef<EolType>("LF");
  const loadSeqRef = useRef(0);

  const languageCompRef = useRef(new Compartment());
  const themeCompRef = useRef(new Compartment());
  const wrapCompRef = useRef(new Compartment());
  const styleIndentCompRef = useRef(new Compartment());

  const handleSaveRef = useRef<(force?: boolean) => Promise<boolean>>(async () => false);
  const requestCloseRef = useRef<() => void>(() => {});

  useEffect(() => {
    eolRef.current = eol;
  }, [eol]);

  useEffect(() => {
    savePrefs(prefs);
  }, [prefs]);

  useEffect(() => {
    const root = document.documentElement;
    const sync = () => setIsDark(root.classList.contains("dark"));
    sync();
    const obs = new MutationObserver(sync);
    obs.observe(root, { attributes: true, attributeFilter: ["class"] });
    return () => obs.disconnect();
  }, []);

  const loadFile = useCallback(
    async (target: PreviewTarget) => {
      const seq = ++loadSeqRef.current;
      setLoading(true);
      setBanner(null);
      try {
        const res =
          target.scope === "remote"
            ? await EditorService.readRemotePreview(target.sessionId, target.path)
            : await EditorService.readLocalPreview(target.path);
        if (seq !== loadSeqRef.current) return;
        const raw = res.content ?? "";
        const detectedEol = detectEol(raw);
        const normalized = normalizeLf(raw);
        savedContentRef.current = normalized;
        savedEolRef.current = detectedEol;
        eolRef.current = detectedEol;
        setEol(detectedEol);
        setLang(detectLanguage(res.fileName));
        setDirty(false);
        setResult({ ...res, content: normalized });
        setDocVersion((v) => v + 1);
      } catch (err) {
        if (seq !== loadSeqRef.current) return;
        addToast("error", formatErrorMessage(err, settings.language));
        setPreviewTarget(null);
      } finally {
        if (seq === loadSeqRef.current) {
          setLoading(false);
        }
      }
    },
    [addToast, setPreviewTarget, settings.language]
  );

  useEffect(() => {
    if (!previewTarget) {
      loadSeqRef.current++;
      setResult(null);
      setDirty(false);
      setBanner(null);
      setFullscreen(false);
      return;
    }
    void loadFile(previewTarget);
  }, [previewTarget, loadFile]);

  const handleSave = useCallback(
    async (force = false): Promise<boolean> => {
      if (!previewTarget || !result || result.kind !== "text" || !editorViewRef.current) {
        return false;
      }
      const docLf = editorViewRef.current.state.doc.toString();
      const payload = applyEol(docLf, eolRef.current);
      setSaving(true);
      try {
        const savedMeta =
          previewTarget.scope === "remote"
            ? await EditorService.saveRemoteText(
                previewTarget.sessionId,
                previewTarget.path,
                payload,
                result.modTime,
                force
              )
            : await EditorService.saveLocalText(
                previewTarget.path,
                payload,
                result.modTime,
                force
              );

        savedContentRef.current = docLf;
        savedEolRef.current = eolRef.current;
        setDirty(false);
        setBanner(null);
        setResult((prev) =>
          prev
            ? {
                ...prev,
                size: savedMeta.size,
                modTime: savedMeta.modTime,
              }
            : prev
        );
        addToast(
          "success",
          previewTarget.scope === "remote" ? dict.previewModal.savedRemote : dict.previewModal.savedLocal
        );
        if (activeTabId) {
          void refreshPane(activeTabId, previewTarget.scope);
        }
        return true;
      } catch (err) {
        const raw = err instanceof Error ? err.message : String(err ?? "");
        if (!force && (raw.includes("REMOTE_FILE_CHANGED") || raw.includes("LOCAL_FILE_CHANGED"))) {
          setBanner("conflict");
        } else {
          addToast("error", formatErrorMessage(err, settings.language));
        }
        return false;
      } finally {
        setSaving(false);
      }
    },
    [previewTarget, result, activeTabId, refreshPane, addToast, dict, settings.language]
  );

  const requestClose = useCallback(() => {
    if (dirty && result?.kind === "text") {
      setBanner("close_unsaved");
      return;
    }
    setPreviewTarget(null);
  }, [dirty, result, setPreviewTarget]);

  useEffect(() => {
    handleSaveRef.current = handleSave;
    requestCloseRef.current = requestClose;
  }, [handleSave, requestClose]);

  // Create CodeMirror instance only when a new document is loaded
  useEffect(() => {
    if (!result || result.kind !== "text" || !editorHostRef.current) return;

    const initialText = result.content ?? "";
    const state = EditorState.create({
      doc: initialText,
      extensions: [
        basicSetup,
        keymap.of([
          indentWithTab,
          {
            key: "Mod-s",
            preventDefault: true,
            run: () => {
              void handleSaveRef.current(false);
              return true;
            },
          },
        ]),
        languageCompRef.current.of(getLanguageExtension(lang)),
        themeCompRef.current.of(isDark ? oneDark : []),
        wrapCompRef.current.of(prefs.wordWrap ? EditorView.lineWrapping : []),
        styleIndentCompRef.current.of(buildStyleAndIndentExtension(prefs.fontSize, prefs.tabSize)),
        EditorView.updateListener.of((update) => {
          if (update.docChanged || update.selectionSet) {
            const st = update.state;
            const head = st.selection.main.head;
            const lineObj = st.doc.lineAt(head);
            const selected = st.selection.ranges.reduce((acc, r) => acc + Math.abs(r.to - r.from), 0);
            setCursorInfo({
              line: lineObj.number,
              col: head - lineObj.from + 1,
              selected,
              lines: st.doc.lines,
            });
            setHistoryDepth({
              undo: undoDepth(st),
              redo: redoDepth(st),
            });
          }
          if (update.docChanged) {
            const cur = update.state.doc.toString();
            setDirty(cur !== savedContentRef.current || eolRef.current !== savedEolRef.current);
          }
        }),
      ],
    });

    const view = new EditorView({ state, parent: editorHostRef.current });
    editorViewRef.current = view;

    const lineObj = state.doc.lineAt(0);
    setCursorInfo({
      line: lineObj.number,
      col: 1,
      selected: 0,
      lines: state.doc.lines,
    });
    setHistoryDepth({ undo: 0, redo: 0 });
    view.focus();

    return () => {
      view.destroy();
      editorViewRef.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [docVersion]);

  // Dynamic reconfiguration without recreating EditorView
  useEffect(() => {
    const view = editorViewRef.current;
    if (!view) return;
    view.dispatch({
      effects: languageCompRef.current.reconfigure(getLanguageExtension(lang)),
    });
  }, [lang]);

  useEffect(() => {
    const view = editorViewRef.current;
    if (!view) return;
    view.dispatch({
      effects: themeCompRef.current.reconfigure(isDark ? oneDark : []),
    });
  }, [isDark]);

  useEffect(() => {
    const view = editorViewRef.current;
    if (!view) return;
    view.dispatch({
      effects: wrapCompRef.current.reconfigure(prefs.wordWrap ? EditorView.lineWrapping : []),
    });
  }, [prefs.wordWrap]);

  useEffect(() => {
    const view = editorViewRef.current;
    if (!view) return;
    view.dispatch({
      effects: styleIndentCompRef.current.reconfigure(
        buildStyleAndIndentExtension(prefs.fontSize, prefs.tabSize)
      ),
    });
  }, [prefs.fontSize, prefs.tabSize]);

  // Window keyboard shortcuts for Save and Escape
  useEffect(() => {
    if (!previewTarget) return;
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
        e.preventDefault();
        void handleSaveRef.current(false);
        return;
      }
      if (e.key === "Escape") {
        if (editorViewRef.current && searchPanelOpen(editorViewRef.current.state)) {
          return;
        }
        e.preventDefault();
        if (banner) {
          setBanner(null);
          return;
        }
        requestCloseRef.current();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [previewTarget, banner]);

  if (!previewTarget) return null;

  const isText = result?.kind === "text";

  const handleToggleEol = () => {
    const next: EolType = eol === "LF" ? "CRLF" : "LF";
    eolRef.current = next;
    setEol(next);
    if (editorViewRef.current) {
      const cur = editorViewRef.current.state.doc.toString();
      setDirty(cur !== savedContentRef.current || next !== savedEolRef.current);
    }
  };

  const handleFormatJson = () => {
    const view = editorViewRef.current;
    if (!view) return;
    try {
      const raw = view.state.doc.toString();
      const formatted = JSON.stringify(JSON.parse(raw), null, prefs.tabSize);
      if (formatted !== raw) {
        view.dispatch({
          changes: { from: 0, to: view.state.doc.length, insert: formatted },
        });
      }
      view.focus();
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      addToast("error", dict.previewModal.formatJsonError.replace("{msg}", msg));
    }
  };

  const handleCopy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      addToast("success", dict.common.copied);
    } catch {
      // ignore clipboard errors
    }
  };

  const handleReloadClick = () => {
    if (dirty && isText) {
      setBanner("reload_unsaved");
      return;
    }
    void loadFile(previewTarget);
  };

  const languageOptions: { value: EditorLang; label: string }[] = [
    { value: "plain", label: dict.previewModal.plainText },
    { value: "json", label: "JSON" },
    { value: "yaml", label: "YAML" },
    { value: "markdown", label: "Markdown" },
    { value: "javascript", label: "JavaScript" },
    { value: "jsx", label: "JSX" },
    { value: "typescript", label: "TypeScript" },
    { value: "tsx", label: "TSX" },
    { value: "html", label: "HTML" },
    { value: "css", label: "CSS" },
    { value: "xml", label: "XML / SVG" },
  ];

  return (
    <div
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) requestClose();
      }}
      className={`fixed inset-0 z-50 flex items-center justify-center bg-black/50 backdrop-blur-[2px] ${
        fullscreen ? "p-0" : "p-5"
      }`}
    >
      <div
        className={`ftpgo-modal-enter flex flex-col overflow-hidden border ${
          fullscreen ? "w-screen h-screen rounded-none" : "w-[92vw] max-w-6xl h-[88vh] rounded-2xl"
        }`}
        style={{ backgroundColor: "var(--bg-elevated)", borderColor: "var(--border-color)" }}
      >
        {/* Top Header */}
        <div
          className="flex items-center justify-between px-4 py-2.5 border-b text-sm gap-3 shrink-0"
          style={{ borderColor: "var(--border-color)" }}
        >
          <div className="flex items-center gap-2 min-w-0">
            <span
              className="px-2 py-0.5 rounded-md text-[11px] font-semibold shrink-0"
              style={{
                backgroundColor:
                  previewTarget.scope === "remote"
                    ? "rgba(37, 123, 255, 0.14)"
                    : "rgba(22, 163, 74, 0.14)",
                color: previewTarget.scope === "remote" ? "var(--primary)" : "var(--upload)",
              }}
            >
              {previewTarget.scope === "remote"
                ? previewTarget.siteName || dict.previewModal.remoteBadge
                : dict.previewModal.localBadge}
            </span>

            <button
              type="button"
              onClick={() => void handleCopy(previewTarget.path)}
              title={dict.previewModal.copyPath}
              className="font-mono text-xs sm:text-[13px] font-medium truncate hover:underline cursor-pointer text-left"
            >
              {previewTarget.path}
            </button>

            {dirty && (
              <span className="px-2 py-0.5 rounded text-[11px] bg-amber-500/15 text-amber-600 dark:text-amber-400 font-medium shrink-0">
                {dict.previewModal.unsaved}
              </span>
            )}
          </div>

          <div className="flex items-center gap-2 shrink-0">
            <button
              type="button"
              onClick={() => setFullscreen((v) => !v)}
              title={fullscreen ? dict.previewModal.exitFullscreen : dict.previewModal.fullscreen}
              className="p-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              {fullscreen ? <Minimize2 className="w-4 h-4" /> : <Maximize2 className="w-4 h-4" />}
            </button>

            {isText && (
              <button
                type="button"
                onClick={() => void handleSave(false)}
                disabled={saving || !dirty}
                className="ftpgo-btn-primary flex items-center gap-1.5 px-3.5 h-8 rounded-lg font-medium text-xs cursor-pointer disabled:opacity-45"
              >
                <Save className="w-3.5 h-3.5" />
                <span>
                  {saving
                    ? dict.previewModal.saving
                    : previewTarget.scope === "remote"
                    ? dict.previewModal.saveRemote
                    : dict.previewModal.saveLocal}
                </span>
              </button>
            )}

            <button
              type="button"
              onClick={requestClose}
              title={dict.common.close}
              className="p-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {/* Editor Toolbar (text mode) */}
        {isText && !loading && (
          <div
            className="flex items-center justify-between px-3 py-1.5 border-b text-xs gap-2 shrink-0 overflow-x-auto no-scrollbar"
            style={{ backgroundColor: "var(--bg-sidebar)", borderColor: "var(--border-color)" }}
          >
            <div className="flex items-center gap-1 shrink-0">
              <button
                type="button"
                disabled={historyDepth.undo === 0}
                onClick={() => {
                  const view = editorViewRef.current;
                  if (view) {
                    undo(view);
                    view.focus();
                  }
                }}
                title={dict.previewModal.undo}
                className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 disabled:opacity-35 cursor-pointer"
              >
                <Undo2 className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                disabled={historyDepth.redo === 0}
                onClick={() => {
                  const view = editorViewRef.current;
                  if (view) {
                    redo(view);
                    view.focus();
                  }
                }}
                title={dict.previewModal.redo}
                className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 disabled:opacity-35 cursor-pointer"
              >
                <Redo2 className="w-3.5 h-3.5" />
              </button>

              <div className="w-px h-4 mx-1" style={{ backgroundColor: "var(--border-color)" }} />

              <button
                type="button"
                onClick={() => {
                  const view = editorViewRef.current;
                  if (view) openSearchPanel(view);
                }}
                title={dict.previewModal.findReplace}
                className="flex items-center gap-1 px-2 h-7 rounded-md hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
              >
                <Search className="w-3.5 h-3.5" />
                <span className="hidden sm:inline">{dict.common.search}</span>
              </button>

              <button
                type="button"
                onClick={() => {
                  const view = editorViewRef.current;
                  if (view) gotoLine(view);
                }}
                title={dict.previewModal.goToLine}
                className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
              >
                <ListOrdered className="w-3.5 h-3.5" />
              </button>

              <button
                type="button"
                onClick={() => setPrefs((p) => ({ ...p, wordWrap: !p.wordWrap }))}
                title={dict.previewModal.wordWrap}
                className="flex items-center gap-1 px-2 h-7 rounded-md hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
                style={{
                  backgroundColor: prefs.wordWrap ? "var(--bg-selected)" : "transparent",
                  color: prefs.wordWrap ? "var(--primary)" : "inherit",
                }}
              >
                <WrapText className="w-3.5 h-3.5" />
                <span className="hidden md:inline">{dict.previewModal.wordWrap}</span>
              </button>

              {lang === "json" && (
                <button
                  type="button"
                  onClick={handleFormatJson}
                  title={dict.previewModal.formatJson}
                  className="flex items-center gap-1 px-2 h-7 rounded-md hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
                >
                  <Braces className="w-3.5 h-3.5" />
                  <span className="hidden md:inline">{dict.previewModal.formatJson}</span>
                </button>
              )}
            </div>

            <div className="flex items-center gap-1 shrink-0">
              <button
                type="button"
                onClick={() => setPrefs((p) => ({ ...p, fontSize: Math.max(11, p.fontSize - 1) }))}
                title={dict.previewModal.fontDecrease}
                className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
              >
                <Minus className="w-3.5 h-3.5" />
              </button>
              <span className="w-9 text-center font-mono text-[11px] tabular-nums">
                {prefs.fontSize}px
              </span>
              <button
                type="button"
                onClick={() => setPrefs((p) => ({ ...p, fontSize: Math.min(22, p.fontSize + 1) }))}
                title={dict.previewModal.fontIncrease}
                className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" />
              </button>

              <div className="w-px h-4 mx-1" style={{ backgroundColor: "var(--border-color)" }} />

              <button
                type="button"
                onClick={() => {
                  const view = editorViewRef.current;
                  if (view) void handleCopy(view.state.doc.toString());
                }}
                title={dict.previewModal.copyContent}
                className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
              >
                <Copy className="w-3.5 h-3.5" />
              </button>
              <button
                type="button"
                onClick={handleReloadClick}
                title={dict.previewModal.reload}
                className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
              >
                <RefreshCw className="w-3.5 h-3.5" />
              </button>
            </div>
          </div>
        )}

        {/* Inline Confirmation / Conflict Banner */}
        {banner && (
          <div
            className="flex flex-wrap items-center justify-between gap-2 px-4 py-2 border-b text-xs shrink-0"
            style={{
              backgroundColor:
                banner === "conflict" ? "rgba(220, 38, 38, 0.1)" : "rgba(217, 119, 6, 0.12)",
              borderColor: "var(--border-color)",
            }}
          >
            <div className="flex items-center gap-2 font-medium">
              <AlertTriangle
                className="w-4 h-4 shrink-0"
                style={{ color: banner === "conflict" ? "var(--danger)" : "var(--warning)" }}
              />
              <span>
                {banner === "conflict"
                  ? previewTarget.scope === "remote"
                    ? dict.previewModal.remoteChangedConfirm
                    : dict.previewModal.localChangedConfirm
                  : banner === "close_unsaved"
                  ? dict.previewModal.unsavedCloseConfirm
                  : dict.previewModal.reloadUnsavedConfirm}
              </span>
            </div>

            <div className="flex items-center gap-2">
              {banner === "conflict" && (
                <>
                  <button
                    type="button"
                    onClick={() => void loadFile(previewTarget)}
                    className="ftpgo-btn-secondary px-2.5 h-7 rounded-md cursor-pointer"
                  >
                    {dict.previewModal.reloadLatest}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleSave(true)}
                    disabled={saving}
                    className="px-2.5 h-7 rounded-md text-white font-medium cursor-pointer"
                    style={{ backgroundColor: "var(--danger)" }}
                  >
                    {dict.previewModal.forceOverwrite}
                  </button>
                  <button
                    type="button"
                    onClick={() => setBanner(null)}
                    className="ftpgo-btn-secondary px-2.5 h-7 rounded-md cursor-pointer"
                  >
                    {dict.common.cancel}
                  </button>
                </>
              )}

              {banner === "close_unsaved" && (
                <>
                  <button
                    type="button"
                    onClick={() => setPreviewTarget(null)}
                    className="ftpgo-btn-secondary px-2.5 h-7 rounded-md cursor-pointer"
                  >
                    {dict.previewModal.discardAndClose}
                  </button>
                  <button
                    type="button"
                    onClick={async () => {
                      const ok = await handleSave(false);
                      if (ok) setPreviewTarget(null);
                    }}
                    disabled={saving}
                    className="ftpgo-btn-primary px-2.5 h-7 rounded-md font-medium cursor-pointer"
                  >
                    {dict.previewModal.saveAndClose}
                  </button>
                  <button
                    type="button"
                    onClick={() => setBanner(null)}
                    className="ftpgo-btn-secondary px-2.5 h-7 rounded-md cursor-pointer"
                  >
                    {dict.previewModal.keepEditing}
                  </button>
                </>
              )}

              {banner === "reload_unsaved" && (
                <>
                  <button
                    type="button"
                    onClick={() => void loadFile(previewTarget)}
                    className="px-2.5 h-7 rounded-md text-white font-medium cursor-pointer"
                    style={{ backgroundColor: "var(--warning)" }}
                  >
                    {dict.previewModal.discardAndReload}
                  </button>
                  <button
                    type="button"
                    onClick={() => setBanner(null)}
                    className="ftpgo-btn-secondary px-2.5 h-7 rounded-md cursor-pointer"
                  >
                    {dict.common.cancel}
                  </button>
                </>
              )}
            </div>
          </div>
        )}

        {/* Main Content */}
        <div className="flex-1 min-h-0 overflow-hidden relative">
          {loading ? (
            <div className="h-full flex items-center justify-center text-sm" style={{ color: "var(--text-muted)" }}>
              {dict.common.loading}
            </div>
          ) : result?.kind === "image" ? (
            <div className="h-full flex items-center justify-center p-6 overflow-auto" style={{ backgroundColor: "var(--bg-app)" }}>
              <img src={result.content} alt={result.fileName} className="max-w-full max-h-full object-contain rounded shadow" />
            </div>
          ) : isText ? (
            <div ref={editorHostRef} className="ftpgo-cm-host h-full selectable-text" />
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

        {/* Status Bar (text mode) */}
        {isText && !loading && (
          <div
            className="flex items-center justify-between px-4 py-1.5 border-t text-[11px] gap-4 shrink-0"
            style={{
              backgroundColor: "var(--bg-sidebar)",
              borderColor: "var(--border-color)",
              color: "var(--text-secondary)",
            }}
          >
            <div className="flex items-center gap-3 tabular-nums">
              <span>
                {dict.previewModal.lineCol
                  .replace("{line}", String(cursorInfo.line))
                  .replace("{col}", String(cursorInfo.col))}
              </span>
              {cursorInfo.selected > 0 && (
                <span>
                  {dict.previewModal.selectedChars.replace("{count}", String(cursorInfo.selected))}
                </span>
              )}
              <span>{dict.previewModal.linesCount.replace("{count}", String(cursorInfo.lines))}</span>
              <span>{formatBytes(result?.size ?? 0)}</span>
            </div>

            <div className="flex items-center gap-3">
              <span>UTF-8</span>
              <button
                type="button"
                onClick={handleToggleEol}
                className="px-1.5 py-0.5 rounded hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer font-mono"
              >
                {eol}
              </button>
              <button
                type="button"
                onClick={() => setPrefs((p) => ({ ...p, tabSize: p.tabSize === 2 ? 4 : 2 }))}
                className="px-1.5 py-0.5 rounded hover:bg-black/5 dark:hover:bg-white/10 cursor-pointer"
              >
                {dict.previewModal.spaces.replace("{n}", String(prefs.tabSize))}
              </button>
              <select
                value={lang}
                onChange={(e) => setLang(e.target.value as EditorLang)}
                className="bg-transparent outline-none cursor-pointer font-medium"
                style={{ color: "var(--text-primary)" }}
              >
                {languageOptions.map((opt) => (
                  <option key={opt.value} value={opt.value} style={{ backgroundColor: "var(--bg-elevated)" }}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>
          </div>
        )}
      </div>
    </div>
  );
};
