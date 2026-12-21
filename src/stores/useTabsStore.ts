import { create } from "zustand";
import {
  Capabilities,
  DirLoadProgressEvent,
  Entry,
  LocalFSService,
  SessionService,
  SessionStatus,
  SiteConfig,
  SiteSecrets,
} from "../mygo";
import { formatErrorMessage } from "../i18n";
import { useAppStore } from "./useAppStore";

export type SortField = "name" | "size" | "mode" | "modTime";
export type SortDir = "asc" | "desc";

export const REMOTE_PAGE_SIZE = 300;
const MAX_CACHED_PAGES = 15;

export interface PaneState {
  path: string;
  entries: Entry[];
  pageSize: number;
  pageCache: Record<number, Entry[]>;
  pageOrder: number[];
  totalCount: number;
  matchCount: number;
  fromCache: boolean;
  loadElapsedMs: number;
  loadingProgressCount: number;
  requestSeq: number;
  selectAllMode: boolean;
  excludedPaths: string[];
  loading: boolean;
  error: string;
  history: string[];
  historyIdx: number;
  selected: string[];
  anchorPath: string;
  filter: string;
  showHidden: boolean;
  sortField: SortField;
  sortDir: SortDir;
}

function createPaneState(initialPath: string, showHidden: boolean): PaneState {
  return {
    path: initialPath,
    entries: [],
    pageSize: REMOTE_PAGE_SIZE,
    pageCache: {},
    pageOrder: [],
    totalCount: 0,
    matchCount: 0,
    fromCache: false,
    loadElapsedMs: 0,
    loadingProgressCount: 0,
    requestSeq: 0,
    selectAllMode: false,
    excludedPaths: [],
    loading: false,
    error: "",
    history: [initialPath],
    historyIdx: 0,
    selected: [],
    anchorPath: "",
    filter: "",
    showHidden,
    sortField: "name",
    sortDir: "asc",
  };
}

function putPageLRU(
  cache: Record<number, Entry[]>,
  order: number[],
  pageIndex: number,
  items: Entry[]
): { pageCache: Record<number, Entry[]>; pageOrder: number[] } {
  const nextCache: Record<number, Entry[]> = { ...cache, [pageIndex]: items };
  const nextOrder = order.filter((idx) => idx !== pageIndex);
  nextOrder.push(pageIndex);
  while (nextOrder.length > MAX_CACHED_PAGES) {
    const evicted = nextOrder.shift();
    if (evicted !== undefined) {
      delete nextCache[evicted];
    }
  }
  return { pageCache: nextCache, pageOrder: nextOrder };
}

export function getRemoteEntryAt(pane: PaneState, index: number): Entry | undefined {
  const pageIdx = Math.floor(index / pane.pageSize);
  const offset = index % pane.pageSize;
  return pane.pageCache[pageIdx]?.[offset];
}

export function findRemoteEntryByPath(pane: PaneState, targetPath: string): Entry | undefined {
  for (const pageIdx of pane.pageOrder) {
    const items = pane.pageCache[pageIdx];
    if (!items) continue;
    const found = items.find((e) => e.path === targetPath);
    if (found) return found;
  }
  return undefined;
}

const inflightRemotePages = new Set<string>();

export interface ConnectionTab {
  id: string;
  title: string;
  siteId: string;
  siteSnapshot: SiteConfig | null;
  color: string;
  envTag: string;
  sessionId: string;
  status: SessionStatus | "idle";
  statusMsg: string;
  capabilities: Capabilities | null;
  local: PaneState;
  remote: PaneState;
}

let systemDownloadsDirCache = "";

async function resolveSystemDownloadsDir(): Promise<string> {
  if (systemDownloadsDirCache) return systemDownloadsDirCache;
  try {
    systemDownloadsDirCache = await LocalFSService.getDownloadsDir();
  } catch {
    try {
      systemDownloadsDirCache = await LocalFSService.getHomeDir();
    } catch {
      systemDownloadsDirCache = "/";
    }
  }
  return systemDownloadsDirCache;
}

export async function resolveDefaultLocalDir(): Promise<string> {
  const custom = useAppStore.getState().settings.defaultDownloadDir?.trim();
  if (custom) return custom;
  return resolveSystemDownloadsDir();
}

