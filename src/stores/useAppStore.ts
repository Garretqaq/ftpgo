import { create } from "zustand";
import {
  AppInfo,
  AppSettings,
  ConflictPrompt,
  HostKeyPrompt,
  SiteConfig,
  SiteGroup,
  SiteService,
  AppService,
  UpdateService,
  Status as UpdateStatus,
} from "../mygo";

export interface ToastItem {
  id: string;
  kind: "info" | "success" | "warning" | "error";
  message: string;
  actionLabel?: string;
  onAction?: () => void;
}

export type PreviewTarget =
  | { scope: "remote"; sessionId: string; path: string; siteName?: string }
  | { scope: "local"; path: string };

export interface ChmodTarget {
  sessionId: string;
  paths: string[];
  initialMode: string;
}

export interface DeleteTarget {
  scope: "local" | "remote";
  sessionId?: string;
  paths: string[];
  isProd?: boolean;
}

export type NavSection = "sites" | "workspace" | "transfers" | "logs" | "settings";
export type SettingsCat = "general" | "appearance" | "transfer" | "updates" | "about";

interface AppState {
  settings: AppSettings;
  appInfo: AppInfo | null;
  groups: SiteGroup[];
  sites: SiteConfig[];
  activeNav: NavSection;
  sidebarOpen: boolean;
  viewMode: "dual" | "single";
  drawerOpen: boolean;
  drawerTab: "queue" | "logs";
  quickConnectOpen: boolean;
  focusedPane: "local" | "remote";
  siteSearch: string;

  siteModalOpen: boolean;
  editingSite: SiteConfig | null;
  settingsOpen: boolean;
  settingsCategory: SettingsCat;
  previewTarget: PreviewTarget | null;
  chmodTarget: ChmodTarget | null;
  deleteTarget: DeleteTarget | null;
  conflictQueue: ConflictPrompt[];
  hostKeyQueue: HostKeyPrompt[];
  passwordPromptSite: SiteConfig | null;
  toasts: ToastItem[];
  updateStatus: UpdateStatus | null;

  initApp: () => Promise<void>;
  refreshSites: () => Promise<void>;
  setActiveNav: (nav: NavSection) => void;
  updateSettings: (next: AppSettings) => Promise<void>;
  cycleTheme: () => Promise<void>;
  toggleLanguage: () => Promise<void>;
  setSidebarOpen: (v: boolean) => void;
  setViewMode: (v: "dual" | "single") => void;
  setDrawerOpen: (v: boolean) => void;
  setDrawerTab: (t: "queue" | "logs") => void;
  setQuickConnectOpen: (v: boolean) => void;
  setFocusedPane: (p: "local" | "remote") => void;
  setSiteSearch: (q: string) => void;
  openSiteModal: (site?: SiteConfig | null) => void;
  closeSiteModal: () => void;
  setSettingsOpen: (v: boolean) => void;
  setSettingsCategory: (cat: SettingsCat) => void;
  setPreviewTarget: (t: PreviewTarget | null) => void;
  setChmodTarget: (t: ChmodTarget | null) => void;
  setDeleteTarget: (t: DeleteTarget | null) => void;
  pushConflict: (p: ConflictPrompt) => void;
  shiftConflict: (conflictId: string) => void;
  pushHostKey: (p: HostKeyPrompt) => void;
  shiftHostKey: (promptId: string) => void;
  setPasswordPromptSite: (site: SiteConfig | null) => void;
  addToast: (kind: ToastItem["kind"], message: string, actionLabel?: string, onAction?: () => void) => void;
  removeToast: (id: string) => void;

  setUpdateStatus: (status: UpdateStatus) => void;
  refreshUpdateStatus: () => Promise<void>;
  checkForUpdate: () => Promise<void>;
  startUpdateDownload: () => Promise<void>;
  cancelUpdateDownload: () => Promise<void>;
  clearUpdateDownload: () => Promise<void>;
  installUpdate: () => Promise<void>;
  ignoreUpdate: (version: string) => Promise<void>;
  clearIgnoredUpdate: () => Promise<void>;
}

const defaultSettings: AppSettings = {
  theme: "system",
  language: "zh-CN",
  maxConcurrency: 3,
  defaultConflictAction: "ask",
  defaultDownloadDir: "",
  showHiddenFiles: false,
  keepAliveSeconds: 30,
  windowBounds: { width: 1280, height: 820 },
  updateCheckEnabled: true,
  updateAutoDownload: false,
  updateCheckInterval: "24h",
  updateIgnoredVersion: "",
};

export function applyDomTheme(theme: string) {
  const root = document.documentElement;
  const prefersDark =
    typeof window !== "undefined" && window.matchMedia?.("(prefers-color-scheme: dark)").matches;
  const useDark = theme === "dark" || (theme === "system" && prefersDark);
  root.classList.toggle("dark", useDark);
}

