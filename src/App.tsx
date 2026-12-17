import React, { useEffect } from "react";
import { Download, Plus, Upload, Zap } from "lucide-react";
import { AppService, EditorService, SiteService, TransferService, events } from "./mygo";
import { formatErrorMessage, getDict, useI18n } from "./i18n";
import { applyDomTheme, useAppStore } from "./stores/useAppStore";
import { useTabsStore } from "./stores/useTabsStore";
import { useTransferStore } from "./stores/useTransferStore";
import { useShortcuts } from "./hooks/useShortcuts";
import { TopBar } from "./components/TopBar";
import { Sidebar } from "./components/Sidebar";
import { FilePane } from "./components/FilePane";
import { BottomDrawer } from "./components/BottomDrawer";
import { SiteModal } from "./components/SiteModal";
import { PreviewEditorModal } from "./components/PreviewEditorModal";
import { ChmodModal } from "./components/ChmodModal";
import { ConflictModal } from "./components/ConflictModal";
import { HostKeyModal } from "./components/HostKeyModal";
import { SettingsModal } from "./components/SettingsModal";
import { ConfirmDeleteModal } from "./components/ConfirmDeleteModal";
import { PasswordPromptModal } from "./components/PasswordPromptModal";
import { ToastContainer } from "./components/ToastContainer";