interface TabsState {
  tabs: ConnectionTab[];
  activeTabId: string;

  initDefaultTab: () => Promise<void>;
  newBlankTab: () => Promise<string>;
  duplicateTab: (tabId: string) => Promise<void>;
  closeTab: (tabId: string) => Promise<void>;
  closeOtherTabs: (tabId: string) => Promise<void>;
  setActiveTab: (tabId: string) => void;
  reorderTabs: (fromId: string, toId: string) => void;

  connectSiteInTab: (site: SiteConfig, secrets?: SiteSecrets, reuseCurrentIfIdle?: boolean) => Promise<void>;
  quickConnectInTab: (site: SiteConfig, secrets: SiteSecrets) => Promise<void>;
  reconnectTab: (tabId: string) => Promise<void>;
  applySessionState: (sessionId: string, status: SessionStatus, remotePath: string, msg?: string) => void;
  applyDirLoadProgress: (ev: DirLoadProgressEvent) => void;

  navigateLocal: (tabId: string, targetPath: string, pushHistory?: boolean) => Promise<void>;
  navigateRemote: (tabId: string, targetPath: string, pushHistory?: boolean, forceRefresh?: boolean) => Promise<void>;
  reloadRemoteView: (tabId: string, forceRefresh?: boolean) => Promise<void>;
  loadRemotePage: (tabId: string, pageIndex: number) => Promise<void>;
  cancelRemoteLoad: (tabId: string) => Promise<void>;
  goBack: (tabId: string, side: "local" | "remote") => Promise<void>;
  goForward: (tabId: string, side: "local" | "remote") => Promise<void>;
  refreshPane: (tabId: string, side: "local" | "remote", force?: boolean) => Promise<void>;
  updatePane: (tabId: string, side: "local" | "remote", patch: Partial<PaneState>) => void;
  syncDefaultLocalDir: (nextDir: string) => Promise<void>;
}

function isCanceledError(err: unknown): boolean {
  const msg = String(err ?? "").toLowerCase();
  return msg.includes("context canceled") || msg.includes("canceled");
}

