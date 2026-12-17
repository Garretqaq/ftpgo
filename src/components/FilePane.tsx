import React, { useEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  Archive,
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ChevronRight,
  Columns2,
  Copy,
  Download,
  Edit3,
  Eye,
  EyeOff,
  File,
  FileCode2,
  FileImage,
  FilePlus,
  Folder,
  FolderOpen,
  FolderPlus,
  Lock,
  PanelRight,
  Pencil,
  RefreshCw,
  Search,
  Trash2,
  Upload,
  X,
} from "lucide-react";
import {
  EditorService,
  Entry,
  LocalFSService,
  SessionService,
  TransferService,
} from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import {
  buildRemoteURL,
  formatBytes,
  formatDateTime,
  joinLocalPath,
  joinRemotePath,
  parentLocalPath,
  parentRemotePath,
  splitPathSegments,
} from "../utils/format";
import { useAppStore } from "../stores/useAppStore";
import { ConnectionTab, SortField, useTabsStore } from "../stores/useTabsStore";

interface FilePaneProps {
  tab: ConnectionTab;
  side: "local" | "remote";
}

function renderEntryIcon(entry: Entry) {
  if (entry.isDir) {
    return <Folder className="w-4 h-4 shrink-0" style={{ color: "var(--folder)" }} />;
  }
  const lower = entry.name.toLowerCase();
  if (/\.(png|jpe?g|gif|webp|svg|ico)$/.test(lower)) {
    return <FileImage className="w-4 h-4 shrink-0" style={{ color: "var(--upload)" }} />;
  }
  if (/\.(zip|tar|gz|tgz|rar|7z|bz2)$/.test(lower)) {
    return <Archive className="w-4 h-4 shrink-0" style={{ color: "var(--warning)" }} />;
  }
  if (/\.(ts|tsx|js|jsx|go|py|rs|java|json|ya?ml|toml|xml|html|css|sh|conf|env|md|sql)$/.test(lower)) {
    return <FileCode2 className="w-4 h-4 shrink-0" style={{ color: "var(--primary)" }} />;
  }
  return <File className="w-4 h-4 shrink-0 opacity-60" />;
}

