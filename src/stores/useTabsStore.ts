import { create } from "zustand";
import {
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

export interface PaneState {
  path: string;
  entries: Entry[];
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
  local: PaneState;
  remote: PaneState;
}

function createPaneState(initialPath: string, showHidden: boolean): PaneState {
  return {
    path: initialPath,
    entries: [],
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

let homeDirCache = "";

async function resolveHomeDir(): Promise<string> {
  if (homeDirCache) return homeDirCache;
  try {
    homeDirCache = await LocalFSService.getHomeDir();
  } catch {
    homeDirCache = "/";
  }
  return homeDirCache;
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

  navigateLocal: (tabId: string, targetPath: string, pushHistory?: boolean) => Promise<void>;
  navigateRemote: (tabId: string, targetPath: string, pushHistory?: boolean) => Promise<void>;
  goBack: (tabId: string, side: "local" | "remote") => Promise<void>;
  goForward: (tabId: string, side: "local" | "remote") => Promise<void>;
  refreshPane: (tabId: string, side: "local" | "remote") => Promise<void>;
  updatePane: (tabId: string, side: "local" | "remote", patch: Partial<PaneState>) => void;
}

export const useTabsStore = create<TabsState>((set, get) => ({
  tabs: [],
  activeTabId: "",

  initDefaultTab: async () => {
    if (get().tabs.length > 0) return;
    await get().newBlankTab();
  },

  newBlankTab: async () => {
    const home = await resolveHomeDir();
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
      local: createPaneState(home, showHidden),
      remote: createPaneState("/", showHidden),
    };
    set((s) => ({ tabs: [...s.tabs, tab], activeTabId: id }));
    await get().navigateLocal(id, home, false);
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
      site.username !== "anonymous"
    ) {
      useAppStore.getState().setPasswordPromptSite(site);
      return;
    }
    const lang = useAppStore.getState().settings.language;
    const active = get().tabs.find((t) => t.id === get().activeTabId);
    let targetTabId =
      reuseCurrentIfIdle && active && active.status === "idle" && !active.sessionId
        ? active.id
        : await get().newBlankTab();

    const localInit = site.defaultLocalDir || (await resolveHomeDir());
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
        await get().navigateRemote(tabId, tab.remote.path, false);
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

  navigateRemote: async (tabId, targetPath, pushHistory = true) => {
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab || !tab.sessionId) return;
    get().updatePane(tabId, "remote", { loading: true, error: "" });
    try {
      const entries = await SessionService.listRemoteDir(tab.sessionId, targetPath);
      set((s) => ({
        tabs: s.tabs.map((t) => {
          if (t.id !== tabId) return t;
          let history = t.remote.history;
          let historyIdx = t.remote.historyIdx;
          if (pushHistory && targetPath !== history[historyIdx]) {
            history = [...history.slice(0, historyIdx + 1), targetPath];
            historyIdx = history.length - 1;
          }
          return {
            ...t,
            remote: {
              ...t.remote,
              path: targetPath,
              entries: entries ?? [],
              loading: false,
              error: "",
              history,
              historyIdx,
              selected: [],
              anchorPath: "",
            },
          };
        }),
      }));
    } catch (e) {
      const lang = useAppStore.getState().settings.language;
      get().updatePane(tabId, "remote", {
        loading: false,
        error: formatErrorMessage(e, lang),
      });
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

  refreshPane: async (tabId, side) => {
    const tab = get().tabs.find((t) => t.id === tabId);
    if (!tab) return;
    if (side === "local") {
      await get().navigateLocal(tabId, tab.local.path, false);
    } else if (tab.sessionId) {
      await get().navigateRemote(tabId, tab.remote.path, false);
    }
  },

  updatePane: (tabId, side, patch) => {
    set((s) => ({
      tabs: s.tabs.map((t) =>
        t.id === tabId ? { ...t, [side]: { ...t[side], ...patch } } : t
      ),
    }));
  },
}));