export const App: React.FC = () => {
  const dict = useI18n();
  useShortcuts();

  const {
    settings,
    sites,
    viewMode,
    openSiteModal,
    setQuickConnectOpen,
    addToast,
  } = useAppStore();
  const { tabs, activeTabId } = useTabsStore();

  useEffect(() => {
    void (async () => {
      await useAppStore.getState().initApp();
      await useTabsStore.getState().initDefaultTab();
      await useTransferStore.getState().loadTasks();
    })();

    const media = window.matchMedia?.("(prefers-color-scheme: dark)");
    const onThemeMedia = () => {
      applyDomTheme(useAppStore.getState().settings.theme);
    };
    media?.addEventListener("change", onThemeMedia);

    const offProgress = events.transferProgress.on((batch) => {
      useTransferStore.getState().upsertBatch(batch.tasks ?? []);
      const completed = (batch.tasks ?? []).some((t) => t.status === "completed");
      if (completed) {
        const cur = useTabsStore.getState();
        const tab = cur.tabs.find((t) => t.id === cur.activeTabId);
        if (tab) {
          void cur.refreshPane(tab.id, "local");
          if (tab.sessionId) void cur.refreshPane(tab.id, "remote");
        }
      }
    });

    const offConflict = events.transferConflict.on((prompt) => {
      useAppStore.getState().pushConflict(prompt);
    });

    const offState = events.sessionState.on((ev) => {
      useTabsStore.getState().applySessionState(ev.sessionId, ev.status, ev.remotePath, ev.message);
    });

    const offHostKey = events.sessionHostkey.on((prompt) => {
      useAppStore.getState().pushHostKey(prompt);
    });

    const offLog = events.logEntry.on((entry) => {
      useTransferStore.getState().appendLog(entry);
    });

    const offEditor = events.editorChanged.on((ev) => {
      const lang = useAppStore.getState().settings.language;
      const d = getDict(lang);
      if (ev.syncStatus === "opened") {
        useAppStore.getState().addToast("info", d.editorEvents.opened.replace("{name}", ev.fileName));
      } else if (ev.syncStatus === "synced") {
        useAppStore.getState().addToast("success", d.editorEvents.synced.replace("{name}", ev.fileName));
        const cur = useTabsStore.getState();
        const tab = cur.tabs.find((t) => t.sessionId === ev.sessionId);
        if (tab) void cur.refreshPane(tab.id, "remote");
      } else if (ev.syncStatus === "pending") {
        useAppStore.getState().addToast(
          "warning",
          d.editorEvents.pending.replace("{name}", ev.fileName),
          d.pane.upload,
          () => {
            void EditorService.uploadEditedTempFile(ev.editId);
          }
        );
      } else if (ev.syncStatus === "error") {
        useAppStore.getState().addToast(
          "error",
          d.editorEvents.error.replace("{name}", ev.fileName).replace("{msg}", ev.message ?? "")
        );
      }
    });

    const offDrop = events.fileDrop.on(async (payload) => {
      const paths = payload.paths ?? [];
      if (paths.length === 0) return;
      const cur = useTabsStore.getState();
      const tab = cur.tabs.find((t) => t.id === cur.activeTabId);
      const lang = useAppStore.getState().settings.language;
      const d = getDict(lang);
      if (!tab || !tab.sessionId) {
        useAppStore.getState().addToast("warning", d.pane.dropSwitchHint);
        return;
      }
      try {
        await TransferService.enqueueUpload(tab.sessionId, paths, tab.remote.path);
        useAppStore.getState().setDrawerTab("queue");
      } catch (err) {
        useAppStore.getState().addToast("error", formatErrorMessage(err, lang));
      }
    });

    const offMenu = events.menuAction.on(async (ev) => {
      const app = useAppStore.getState();
      const tabState = useTabsStore.getState();
      const d = getDict(app.settings.language);
      switch (ev.action) {
        case "open-settings":
          app.setSettingsOpen(true);
          break;
        case "new-tab":
          void tabState.newBlankTab();
          break;
        case "new-site":
          app.openSiteModal(null);
          break;
        case "close-tab":
          if (tabState.activeTabId) void tabState.closeTab(tabState.activeTabId);
          break;
        case "toggle-sidebar":
          app.setSidebarOpen(!app.sidebarOpen);
          break;
        case "toggle-view-mode":
          app.setViewMode(app.viewMode === "dual" ? "single" : "dual");
          break;
        case "toggle-drawer":
          app.setDrawerOpen(!app.drawerOpen);
          break;
        case "refresh":
          if (tabState.activeTabId) void tabState.refreshPane(tabState.activeTabId, app.focusedPane);
          break;
        case "refresh-transfers":
          void useTransferStore.getState().loadTasks();
          break;
        case "import-sites": {
          const files = await AppService.pickFiles({
            title: d.sidebar.importSites,
            multiple: false,
            directories: false,
            extensions: ["json"],
            filterName: "FtpGo Config",
          });
          if (files?.[0]) {
            const imported = await SiteService.importSites(files[0]);
            await app.refreshSites();
            app.addToast("success", d.sidebar.importDone.replace("{count}", String(imported?.length ?? 0)));
          }
          break;
        }
        case "export-sites": {
          const outPath = await AppService.pickSavePath({
            title: d.sidebar.exportSites,
            defaultName: "ftpgo-sites.ftpgo.json",
          });
          if (outPath) {
            await SiteService.exportSites([], outPath);
            app.addToast("success", d.sidebar.exportDone);
          }
          break;
        }
      }
    });

    return () => {
      media?.removeEventListener("change", onThemeMedia);
      offProgress();
      offConflict();
      offState();
      offHostKey();
      offLog();
      offEditor();
      offDrop();
      offMenu();
    };
  }, []);

  const activeTab = tabs.find((t) => t.id === activeTabId);
  const showWelcome =
    activeTab && activeTab.status === "idle" && !activeTab.sessionId && sites.length === 0;

  const handleImportWelcome = async () => {
    try {
      const files = await AppService.pickFiles({
        title: dict.sidebar.importSites,
        multiple: false,
        directories: false,
        extensions: ["json"],
        filterName: "FtpGo Config",
      });
      if (!files?.[0]) return;
      const imported = await SiteService.importSites(files[0]);
      await useAppStore.getState().refreshSites();
      addToast("success", dict.sidebar.importDone.replace("{count}", String(imported?.length ?? 0)));
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  return (
    <div className="h-screen w-screen flex flex-col overflow-hidden">
      <TopBar />

      <div className="flex-1 flex min-h-0 overflow-hidden">
        <Sidebar />

        <main className="flex-1 flex min-w-0 min-h-0 overflow-hidden">
          {showWelcome ? (
            <div className="flex-1 flex items-center justify-center p-8">
              <div
                className="max-w-lg w-full rounded-2xl border p-8 text-center space-y-5 shadow-sm"
                style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
              >
                <div
                  className="mx-auto w-14 h-14 rounded-2xl flex items-center justify-center text-white text-2xl font-bold shadow"
                  style={{ backgroundColor: "var(--primary)" }}
                >
                  F
                </div>
                <div className="space-y-1.5">
                  <h1 className="text-lg font-bold">{dict.welcome.title}</h1>
                  <p className="text-xs" style={{ color: "var(--text-secondary)" }}>
                    {dict.welcome.subtitle}
                  </p>
                </div>
                <div className="flex items-center justify-center gap-3 text-xs">
                  <button
                    onClick={() => openSiteModal(null)}
                    className="flex items-center gap-1.5 px-4 py-2 rounded-lg text-white font-medium cursor-pointer"
                    style={{ backgroundColor: "var(--primary)" }}
                  >
                    <Plus className="w-4 h-4" />
                    <span>{dict.welcome.newSiteBtn}</span>
                  </button>
                  <button
                    onClick={() => void handleImportWelcome()}
                    className="flex items-center gap-1.5 px-4 py-2 rounded-lg border cursor-pointer"
                    style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
                  >
                    <Download className="w-4 h-4" />
                    <span>{dict.welcome.importBtn}</span>
                  </button>
                  <button
                    onClick={() => setQuickConnectOpen(true)}
                    className="flex items-center gap-1.5 px-4 py-2 rounded-lg border cursor-pointer"
                    style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
                  >
                    <Zap className="w-4 h-4" />
                    <span>{dict.topBar.quickConnect}</span>
                  </button>
                </div>
                <div
                  className="flex items-center justify-center gap-1.5 text-[11px] pt-2"
                  style={{ color: "var(--text-muted)" }}
                >
                  <Upload className="w-3.5 h-3.5" />
                  <span>{dict.welcome.tipDrag}</span>
                </div>
              </div>
            </div>
          ) : activeTab ? (
            <>
              {viewMode === "dual" && <FilePane tab={activeTab} side="local" />}
              <FilePane tab={activeTab} side="remote" />
            </>
          ) : null}
        </main>
      </div>

      <BottomDrawer />

      {/* Modals & Toasts */}
      <SiteModal />
      <PreviewEditorModal />
      <ChmodModal />
      <ConflictModal />
      <HostKeyModal />
      <SettingsModal />
      <ConfirmDeleteModal />
      <PasswordPromptModal />
      <ToastContainer />
    </div>
  );
};

export default App;
