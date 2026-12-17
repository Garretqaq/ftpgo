import React, { useState } from "react";
import {
  ArrowUpDown,
  Columns2,
  Globe,
  Monitor,
  Moon,
  PanelLeft,
  PanelRight,
  Plus,
  RefreshCw,
  Settings,
  Sun,
  X,
} from "lucide-react";
import { useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";
import { useTransferStore } from "../stores/useTransferStore";

export const TopBar: React.FC = () => {
  const dict = useI18n();
  const {
    settings,
    activeNav,
    setActiveNav,
    sidebarOpen,
    setSidebarOpen,
    viewMode,
    setViewMode,
    cycleTheme,
    toggleLanguage,
  } = useAppStore();

  const {
    tabs,
    activeTabId,
    setActiveTab,
    newBlankTab,
    closeTab,
    closeOtherTabs,
    duplicateTab,
    reconnectTab,
    reorderTabs,
  } = useTabsStore();

  const tasks = useTransferStore((s) => s.tasks);
  const activeTaskCount = tasks.filter(
    (t) =>
      t.status === "running" ||
      t.status === "queued" ||
      t.status === "scanning" ||
      t.status === "conflict"
  ).length;

  const [dragTabId, setDragTabId] = useState<string>("");
  const [tabMenu, setTabMenu] = useState<{ tabId: string; x: number; y: number } | null>(null);

  const themeIcon =
    settings.theme === "light" ? (
      <Sun className="w-3.5 h-3.5" />
    ) : settings.theme === "dark" ? (
      <Moon className="w-3.5 h-3.5" />
    ) : (
      <Monitor className="w-3.5 h-3.5" />
    );

  const themeTitle =
    settings.theme === "light"
      ? dict.topBar.themeLight
      : settings.theme === "dark"
      ? dict.topBar.themeDark
      : dict.topBar.themeSystem;

  return (
    <header
      className="flex items-center justify-between px-3 h-10 border-b select-none shrink-0"
      style={{
        backgroundColor: "var(--bg-chrome)",
        borderColor: "var(--border-color)",
      }}
    >
      {/* Left: Sidebar Toggle + Connection Tabs + Settings Tab */}
      <div className="flex items-center gap-1.5 flex-1 min-w-0">
        <button
          onClick={() => setSidebarOpen(!sidebarOpen)}
          title={dict.topBar.toggleSidebar}
          className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 transition-colors cursor-pointer shrink-0"
          style={{ color: "var(--text-secondary)" }}
        >
          <PanelLeft className="w-4 h-4" />
        </button>

        <div className="flex items-center gap-1 overflow-x-auto no-scrollbar min-w-0">
          {tabs.map((tab) => {
            const active = activeNav === "workspace" && tab.id === activeTabId;
            const statusColor =
              tab.status === "connected"
                ? "#16a34a"
                : tab.status === "connecting" || tab.status === "reconnecting"
                ? "#d97706"
                : tab.status === "error"
                ? "#dc2626"
                : "#9ca3af";
            return (
              <div
                key={tab.id}
                draggable
                onDragStart={() => setDragTabId(tab.id)}
                onDragOver={(e) => e.preventDefault()}
                onDrop={() => {
                  if (dragTabId && dragTabId !== tab.id) reorderTabs(dragTabId, tab.id);
                  setDragTabId("");
                }}
                onClick={() => setActiveTab(tab.id)}
                onContextMenu={(e) => {
                  e.preventDefault();
                  setTabMenu({ tabId: tab.id, x: e.clientX, y: e.clientY });
                }}
                className="group flex items-center gap-1.5 px-2.5 h-7 rounded-md text-xs cursor-pointer shrink-0 max-w-[185px] border transition-all"
                style={{
                  backgroundColor: active ? "var(--bg-surface)" : "transparent",
                  borderColor: active ? "var(--border-color)" : "transparent",
                  boxShadow: active ? "var(--shadow-card)" : "none",
                  color: active ? "var(--text-primary)" : "var(--text-secondary)",
                }}
              >
                <span
                  className="w-1.5 h-1.5 rounded-full shrink-0"
                  style={{ backgroundColor: tab.envTag === "prod" ? "#dc2626" : statusColor }}
                />
                {tab.envTag === "prod" && (
                  <span className="px-1 rounded text-[9px] font-bold bg-red-500/15 text-red-600 dark:text-red-400">
                    PROD
                  </span>
                )}
                <span className="truncate font-medium">{tab.title}</span>
                <button
                  onClick={(e) => {
                    e.stopPropagation();
                    void closeTab(tab.id);
                  }}
                  title={dict.topBar.closeTab}
                  className={`ml-0.5 p-0.5 rounded hover:bg-black/8 dark:hover:bg-white/10 transition-opacity cursor-pointer ${
                    active ? "opacity-65 hover:opacity-100" : "opacity-0 group-hover:opacity-70 hover:opacity-100"
                  }`}
                >
                  <X className="w-3 h-3" />
                </button>
              </div>
            );
          })}

          {activeNav === "settings" && (
            <div
              className="flex items-center gap-1.5 px-2.5 h-7 rounded-md text-xs border shrink-0"
              style={{
                backgroundColor: "var(--bg-surface)",
                borderColor: "var(--border-color)",
                boxShadow: "var(--shadow-card)",
                color: "var(--text-primary)",
              }}
            >
              <Settings className="w-3 h-3 opacity-70" />
              <span className="font-medium">{dict.nav.settings}</span>
              <button
                onClick={() => setActiveNav("sites")}
                className="ml-0.5 p-0.5 rounded hover:bg-black/8 dark:hover:bg-white/10 opacity-65 hover:opacity-100 cursor-pointer"
              >
                <X className="w-3 h-3" />
              </button>
            </div>
          )}

          <button
            onClick={() => {
              void newBlankTab();
              setActiveNav("workspace");
            }}
            title={dict.topBar.newTab}
            className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 transition-colors cursor-pointer shrink-0"
            style={{ color: "var(--text-secondary)" }}
          >
            <Plus className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      {/* Right Icon Utility Strip (Motty-style compact icon bar) */}
      <div className="flex items-center gap-1 shrink-0">
        <button
          onClick={() => setActiveNav("transfers")}
          title={dict.nav.transfers}
          className="relative p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 transition-colors cursor-pointer"
          style={{
            backgroundColor: activeNav === "transfers" ? "var(--bg-surface)" : "transparent",
            color: activeNav === "transfers" ? "var(--primary)" : "var(--text-secondary)",
          }}
        >
          <ArrowUpDown className="w-3.5 h-3.5" />
          {activeTaskCount > 0 && (
            <span
              className="absolute top-0.5 right-0.5 w-1.5 h-1.5 rounded-full"
              style={{ backgroundColor: "var(--upload)" }}
            />
          )}
        </button>

        <button
          onClick={() => setViewMode(viewMode === "dual" ? "single" : "dual")}
          title={viewMode === "dual" ? dict.topBar.dualPane : dict.topBar.singlePane}
          className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 transition-colors cursor-pointer"
          style={{ color: "var(--text-secondary)" }}
        >
          {viewMode === "dual" ? (
            <Columns2 className="w-3.5 h-3.5" />
          ) : (
            <PanelRight className="w-3.5 h-3.5" />
          )}
        </button>

        <button
          onClick={() => void cycleTheme()}
          title={themeTitle}
          className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 transition-colors cursor-pointer"
          style={{ color: "var(--text-secondary)" }}
        >
          {themeIcon}
        </button>

        <button
          onClick={() => void toggleLanguage()}
          title={dict.topBar.switchLang}
          className="flex items-center gap-1 px-2 h-7 rounded-md hover:bg-black/5 dark:hover:bg-white/5 transition-colors text-[11px] font-medium cursor-pointer"
          style={{ color: "var(--text-secondary)" }}
        >
          <Globe className="w-3.5 h-3.5" />
          <span>{settings.language === "en-US" ? "中" : "EN"}</span>
        </button>

        <button
          onClick={() => setActiveNav(activeNav === "settings" ? "sites" : "settings")}
          title={dict.common.settings}
          className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 transition-colors cursor-pointer"
          style={{
            backgroundColor: activeNav === "settings" ? "var(--bg-surface)" : "transparent",
            color: activeNav === "settings" ? "var(--text-primary)" : "var(--text-secondary)",
          }}
        >
          <Settings className="w-3.5 h-3.5" />
        </button>
      </div>

      {/* Tab Context Menu */}
      {tabMenu && (
        <div
          className="fixed inset-0 z-50"
          onClick={() => setTabMenu(null)}
          onContextMenu={(e) => {
            e.preventDefault();
            setTabMenu(null);
          }}
        >
          <div
            className="ftpgo-menu-enter fixed p-1 rounded-xl border min-w-[160px] text-xs"
            style={{
              left: tabMenu.x,
              top: tabMenu.y,
              backgroundColor: "var(--bg-elevated)",
              borderColor: "var(--border-color)",
            }}
          >
            <button
              onClick={() => {
                void reconnectTab(tabMenu.tabId);
                setTabMenu(null);
              }}
              className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              <RefreshCw className="w-3.5 h-3.5" />
              <span>{dict.topBar.reconnect}</span>
            </button>
            <button
              onClick={() => {
                void duplicateTab(tabMenu.tabId);
                setTabMenu(null);
              }}
              className="w-full px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              {dict.topBar.duplicateTab}
            </button>
            <div className="my-1 border-t" style={{ borderColor: "var(--border-color)" }} />
            <button
              onClick={() => {
                void closeTab(tabMenu.tabId);
                setTabMenu(null);
              }}
              className="w-full px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              {dict.topBar.closeTab}
            </button>
            <button
              onClick={() => {
                void closeOtherTabs(tabMenu.tabId);
                setTabMenu(null);
              }}
              className="w-full px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              {dict.topBar.closeOtherTabs}
            </button>
          </div>
        </div>
      )}
    </header>
  );
};