export const FilePane: React.FC<FilePaneProps> = ({ tab, side }) => {
  const dict = useI18n();
  const isRemote = side === "remote";
  const pane = tab[side];

  const {
    settings,
    viewMode,
    setViewMode,
    setActiveNav,
    focusedPane,
    setFocusedPane,
    setPreviewTarget,
    setChmodTarget,
    setDeleteTarget,
    addToast,
  } = useAppStore();

  const {
    navigateLocal,
    navigateRemote,
    goBack,
    goForward,
    refreshPane,
    updatePane,
    reconnectTab,
  } = useTabsStore();

  const [editingPath, setEditingPath] = useState(false);
  const [pathDraft, setPathDraft] = useState(pane.path);
  const [creatingKind, setCreatingKind] = useState<"folder" | "file" | null>(null);
  const [createName, setCreateName] = useState("");
  const [renamingPath, setRenamingPath] = useState<string>("");
  const [renameDraft, setRenameDraft] = useState("");
  const [contextMenu, setContextMenu] = useState<{ x: number; y: number; entry?: Entry } | null>(null);
  const [dropActive, setDropActive] = useState(false);
  const [dropTargetDir, setDropTargetDir] = useState<string>("");

  const scrollRef = useRef<HTMLDivElement>(null);
  const filterInputRef = useRef<HTMLInputElement>(null);
  const pathInputRef = useRef<HTMLInputElement>(null);
  const renameSubmittingRef = useRef(false);

  useEffect(() => {
    setPathDraft(pane.path);
  }, [pane.path]);

  useEffect(() => {
    const onShortcut = (ev: Event) => {
      const detail = (ev as CustomEvent<{ action: string; side?: string }>).detail;
      if (!detail || (detail.side && detail.side !== side)) return;
      if (focusedPane !== side) return;
      if (detail.action === "focus-filter") filterInputRef.current?.focus();
      if (detail.action === "focus-path") {
        setPathDraft(pane.path);
        setEditingPath(true);
        setTimeout(() => pathInputRef.current?.select(), 0);
      }
      if (detail.action === "new-folder") {
        setCreatingKind("folder");
        setCreateName("");
      }
      if (detail.action === "rename" && pane.selected.length === 1) {
        const target = pane.entries.find((e) => e.path === pane.selected[0]);
        if (target) {
          setRenamingPath(target.path);
          setRenameDraft(target.name);
        }
      }
    };
    window.addEventListener("ftpgo:pane-action", onShortcut);
    return () => window.removeEventListener("ftpgo:pane-action", onShortcut);
  }, [focusedPane, side, pane.path, pane.selected, pane.entries]);

  const visibleEntries = useMemo(() => {
    const q = pane.filter.trim().toLowerCase();
    const list = pane.entries.filter((e) => {
      if (!pane.showHidden && e.name.startsWith(".")) return false;
      if (q && !e.name.toLowerCase().includes(q)) return false;
      return true;
    });
    list.sort((a, b) => {
      if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
      let cmp = 0;
      switch (pane.sortField) {
        case "size":
          cmp = a.size - b.size;
          break;
        case "mode":
          cmp = a.mode.localeCompare(b.mode);
          break;
        case "modTime":
          cmp = (a.modTime || "").localeCompare(b.modTime || "");
          break;
        default:
          cmp = a.name.localeCompare(b.name, undefined, { sensitivity: "base" });
      }
      return pane.sortDir === "asc" ? cmp : -cmp;
    });
    return list;
  }, [pane.entries, pane.showHidden, pane.filter, pane.sortField, pane.sortDir]);

  const virtualizer = useVirtualizer({
    count: visibleEntries.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 34,
    overscan: 12,
  });

  const navigateTo = async (target: string) => {
    if (isRemote) await navigateRemote(tab.id, target);
    else await navigateLocal(tab.id, target);
  };

  const handleSort = (field: SortField) => {
    if (pane.sortField === field) {
      updatePane(tab.id, side, { sortDir: pane.sortDir === "asc" ? "desc" : "asc" });
    } else {
      updatePane(tab.id, side, { sortField: field, sortDir: "asc" });
    }
  };

  const handleRowClick = (e: React.MouseEvent, entry: Entry) => {
    setFocusedPane(side);
    const meta = e.metaKey || e.ctrlKey;
    if (e.shiftKey && pane.anchorPath) {
      const idxA = visibleEntries.findIndex((x) => x.path === pane.anchorPath);
      const idxB = visibleEntries.findIndex((x) => x.path === entry.path);
      if (idxA >= 0 && idxB >= 0) {
        const [start, end] = idxA < idxB ? [idxA, idxB] : [idxB, idxA];
        const range = visibleEntries.slice(start, end + 1).map((x) => x.path);
        updatePane(tab.id, side, { selected: range });
        return;
      }
    }
    if (meta) {
      const exists = pane.selected.includes(entry.path);
      const next = exists
        ? pane.selected.filter((p) => p !== entry.path)
        : [...pane.selected, entry.path];
      updatePane(tab.id, side, { selected: next, anchorPath: entry.path });
      return;
    }
    updatePane(tab.id, side, { selected: [entry.path], anchorPath: entry.path });
  };

  const handleRowDoubleClick = async (entry: Entry) => {
    if (entry.isDir) {
      await navigateTo(entry.path);
      return;
    }
    if (isRemote) {
      if (tab.sessionId) {
        setPreviewTarget({ sessionId: tab.sessionId, remotePath: entry.path });
      }
    } else {
      try {
        await LocalFSService.openInOS(entry.path);
      } catch (err) {
        addToast("error", formatErrorMessage(err, settings.language));
      }
    }
  };

  const handleSubmitCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    const name = createName.trim();
    if (!name || !creatingKind) return;
    try {
      if (isRemote) {
        if (!tab.sessionId) return;
        const target = joinRemotePath(pane.path, name);
        if (creatingKind === "folder") await SessionService.mkdir(tab.sessionId, target);
        else await SessionService.createFile(tab.sessionId, target);
      } else {
        const target = joinLocalPath(pane.path, name);
        if (creatingKind === "folder") await LocalFSService.mkdir(target);
        else await LocalFSService.createFile(target);
      }
      setCreatingKind(null);
      setCreateName("");
      await refreshPane(tab.id, side);
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const handleSubmitRename = async (entry: Entry) => {
    if (renameSubmittingRef.current) return;
    renameSubmittingRef.current = true;
    const nextName = renameDraft.trim();
    setRenamingPath("");
    try {
      if (!nextName || nextName === entry.name) return;
      if (isRemote) {
        if (!tab.sessionId) return;
        await SessionService.rename(
          tab.sessionId,
          entry.path,
          joinRemotePath(parentRemotePath(entry.path), nextName)
        );
      } else {
        await LocalFSService.rename(
          entry.path,
          joinLocalPath(parentLocalPath(entry.path), nextName)
        );
      }
      await refreshPane(tab.id, side);
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    } finally {
      renameSubmittingRef.current = false;
    }
  };

  const triggerTransfer = async (paths: string[], dir: "upload" | "download", targetDir?: string) => {
    if (!tab.sessionId || paths.length === 0) return;
    try {
      if (dir === "upload") {
        await TransferService.enqueueUpload(tab.sessionId, paths, targetDir || tab.remote.path);
      } else {
        await TransferService.enqueueDownload(tab.sessionId, paths, targetDir || tab.local.path);
      }
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const handleDragStart = (e: React.DragEvent, entry: Entry) => {
    const paths = pane.selected.includes(entry.path) ? pane.selected : [entry.path];
    e.dataTransfer.setData(
      "application/x-ftpgo-items",
      JSON.stringify({ sourceSide: side, tabId: tab.id, paths })
    );
    e.dataTransfer.effectAllowed = "copy";
  };

  const handleDropOnTarget = async (e: React.DragEvent, targetDir?: string) => {
    e.preventDefault();
    e.stopPropagation();
    setDropActive(false);
    setDropTargetDir("");

    const raw = e.dataTransfer.getData("application/x-ftpgo-items");
    if (!raw) return;
    try {
      const payload = JSON.parse(raw) as {
        sourceSide: "local" | "remote";
        tabId: string;
        paths: string[];
      };
      if (payload.tabId !== tab.id || payload.sourceSide === side) return;
      if (isRemote && payload.sourceSide === "local") {
        await triggerTransfer(payload.paths, "upload", targetDir || pane.path);
      } else if (!isRemote && payload.sourceSide === "remote") {
        await triggerTransfer(payload.paths, "download", targetDir || pane.path);
      }
    } catch {
      // ignore malformed drop payload
    }
  };

  const handleCopy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      addToast("success", dict.common.copied);
    } catch {
      // ignore
    }
  };

  const segments = splitPathSegments(pane.path, isRemote);
  const isFocused = focusedPane === side;
  const remoteDisconnected = isRemote && !tab.sessionId;

  return (
    <div
      onMouseDown={() => setFocusedPane(side)}
      onDragOver={(e) => {
        if (e.dataTransfer.types.includes("application/x-ftpgo-items")) {
          e.preventDefault();
          setDropActive(true);
        }
      }}
      onDragLeave={() => {
        setDropActive(false);
        setDropTargetDir("");
      }}
      onDrop={(e) => void handleDropOnTarget(e)}
      className="relative flex-1 flex flex-col min-w-0 h-full border-r last:border-r-0"
      style={{
        backgroundColor: "var(--bg-surface)",
        borderColor: "var(--border-color)",
      }}
    >
      {/* Top Focus Accent Bar */}
      <div
        className="h-[2px] w-full transition-colors"
        style={{ backgroundColor: isFocused ? "var(--primary)" : "transparent" }}
      />

      {/* Pane Header + Toolbar */}
      <div
        className="flex items-center justify-between px-3 h-10 shrink-0 border-b gap-2"
        style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-center gap-2 text-xs font-semibold min-w-0">
          <span
            className="w-2 h-2 rounded-full shrink-0"
            style={{
              backgroundColor: isRemote
                ? tab.status === "connected"
                  ? "var(--upload)"
                  : "var(--text-muted)"
                : "var(--navy)",
            }}
          />
          <span
            className="truncate"
            style={{ color: isFocused ? "var(--text-primary)" : "var(--text-secondary)" }}
          >
            {isRemote
              ? `${dict.pane.remoteTitle}${tab.siteSnapshot ? ` · ${tab.title}` : ""}`
              : dict.pane.localTitle}
          </span>
        </div>

        <div className="flex items-center gap-0.5 shrink-0">
          <button
            onClick={() => void goBack(tab.id, side)}
            disabled={pane.historyIdx <= 0}
            title={dict.pane.back}
            className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 disabled:opacity-30 cursor-pointer transition-colors"
          >
            <ArrowLeft className="w-3.5 h-3.5" />
          </button>
          <button
            onClick={() => void goForward(tab.id, side)}
            disabled={pane.historyIdx >= pane.history.length - 1}
            title={dict.pane.forward}
            className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 disabled:opacity-30 cursor-pointer transition-colors"
          >
            <ArrowRight className="w-3.5 h-3.5" />
          </button>
          <button
            onClick={() =>
              void navigateTo(isRemote ? parentRemotePath(pane.path) : parentLocalPath(pane.path))
            }
            disabled={remoteDisconnected}
            title={dict.pane.up}
            className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 disabled:opacity-30 cursor-pointer transition-colors"
          >
            <ArrowUp className="w-3.5 h-3.5" />
          </button>
          <button
            onClick={() => void refreshPane(tab.id, side)}
            disabled={remoteDisconnected}
            title={dict.common.refresh}
            className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 disabled:opacity-30 cursor-pointer transition-colors"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${pane.loading ? "animate-spin" : ""}`} />
          </button>
          <div className="w-px h-4 mx-1" style={{ backgroundColor: "var(--border-color)" }} />
          <button
            onClick={() => {
              setCreatingKind("folder");
              setCreateName("");
            }}
            disabled={remoteDisconnected}
            title={dict.pane.newFolder}
            className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 disabled:opacity-30 cursor-pointer transition-colors"
          >
            <FolderPlus className="w-3.5 h-3.5" />
          </button>
          <button
            onClick={() => {
              setCreatingKind("file");
              setCreateName("");
            }}
            disabled={remoteDisconnected}
            title={dict.pane.newFile}
            className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 disabled:opacity-30 cursor-pointer transition-colors"
          >
            <FilePlus className="w-3.5 h-3.5" />
          </button>
          <button
            onClick={() => updatePane(tab.id, side, { showHidden: !pane.showHidden })}
            title={dict.pane.showHidden}
            className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer transition-colors"
            style={{
              backgroundColor: pane.showHidden ? "var(--bg-selected)" : "transparent",
              color: pane.showHidden ? "var(--primary)" : "inherit",
            }}
          >
            {pane.showHidden ? <Eye className="w-3.5 h-3.5" /> : <EyeOff className="w-3.5 h-3.5" />}
          </button>

          {isRemote && (
            <>
              <div className="w-px h-4 mx-1" style={{ backgroundColor: "var(--border-color)" }} />
              <div
                className="inline-flex items-center p-0.5 rounded-lg border text-[11px]"
                style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
              >
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    setViewMode("dual");
                  }}
                  title={dict.topBar.dualPane}
                  className="flex items-center gap-1 px-2 h-6 rounded-md font-medium transition-all cursor-pointer"
                  style={{
                    backgroundColor: viewMode === "dual" ? "var(--bg-surface)" : "transparent",
                    color: viewMode === "dual" ? "var(--text-primary)" : "var(--text-secondary)",
                    boxShadow: viewMode === "dual" ? "var(--shadow-card)" : "none",
                  }}
                >
                  <Columns2 className="w-3 h-3" />
                  <span>{dict.pane.dualShort}</span>
                </button>
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    setViewMode("single");
                  }}
                  title={dict.topBar.singlePane}
                  className="flex items-center gap-1 px-2 h-6 rounded-md font-medium transition-all cursor-pointer"
                  style={{
                    backgroundColor: viewMode === "single" ? "var(--bg-surface)" : "transparent",
                    color: viewMode === "single" ? "var(--text-primary)" : "var(--text-secondary)",
                    boxShadow: viewMode === "single" ? "var(--shadow-card)" : "none",
                  }}
                >
                  <PanelRight className="w-3 h-3" />
                  <span>{dict.pane.singleShort}</span>
                </button>
              </div>
            </>
          )}
        </div>
      </div>

      {/* Breadcrumb / Editable Path + Filter */}
      <div
        className="flex items-center gap-2 px-3 h-11 shrink-0 border-b text-xs"
        style={{ backgroundColor: "var(--bg-sidebar)", borderColor: "var(--border-color)" }}
      >
        <div
          onClick={() => {
            if (!editingPath) {
              setPathDraft(pane.path);
              setEditingPath(true);
              setTimeout(() => pathInputRef.current?.focus(), 0);
            }
          }}
          className="ftpgo-input flex-1 flex items-center gap-0.5 px-2.5 h-7 rounded-lg min-w-0 overflow-x-auto no-scrollbar cursor-text"
        >
          {editingPath ? (
            <form
              className="w-full"
              onSubmit={(e) => {
                e.preventDefault();
                setEditingPath(false);
                if (pathDraft.trim()) void navigateTo(pathDraft.trim());
              }}
            >
              <input
                ref={pathInputRef}
                value={pathDraft}
                onChange={(e) => setPathDraft(e.target.value)}
                onBlur={() => setEditingPath(false)}
                onKeyDown={(e) => {
                  if (e.key === "Escape") setEditingPath(false);
                }}
                className="w-full bg-transparent outline-none font-mono text-xs"
              />
            </form>
          ) : (
            segments.map((seg, i) => {
              const isLast = i === segments.length - 1;
              return (
                <React.Fragment key={seg.fullPath}>
                  {i > 0 && seg.label !== "/" && (
                    <ChevronRight className="w-3 h-3 opacity-35 shrink-0" />
                  )}
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      void navigateTo(seg.fullPath);
                    }}
                    className={`px-1.5 py-0.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 shrink-0 cursor-pointer font-mono text-[11.5px] transition-colors ${
                      isLast ? "font-semibold text-[var(--text-primary)]" : "text-[var(--text-secondary)]"
                    }`}
                  >
                    {seg.label}
                  </button>
                </React.Fragment>
              );
            })
          )}
        </div>

        <div className="ftpgo-input flex items-center gap-1.5 px-2.5 h-7 rounded-lg w-40 shrink-0">
          <Search className="w-3 h-3 opacity-45 shrink-0" />
          <input
            ref={filterInputRef}
            value={pane.filter}
            onChange={(e) => updatePane(tab.id, side, { filter: e.target.value })}
            placeholder={dict.pane.filterPlaceholder}
            className="w-full bg-transparent outline-none text-xs"
          />
          {pane.filter && (
            <button
              type="button"
              onClick={() => updatePane(tab.id, side, { filter: "" })}
              className="opacity-50 hover:opacity-100 cursor-pointer"
            >
              <X className="w-3 h-3" />
            </button>
          )}
        </div>
      </div>

      {/* Inline Create Bar */}
      {creatingKind && (
        <form
          onSubmit={handleSubmitCreate}
          className="flex items-center gap-2 px-3 py-2 border-b text-xs"
          style={{ backgroundColor: "var(--bg-selected)", borderColor: "var(--border-color)" }}
        >
          <span className="font-medium">
            {creatingKind === "folder" ? dict.pane.newFolder : dict.pane.newFile}:
          </span>
          <input
            autoFocus
            value={createName}
            onChange={(e) => setCreateName(e.target.value)}
            placeholder={
              creatingKind === "folder" ? dict.pane.folderNamePlaceholder : dict.pane.fileNamePlaceholder
            }
            onKeyDown={(e) => {
              if (e.key === "Escape") setCreatingKind(null);
            }}
            className="ftpgo-input flex-1 h-7 px-2.5 rounded-md outline-none"
          />
          <button type="submit" className="ftpgo-btn-primary px-3 h-7 rounded-md font-medium cursor-pointer">
            {dict.common.create}
          </button>
          <button
            type="button"
            onClick={() => setCreatingKind(null)}
            className="ftpgo-btn-secondary px-2.5 h-7 rounded-md cursor-pointer"
          >
            {dict.common.cancel}
          </button>
        </form>
      )}

      {/* Table Header */}
      <div
        className="flex items-center px-3.5 h-8 border-b text-[11px] font-semibold uppercase tracking-wider shrink-0"
        style={{
          backgroundColor: "var(--bg-surface)",
          borderColor: "var(--border-color)",
          color: "var(--text-muted)",
        }}
      >
        <button
          onClick={() => handleSort("name")}
          className="flex-1 flex items-center gap-1 text-left cursor-pointer hover:text-[var(--text-primary)]"
        >
          <span>{dict.pane.colName}</span>
          {pane.sortField === "name" &&
            (pane.sortDir === "asc" ? <ArrowUp className="w-3 h-3" /> : <ArrowDown className="w-3 h-3" />)}
        </button>
        <button
          onClick={() => handleSort("size")}
          className="w-20 flex items-center justify-end gap-1 cursor-pointer hover:text-[var(--text-primary)]"
        >
          <span>{dict.pane.colSize}</span>
        </button>
        {isRemote && (
          <button
            onClick={() => handleSort("mode")}
            className="w-16 flex items-center justify-center gap-1 cursor-pointer hover:text-[var(--text-primary)]"
          >
            <span>{dict.pane.colMode}</span>
          </button>
        )}
        <button
          onClick={() => handleSort("modTime")}
          className="w-36 flex items-center justify-end gap-1 cursor-pointer hover:text-[var(--text-primary)]"
        >
          <span>{dict.pane.colModified}</span>
        </button>
      </div>

      {/* Body */}
      {remoteDisconnected ? (
        <div
          className="flex-1 flex flex-col items-center justify-center gap-3 p-6 text-xs"
          style={{ color: "var(--text-muted)" }}
        >
          <div>{tab.statusMsg || dict.pane.notConnected}</div>
          {tab.siteSnapshot ? (
            <button
              onClick={() => void reconnectTab(tab.id)}
              className="ftpgo-btn-primary px-4 h-8 rounded-lg font-medium cursor-pointer"
            >
              {dict.pane.reconnectBtn}
            </button>
          ) : (
            <button
              onClick={() => setActiveNav("sites")}
              className="ftpgo-btn-secondary px-4 h-8 rounded-lg font-medium cursor-pointer"
            >
              {dict.pane.goToSites}
            </button>
          )}
        </div>
      ) : pane.error ? (
        <div className="flex-1 flex flex-col items-center justify-center gap-3 p-6 text-xs text-red-500">
          <div>{pane.error}</div>
          <button
            onClick={() => void refreshPane(tab.id, side)}
            className="ftpgo-btn-secondary px-3.5 h-8 rounded-lg cursor-pointer"
          >
            {dict.common.refresh}
          </button>
        </div>
      ) : (
        <div
          ref={scrollRef}
          onContextMenu={(e) => {
            e.preventDefault();
            setContextMenu({ x: e.clientX, y: e.clientY });
          }}
          className="flex-1 overflow-y-auto relative"
        >
          {visibleEntries.length === 0 ? (
            <div className="h-full flex items-center justify-center text-xs" style={{ color: "var(--text-muted)" }}>
              {pane.loading ? dict.common.loading : dict.common.empty}
            </div>
          ) : (
            <div style={{ height: `${virtualizer.getTotalSize()}px`, position: "relative", width: "100%" }}>
              {virtualizer.getVirtualItems().map((vRow) => {
                const entry = visibleEntries[vRow.index];
                if (!entry) return null;
                const selected = pane.selected.includes(entry.path);
                const isDropFolder = dropTargetDir === entry.path;

                return (
                  <div
                    key={entry.path}
                    draggable={!renamingPath}
                    onDragStart={(e) => handleDragStart(e, entry)}
                    onDragOver={(e) => {
                      if (entry.isDir && e.dataTransfer.types.includes("application/x-ftpgo-items")) {
                        e.preventDefault();
                        e.stopPropagation();
                        setDropTargetDir(entry.path);
                      }
                    }}
                    onDrop={(e) => {
                      if (entry.isDir) void handleDropOnTarget(e, entry.path);
                    }}
                    onClick={(e) => handleRowClick(e, entry)}
                    onDoubleClick={() => void handleRowDoubleClick(entry)}
                    onContextMenu={(e) => {
                      e.preventDefault();
                      e.stopPropagation();
                      if (!pane.selected.includes(entry.path)) {
                        updatePane(tab.id, side, { selected: [entry.path], anchorPath: entry.path });
                      }
                      setContextMenu({ x: e.clientX, y: e.clientY, entry });
                    }}
                    className="group absolute top-0 left-0 w-full flex items-center px-3.5 h-[34px] text-[12.5px] cursor-default transition-colors hover:bg-black/[0.03] dark:hover:bg-white/[0.035]"
                    style={{
                      transform: `translateY(${vRow.start}px)`,
                      backgroundColor: isDropFolder
                        ? "rgba(37,123,255,0.22)"
                        : selected
                        ? "var(--bg-selected)"
                        : "transparent",
                      boxShadow: selected ? "inset 2.5px 0 0 var(--primary)" : "none",
                    }}
                  >
                    <div className="flex-1 flex items-center gap-2.5 min-w-0 pr-2">
                      {renderEntryIcon(entry)}
                      {renamingPath === entry.path ? (
                        <input
                          autoFocus
                          value={renameDraft}
                          onChange={(e) => setRenameDraft(e.target.value)}
                          onBlur={() => void handleSubmitRename(entry)}
                          onKeyDown={(e) => {
                            if (e.key === "Enter") void handleSubmitRename(entry);
                            if (e.key === "Escape") setRenamingPath("");
                          }}
                          onClick={(e) => e.stopPropagation()}
                          className="ftpgo-input flex-1 h-6 px-2 rounded-md outline-none text-xs"
                        />
                      ) : (
                        <span className="truncate flex-1">{entry.name}</span>
                      )}

                      {/* Hover Quick Actions */}
                      {!renamingPath && tab.sessionId && (
                        <div className="opacity-0 group-hover:opacity-100 flex items-center gap-0.5 transition-opacity shrink-0">
                          {isRemote && !entry.isDir && (
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                setPreviewTarget({ sessionId: tab.sessionId, remotePath: entry.path });
                              }}
                              title={dict.pane.previewEdit}
                              className="p-1 rounded hover:bg-black/8 dark:hover:bg-white/10 cursor-pointer"
                            >
                              <Eye className="w-3.5 h-3.5 opacity-75" />
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              void triggerTransfer([entry.path], isRemote ? "download" : "upload");
                            }}
                            title={isRemote ? dict.pane.download : dict.pane.upload}
                            className="p-1 rounded hover:bg-black/8 dark:hover:bg-white/10 cursor-pointer"
                          >
                            {isRemote ? (
                              <Download className="w-3.5 h-3.5" style={{ color: "var(--download)" }} />
                            ) : (
                              <Upload className="w-3.5 h-3.5" style={{ color: "var(--upload)" }} />
                            )}
                          </button>
                        </div>
                      )}
                    </div>
                    <div className="w-20 text-right tabular-nums text-[11.5px]" style={{ color: "var(--text-secondary)" }}>
                      {entry.isDir ? "--" : formatBytes(entry.size)}
                    </div>
                    {isRemote && (
                      <div className="w-16 text-center font-mono text-[11px]" style={{ color: "var(--text-muted)" }}>
                        {entry.mode || "--"}
                      </div>
                    )}
                    <div className="w-36 text-right tabular-nums text-[11.5px]" style={{ color: "var(--text-secondary)" }}>
                      {formatDateTime(entry.modTime)}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      {/* Drop Overlay */}
      {dropActive && (
        <div
          className="pointer-events-none absolute inset-2.5 rounded-xl border-2 border-dashed flex items-center justify-center text-sm font-semibold backdrop-blur-[1px]"
          style={{
            borderColor: "var(--primary)",
            backgroundColor: "rgba(37, 123, 255, 0.08)",
            color: "var(--primary)",
          }}
        >
          {isRemote ? dict.pane.upload : dict.pane.download}
        </div>
      )}

      {/* Context Menu */}
      {contextMenu && (
        <div
          className="fixed inset-0 z-50"
          onClick={() => setContextMenu(null)}
          onContextMenu={(e) => {
            e.preventDefault();
            setContextMenu(null);
          }}
        >
          <div
            className="ftpgo-menu-enter fixed p-1 rounded-xl border min-w-[190px] text-xs"
            style={{
              left: Math.min(contextMenu.x, window.innerWidth - 210),
              top: Math.min(contextMenu.y, window.innerHeight - 300),
              backgroundColor: "var(--bg-elevated)",
              borderColor: "var(--border-color)",
            }}
          >
            {contextMenu.entry && (
              <>
                {isRemote ? (
                  <button
                    onClick={() => {
                      const paths = pane.selected.length ? pane.selected : [contextMenu.entry!.path];
                      void triggerTransfer(paths, "download");
                      setContextMenu(null);
                    }}
                    className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer font-medium"
                  >
                    <Download className="w-3.5 h-3.5" style={{ color: "var(--download)" }} />
                    <span>{dict.pane.download}</span>
                  </button>
                ) : (
                  <button
                    disabled={!tab.sessionId}
                    onClick={() => {
                      const paths = pane.selected.length ? pane.selected : [contextMenu.entry!.path];
                      void triggerTransfer(paths, "upload");
                      setContextMenu(null);
                    }}
                    className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 disabled:opacity-40 cursor-pointer font-medium"
                  >
                    <Upload className="w-3.5 h-3.5" style={{ color: "var(--upload)" }} />
                    <span>{dict.pane.upload}</span>
                  </button>
                )}

                {isRemote && !contextMenu.entry.isDir && tab.sessionId && (
                  <>
                    <button
                      onClick={() => {
                        setPreviewTarget({ sessionId: tab.sessionId, remotePath: contextMenu.entry!.path });
                        setContextMenu(null);
                      }}
                      className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                    >
                      <Eye className="w-3.5 h-3.5" />
                      <span>{dict.pane.previewEdit}</span>
                    </button>
                    <button
                      onClick={async () => {
                        const targetPath = contextMenu.entry!.path;
                        setContextMenu(null);
                        try {
                          await EditorService.openWithExternalEditor(tab.sessionId, targetPath, "");
                        } catch (err) {
                          addToast("error", formatErrorMessage(err, settings.language));
                        }
                      }}
                      className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                    >
                      <Edit3 className="w-3.5 h-3.5" />
                      <span>{dict.pane.externalEdit}</span>
                    </button>
                  </>
                )}

                {!isRemote && (
                  <>
                    <button
                      onClick={() => {
                        void LocalFSService.openInOS(contextMenu.entry!.path);
                        setContextMenu(null);
                      }}
                      className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                    >
                      <FolderOpen className="w-3.5 h-3.5" />
                      <span>{dict.pane.openLocal}</span>
                    </button>
                    <button
                      onClick={() => {
                        void LocalFSService.revealInFileManager(contextMenu.entry!.path);
                        setContextMenu(null);
                      }}
                      className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                    >
                      <Folder className="w-3.5 h-3.5" />
                      <span>{dict.pane.revealLocal}</span>
                    </button>
                  </>
                )}

                <div className="my-1 border-t" style={{ borderColor: "var(--border-color)" }} />

                <button
                  onClick={() => {
                    setRenamingPath(contextMenu.entry!.path);
                    setRenameDraft(contextMenu.entry!.name);
                    setContextMenu(null);
                  }}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <Pencil className="w-3.5 h-3.5" />
                  <span>{dict.common.rename}</span>
                </button>

                {isRemote && tab.sessionId && tab.siteSnapshot?.protocol === "sftp" && (
                  <button
                    onClick={() => {
                      const paths = pane.selected.length ? pane.selected : [contextMenu.entry!.path];
                      setChmodTarget({
                        sessionId: tab.sessionId,
                        paths,
                        initialMode: contextMenu.entry!.mode || "0644",
                      });
                      setContextMenu(null);
                    }}
                    className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                  >
                    <Lock className="w-3.5 h-3.5" />
                    <span>{dict.pane.chmod}</span>
                  </button>
                )}

                <button
                  onClick={() => {
                    void handleCopy(contextMenu.entry!.path);
                    setContextMenu(null);
                  }}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <Copy className="w-3.5 h-3.5" />
                  <span>{dict.pane.copyPath}</span>
                </button>

                {isRemote && tab.siteSnapshot && (
                  <button
                    onClick={() => {
                      const url = buildRemoteURL(
                        tab.siteSnapshot!.protocol,
                        tab.siteSnapshot!.username,
                        tab.siteSnapshot!.host,
                        tab.siteSnapshot!.port,
                        contextMenu.entry!.path
                      );
                      void handleCopy(url);
                      setContextMenu(null);
                    }}
                    className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                  >
                    <Copy className="w-3.5 h-3.5" />
                    <span>{dict.pane.copyUrl}</span>
                  </button>
                )}

                <div className="my-1 border-t" style={{ borderColor: "var(--border-color)" }} />

                <button
                  onClick={() => {
                    const paths = pane.selected.length ? pane.selected : [contextMenu.entry!.path];
                    setDeleteTarget({
                      scope: side,
                      sessionId: tab.sessionId,
                      paths,
                      isProd: isRemote && tab.envTag === "prod",
                    });
                    setContextMenu(null);
                  }}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left text-red-600 dark:text-red-400 hover:bg-red-500/10 cursor-pointer"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                  <span>{dict.common.delete}</span>
                </button>
              </>
            )}

            {!contextMenu.entry && (
              <>
                <button
                  onClick={() => {
                    setCreatingKind("folder");
                    setCreateName("");
                    setContextMenu(null);
                  }}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <FolderPlus className="w-3.5 h-3.5" />
                  <span>{dict.pane.newFolder}</span>
                </button>
                <button
                  onClick={() => {
                    setCreatingKind("file");
                    setCreateName("");
                    setContextMenu(null);
                  }}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <FilePlus className="w-3.5 h-3.5" />
                  <span>{dict.pane.newFile}</span>
                </button>
                <button
                  onClick={() => {
                    void refreshPane(tab.id, side);
                    setContextMenu(null);
                  }}
                  className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <RefreshCw className="w-3.5 h-3.5" />
                  <span>{dict.common.refresh}</span>
                </button>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  );
};
