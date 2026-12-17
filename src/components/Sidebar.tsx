import React, { useMemo, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  Clock,
  Copy,
  Download,
  Folder,
  FolderPlus,
  Pencil,
  Plus,
  Search,
  Server,
  Trash2,
  Upload,
} from "lucide-react";
import { AppService, SiteConfig, SiteService } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";

export const Sidebar: React.FC = () => {
  const dict = useI18n();
  const {
    settings,
    groups,
    sites,
    sidebarOpen,
    siteSearch,
    setSiteSearch,
    openSiteModal,
    refreshSites,
    addToast,
  } = useAppStore();
  const { connectSiteInTab } = useTabsStore();

  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({});
  const [creatingGroup, setCreatingGroup] = useState(false);
  const [groupName, setGroupName] = useState("");
  const [siteMenu, setSiteMenu] = useState<{ site: SiteConfig; x: number; y: number } | null>(null);

  const filteredSites = useMemo(() => {
    const q = siteSearch.trim().toLowerCase();
    if (!q) return sites;
    return sites.filter(
      (s) =>
        s.name.toLowerCase().includes(q) ||
        s.host.toLowerCase().includes(q) ||
        s.username.toLowerCase().includes(q) ||
        (s.envTag || "").toLowerCase().includes(q)
    );
  }, [sites, siteSearch]);

  const recentSites = useMemo(() => {
    return [...filteredSites]
      .filter((s) => Boolean(s.lastConnectedAt))
      .sort((a, b) => (b.lastConnectedAt ?? "").localeCompare(a.lastConnectedAt ?? ""))
      .slice(0, 4);
  }, [filteredSites]);

  if (!sidebarOpen) return null;

  const toggleGroup = (id: string) => {
    setCollapsedGroups((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const handleCreateGroup = async (e: React.FormEvent) => {
    e.preventDefault();
    const name = groupName.trim();
    if (!name) return;
    try {
      await SiteService.saveGroup({ id: "", name, sortOrder: groups.length + 1 });
      setGroupName("");
      setCreatingGroup(false);
      await refreshSites();
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const handleImport = async () => {
    try {
      const files = await AppService.pickFiles({
        title: dict.sidebar.importSites,
        multiple: false,
        directories: false,
        extensions: ["json"],
        filterName: "FtpGo Config",
      });
      if (!files || files.length === 0 || !files[0]) return;
      const imported = await SiteService.importSites(files[0]);
      await refreshSites();
      addToast(
        "success",
        dict.sidebar.importDone.replace("{count}", String(imported?.length ?? 0))
      );
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const handleExport = async (ids: string[]) => {
    try {
      const outPath = await AppService.pickSavePath({
        title: dict.sidebar.exportSites,
        defaultName: "ftpgo-sites.ftpgo.json",
      });
      if (!outPath) return;
      await SiteService.exportSites(ids, outPath);
      addToast("success", dict.sidebar.exportDone);
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const handleDuplicate = async (site: SiteConfig) => {
    try {
      await SiteService.saveSite(
        {
          ...site,
          id: "",
          name: `${site.name} (Copy)`,
          hasPassword: false,
          hasPassphrase: false,
          lastConnectedAt: undefined,
        },
        {}
      );
      await refreshSites();
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const handleDeleteSite = async (site: SiteConfig) => {
    try {
      await SiteService.deleteSite(site.id);
      await refreshSites();
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    }
  };

  const renderProtocolBadge = (proto: string) => {
    const upper = proto.toUpperCase();
    const badgeStyle =
      proto === "sftp"
        ? { backgroundColor: "rgba(37,123,255,0.12)", color: "var(--primary)" }
        : proto === "ftps"
        ? { backgroundColor: "rgba(217,119,6,0.13)", color: "var(--warning)" }
        : { backgroundColor: "var(--bg-subtle)", color: "var(--text-secondary)" };
    return (
      <span
        className="px-1.5 py-0.2 rounded font-mono text-[10px] font-semibold tracking-tight shrink-0"
        style={badgeStyle}
      >
        {upper}
      </span>
    );
  };

  const renderSiteItem = (site: SiteConfig, keyPrefix = "g") => (
    <div
      key={`${keyPrefix}-${site.id}`}
      onDoubleClick={() => void connectSiteInTab(site, {}, true)}
      onContextMenu={(e) => {
        e.preventDefault();
        setSiteMenu({ site, x: e.clientX, y: e.clientY });
      }}
      className="group flex items-center gap-2.5 px-2.5 py-2 rounded-lg cursor-pointer text-xs transition-colors hover:bg-black/[0.045] dark:hover:bg-white/[0.05]"
    >
      <div className="relative shrink-0">
        <Server className="w-4 h-4 opacity-70" />
        <span
          className="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full ring-2 ring-[var(--bg-sidebar)]"
          style={{ backgroundColor: site.color || "var(--primary)" }}
        />
      </div>
      <div className="flex-1 min-w-0 space-y-0.5">
        <div className="flex items-center gap-1.5">
          <span className="truncate font-medium text-[12.5px]">{site.name}</span>
          {site.envTag === "prod" && (
            <span className="px-1 rounded text-[9px] font-bold bg-red-500/15 text-red-600 dark:text-red-400">
              PROD
            </span>
          )}
        </div>
        <div className="flex items-center gap-1.5 text-[11px] truncate" style={{ color: "var(--text-muted)" }}>
          {renderProtocolBadge(site.protocol)}
          <span className="truncate">
            {site.host}:{site.port}
          </span>
        </div>
      </div>
      <button
        onClick={(e) => {
          e.stopPropagation();
          void connectSiteInTab(site, {}, true);
        }}
        className="ftpgo-btn-primary opacity-0 group-hover:opacity-100 px-2 py-1 rounded-md text-[11px] font-medium cursor-pointer"
      >
        Go
      </button>
    </div>
  );

  const ungroupedSites = filteredSites.filter(
    (s) => !s.groupId || !groups.some((g) => g.id === s.groupId)
  );

  return (
    <aside
      className="w-72 shrink-0 flex flex-col border-r h-full"
      style={{
        backgroundColor: "var(--bg-sidebar)",
        borderColor: "var(--border-color)",
      }}
    >
      {/* Header */}
      <div
        className="flex items-center justify-between px-3.5 py-2.5 border-b"
        style={{ borderColor: "var(--border-color)" }}
      >
        <span
          className="font-semibold text-[11px] uppercase tracking-wider"
          style={{ color: "var(--text-secondary)" }}
        >
          {dict.sidebar.title}
        </span>
        <button
          onClick={() => setCreatingGroup(!creatingGroup)}
          title={dict.sidebar.newGroup}
          className="p-1 rounded-md hover:bg-black/5 dark:hover:bg-white/5 transition-colors cursor-pointer"
          style={{ color: "var(--text-secondary)" }}
        >
          <FolderPlus className="w-3.5 h-3.5" />
        </button>
      </div>

      {/* Search */}
      <div className="p-2.5 border-b space-y-2" style={{ borderColor: "var(--border-color)" }}>
        <div className="ftpgo-input flex items-center gap-2 px-2.5 h-8 rounded-lg">
          <Search className="w-3.5 h-3.5 opacity-55 shrink-0" />
          <input
            value={siteSearch}
            onChange={(e) => setSiteSearch(e.target.value)}
            placeholder={dict.sidebar.searchPlaceholder}
            className="w-full bg-transparent outline-none text-xs"
          />
        </div>
        {creatingGroup && (
          <form onSubmit={handleCreateGroup} className="flex gap-1.5">
            <input
              autoFocus
              value={groupName}
              onChange={(e) => setGroupName(e.target.value)}
              placeholder={dict.sidebar.groupNamePrompt}
              className="ftpgo-input flex-1 h-7 px-2.5 text-xs rounded-md outline-none"
            />
            <button
              type="submit"
              className="ftpgo-btn-primary px-2.5 h-7 text-xs rounded-md font-medium cursor-pointer"
            >
              {dict.common.create}
            </button>
          </form>
        )}
      </div>

      {/* Tree */}
      <div className="flex-1 overflow-y-auto p-2 space-y-3">
        {recentSites.length > 0 && (
          <div>
            <div
              className="flex items-center gap-1.5 px-2 py-1 text-[10.5px] font-semibold uppercase tracking-wider"
              style={{ color: "var(--text-muted)" }}
            >
              <Clock className="w-3 h-3" />
              <span>{dict.sidebar.recent}</span>
            </div>
            <div className="space-y-0.5">{recentSites.map((s) => renderSiteItem(s, "recent"))}</div>
          </div>
        )}

        {groups.map((grp) => {
          const groupSites = filteredSites.filter((s) => s.groupId === grp.id);
          const collapsed = !!collapsedGroups[grp.id];
          return (
            <div key={grp.id}>
              <div
                onClick={() => toggleGroup(grp.id)}
                className="group flex items-center justify-between px-2 py-1.5 rounded-lg cursor-pointer hover:bg-black/[0.04] dark:hover:bg-white/[0.04]"
              >
                <div className="flex items-center gap-1.5 text-xs font-medium min-w-0">
                  {collapsed ? (
                    <ChevronRight className="w-3.5 h-3.5 opacity-60" />
                  ) : (
                    <ChevronDown className="w-3.5 h-3.5 opacity-60" />
                  )}
                  <Folder className="w-3.5 h-3.5 shrink-0" style={{ color: "var(--folder)" }} />
                  <span className="truncate">{grp.name}</span>
                  <span className="text-[11px] tabular-nums" style={{ color: "var(--text-muted)" }}>
                    {groupSites.length}
                  </span>
                </div>
                <button
                  onClick={async (e) => {
                    e.stopPropagation();
                    await SiteService.deleteGroup(grp.id);
                    await refreshSites();
                  }}
                  title={dict.sidebar.deleteGroup}
                  className="opacity-0 group-hover:opacity-70 hover:opacity-100 p-1 rounded cursor-pointer"
                >
                  <Trash2 className="w-3 h-3" />
                </button>
              </div>
              {!collapsed && (
                <div className="pl-2.5 mt-0.5 space-y-0.5">{groupSites.map((s) => renderSiteItem(s))}</div>
              )}
            </div>
          );
        })}

        {ungroupedSites.length > 0 && (
          <div>
            {groups.length > 0 && (
              <div
                className="px-2 py-1 text-[10.5px] font-semibold uppercase tracking-wider"
                style={{ color: "var(--text-muted)" }}
              >
                {dict.sidebar.ungrouped}
              </div>
            )}
            <div className="space-y-0.5">{ungroupedSites.map((s) => renderSiteItem(s))}</div>
          </div>
        )}

        {filteredSites.length === 0 && (
          <div className="px-4 py-12 text-center text-xs space-y-1.5" style={{ color: "var(--text-muted)" }}>
            <div className="font-medium text-[var(--text-secondary)]">{dict.sidebar.emptySites}</div>
            <div className="leading-relaxed">{dict.sidebar.emptyHint}</div>
          </div>
        )}
      </div>

      {/* Footer Actions */}
      <div
        className="p-2.5 border-t flex items-center gap-1.5"
        style={{ borderColor: "var(--border-color)" }}
      >
        <button
          onClick={() => openSiteModal(null)}
          className="ftpgo-btn-primary flex-1 flex items-center justify-center gap-1.5 h-8 rounded-lg text-xs font-medium cursor-pointer"
        >
          <Plus className="w-3.5 h-3.5" />
          <span>{dict.sidebar.newSite}</span>
        </button>
        <button
          onClick={() => void handleImport()}
          title={dict.sidebar.importSites}
          className="ftpgo-btn-secondary flex items-center gap-1 px-2.5 h-8 rounded-lg text-xs cursor-pointer"
        >
          <Download className="w-3.5 h-3.5" />
          <span>{dict.sidebar.importSites}</span>
        </button>
        <button
          onClick={() => void handleExport([])}
          title={dict.sidebar.exportSites}
          className="ftpgo-btn-secondary flex items-center gap-1 px-2.5 h-8 rounded-lg text-xs cursor-pointer"
        >
          <Upload className="w-3.5 h-3.5" />
          <span>{dict.sidebar.exportSites}</span>
        </button>
      </div>

      {/* Site Context Menu */}
      {siteMenu && (
        <div
          className="fixed inset-0 z-50"
          onClick={() => setSiteMenu(null)}
          onContextMenu={(e) => {
            e.preventDefault();
            setSiteMenu(null);
          }}
        >
          <div
            className="ftpgo-menu-enter fixed p-1 rounded-xl border min-w-[160px] text-xs"
            style={{
              left: siteMenu.x,
              top: siteMenu.y,
              backgroundColor: "var(--bg-elevated)",
              borderColor: "var(--border-color)",
            }}
          >
            <button
              onClick={() => {
                void connectSiteInTab(siteMenu.site, {}, false);
                setSiteMenu(null);
              }}
              className="w-full px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer font-medium"
            >
              {dict.topBar.connect}
            </button>
            <button
              onClick={() => {
                openSiteModal(siteMenu.site);
                setSiteMenu(null);
              }}
              className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              <Pencil className="w-3.5 h-3.5" />
              <span>{dict.common.edit}</span>
            </button>
            <button
              onClick={() => {
                void handleDuplicate(siteMenu.site);
                setSiteMenu(null);
              }}
              className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              <Copy className="w-3.5 h-3.5" />
              <span>{dict.common.duplicate}</span>
            </button>
            <button
              onClick={() => {
                void handleExport([siteMenu.site.id]);
                setSiteMenu(null);
              }}
              className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              <Upload className="w-3.5 h-3.5" />
              <span>{dict.sidebar.exportSites}</span>
            </button>
            <div className="my-1 border-t" style={{ borderColor: "var(--border-color)" }} />
            <button
              onClick={() => {
                void handleDeleteSite(siteMenu.site);
                setSiteMenu(null);
              }}
              className="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-left text-red-600 dark:text-red-400 hover:bg-red-500/10 cursor-pointer"
            >
              <Trash2 className="w-3.5 h-3.5" />
              <span>{dict.common.delete}</span>
            </button>
          </div>
        </div>
      )}
    </aside>
  );
};
