import { useEffect } from "react";
import { SessionService } from "../mygo";
import { isMacOS, parentLocalPath, parentRemotePath } from "../utils/format";
import { useAppStore } from "../stores/useAppStore";
import { findRemoteEntryByPath, useTabsStore } from "../stores/useTabsStore";

function dispatchPaneAction(action: string, side?: "local" | "remote") {
  window.dispatchEvent(new CustomEvent("ftpgo:pane-action", { detail: { action, side } }));
}

export function useShortcuts() {
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const inInput =
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.tagName === "SELECT" ||
          target.isContentEditable);

      const app = useAppStore.getState();
      const tabs = useTabsStore.getState();
      const activeTab = tabs.tabs.find((t) => t.id === tabs.activeTabId);

      // Ignore global shortcuts when a modal dialog is open (except Esc/save handled inside modal)
      const modalOpen =
        app.siteModalOpen ||
        app.settingsOpen ||
        Boolean(app.previewTarget) ||
        Boolean(app.chmodTarget) ||
        Boolean(app.deleteTarget) ||
        app.conflictQueue.length > 0 ||
        app.hostKeyQueue.length > 0;
      if (modalOpen) return;

      const mod = isMacOS ? e.metaKey : e.ctrlKey;
      const key = e.key.toLowerCase();

      if (mod && key === "t") {
        e.preventDefault();
        void tabs.newBlankTab();
        app.setActiveNav("workspace");
        return;
      }
      if (mod && key === "w") {
        e.preventDefault();
        if (activeTab) void tabs.closeTab(activeTab.id);
        return;
      }
      if ((mod && key === "r") || e.key === "F5") {
        e.preventDefault();
        if (activeTab) void tabs.refreshPane(activeTab.id, app.focusedPane);
        return;
      }
      if (mod && key === "f") {
        e.preventDefault();
        dispatchPaneAction("focus-filter", app.focusedPane);
        return;
      }
      if (mod && key === "l") {
        e.preventDefault();
        dispatchPaneAction("focus-path", app.focusedPane);
        return;
      }
      if (mod && key === "b") {
        e.preventDefault();
        app.setSidebarOpen(!app.sidebarOpen);
        return;
      }
      if (mod && key === "j") {
        e.preventDefault();
        app.setDrawerOpen(!app.drawerOpen);
        return;
      }
      if (mod && e.key === "\\") {
        e.preventDefault();
        app.setViewMode(app.viewMode === "dual" ? "single" : "dual");
        return;
      }
      if (mod && key === ",") {
        e.preventDefault();
        app.setSettingsOpen(true);
        return;
      }
      if (mod && e.shiftKey && key === "n") {
        e.preventDefault();
        dispatchPaneAction("new-folder", app.focusedPane);
        return;
      }

      if (inInput) return;

      if (mod && key === "a") {
        e.preventDefault();
        dispatchPaneAction("select-all", app.focusedPane);
        return;
      }

      if (e.key === "Tab") {
        if (app.viewMode === "dual") {
          e.preventDefault();
          app.setFocusedPane(app.focusedPane === "local" ? "remote" : "local");
        }
        return;
      }

      if (e.key === "F2" || (isMacOS && e.key === "Enter")) {
        e.preventDefault();
        dispatchPaneAction("rename", app.focusedPane);
        return;
      }

      if ((isMacOS && e.metaKey && e.key === "Backspace") || e.key === "Delete") {
        if (!activeTab) return;
        const pane = activeTab[app.focusedPane];
        if (app.focusedPane === "remote" && pane.selectAllMode && activeTab.sessionId) {
          e.preventDefault();
          void SessionService.resolveRemoteSelection(
            activeTab.sessionId,
            pane.path,
            pane.filter,
            pane.showHidden,
            pane.excludedPaths
          ).then((paths) => {
            if (!paths || paths.length === 0) return;
            app.setDeleteTarget({
              scope: "remote",
              sessionId: activeTab.sessionId,
              paths,
              isProd: activeTab.envTag === "prod",
            });
          });
          return;
        }
        if (pane.selected.length === 0) return;
        e.preventDefault();
        app.setDeleteTarget({
          scope: app.focusedPane,
          sessionId: activeTab.sessionId,
          paths: pane.selected,
          isProd: app.focusedPane === "remote" && activeTab.envTag === "prod",
        });
        return;
      }

      if (e.key === " " && activeTab) {
        if (app.focusedPane === "remote") {
          const sel = activeTab.remote.selected;
          if (sel.length === 1 && !activeTab.remote.selectAllMode && activeTab.sessionId) {
            const entry = findRemoteEntryByPath(activeTab.remote, sel[0]!);
            if (entry && !entry.isDir) {
              e.preventDefault();
              app.setPreviewTarget({
                scope: "remote",
                sessionId: activeTab.sessionId,
                path: entry.path,
                siteName: activeTab.title,
              });
            }
          }
        } else {
          const sel = activeTab.local.selected;
          if (sel.length === 1) {
            const entry = activeTab.local.entries.find((x) => x.path === sel[0]);
            if (entry && !entry.isDir) {
              e.preventDefault();
              app.setPreviewTarget({ scope: "local", path: entry.path });
            }
          }
        }
        return;
      }

      if (
        (isMacOS && e.metaKey && e.key === "ArrowUp") ||
        (!isMacOS && e.altKey && e.key === "ArrowUp") ||
        e.key === "Backspace"
      ) {
        if (!activeTab) return;
        e.preventDefault();
        if (app.focusedPane === "local") {
          void tabs.navigateLocal(activeTab.id, parentLocalPath(activeTab.local.path));
        } else if (activeTab.sessionId) {
          void tabs.navigateRemote(activeTab.id, parentRemotePath(activeTab.remote.path));
        }
      }
    };

    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);
}