export const useTabsStore = create<TabsState>((set, get) => ({
  tabs: [],
  activeTabId: "",

  initDefaultTab: async () => {
    if (get().tabs.length > 0) return;
    await get().newBlankTab();
  },

  newBlankTab: async () => {
    const defaultLocal = await resolveDefaultLocalDir();
    const showHidden = useAppStore.getState().settings.showHiddenFiles;
    const id = `tab-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
    const tab: ConnectionTab = {
      id,
      title: useAppStore.getState().settings.language === "en-US" ? "New Tab" : "新标签页",
      siteId: "",
      siteSnapshot: null,
      color: "#257BFF",
      envTag: "",
      sessionId: "",
      status: "idle",
      statusMsg: "",
      capabilities: null,
      local: createPaneState(defaultLocal, showHidden),
      remote: createPaneState("/", showHidden),
    };
    set((s) => ({ tabs: [...s.tabs, tab], activeTabId: id }));
    await get().navigateLocal(id, defaultLocal, false);
    return id;
  },

  duplicateTab: async (tabId) => {
    const src = get().tabs.find((t) => t.id === tabId);
    if (!src) return;
    if (src.siteSnapshot && src.siteId) {
      await get().connectSiteInTab(src.siteSnapshot, {}, false);
      return;
    }
    await get().newBlankTab();
  },

  closeTab: async (tabId) => {
    const target = get().tabs.find((t) => t.id === tabId);
    if (target?.sessionId) {
      try {
        await SessionService.disconnect(target.sessionId);
      } catch {
        // ignore disconnect errors on close
      }
    }
    set((s) => {
      const remaining = s.tabs.filter((t) => t.id !== tabId);
      let nextActive = s.activeTabId;
      if (s.activeTabId === tabId) {
        const idx = s.tabs.findIndex((t) => t.id === tabId);
        nextActive = remaining[Math.max(0, idx - 1)]?.id ?? "";
      }
      return { tabs: remaining, activeTabId: nextActive };
    });
    if (get().tabs.length === 0) {
      await get().newBlankTab();
    }
  },

  closeOtherTabs: async (tabId) => {
    const others = get().tabs.filter((t) => t.id !== tabId);
    for (const t of others) {
      if (t.sessionId) {
        try {
          await SessionService.disconnect(t.sessionId);
        } catch {
          // ignore
        }
      }
    }
    set((s) => ({
      tabs: s.tabs.filter((t) => t.id === tabId),
      activeTabId: tabId,
    }));
  },

  setActiveTab: (tabId) => {
    useAppStore.getState().setActiveNav("workspace");
    set({ activeTabId: tabId });
  },

  reorderTabs: (fromId, toId) => {
    if (fromId === toId) return;
    set((s) => {
      const fromIdx = s.tabs.findIndex((t) => t.id === fromId);
      const toIdx = s.tabs.findIndex((t) => t.id === toId);
      if (fromIdx < 0 || toIdx < 0) return s;
      const next = [...s.tabs];
      const [moved] = next.splice(fromIdx, 1);
      if (!moved) return s;
      next.splice(toIdx, 0, moved);
      return { tabs: next };
    });
  },

  connectSiteInTab: async (site, secrets = {}, reuseCurrentIfIdle = true) => {
    if (
      site.authType === "password" &&
      !site.hasPassword &&
      !secrets.password &&
      Boolean(site.username) &&
      site.username !== "anonymous"
    ) {
      useAppStore.getState().setPasswordPromptSite(site);
      return;
    }
    const lang = useAppStore.getState().settings.language;
    const active = get().tabs.find((t) => t.id === get().activeTabId);
    const targetTabId =
      reuseCurrentIfIdle && active && active.status === "idle" && !active.sessionId
        ? active.id
        : await get().newBlankTab();

    const localInit = site.defaultLocalDir || (await resolveDefaultLocalDir());
    const remoteInit = site.defaultRemoteDir || "/";

    useAppStore.getState().setActiveNav("workspace");
    set((s) => ({
      activeTabId: targetTabId,
      tabs: s.tabs.map((t) =>
        t.id === targetTabId
          ? {
              ...t,
              title: site.name || site.host,
              siteId: site.id,
              siteSnapshot: site,
              color: site.color || "#257BFF",
              envTag: site.envTag || "",
              status: "connecting",
              statusMsg: "",
            }
          : t
      ),
    }));

    void get().navigateLocal(targetTabId, localInit, false);

    try {
      const info = await SessionService.connect(site.id, secrets);
      if (!info) return;
      set((s) => ({
        tabs: s.tabs.map((t) =>
          t.id === targetTabId
            ? {
                ...t,
                sessionId: info.sessionId,
                status: "connected",
                capabilities: info.capabilities ?? null,
                remote: { ...t.remote, path: info.remotePath || remoteInit, error: "" },
              }
            : t
        ),
      }));
      await get().navigateRemote(targetTabId, info.remotePath || remoteInit, false);
      await useAppStore.getState().refreshSites();
    } catch (e) {
      const msg = formatErrorMessage(e, lang);
      set((s) => ({
        tabs: s.tabs.map((t) =>
          t.id === targetTabId ? { ...t, status: "error", statusMsg: msg } : t
        ),
      }));
      useAppStore.getState().addToast("error", msg);
    }
  },

  quickConnectInTab: async (site, secrets) => {
    const lang = useAppStore.getState().settings.language;
    const active = get().tabs.find((t) => t.id === get().activeTabId);
    const targetTabId =
      active && active.status === "idle" && !active.sessionId ? active.id : await get().newBlankTab();

    useAppStore.getState().setActiveNav("workspace");
    set((s) => ({
      activeTabId: targetTabId,
      tabs: s.tabs.map((t) =>
        t.id === targetTabId
          ? {
              ...t,
              title: site.name || site.host,
              siteId: "",
              siteSnapshot: site,
              color: "#257BFF",
              envTag: "",
              status: "connecting",
              statusMsg: "",
            }
          : t
      ),
    }));

    try {
      const info = await SessionService.quickConnect(site, secrets);
      if (!info) return;
      set((s) => ({
        tabs: s.tabs.map((t) =>
          t.id === targetTabId
            ? {
                ...t,
                sessionId: info.sessionId,
                siteSnapshot: info.site,
                status: "connected",
                capabilities: info.capabilities ?? null,
                remote: { ...t.remote, path: info.remotePath || "/", error: "" },
              }
            : t
        ),
      }));
      await get().navigateRemote(targetTabId, info.remotePath || "/", false);
    } catch (e) {
      const msg = formatErrorMessage(e, lang);
      set((s) => ({
        tabs: s.tabs.map((t) =>
          t.id === targetTabId ? { ...t, status: "error", statusMsg: msg } : t
        ),
      }));
      useAppStore.getState().addToast("error", msg);
    }
  },

  reconnectTab: async (tabId) => {
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab) return;
    if (tab.sessionId) {
      try {
        await SessionService.reconnect(tab.sessionId);
        // Capabilities are a protocol-level guarantee, but a reconnected session
        // is a fresh client: refresh them before the UI re-enables actions.
        try {
          const caps = await SessionService.capabilities(tab.sessionId);
          set((s) => ({
            tabs: s.tabs.map((t) => (t.id === tabId ? { ...t, capabilities: caps } : t)),
          }));
        } catch {
          // Keep the previous declaration when the session just went away.
        }
        await get().navigateRemote(tabId, tab.remote.path, false, true);
        return;
      } catch (e) {
        const lang = useAppStore.getState().settings.language;
        useAppStore.getState().addToast("error", formatErrorMessage(e, lang));
        return;
      }
    }
    if (tab.siteId && tab.siteSnapshot) {
      await get().connectSiteInTab(tab.siteSnapshot, {}, false);
    }
  },

  applySessionState: (sessionId, status, remotePath, msg = "") => {
    set((s) => ({
      tabs: s.tabs.map((t) =>
        t.sessionId === sessionId
          ? {
              ...t,
              status,
              statusMsg: msg,
              remote: remotePath ? { ...t.remote, path: remotePath } : t.remote,
            }
          : t
      ),
    }));
  },

  applyDirLoadProgress: (ev) => {
    set((s) => ({
      tabs: s.tabs.map((t) =>
        t.sessionId === ev.sessionId
          ? {
              ...t,
              remote: {
                ...t.remote,
                loadingProgressCount: ev.done ? 0 : ev.loaded,
              },
            }
          : t
      ),
    }));
  },

  navigateLocal: async (tabId, targetPath, pushHistory = true) => {
    get().updatePane(tabId, "local", { loading: true, error: "" });
    try {
      const entries = await LocalFSService.listLocalDir(targetPath);
      set((s) => ({
        tabs: s.tabs.map((t) => {
          if (t.id !== tabId) return t;
          let history = t.local.history;
          let historyIdx = t.local.historyIdx;
          if (pushHistory && targetPath !== history[historyIdx]) {
            history = [...history.slice(0, historyIdx + 1), targetPath];
            historyIdx = history.length - 1;
          }
          return {
            ...t,
            local: {
              ...t.local,
              path: targetPath,
              entries: entries ?? [],
              loading: false,
              error: "",
              history,
              historyIdx,
              selected: [],
              anchorPath: "",
              selectAllMode: false,
              excludedPaths: [],
            },
          };
        }),
      }));
    } catch (e) {
      const lang = useAppStore.getState().settings.language;
      get().updatePane(tabId, "local", {
        loading: false,
        error: formatErrorMessage(e, lang),
      });
    }
  },

  navigateRemote: async (tabId, targetPath, pushHistory = true, forceRefresh = false) => {
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab || !tab.sessionId) return;

    const reqSeq = tab.remote.requestSeq + 1;
    const isSamePath = targetPath === tab.remote.path;
    const queryFilter = isSamePath ? tab.remote.filter : "";

    set((s) => ({
      tabs: s.tabs.map((t) =>
        t.id === tabId
          ? {
              ...t,
              remote: {
                ...t.remote,
                requestSeq: reqSeq,
                loading: true,
                loadingProgressCount: 0,
                error: "",
                ...(isSamePath
                  ? {}
                  : {
                      filter: "",
                      pageCache: {},
                      pageOrder: [],
                      totalCount: 0,
                      matchCount: 0,
                      selected: [],
                      anchorPath: "",
                      selectAllMode: false,
                      excludedPaths: [],
                    }),
              },
            }
          : t
      ),
    }));

    try {
      const page = await SessionService.queryRemoteDir({
        sessionId: tab.sessionId,
        path: targetPath,
        forceRefresh,
        filter: queryFilter,
        showHidden: tab.remote.showHidden,
        sortField: tab.remote.sortField,
        sortDir: tab.remote.sortDir,
        offset: 0,
        limit: REMOTE_PAGE_SIZE,
      });

      set((s) => ({
        tabs: s.tabs.map((t) => {
          if (t.id !== tabId) return t;
          if (t.remote.requestSeq !== reqSeq) return t;
          const resolvedPath = page.path || targetPath;
          let history = t.remote.history;
          let historyIdx = t.remote.historyIdx;
          if (pushHistory && resolvedPath !== history[historyIdx]) {
            history = [...history.slice(0, historyIdx + 1), resolvedPath];
            historyIdx = history.length - 1;
          }
          const lru = putPageLRU({}, [], 0, page.items ?? []);
          return {
            ...t,
            remote: {
              ...t.remote,
              path: resolvedPath,
              entries: [],
              pageCache: lru.pageCache,
              pageOrder: lru.pageOrder,
              totalCount: page.totalCount ?? 0,
              matchCount: page.matchCount ?? 0,
              fromCache: Boolean(page.fromCache),
              loadElapsedMs: page.loadElapsedMs ?? 0,
              loadingProgressCount: 0,
              loading: false,
              error: "",
              history,
              historyIdx,
              selected: [],
              anchorPath: "",
              selectAllMode: false,
              excludedPaths: [],
            },
          };
        }),
      }));
    } catch (e) {
      const latest = get().tabs.find((t) => t.id === tabId);
      if (!latest || latest.remote.requestSeq !== reqSeq) return;
      if (isCanceledError(e)) {
        get().updatePane(tabId, "remote", {
          loading: false,
          loadingProgressCount: 0,
        });
        return;
      }
      const lang = useAppStore.getState().settings.language;
      get().updatePane(tabId, "remote", {
        loading: false,
        loadingProgressCount: 0,
        error: formatErrorMessage(e, lang),
      });
    }
  },

  reloadRemoteView: async (tabId, forceRefresh = false) => {
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab || !tab.sessionId) return;

    const reqSeq = tab.remote.requestSeq + 1;
    get().updatePane(tabId, "remote", {
      requestSeq: reqSeq,
      loading: forceRefresh,
      loadingProgressCount: 0,
      error: "",
    });

    try {
      const page = await SessionService.queryRemoteDir({
        sessionId: tab.sessionId,
        path: tab.remote.path,
        forceRefresh,
        filter: tab.remote.filter,
        showHidden: tab.remote.showHidden,
        sortField: tab.remote.sortField,
        sortDir: tab.remote.sortDir,
        offset: 0,
        limit: REMOTE_PAGE_SIZE,
      });

      set((s) => ({
        tabs: s.tabs.map((t) => {
          if (t.id !== tabId) return t;
          if (t.remote.requestSeq !== reqSeq) return t;
          const lru = putPageLRU({}, [], 0, page.items ?? []);
          return {
            ...t,
            remote: {
              ...t.remote,
              path: page.path || t.remote.path,
              pageCache: lru.pageCache,
              pageOrder: lru.pageOrder,
              totalCount: page.totalCount ?? 0,
              matchCount: page.matchCount ?? 0,
              fromCache: Boolean(page.fromCache),
              loadElapsedMs: page.loadElapsedMs ?? 0,
              loadingProgressCount: 0,
              loading: false,
              error: "",
            },
          };
        }),
      }));
    } catch (e) {
      const latest = get().tabs.find((t) => t.id === tabId);
      if (!latest || latest.remote.requestSeq !== reqSeq) return;
      if (isCanceledError(e)) {
        get().updatePane(tabId, "remote", { loading: false, loadingProgressCount: 0 });
        return;
      }
      const lang = useAppStore.getState().settings.language;
      get().updatePane(tabId, "remote", {
        loading: false,
        loadingProgressCount: 0,
        error: formatErrorMessage(e, lang),
      });
    }
  },

  loadRemotePage: async (tabId, pageIndex) => {
    if (pageIndex < 0) return;
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab || !tab.sessionId) return;
    if (tab.remote.pageCache[pageIndex]) return;
    const totalPages = Math.ceil(tab.remote.matchCount / tab.remote.pageSize);
    if (pageIndex >= totalPages) return;

    const reqSeq = tab.remote.requestSeq;
    const inflightKey = `${tabId}:${reqSeq}:${pageIndex}`;
    if (inflightRemotePages.has(inflightKey)) return;
    inflightRemotePages.add(inflightKey);

    try {
      const page = await SessionService.queryRemoteDir({
        sessionId: tab.sessionId,
        path: tab.remote.path,
        forceRefresh: false,
        filter: tab.remote.filter,
        showHidden: tab.remote.showHidden,
        sortField: tab.remote.sortField,
        sortDir: tab.remote.sortDir,
        offset: pageIndex * tab.remote.pageSize,
        limit: tab.remote.pageSize,
      });

      set((s) => ({
        tabs: s.tabs.map((t) => {
          if (t.id !== tabId) return t;
          if (t.remote.requestSeq !== reqSeq) return t;
          const lru = putPageLRU(
            t.remote.pageCache,
            t.remote.pageOrder,
            pageIndex,
            page.items ?? []
          );
          return {
            ...t,
            remote: {
              ...t.remote,
              pageCache: lru.pageCache,
              pageOrder: lru.pageOrder,
              totalCount: page.totalCount ?? t.remote.totalCount,
              matchCount: page.matchCount ?? t.remote.matchCount,
            },
          };
        }),
      }));
    } catch {
      // Ignore transient page prefetch errors; scroll/retry will re-fetch if needed
    } finally {
      inflightRemotePages.delete(inflightKey);
    }
  },

  cancelRemoteLoad: async (tabId) => {
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab || !tab.sessionId) return;
    get().updatePane(tabId, "remote", {
      requestSeq: tab.remote.requestSeq + 1,
      loading: false,
      loadingProgressCount: 0,
    });
    try {
      await SessionService.cancelRemoteList(tab.sessionId);
    } catch {
      // ignore cancel errors
    }
  },

  goBack: async (tabId, side) => {
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab) return;
    const pane = tab[side];
    if (pane.historyIdx <= 0) return;
    const nextIdx = pane.historyIdx - 1;
    const target = pane.history[nextIdx];
    if (!target) return;
    get().updatePane(tabId, side, { historyIdx: nextIdx });
    if (side === "local") {
      await get().navigateLocal(tabId, target, false);
    } else {
      await get().navigateRemote(tabId, target, false);
    }
  },

  goForward: async (tabId, side) => {
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab) return;
    const pane = tab[side];
    if (pane.historyIdx >= pane.history.length - 1) return;
    const nextIdx = pane.historyIdx + 1;
    const target = pane.history[nextIdx];
    if (!target) return;
    get().updatePane(tabId, side, { historyIdx: nextIdx });
    if (side === "local") {
      await get().navigateLocal(tabId, target, false);
    } else {
      await get().navigateRemote(tabId, target, false);
    }
  },

  refreshPane: async (tabId, side, force = true) => {
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab) return;
    if (side === "local") {
      await get().navigateLocal(tabId, tab.local.path, false);
    } else if (tab.sessionId) {
      await get().navigateRemote(tabId, tab.remote.path, false, force);
    }
  },

  updatePane: (tabId, side, patch) => {
    set((s) => ({
      tabs: s.tabs.map((t) =>
        t.id === tabId ? { ...t, [side]: { ...t[side], ...patch } } : t
      ),
    }));
  },

  syncDefaultLocalDir: async (nextDir) => {
    const resolved = nextDir.trim() || (await resolveSystemDownloadsDir());
    const candidates = get().tabs.filter(
      (t) => !t.siteSnapshot?.defaultLocalDir && t.local.history.length <= 1
    );
    await Promise.all(
      candidates.map(async (t) => {
        set((s) => ({
          tabs: s.tabs.map((item) =>
            item.id === t.id
              ? {
                  ...item,
                  local: {
                    ...item.local,
                    history: [resolved],
                    historyIdx: 0,
                  },
                }
              : item
          ),
        }));
        await get().navigateLocal(t.id, resolved, false);
      })
    );
  },
}));