export const useAppStore = create<AppState>((set, get) => ({
  settings: defaultSettings,
  appInfo: null,
  groups: [],
  sites: [],
  activeNav: "sites",
  sidebarOpen: true,
  viewMode: "dual",
  drawerOpen: true,
  drawerTab: "queue",
  quickConnectOpen: false,
  focusedPane: "remote",
  siteSearch: "",

  siteModalOpen: false,
  editingSite: null,
  settingsOpen: false,
  settingsCategory: "appearance",
  previewTarget: null,
  chmodTarget: null,
  deleteTarget: null,
  conflictQueue: [],
  hostKeyQueue: [],
  passwordPromptSite: null,
  toasts: [],
  updateStatus: null,

  initApp: async () => {
    try {
      const [settings, info, bundle, updateStatus] = await Promise.all([
        AppService.getSettings(),
        AppService.getAppInfo(),
        SiteService.listSites(),
        UpdateService.getUpdateStatus(),
      ]);
      applyDomTheme(settings.theme);
      set({
        settings,
        appInfo: info,
        groups: bundle.groups ?? [],
        sites: bundle.sites ?? [],
        updateStatus,
      });
    } catch (e) {
      get().addToast("error", String(e));
    }
  },

  refreshSites: async () => {
    const bundle = await SiteService.listSites();
    set({ groups: bundle.groups ?? [], sites: bundle.sites ?? [] });
  },

  updateSettings: async (next) => {
    const saved = await AppService.updateSettings(next);
    applyDomTheme(saved.theme);
    set({ settings: saved });
  },

  cycleTheme: async () => {
    const cur = get().settings.theme;
    const order = ["system", "light", "dark"];
    const next = order[(order.indexOf(cur) + 1) % order.length] ?? "system";
    const saved = await AppService.setTheme(next);
    applyDomTheme(saved.theme);
    set({ settings: saved });
  },

  toggleLanguage: async () => {
    const cur = get().settings.language;
    const next = cur === "en-US" ? "zh-CN" : "en-US";
    const saved = await AppService.setLanguage(next);
    set({ settings: saved });
  },

  setActiveNav: (nav) => set({ activeNav: nav, settingsOpen: nav === "settings" }),
  setSidebarOpen: (v) => set({ sidebarOpen: v }),
  setViewMode: (v) => set({ viewMode: v }),
  setDrawerOpen: (v) => set({ drawerOpen: v }),
  setDrawerTab: (t) => set({ drawerTab: t, drawerOpen: true }),
  setQuickConnectOpen: (v) => set({ quickConnectOpen: v }),
  setFocusedPane: (p) => set({ focusedPane: p }),
  setSiteSearch: (q) => set({ siteSearch: q }),
  openSiteModal: (site = null) => set({ siteModalOpen: true, editingSite: site }),
  closeSiteModal: () => set({ siteModalOpen: false, editingSite: null }),
  setSettingsOpen: (v) => set({ settingsOpen: v, activeNav: v ? "settings" : "sites" }),
  setSettingsCategory: (settingsCategory) => set({ settingsCategory }),
  setPreviewTarget: (t) => set({ previewTarget: t }),
  setChmodTarget: (t) => set({ chmodTarget: t }),
  setDeleteTarget: (t) => set({ deleteTarget: t }),

  pushConflict: (p) => set((s) => ({ conflictQueue: [...s.conflictQueue, p] })),
  shiftConflict: (conflictId) =>
    set((s) => ({ conflictQueue: s.conflictQueue.filter((c) => c.conflictId !== conflictId) })),

  pushHostKey: (p) => set((s) => ({ hostKeyQueue: [...s.hostKeyQueue, p] })),
  shiftHostKey: (promptId) =>
    set((s) => ({ hostKeyQueue: s.hostKeyQueue.filter((h) => h.promptId !== promptId) })),
  setPasswordPromptSite: (site) => set({ passwordPromptSite: site }),

  addToast: (kind, message, actionLabel, onAction) => {
    const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    set((s) => ({ toasts: [...s.toasts.slice(-4), { id, kind, message, actionLabel, onAction }] }));
    setTimeout(() => {
      get().removeToast(id);
    }, 4500);
  },
  removeToast: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),

  // Update state mirrors the Go backend. Events only refresh this snapshot; the
  // persisted status in Go remains the source of truth.
  setUpdateStatus: (status) => set({ updateStatus: status }),

  refreshUpdateStatus: async () => {
    const status = await UpdateService.getUpdateStatus();
    set({ updateStatus: status });
  },

  checkForUpdate: async () => {
    const status = await UpdateService.checkForUpdate();
    set({ updateStatus: status });
  },

  startUpdateDownload: async () => {
    const status = await UpdateService.startUpdateDownload();
    set({ updateStatus: status });
  },

  cancelUpdateDownload: async () => {
    const status = await UpdateService.cancelUpdateDownload();
    set({ updateStatus: status });
  },

  clearUpdateDownload: async () => {
    const status = await UpdateService.clearUpdateDownload();
    set({ updateStatus: status });
  },

  installUpdate: async () => {
    await UpdateService.installUpdate();
    await get().refreshUpdateStatus();
  },

  ignoreUpdate: async (version) => {
    const saved = await UpdateService.ignoreUpdate(version);
    applyDomTheme(saved.theme);
    set({ settings: saved });
    await get().refreshUpdateStatus();
  },

  clearIgnoredUpdate: async () => {
    const saved = await UpdateService.clearIgnoredUpdate();
    applyDomTheme(saved.theme);
    set({ settings: saved });
    await get().refreshUpdateStatus();
  },
}));
