import React, { useEffect } from "react";
import { AppService, EditorService, SiteService, TransferService, events } from "./mygo";
import { formatErrorMessage, getDict } from "./i18n";
import { applyDomTheme, useAppStore } from "./stores/useAppStore";
import { useTabsStore } from "./stores/useTabsStore";
import { useTransferStore } from "./stores/useTransferStore";
import { useShortcuts } from "./hooks/useShortcuts";
import { TopBar } from "./components/TopBar";
import { Sidebar } from "./components/Sidebar";
import { SitesView } from "./components/SitesView";
import { SettingsView } from "./components/SettingsView";
import { FilePane } from "./components/FilePane";
import { BottomDrawer } from "./components/BottomDrawer";
import { SiteModal } from "./components/SiteModal";
import { PreviewEditorModal } from "./components/PreviewEditorModal";
import { ChmodModal } from "./components/ChmodModal";
import { ConflictModal } from "./components/ConflictModal";
import { HostKeyModal } from "./components/HostKeyModal";
import { ConfirmDeleteModal } from "./components/ConfirmDeleteModal";
import { PasswordPromptModal } from "./components/PasswordPromptModal";
import { ToastContainer } from "./components/ToastContainer";

export const App: React.FC = () => {
  useShortcuts();

  const { activeNav, viewMode } = useAppStore();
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
          app.setActiveNav("settings");
          break;
        case "new-tab":
          void tabState.newBlankTab();
          app.setActiveNav("workspace");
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

  return (
    <div className="h-screen w-screen flex overflow-hidden">
      <Sidebar />

      <div className="flex-1 flex flex-col min-w-0 min-h-0 overflow-hidden">
        <TopBar />

        <main className="flex-1 flex flex-col min-w-0 min-h-0 overflow-hidden">
          {activeNav === "sites" && <SitesView />}

          {activeNav === "workspace" && (
            <>
              <div className="flex-1 flex min-w-0 min-h-0 overflow-hidden">
                {activeTab && (
                  <>
                    {viewMode === "dual" && <FilePane tab={activeTab} side="local" />}
                    <FilePane tab={activeTab} side="remote" />
                  </>
                )}
              </div>
              <BottomDrawer />
            </>
          )}

          {activeNav === "transfers" && <BottomDrawer fullPage forcedTab="queue" />}

          {activeNav === "logs" && <BottomDrawer fullPage forcedTab="logs" />}

          {activeNav === "settings" && <SettingsView />}
        </main>
      </div>

      {/* Modals & Toasts */}
      <SiteModal />
      <PreviewEditorModal />
      <ChmodModal />
      <ConflictModal />
      <HostKeyModal />
      <ConfirmDeleteModal />
      <PasswordPromptModal />
      <ToastContainer />
    </div>
  );
};

export default App;
