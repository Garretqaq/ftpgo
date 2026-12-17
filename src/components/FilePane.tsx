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
  Eye,
  EyeOff,
  File,
  FileCode2,
  FileImage,
  FilePlus,
  Folder,
  FolderOpen,
  FolderPlus,
  Loader2,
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
import {
  ConnectionTab,
  findRemoteEntryByPath,
  getRemoteEntryAt,
  SortField,
  useTabsStore,
} from "../stores/useTabsStore";

const nameCollator = new Intl.Collator(undefined, { sensitivity: "base" });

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
    reloadRemoteView,
    loadRemotePage,
    cancelRemoteLoad,
    goBack,
    goForward,
    refreshPane,
    updatePane,
    reconnectTab,
  } = useTabsStore();

  const [editingPath, setEditingPath] = useState(false);
  const [pathDraft, setPathDraft] = useState(pane.path);
  const [filterDraft, setFilterDraft] = useState(pane.filter);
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
  const filterTimerRef = useRef<number | null>(null);

  useEffect(() => {
    setPathDraft(pane.path);
  }, [pane.path]);

  useEffect(() => {
    setFilterDraft(pane.filter);
  }, [pane.filter]);

  useEffect(() => {
    return () => {
      if (filterTimerRef.current !== null) {
        window.clearTimeout(filterTimerRef.current);
      }
    };
  }, []);

  const visibleLocalEntries = useMemo(() => {
    if (isRemote) return [] as Entry[];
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
          cmp = nameCollator.compare(a.name, b.name);
      }
      return pane.sortDir === "asc" ? cmp : -cmp;
    });
    return list;
  }, [isRemote, pane.entries, pane.showHidden, pane.filter, pane.sortField, pane.sortDir]);

  const rowCount = isRemote ? pane.matchCount : visibleLocalEntries.length;

  const selectedSet = useMemo(() => new Set(pane.selected), [pane.selected]);
  const excludedSet = useMemo(() => new Set(pane.excludedPaths), [pane.excludedPaths]);

  const selectedCount = pane.selectAllMode
    ? Math.max(0, rowCount - pane.excludedPaths.length)
    : pane.selected.length;

  const isPathSelected = (p: string) =>
    pane.selectAllMode ? !excludedSet.has(p) : selectedSet.has(p);

  const virtualizer = useVirtualizer({
    count: rowCount,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 34,
    overscan: 12,
  });

  const virtualItems = virtualizer.getVirtualItems();

  useEffect(() => {
    if (!isRemote || !tab.sessionId || pane.matchCount === 0 || virtualItems.length === 0) {
      return;
    }
    const first = virtualItems[0]!.index;
    const last = virtualItems[virtualItems.length - 1]!.index;
    const totalPages = Math.ceil(pane.matchCount / pane.pageSize);
    const minPage = Math.max(0, Math.floor(first / pane.pageSize) - 1);
    const maxPage = Math.min(totalPages - 1, Math.floor(last / pane.pageSize) + 1);
    for (let p = minPage; p <= maxPage; p++) {
      if (!pane.pageCache[p]) {
        void loadRemotePage(tab.id, p);
      }
    }
  }, [
    isRemote,
    tab.id,
    tab.sessionId,
    pane.matchCount,
    pane.pageSize,
    pane.pageCache,
    virtualItems,
    loadRemotePage,
  ]);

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
      if (detail.action === "select-all") {
        if (isRemote) {
          updatePane(tab.id, "remote", {
            selectAllMode: true,
            excludedPaths: [],
            selected: [],
          });
        } else {
          updatePane(tab.id, "local", {
            selectAllMode: false,
            excludedPaths: [],
            selected: visibleLocalEntries.map((e) => e.path),
          });
        }
      }
      if (detail.action === "rename" && pane.selected.length === 1 && !pane.selectAllMode) {
        const target = isRemote
          ? findRemoteEntryByPath(pane, pane.selected[0]!)
          : pane.entries.find((e) => e.path === pane.selected[0]);
        if (target) {
          setRenamingPath(target.path);
          setRenameDraft(target.name);
        }
      }
    };
    window.addEventListener("ftpgo:pane-action", onShortcut);
    return () => window.removeEventListener("ftpgo:pane-action", onShortcut);
  }, [
    focusedPane,
    side,
    isRemote,
    tab.id,
    pane,
    visibleLocalEntries,
    updatePane,
  ]);

  const navigateTo = async (target: string) => {
    if (isRemote) await navigateRemote(tab.id, target);
    else await navigateLocal(tab.id, target);
  };

  const handleFilterInputChange = (val: string) => {
    setFilterDraft(val);
    if (filterTimerRef.current !== null) {
      window.clearTimeout(filterTimerRef.current);
    }
    filterTimerRef.current = window.setTimeout(() => {
      filterTimerRef.current = null;
      updatePane(tab.id, side, { filter: val, selectAllMode: false, excludedPaths: [], selected: [] });
      if (isRemote && tab.sessionId) {
        void reloadRemoteView(tab.id, false);
      }
    }, 150);
  };

  const clearFilterImmediate = () => {
    if (filterTimerRef.current !== null) {
      window.clearTimeout(filterTimerRef.current);
      filterTimerRef.current = null;
    }
    setFilterDraft("");
    updatePane(tab.id, side, { filter: "", selectAllMode: false, excludedPaths: [], selected: [] });
    if (isRemote && tab.sessionId) {
      void reloadRemoteView(tab.id, false);
    }
  };

  const handleSort = (field: SortField) => {
    const nextDir =
      pane.sortField === field ? (pane.sortDir === "asc" ? "desc" : "asc") : "asc";
    updatePane(tab.id, side, { sortField: field, sortDir: nextDir });
    if (isRemote && tab.sessionId) {
      void reloadRemoteView(tab.id, false);
    }
  };

  const findIndexInCache = (targetPath: string): number => {
    for (const pageIdx of pane.pageOrder) {
      const items = pane.pageCache[pageIdx];
      if (!items) continue;
      const offset = items.findIndex((x) => x.path === targetPath);
      if (offset >= 0) return pageIdx * pane.pageSize + offset;
    }
    return -1;
  };

  const handleRowClick = (e: React.MouseEvent, entry: Entry, rowIndex: number) => {
    setFocusedPane(side);
    const meta = e.metaKey || e.ctrlKey;
    if (e.shiftKey && pane.anchorPath) {
      if (isRemote) {
        const idxA = findIndexInCache(pane.anchorPath);
        const idxB = rowIndex;
        if (idxA >= 0 && idxB >= 0) {
          const [start, end] = idxA < idxB ? [idxA, idxB] : [idxB, idxA];
          const range: string[] = [];
          for (let i = start; i <= end; i++) {
            const it = getRemoteEntryAt(pane, i);
            if (it) range.push(it.path);
          }
          if (range.length > 0) {
            updatePane(tab.id, side, {
              selected: range,
              selectAllMode: false,
              excludedPaths: [],
            });
            return;
          }
        }
      } else {
        const idxA = visibleLocalEntries.findIndex((x) => x.path === pane.anchorPath);
        const idxB = rowIndex;
        if (idxA >= 0 && idxB >= 0) {
          const [start, end] = idxA < idxB ? [idxA, idxB] : [idxB, idxA];
          const range = visibleLocalEntries.slice(start, end + 1).map((x) => x.path);
          updatePane(tab.id, side, {
            selected: range,
            selectAllMode: false,
            excludedPaths: [],
          });
          return;
        }
      }
    }
    if (meta) {
      if (pane.selectAllMode) {
        const excluded = excludedSet.has(entry.path);
        const nextExcluded = excluded
          ? pane.excludedPaths.filter((p) => p !== entry.path)
          : [...pane.excludedPaths, entry.path];
        updatePane(tab.id, side, { excludedPaths: nextExcluded, anchorPath: entry.path });
        return;
      }
      const exists = selectedSet.has(entry.path);
      const next = exists
        ? pane.selected.filter((p) => p !== entry.path)
        : [...pane.selected, entry.path];
      updatePane(tab.id, side, { selected: next, anchorPath: entry.path });
      return;
    }
    updatePane(tab.id, side, {
      selected: [entry.path],
      anchorPath: entry.path,
      selectAllMode: false,
      excludedPaths: [],
    });
  };

  const handleRowDoubleClick = async (entry: Entry) => {
    if (entry.isDir) {
      await navigateTo(entry.path);
      return;
    }
    if (isRemote) {
      if (tab.sessionId) {
        setPreviewTarget({
          scope: "remote",
          sessionId: tab.sessionId,
          path: entry.path,
          siteName: tab.title,
        });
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
        setCreatingKind(null);
        setCreateName("");
        await reloadRemoteView(tab.id, false);
      } else {
        const target = joinLocalPath(pane.path, name);
        if (creatingKind === "folder") await LocalFSService.mkdir(target);
        else await LocalFSService.createFile(target);
        setCreatingKind(null);
        setCreateName("");
        await refreshPane(tab.id, side);
      }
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
        await reloadRemoteView(tab.id, false);
      } else {
        await LocalFSService.rename(
          entry.path,
          joinLocalPath(parentLocalPath(entry.path), nextName)
        );
        await refreshPane(tab.id, side);
      }
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    } finally {
      renameSubmittingRef.current = false;
    }
  };

  const resolveSelectedPaths = async (fallbackEntry?: Entry): Promise<string[]> => {
    if (isRemote && pane.selectAllMode && tab.sessionId) {
      const resolved = await SessionService.resolveRemoteSelection(
        tab.sessionId,
        pane.path,
        pane.filter,
        pane.showHidden,
        pane.excludedPaths
      );
      return resolved ?? [];
    }
    if (pane.selected.length > 0) return pane.selected;
    return fallbackEntry ? [fallbackEntry.path] : [];
  };

  const triggerTransfer = async (paths: string[], dir: "upload" | "download", targetDir?: string) => {
    if (!tab.sessionId || paths.length === 0) return;
    try {
      if (dir === "upload") {
        await TransferService.enqueueUpload(tab.sessionId, paths, targetDir || tab.remote.path);
      } else {
        const defaultDest =
          viewMode === "single"
            ? tab.siteSnapshot?.defaultLocalDir || settings.defaultDownloadDir.trim() || tab.local.path
            : tab.local.path || settings.defaultDownloadDir.trim();
        await TransferService.enqueueDownload(tab.sessionId, paths, targetDir || defaultDest || "");
      }
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const handleDragStart = (e: React.DragEvent, entry: Entry) => {
    if (isRemote && pane.selectAllMode && !excludedSet.has(entry.path)) {
      e.dataTransfer.setData(
        "application/x-ftpgo-items",
        JSON.stringify({
          sourceSide: side,
          tabId: tab.id,
          paths: [],
          selectAllMode: true,
          remotePath: pane.path,
          filter: pane.filter,
          showHidden: pane.showHidden,
          excludedPaths: pane.excludedPaths,
        })
      );
      e.dataTransfer.effectAllowed = "copy";
      return;
    }
    const paths = selectedSet.has(entry.path) ? pane.selected : [entry.path];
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
        selectAllMode?: boolean;
        remotePath?: string;
        filter?: string;
        showHidden?: boolean;
        excludedPaths?: string[];
      };
      if (payload.tabId !== tab.id || payload.sourceSide === side) return;
      let resolvedPaths = payload.paths;
      if (payload.selectAllMode && payload.sourceSide === "remote" && tab.sessionId) {
        resolvedPaths =
          (await SessionService.resolveRemoteSelection(
            tab.sessionId,
            payload.remotePath || tab.remote.path,
            payload.filter || "",
            Boolean(payload.showHidden),
            payload.excludedPaths || []
          )) ?? [];
      }
      if (isRemote && payload.sourceSide === "local") {
        await triggerTransfer(resolvedPaths, "upload", targetDir || pane.path);
      } else if (!isRemote && payload.sourceSide === "remote") {
        await triggerTransfer(resolvedPaths, "download", targetDir || pane.path);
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
  const totalItemsCount = isRemote ? pane.totalCount : pane.entries.length;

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
            onClick={() => void refreshPane(tab.id, side, true)}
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
            onClick={() => {
              const nextShowHidden = !pane.showHidden;
              updatePane(tab.id, side, {
                showHidden: nextShowHidden,
                selectAllMode: false,
                excludedPaths: [],
                selected: [],
              });
              if (isRemote && tab.sessionId) {
                void reloadRemoteView(tab.id, false);
              }
            }}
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
            value={filterDraft}
            onChange={(e) => handleFilterInputChange(e.target.value)}
            placeholder={dict.pane.filterPlaceholder}
            className="w-full bg-transparent outline-none text-xs"
          />
          {filterDraft && (
            <button
              type="button"
              onClick={clearFilterImmediate}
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
          {pane.sortField === "size" &&
            (pane.sortDir === "asc" ? <ArrowUp className="w-3 h-3" /> : <ArrowDown className="w-3 h-3" />)}
        </button>
        {isRemote && (
          <button
            onClick={() => handleSort("mode")}
            className="w-16 flex items-center justify-center gap-1 cursor-pointer hover:text-[var(--text-primary)]"
          >
            <span>{dict.pane.colMode}</span>
            {pane.sortField === "mode" &&
              (pane.sortDir === "asc" ? <ArrowUp className="w-3 h-3" /> : <ArrowDown className="w-3 h-3" />)}
          </button>
        )}
        <button
          onClick={() => handleSort("modTime")}
          className="w-36 flex items-center justify-end gap-1 cursor-pointer hover:text-[var(--text-primary)]"
        >
          <span>{dict.pane.colModified}</span>
          {pane.sortField === "modTime" &&
            (pane.sortDir === "asc" ? <ArrowUp className="w-3 h-3" /> : <ArrowDown className="w-3 h-3" />)}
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
            onClick={() => void refreshPane(tab.id, side, true)}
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
          {isRemote && pane.loading && rowCount > 0 && (
            <div
              className="sticky top-2 z-10 mx-auto w-fit px-3 py-1 rounded-full border shadow-sm flex items-center gap-2 text-xs backdrop-blur-sm"
              style={{
                backgroundColor: "var(--bg-elevated)",
                borderColor: "var(--border-color)",
                color: "var(--text-secondary)",
              }}
            >
              <Loader2 className="w-3.5 h-3.5 animate-spin" style={{ color: "var(--primary)" }} />
              <span>
                {pane.loadingProgressCount > 0
                  ? dict.pane.loadingRemoteCount.replace("{count}", String(pane.loadingProgressCount))
                  : dict.common.loading}
              </span>
              <button
                type="button"
                onClick={() => void cancelRemoteLoad(tab.id)}
                className="px-2 py-0.5 rounded bg-red-500/10 text-red-500 hover:bg-red-500/20 font-medium cursor-pointer"
              >
                {dict.pane.cancelLoad}
              </button>
            </div>
          )}

          {rowCount === 0 ? (
            <div className="h-full flex flex-col items-center justify-center gap-3 text-xs" style={{ color: "var(--text-muted)" }}>
              {pane.loading ? (
                <>
                  <Loader2 className="w-5 h-5 animate-spin" style={{ color: "var(--primary)" }} />
                  <div>
                    {isRemote && pane.loadingProgressCount > 0
                      ? dict.pane.loadingRemoteCount.replace("{count}", String(pane.loadingProgressCount))
                      : dict.common.loading}
                  </div>
                  {isRemote && (
                    <button
                      type="button"
                      onClick={() => void cancelRemoteLoad(tab.id)}
                      className="ftpgo-btn-secondary px-3 h-7 rounded-lg text-xs cursor-pointer"
                    >
                      {dict.pane.cancelLoad}
                    </button>
                  )}
                </>
              ) : (
                dict.common.empty
              )}
            </div>
          ) : (
            <div style={{ height: `${virtualizer.getTotalSize()}px`, position: "relative", width: "100%" }}>
              {virtualItems.map((vRow) => {
                const entry = isRemote
                  ? getRemoteEntryAt(pane, vRow.index)
                  : visibleLocalEntries[vRow.index];

                if (!entry) {
                  return (
                    <div
                      key={`placeholder-${vRow.index}`}
                      className="absolute top-0 left-0 w-full flex items-center px-3.5 h-[34px]"
                      style={{ transform: `translateY(${vRow.start}px)` }}
                    >
                      <div
                        className="h-3.5 w-48 rounded animate-pulse"
                        style={{ backgroundColor: "var(--bg-subtle)" }}
                      />
                    </div>
                  );
                }

                const selected = isPathSelected(entry.path);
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
                    onClick={(e) => handleRowClick(e, entry, vRow.index)}
                    onDoubleClick={() => void handleRowDoubleClick(entry)}
                    onContextMenu={(e) => {
                      e.preventDefault();
                      e.stopPropagation();
                      if (!isPathSelected(entry.path)) {
                        updatePane(tab.id, side, {
                          selected: [entry.path],
                          anchorPath: entry.path,
                          selectAllMode: false,
                          excludedPaths: [],
                        });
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
                      {!renamingPath && (
                        <div className="opacity-0 group-hover:opacity-100 flex items-center gap-0.5 transition-opacity shrink-0">
                          {!entry.isDir && (isRemote ? Boolean(tab.sessionId) : true) && (
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                if (isRemote) {
                                  if (!tab.sessionId) return;
                                  setPreviewTarget({
                                    scope: "remote",
                                    sessionId: tab.sessionId,
                                    path: entry.path,
                                    siteName: tab.title,
                                  });
                                } else {
                                  setPreviewTarget({ scope: "local", path: entry.path });
                                }
                              }}
                              title={dict.pane.previewEdit}
                              className="p-1 rounded hover:bg-black/8 dark:hover:bg-white/10 cursor-pointer"
                            >
                              <Eye className="w-3.5 h-3.5 opacity-75" />
                            </button>
                          )}
                          {tab.sessionId && (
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
                          )}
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

      {/* Footer Status Bar */}
      <div
        className="h-6 px-3 border-t shrink-0 flex items-center justify-between text-[11px] tabular-nums"
        style={{
          backgroundColor: "var(--bg-sidebar)",
          borderColor: "var(--border-color)",
          color: "var(--text-muted)",
        }}
      >
        <div className="flex items-center gap-2 truncate">
          <span>
            {pane.filter.trim() || (!pane.showHidden && totalItemsCount !== rowCount)
              ? dict.pane.statusFiltered
                  .replace("{match}", rowCount.toLocaleString())
                  .replace("{total}", totalItemsCount.toLocaleString())
              : dict.pane.statusItems.replace("{total}", totalItemsCount.toLocaleString())}
          </span>
          {selectedCount > 0 && (
            <>
              <span>·</span>
              <span style={{ color: "var(--primary)" }}>
                {dict.pane.statusSelected.replace("{count}", selectedCount.toLocaleString())}
              </span>
            </>
          )}
        </div>
        {isRemote && tab.sessionId && (
          <div className="flex items-center gap-1.5 shrink-0">
            <span>{pane.fromCache ? dict.pane.statusCached : dict.pane.statusLive}</span>
            {pane.loadElapsedMs > 0 && <span>· {pane.loadElapsedMs}ms</span>}
          </div>
        )}
      </div>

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
                      const fallback = contextMenu.entry!;
                      setContextMenu(null);
                      void (async () => {
                        const paths = await resolveSelectedPaths(fallback);
                        await triggerTransfer(paths, "download");
                      })();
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
                  <button
                    onClick={() => {
                      setPreviewTarget({
                        scope: "remote",
                        sessionId: tab.sessionId,
                        path: contextMenu.entry!.path,
                        siteName: tab.title,
                      });
                      setContextMenu(null);
                    }}
                    className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                  >
                    <Eye className="w-3.5 h-3.5" />
                    <span>{dict.pane.previewEdit}</span>
                  </button>
                )}

                {!isRemote && (
                  <>
                    {!contextMenu.entry.isDir && (
                      <button
                        onClick={() => {
                          setPreviewTarget({ scope: "local", path: contextMenu.entry!.path });
                          setContextMenu(null);
                        }}
                        className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                      >
                        <Eye className="w-3.5 h-3.5" />
                        <span>{dict.pane.previewEdit}</span>
                      </button>
                    )}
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
                      const fallback = contextMenu.entry!;
                      setContextMenu(null);
                      void (async () => {
                        const paths = await resolveSelectedPaths(fallback);
                        setChmodTarget({
                          sessionId: tab.sessionId,
                          paths,
                          initialMode: fallback.mode || "0644",
                        });
                      })();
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
                    const fallback = contextMenu.entry!;
                    setContextMenu(null);
                    void (async () => {
                      const paths = await resolveSelectedPaths(fallback);
                      setDeleteTarget({
                        scope: side,
                        sessionId: tab.sessionId,
                        paths,
                        isProd: isRemote && tab.envTag === "prod",
                      });
                    })();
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
                    void refreshPane(tab.id, side, true);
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
