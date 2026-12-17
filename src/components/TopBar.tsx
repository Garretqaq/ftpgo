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
import { Select } from "./Select";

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
      className="flex flex-col border-b select-none"
      style={{
        backgroundColor: "var(--bg-sidebar)",
        borderColor: "var(--border-color)",
      }}
    >
      <div className="flex items-center gap-2.5 px-3 h-12">
        {/* Brand + Sidebar toggle */}
        <div
          className="flex items-center gap-2 pr-3 border-r"
          style={{ borderColor: "var(--border-color)" }}
        >
          <button
            onClick={() => setSidebarOpen(!sidebarOpen)}
            title={dict.topBar.toggleSidebar}
            className="p-1.5 rounded-lg transition-colors cursor-pointer"
            style={{
              backgroundColor: sidebarOpen ? "var(--bg-selected)" : "transparent",
              color: sidebarOpen ? "var(--primary)" : "var(--text-secondary)",
            }}
          >
            <PanelLeft className="w-4 h-4" />
          </button>
          <div
            className="flex items-center gap-2 font-semibold tracking-tight text-sm"
            style={{ color: "var(--navy)" }}
          >
            <img src="/icon.png" alt="FtpGo" className="w-6 h-6 rounded-lg object-cover shadow-sm" />
            <span>FtpGo</span>
          </div>
        </div>

        {/* Multi-connection Tabs */}
        <div className="flex-1 flex items-center gap-1.5 overflow-x-auto no-scrollbar min-w-0 py-1">
          {tabs.map((tab) => {
            const active = tab.id === activeTabId;
            const statusColor =
              tab.status === "connected"
                ? "#16a34a"
                : tab.status === "connecting" || tab.status === "reconnecting"
                ? "#d97706"
                : tab.status === "error"
                ? "#dc2626"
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
                className="group relative flex items-center gap-2 px-3 h-8 rounded-lg text-xs cursor-pointer shrink-0 max-w-[205px] border transition-all"
                style={{
                  backgroundColor: active ? "var(--bg-surface)" : "transparent",
                  borderColor: active ? "var(--border-strong)" : "transparent",
                  boxShadow: active ? "var(--shadow-card)" : "none",
                  color: active ? "var(--text-primary)" : "var(--text-secondary)",
                }}
              >
                <span
                  className="w-2 h-2 rounded-full shrink-0"
                  style={{ backgroundColor: tab.envTag === "prod" ? "#dc2626" : statusColor }}
                  title={tab.status}
                />
                {tab.envTag === "prod" && (
                  <span className="px-1.5 py-0.5 rounded text-[9px] font-bold tracking-wide bg-red-500/15 text-red-600 dark:text-red-400">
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
                  className={`ml-0.5 p-0.5 rounded-md hover:bg-black/8 dark:hover:bg-white/10 transition-opacity cursor-pointer ${
                    active ? "opacity-65 hover:opacity-100" : "opacity-0 group-hover:opacity-70 hover:opacity-100"
                  }`}
                >
                  <X className="w-3 h-3" />
                </button>
              </div>
            );
          })}
          <button
            onClick={() => void newBlankTab()}
            title={dict.topBar.newTab}
            className="p-1.5 rounded-lg hover:bg-black/5 dark:hover:bg-white/5 transition-colors cursor-pointer shrink-0"
            style={{ color: "var(--text-secondary)" }}
          >
            <Plus className="w-3.5 h-3.5" />
          </button>
        </div>

        {/* Right Controls */}
        <div className="flex items-center gap-1.5 shrink-0">
          {activeTab?.sessionId && !activeTab.siteId && (
            <button
              onClick={handleSaveActiveQuickSite}
              className="ftpgo-btn-secondary flex items-center gap-1.5 px-2.5 h-8 rounded-lg text-xs font-medium cursor-pointer"
              style={{ color: "var(--primary)" }}
            >
              <BookmarkPlus className="w-3.5 h-3.5" />
              <span>{dict.topBar.saveAsSite}</span>
            </button>
          )}

          <button
            onClick={() => setQuickConnectOpen(!quickConnectOpen)}
            className={`flex items-center gap-1.5 px-2.5 h-8 rounded-lg text-xs font-medium cursor-pointer ${
              quickConnectOpen ? "ftpgo-btn-primary" : "ftpgo-btn-secondary"
            }`}
          >
            <Zap className="w-3.5 h-3.5" />
            <span>{dict.topBar.quickConnect}</span>
          </button>

          {/* Segmented Dual / Single Pane Switcher */}
          <div
            className="flex items-center p-0.5 rounded-lg border text-xs"
            style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
          >
            <button
              onClick={() => setViewMode("dual")}
              title={dict.topBar.dualPane}
              className="flex items-center gap-1 px-2 h-7 rounded-md font-medium transition-all cursor-pointer"
              style={{
                backgroundColor: viewMode === "dual" ? "var(--bg-surface)" : "transparent",
                boxShadow: viewMode === "dual" ? "var(--shadow-card)" : "none",
                color: viewMode === "dual" ? "var(--text-primary)" : "var(--text-secondary)",
              }}
            >
              <Columns2 className="w-3.5 h-3.5" />
              <span>{dict.topBar.dualPane}</span>
            </button>
            <button
              onClick={() => setViewMode("single")}
              title={dict.topBar.singlePane}
              className="flex items-center gap-1 px-2 h-7 rounded-md font-medium transition-all cursor-pointer"
              style={{
                backgroundColor: viewMode === "single" ? "var(--bg-surface)" : "transparent",
                boxShadow: viewMode === "single" ? "var(--shadow-card)" : "none",
                color: viewMode === "single" ? "var(--text-primary)" : "var(--text-secondary)",
              }}
            >
              <PanelRight className="w-3.5 h-3.5" />
              <span>{dict.topBar.singlePane}</span>
            </button>
          </div>

          <button
            onClick={() => void cycleTheme()}
            title={themeTitle}
            className="ftpgo-btn-secondary w-8 h-8 flex items-center justify-center rounded-lg cursor-pointer"
          >
            {themeIcon}
          </button>

          <button
            onClick={() => void toggleLanguage()}
            title={dict.topBar.switchLang}
            className="ftpgo-btn-secondary flex items-center gap-1.5 px-2.5 h-8 rounded-lg text-xs font-medium cursor-pointer"
          >
            <Globe className="w-3.5 h-3.5" />
            <span>{dict.topBar.switchLang}</span>
          </button>

          <button
            onClick={() => setSettingsOpen(true)}
            title={dict.common.settings}
            className="ftpgo-btn-secondary w-8 h-8 flex items-center justify-center rounded-lg cursor-pointer"
          >
            <Settings className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      {/* Collapsible Quick Connect Bar */}
      {quickConnectOpen && (
        <form
          onSubmit={handleQuickConnect}
          className="flex flex-wrap items-center gap-2 px-3 py-2.5 border-t text-xs"
          style={{
            backgroundColor: "var(--bg-surface)",
            borderColor: "var(--border-color)",
          }}
        >
          <div className="w-24">
            <Select
              size="sm"
              value={qProto}
              onChange={(val) => handleProtoChange(val as ProtocolType)}
              options={[
                { value: "sftp", label: "SFTP" },
                { value: "ftp", label: "FTP" },
                { value: "ftps", label: "FTPS" },
              ]}
            />
          </div>
          <input
            value={qHost}
            onChange={(e) => setQHost(e.target.value)}
            placeholder={dict.topBar.host}
            className="ftpgo-input w-52 h-7 px-2.5 rounded-md outline-none"
            required
          />
          <input
            value={qPort}
            onChange={(e) => setQPort(e.target.value)}
            placeholder={dict.topBar.port}
            className="ftpgo-input w-16 h-7 px-2.5 rounded-md outline-none text-center tabular-nums"
          />
          <input
            value={qUser}
            onChange={(e) => setQUser(e.target.value)}
            placeholder={dict.topBar.username}
            className="ftpgo-input w-28 h-7 px-2.5 rounded-md outline-none"
          />
          <input
            type="password"
            value={qPass}
            onChange={(e) => setQPass(e.target.value)}
            placeholder={dict.topBar.password}
            className="ftpgo-input w-36 h-7 px-2.5 rounded-md outline-none"
          />
          <button
            type="submit"
            disabled={qLoading}
            className="ftpgo-btn-primary h-7 px-3.5 rounded-md font-medium cursor-pointer disabled:opacity-60"
          >
            {qLoading ? dict.topBar.connecting : dict.topBar.connect}
          </button>
          <button
            type="button"
            onClick={() => setQuickConnectOpen(false)}
            className="p-1 rounded-md opacity-65 hover:opacity-100 cursor-pointer"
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
