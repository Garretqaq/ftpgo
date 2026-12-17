import React, { useState } from "react";
import {
  BookmarkPlus,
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
  Zap,
} from "lucide-react";
import { useI18n, formatErrorMessage } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";
import { ProtocolType } from "../mygo";

export const TopBar: React.FC = () => {
  const dict = useI18n();
  const {
    settings,
    sidebarOpen,
    setSidebarOpen,
    viewMode,
    setViewMode,
    quickConnectOpen,
    setQuickConnectOpen,
    cycleTheme,
    toggleLanguage,
    setSettingsOpen,
    openSiteModal,
    addToast,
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
    quickConnectInTab,
  } = useTabsStore();

  const [dragTabId, setDragTabId] = useState<string>("");
  const [tabMenu, setTabMenu] = useState<{ tabId: string; x: number; y: number } | null>(null);

  const [qProto, setQProto] = useState<ProtocolType>("sftp");
  const [qHost, setQHost] = useState("");
  const [qPort, setQPort] = useState("22");
  const [qUser, setQUser] = useState("root");
  const [qPass, setQPass] = useState("");
  const [qLoading, setQLoading] = useState(false);

  const activeTab = tabs.find((t) => t.id === activeTabId);

  const handleProtoChange = (p: ProtocolType) => {
    setQProto(p);
    if (p === "sftp") setQPort("22");
    else if (p === "ftps") setQPort("21");
    else setQPort("21");
  };

  const handleQuickConnect = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!qHost.trim()) return;
    setQLoading(true);
    try {
      await quickConnectInTab(
        {
          id: "",
          groupId: "",
          name: qHost.trim(),
          color: "#257BFF",
          envTag: "",
          protocol: qProto,
          host: qHost.trim(),
          port: Number(qPort) || (qProto === "sftp" ? 22 : 21),
          username: qUser.trim(),
          authType: "password",
          privateKeyPath: "",
          ftpsMode: qProto === "ftps" ? "explicit" : "none",
          allowInsecureTls: false,
          passiveMode: true,
          charset: "utf-8",
          defaultLocalDir: "",
          defaultRemoteDir: "/",
          maxConcurrency: settings.maxConcurrency,
          hasPassword: false,
          hasPassphrase: false,
        },
        { password: qPass }
      );
      setQuickConnectOpen(false);
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    } finally {
      setQLoading(false);
    }
  };

  const handleSaveActiveQuickSite = () => {
    if (!activeTab?.siteSnapshot) return;
    openSiteModal({
      ...activeTab.siteSnapshot,
      id: "",
      name: activeTab.siteSnapshot.name || activeTab.siteSnapshot.host,
    });
  };

  const themeIcon =
    settings.theme === "light" ? (
      <Sun className="w-4 h-4" />
    ) : settings.theme === "dark" ? (
      <Moon className="w-4 h-4" />
    ) : (
      <Monitor className="w-4 h-4" />
    );

  const themeTitle =
    settings.theme === "light"
      ? dict.topBar.themeLight
      : settings.theme === "dark"
      ? dict.topBar.themeDark
      : dict.topBar.themeSystem;

  return (
    <header
      className="flex flex-col border-b select-none"
      style={{
        backgroundColor: "var(--bg-surface)",
        borderColor: "var(--border-color)",
      }}
    >
      <div className="flex items-center gap-2 px-3 h-11">
        {/* Brand + Sidebar toggle */}
        <div className="flex items-center gap-2 pr-2 border-r" style={{ borderColor: "var(--border-color)" }}>
          <button
            onClick={() => setSidebarOpen(!sidebarOpen)}
            title={dict.topBar.toggleSidebar}
            className="p-1.5 rounded-md hover:opacity-80 transition-colors cursor-pointer"
            style={{ backgroundColor: sidebarOpen ? "var(--bg-subtle)" : "transparent" }}
          >
            <PanelLeft className="w-4 h-4" style={{ color: "var(--primary)" }} />
          </button>
          <div className="flex items-center gap-1.5 font-semibold tracking-tight text-sm" style={{ color: "var(--navy)" }}>
            <span
              className="inline-flex items-center justify-center w-5 h-5 rounded-md text-white text-xs font-bold"
              style={{ backgroundColor: "var(--primary)" }}
            >
              F
            </span>
            <span>FtpGo</span>
          </div>
        </div>

        {/* Multi-connection Tabs */}
        <div className="flex-1 flex items-center gap-1 overflow-x-auto no-scrollbar min-w-0">
          {tabs.map((tab) => {
            const active = tab.id === activeTabId;
            const statusColor =
              tab.status === "connected"
                ? "#22c55e"
                : tab.status === "connecting" || tab.status === "reconnecting"
                ? "#f59e0b"
                : tab.status === "error"
                ? "#ef4444"
                : "#94a3b8";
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
                className="group flex items-center gap-1.5 px-2.5 h-8 rounded-md text-xs cursor-pointer shrink-0 max-w-[190px] border transition-colors"
                style={{
                  backgroundColor: active ? "var(--bg-selected)" : "var(--bg-subtle)",
                  borderColor: active ? "var(--primary)" : "transparent",
                  color: "var(--text-primary)",
                }}
              >
                <span
                  className="w-2 h-2 rounded-full shrink-0"
                  style={{ backgroundColor: tab.envTag === "prod" ? "#dc2626" : statusColor }}
                  title={tab.status}
                />
                {tab.envTag === "prod" && (
                  <span className="px-1 py-0.2 rounded text-[10px] font-bold bg-red-500/15 text-red-600 dark:text-red-400">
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
                  className="ml-0.5 p-0.5 rounded opacity-60 hover:opacity-100 cursor-pointer"
                >
                  <X className="w-3 h-3" />
                </button>
              </div>
            );
          })}
          <button
            onClick={() => void newBlankTab()}
            title={dict.topBar.newTab}
            className="p-1.5 rounded-md hover:opacity-80 cursor-pointer shrink-0"
            style={{ backgroundColor: "var(--bg-subtle)" }}
          >
            <Plus className="w-3.5 h-3.5" />
          </button>
        </div>

        {/* Right Controls */}
        <div className="flex items-center gap-1 shrink-0">
          {activeTab?.sessionId && !activeTab.siteId && (
            <button
              onClick={handleSaveActiveQuickSite}
              className="flex items-center gap-1 px-2 py-1 rounded-md text-xs font-medium cursor-pointer"
              style={{ backgroundColor: "var(--bg-subtle)", color: "var(--primary)" }}
            >
              <BookmarkPlus className="w-3.5 h-3.5" />
              <span>{dict.topBar.saveAsSite}</span>
            </button>
          )}

          <button
            onClick={() => setQuickConnectOpen(!quickConnectOpen)}
            className="flex items-center gap-1 px-2.5 py-1 rounded-md text-xs font-medium cursor-pointer border"
            style={{
              backgroundColor: quickConnectOpen ? "var(--primary)" : "var(--bg-subtle)",
              color: quickConnectOpen ? "#ffffff" : "var(--text-primary)",
              borderColor: quickConnectOpen ? "var(--primary)" : "var(--border-color)",
            }}
          >
            <Zap className="w-3.5 h-3.5" />
            <span>{dict.topBar.quickConnect}</span>
          </button>

          <button
            onClick={() => setViewMode(viewMode === "dual" ? "single" : "dual")}
            title={viewMode === "dual" ? dict.topBar.dualPane : dict.topBar.singlePane}
            className="flex items-center gap-1 px-2 py-1 rounded-md text-xs cursor-pointer border"
            style={{
              backgroundColor: "var(--bg-subtle)",
              borderColor: "var(--border-color)",
            }}
          >
            {viewMode === "dual" ? (
              <>
                <Columns2 className="w-3.5 h-3.5" />
                <span>{dict.topBar.dualPane}</span>
              </>
            ) : (
              <>
                <PanelRight className="w-3.5 h-3.5" />
                <span>{dict.topBar.singlePane}</span>
              </>
            )}
          </button>

          <button
            onClick={() => void cycleTheme()}
            title={themeTitle}
            className="p-1.5 rounded-md cursor-pointer"
            style={{ backgroundColor: "var(--bg-subtle)" }}
          >
            {themeIcon}
          </button>

          <button
            onClick={() => void toggleLanguage()}
            title={dict.topBar.switchLang}
            className="flex items-center gap-1 px-2 py-1 rounded-md text-xs cursor-pointer"
            style={{ backgroundColor: "var(--bg-subtle)" }}
          >
            <Globe className="w-3.5 h-3.5" />
            <span>{dict.topBar.switchLang}</span>
          </button>

          <button
            onClick={() => setSettingsOpen(true)}
            title={dict.common.settings}
            className="p-1.5 rounded-md cursor-pointer"
            style={{ backgroundColor: "var(--bg-subtle)" }}
          >
            <Settings className="w-4 h-4" />
          </button>
        </div>
      </div>

      {/* Collapsible Quick Connect Bar */}
      {quickConnectOpen && (
        <form
          onSubmit={handleQuickConnect}
          className="flex flex-wrap items-center gap-2 px-3 py-2 border-t text-xs"
          style={{
            backgroundColor: "var(--bg-subtle)",
            borderColor: "var(--border-color)",
          }}
        >
          <select
            value={qProto}
            onChange={(e) => handleProtoChange(e.target.value as ProtocolType)}
            className="px-2 py-1 rounded border outline-none"
            style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
          >
            <option value="sftp">SFTP</option>
            <option value="ftp">FTP</option>
            <option value="ftps">FTPS</option>
          </select>
          <input
            value={qHost}
            onChange={(e) => setQHost(e.target.value)}
            placeholder={dict.topBar.host}
            className="w-48 px-2 py-1 rounded border outline-none"
            style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
            required
          />
          <input
            value={qPort}
            onChange={(e) => setQPort(e.target.value)}
            placeholder={dict.topBar.port}
            className="w-16 px-2 py-1 rounded border outline-none"
            style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
          />
          <input
            value={qUser}
            onChange={(e) => setQUser(e.target.value)}
            placeholder={dict.topBar.username}
            className="w-28 px-2 py-1 rounded border outline-none"
            style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
          />
          <input
            type="password"
            value={qPass}
            onChange={(e) => setQPass(e.target.value)}
            placeholder={dict.topBar.password}
            className="w-32 px-2 py-1 rounded border outline-none"
            style={{ backgroundColor: "var(--bg-surface)", borderColor: "var(--border-color)" }}
          />
          <button
            type="submit"
            disabled={qLoading}
            className="px-3 py-1 rounded text-white font-medium cursor-pointer disabled:opacity-60"
            style={{ backgroundColor: "var(--primary)" }}
          >
            {qLoading ? dict.topBar.connecting : dict.topBar.connect}
          </button>
          <button
            type="button"
            onClick={() => setQuickConnectOpen(false)}
            className="p-1 rounded opacity-70 hover:opacity-100 cursor-pointer"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </form>
      )}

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
            className="fixed py-1 rounded-md shadow-lg border min-w-[150px] text-xs"
            style={{
              left: tabMenu.x,
              top: tabMenu.y,
              backgroundColor: "var(--bg-surface)",
              borderColor: "var(--border-color)",
            }}
          >
            <button
              onClick={() => {
                void reconnectTab(tabMenu.tabId);
                setTabMenu(null);
              }}
              className="w-full flex items-center gap-2 px-3 py-1.5 text-left hover:opacity-80 cursor-pointer"
            >
              <RefreshCw className="w-3.5 h-3.5" />
              <span>{dict.topBar.reconnect}</span>
            </button>
            <button
              onClick={() => {
                void duplicateTab(tabMenu.tabId);
                setTabMenu(null);
              }}
              className="w-full px-3 py-1.5 text-left hover:opacity-80 cursor-pointer"
            >
              {dict.topBar.duplicateTab}
            </button>
            <button
              onClick={() => {
                void closeTab(tabMenu.tabId);
                setTabMenu(null);
              }}
              className="w-full px-3 py-1.5 text-left hover:opacity-80 cursor-pointer"
            >
              {dict.topBar.closeTab}
            </button>
            <button
              onClick={() => {
                void closeOtherTabs(tabMenu.tabId);
                setTabMenu(null);
              }}
              className="w-full px-3 py-1.5 text-left hover:opacity-80 cursor-pointer"
            >
              {dict.topBar.closeOtherTabs}
            </button>
          </div>
        </div>
      )}
    </header>
  );
};
