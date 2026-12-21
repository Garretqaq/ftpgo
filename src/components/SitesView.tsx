import React, { useMemo, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  ChevronsDownUp,
  ChevronsUpDown,
  Copy,
  Download,
  Folder,
  FolderPlus,
  LayoutGrid,
  List,
  Pencil,
  Play,
  Plus,
  Search,
  Server,
  Trash2,
  Upload,
  Zap,
} from "lucide-react";
import { AppService, ProtocolType, SiteConfig, SiteService } from "../mygo";
import { formatErrorMessage, useI18n } from "../i18n";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";
import { parseWebdavEndpoint } from "../utils/format";
import { Select } from "./Select";

export const SitesView: React.FC = () => {
  const dict = useI18n();
  const {
    settings,
    groups,
    sites,
    siteSearch,
    setSiteSearch,
    openSiteModal,
    refreshSites,
    addToast,
  } = useAppStore();
  const { tabs, connectSiteInTab, quickConnectInTab } = useTabsStore();

  const [protoFilter, setProtoFilter] = useState<string>("all");
  const [groupFilter, setGroupFilter] = useState<string>("all");
  const [layoutMode, setLayoutMode] = useState<"list" | "card">("list");
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({});
  const [creatingGroup, setCreatingGroup] = useState(false);
  const [groupName, setGroupName] = useState("");
  const [siteMenu, setSiteMenu] = useState<{ site: SiteConfig; x: number; y: number } | null>(null);

  const [quickBarOpen, setQuickBarOpen] = useState(false);
  const [qProto, setQProto] = useState<ProtocolType>("sftp");
  const [qHost, setQHost] = useState("");
  const [qPort, setQPort] = useState("22");
  const [qUser, setQUser] = useState("root");
  const [qPass, setQPass] = useState("");
  const [qLoading, setQLoading] = useState(false);

  const connectedSiteIds = useMemo(() => {
    const set = new Set<string>();
    for (const t of tabs) {
      if (t.siteId && t.status === "connected") set.add(t.siteId);
    }
    return set;
  }, [tabs]);

  const filteredSites = useMemo(() => {
    const q = siteSearch.trim().toLowerCase();
    return sites.filter((s) => {
      if (protoFilter !== "all" && s.protocol !== protoFilter) return false;
      if (groupFilter === "ungrouped" && s.groupId && groups.some((g) => g.id === s.groupId)) {
        return false;
      }
      if (groupFilter !== "all" && groupFilter !== "ungrouped" && s.groupId !== groupFilter) {
        return false;
      }
      if (!q) return true;
      return (
        s.name.toLowerCase().includes(q) ||
        s.host.toLowerCase().includes(q) ||
        s.username.toLowerCase().includes(q) ||
        (s.envTag || "").toLowerCase().includes(q)
      );
    });
  }, [sites, groups, protoFilter, groupFilter, siteSearch]);

  const tryParseQuickTarget = () => {
    const raw = siteSearch.trim();
    if (!raw) {
      setQuickBarOpen(true);
      return;
    }
    // webdav:// and webdavs:// are quick-connect aliases for http(s) WebDAV URLs.
    const dav = raw.match(/^(webdavs?):\/\/(.+)$/i);
    if (dav) {
      let rest = dav[2] ?? "";
      let user = "";
      // userinfo can only precede the first slash: webdav://alice:pw@host/path
      const at = rest.indexOf("@");
      if (at > 0 && !rest.slice(0, at).includes("/")) {
        user = rest.slice(0, at);
        rest = rest.slice(at + 1);
      }
      const [rawUser, rawPass] = user.split(":");
      const userName = rawUser ? decodeURIComponent(rawUser) : "";
      const userPass = rawPass ? decodeURIComponent(rawPass) : "";
      // Plain HTTP cannot carry credentials, so any userinfo upgrades the scheme.
      const scheme = dav[1]?.toLowerCase() === "webdavs" || user ? "https" : "http";
      setQProto("webdav");
      setQUser(userName);
      setQPass(userPass);
      setQHost(`${scheme}://${rest}`);
      setQPort(scheme === "https" ? "443" : "80");
      setQuickBarOpen(true);
      return;
    }
    const m = raw.match(/^(?:(sftp|ftps|ftp):\/\/)?(?:([^@\s]+)@)?([^:\s/]+)(?::(\d+))?/i);
    if (m && m[3]) {
      const proto = (m[1]?.toLowerCase() as ProtocolType) || (protoFilter !== "all" ? (protoFilter as ProtocolType) : "sftp");
      setQProto(proto);
      setQUser(m[2] || "root");
      setQHost(m[3]);
      setQPort(m[4] || (proto === "sftp" ? "22" : "21"));
      setQuickBarOpen(true);
    } else {
      setQuickBarOpen(true);
    }
  };

  const handleQuickSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!qHost.trim()) return;
    setQLoading(true);
    try {
      const isDav = qProto === "webdav";
      let host = qHost.trim();
      let port = Number(qPort) || (qProto === "sftp" ? 22 : 21);
      let webdavUrl: string | undefined;
      if (isDav) {
        const hasCreds = Boolean(qUser.trim() || qPass);
        webdavUrl = /^https?:\/\//i.test(host) ? host : `https://${host}`;
        if (hasCreds && /^http:\/\//i.test(webdavUrl)) {
          // WebDAV credentials are only ever sent over TLS; upgrade silently.
          webdavUrl = webdavUrl.replace(/^http:\/\//i, "https://");
        }
        const endpoint = parseWebdavEndpoint(webdavUrl);
        // Keep the raw text when it is not a URL so the backend reports the
        // precise validation error instead of a generic connection failure.
        host = endpoint.host || qHost.trim();
        port = endpoint.port;
      }
      await quickConnectInTab(
        {
          id: "",
          groupId: "",
          name: host,
          color: "#257BFF",
          envTag: "",
          protocol: qProto,
          host,
          port,
          webdavUrl,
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
      setQuickBarOpen(false);
    } catch (err) {
      addToast("error", formatErrorMessage(err, settings.language));
    } finally {
      setQLoading(false);
    }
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
      if (!files?.[0]) return;
      const imported = await SiteService.importSites(files[0]);
      await refreshSites();
      addToast("success", dict.sidebar.importDone.replace("{count}", String(imported?.length ?? 0)));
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

  const siteEndpoint = (site: SiteConfig): string => {
    if (site.protocol === "webdav" && site.webdavUrl) return site.webdavUrl;
    return `${site.host}:${site.port}`;
  };

  const renderProtoPill = (proto: string) => {
    const upper = proto.toUpperCase();
    const cls =
      proto === "sftp"
        ? "bg-blue-500/12 text-blue-600 dark:text-blue-400"
        : proto === "ftps"
        ? "bg-amber-500/12 text-amber-600 dark:text-amber-400"
        : proto === "webdav"
        ? "bg-emerald-500/12 text-emerald-600 dark:text-emerald-400"
        : "bg-slate-500/12 text-slate-600 dark:text-slate-300";
    return <span className={`px-2 py-0.5 rounded-md font-mono text-[11px] font-semibold ${cls}`}>{upper}</span>;
  };

  const toggleAllGroups = (collapse: boolean) => {
    const next: Record<string, boolean> = {};
    for (const g of groups) next[g.id] = collapse;
    next.__ungrouped = collapse;
    setCollapsedGroups(next);
  };

  const groupedSections = useMemo(() => {
    const list: { id: string; name: string; isSystem?: boolean; items: SiteConfig[] }[] = [];
    for (const grp of groups) {
      const items = filteredSites.filter((s) => s.groupId === grp.id);
      if (items.length > 0 || groupFilter === grp.id) {
        list.push({ id: grp.id, name: grp.name, items });
      }
    }
    const ungrouped = filteredSites.filter(
      (s) => !s.groupId || !groups.some((g) => g.id === s.groupId)
    );
    if (ungrouped.length > 0) {
      list.push({ id: "__ungrouped", name: dict.sidebar.ungrouped, isSystem: true, items: ungrouped });
    }
    return list;
  }, [groups, filteredSites, groupFilter, dict.sidebar.ungrouped]);

  const allCollapsed =
    groupedSections.length > 0 && groupedSections.every((s) => collapsedGroups[s.id]);

  return (
    <div
      className="flex-1 flex flex-col min-w-0 h-full overflow-hidden"
      style={{ backgroundColor: "var(--bg-surface)" }}
    >
      {/* Top Action Bar (Motty-style) */}
      <div className="px-6 pt-5 pb-3 space-y-3 border-b" style={{ borderColor: "var(--border-color)" }}>
        <div className="flex flex-wrap items-center gap-2.5">
          <div className="ftpgo-input flex items-center gap-2 flex-1 min-w-[260px] h-9 px-3 rounded-lg">
            <Search className="w-4 h-4 opacity-45 shrink-0" />
            <input
              value={siteSearch}
              onChange={(e) => setSiteSearch(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && siteSearch.includes("@")) {
                  tryParseQuickTarget();
                }
              }}
              placeholder={dict.sitesView.searchOrQuickPlaceholder}
              className="w-full bg-transparent outline-none text-[13px]"
            />
          </div>

          <div className="w-32">
            <Select
              size="lg"
              value={protoFilter}
              onChange={setProtoFilter}
              options={[
                { value: "all", label: dict.sitesView.allProtocols },
                { value: "sftp", label: "SFTP" },
                { value: "ftp", label: "FTP" },
                { value: "ftps", label: "FTPS" },
                { value: "webdav", label: "WebDAV" },
              ]}
            />
          </div>

          <button
            type="button"
            onClick={tryParseQuickTarget}
            className="ftpgo-btn-secondary h-9 px-3.5 rounded-lg text-[13px] font-medium flex items-center gap-1.5 cursor-pointer"
          >
            <Zap className="w-3.5 h-3.5" />
            <span>{dict.topBar.quickConnect}</span>
          </button>

          <div className="flex-1" />

          <button
            type="button"
            onClick={() => void handleImport()}
            className="ftpgo-btn-secondary h-9 px-3.5 rounded-lg text-[13px] font-medium flex items-center gap-1.5 cursor-pointer"
          >
            <Download className="w-3.5 h-3.5" />
            <span>{dict.sidebar.importSites}</span>
          </button>

          <button
            type="button"
            onClick={() => void handleExport([])}
            className="ftpgo-btn-secondary h-9 px-3.5 rounded-lg text-[13px] font-medium flex items-center gap-1.5 cursor-pointer"
          >
            <Upload className="w-3.5 h-3.5" />
            <span>{dict.sidebar.exportSites}</span>
          </button>

          <button
            type="button"
            onClick={() => openSiteModal(null)}
            className="ftpgo-btn-ink h-9 px-4 rounded-lg text-[13px] font-medium flex items-center gap-1.5 cursor-pointer"
          >
            <Plus className="w-4 h-4" />
            <span>{dict.sidebar.newSite}</span>
          </button>
        </div>

        {/* Inline Quick Connect Strip */}
        {quickBarOpen && (
          <form
            onSubmit={handleQuickSubmit}
            className="flex flex-wrap items-center gap-2 p-3 rounded-xl border text-xs"
            style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
          >
            <div className="w-24">
              <Select
                size="sm"
                value={qProto}
                onChange={(v) => {
                  const p = v as ProtocolType;
                  setQProto(p);
                  setQPort(p === "sftp" ? "22" : p === "webdav" ? "443" : "21");
                  if (p === "webdav") {
                    // WebDAV prefers anonymous or explicit credentials, not the SFTP default.
                    if (qUser === "root") setQUser("");
                    if (!/^https?:\/\//i.test(qHost)) {
                      setQHost(qHost ? `https://${qHost.replace(/^webdavs?:\/\//i, "")}` : "");
                    }
                  }
                }}
                options={[
                  { value: "sftp", label: "SFTP" },
                  { value: "ftp", label: "FTP" },
                  { value: "ftps", label: "FTPS" },
                  { value: "webdav", label: "WebDAV" },
                ]}
              />
            </div>
            <input
              value={qHost}
              onChange={(e) => setQHost(e.target.value)}
              placeholder={qProto === "webdav" ? "https://example.com/remote.php/dav/files/user/" : dict.topBar.host}
              className="ftpgo-input flex-1 min-w-[160px] h-7 px-2.5 rounded-md outline-none"
              required
            />
            {qProto !== "webdav" && (
              <input
                value={qPort}
                onChange={(e) => setQPort(e.target.value)}
                placeholder={dict.topBar.port}
                className="ftpgo-input w-16 h-7 px-2 rounded-md outline-none text-center tabular-nums"
              />
            )}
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
              className="ftpgo-btn-ink h-7 px-3.5 rounded-md font-medium cursor-pointer disabled:opacity-50"
            >
              {qLoading ? dict.topBar.connecting : dict.topBar.connect}
            </button>
            <button
              type="button"
              onClick={() => setQuickBarOpen(false)}
              className="ftpgo-btn-secondary h-7 px-2.5 rounded-md cursor-pointer"
            >
              {dict.common.cancel}
            </button>
          </form>
        )}

        {/* Group Filter Pills + View Switch */}
        <div className="flex items-center justify-between gap-3 pt-1">
          <div className="flex items-center gap-1.5 overflow-x-auto no-scrollbar">
            <button
              type="button"
              onClick={() => setGroupFilter("all")}
              className="px-3 h-7 rounded-full text-xs font-medium transition-colors cursor-pointer shrink-0"
              style={{
                backgroundColor: groupFilter === "all" ? "var(--bg-hover)" : "transparent",
                color: groupFilter === "all" ? "var(--text-primary)" : "var(--text-secondary)",
              }}
            >
              {dict.sitesView.allCount} {sites.length}
            </button>

            {groups.map((grp) => {
              const count = sites.filter((s) => s.groupId === grp.id).length;
              const active = groupFilter === grp.id;
              return (
                <button
                  key={grp.id}
                  type="button"
                  onClick={() => setGroupFilter(grp.id)}
                  className="px-3 h-7 rounded-full text-xs font-medium transition-colors cursor-pointer shrink-0"
                  style={{
                    backgroundColor: active ? "var(--bg-hover)" : "transparent",
                    color: active ? "var(--text-primary)" : "var(--text-secondary)",
                  }}
                >
                  {grp.name} {count}
                </button>
              );
            })}

            <button
              type="button"
              onClick={() => setCreatingGroup((v) => !v)}
              className="flex items-center gap-1 px-2.5 h-7 rounded-full text-xs hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer shrink-0"
              style={{ color: "var(--text-muted)" }}
            >
              <FolderPlus className="w-3.5 h-3.5" />
              <span>{dict.sidebar.newGroup}</span>
            </button>

            {creatingGroup && (
              <form onSubmit={handleCreateGroup} className="flex items-center gap-1.5 ml-1">
                <input
                  autoFocus
                  value={groupName}
                  onChange={(e) => setGroupName(e.target.value)}
                  placeholder={dict.sidebar.groupNamePrompt}
                  className="ftpgo-input w-36 h-7 px-2.5 rounded-md text-xs outline-none"
                />
                <button
                  type="submit"
                  className="ftpgo-btn-ink h-7 px-2.5 rounded-md text-xs font-medium cursor-pointer"
                >
                  {dict.common.create}
                </button>
              </form>
            )}
          </div>

          <div className="flex items-center gap-1 shrink-0" style={{ color: "var(--text-secondary)" }}>
            <button
              type="button"
              onClick={() => toggleAllGroups(!allCollapsed)}
              title={allCollapsed ? dict.sitesView.expandAll : dict.sitesView.collapseAll}
              className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              {allCollapsed ? <ChevronsUpDown className="w-4 h-4" /> : <ChevronsDownUp className="w-4 h-4" />}
            </button>
            <button
              type="button"
              onClick={() => setLayoutMode("list")}
              title={dict.sitesView.listView}
              className="p-1.5 rounded-md cursor-pointer"
              style={{
                backgroundColor: layoutMode === "list" ? "var(--bg-hover)" : "transparent",
              }}
            >
              <List className="w-4 h-4" />
            </button>
            <button
              type="button"
              onClick={() => setLayoutMode("card")}
              title={dict.sitesView.cardView}
              className="p-1.5 rounded-md cursor-pointer"
              style={{
                backgroundColor: layoutMode === "card" ? "var(--bg-hover)" : "transparent",
              }}
            >
              <LayoutGrid className="w-4 h-4" />
            </button>
          </div>
        </div>
      </div>

      {/* Main Content */}
      <div className="flex-1 overflow-y-auto px-6 py-4">
        {filteredSites.length === 0 ? (
          <div className="h-full flex items-center justify-center">
            <div
              className="max-w-md w-full rounded-2xl border p-8 text-center space-y-4"
              style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
            >
              <img src="/icon.png" alt="FtpGo" className="mx-auto w-16 h-16 rounded-2xl object-cover shadow-sm" />
              <div className="space-y-1">
                <h2 className="text-base font-semibold">{dict.sidebar.emptySites}</h2>
                <p className="text-xs leading-relaxed" style={{ color: "var(--text-secondary)" }}>
                  {dict.sidebar.emptyHint}
                </p>
              </div>
              <div className="flex items-center justify-center gap-2.5 pt-1">
                <button
                  onClick={() => openSiteModal(null)}
                  className="ftpgo-btn-ink h-9 px-4 rounded-lg text-xs font-medium flex items-center gap-1.5 cursor-pointer"
                >
                  <Plus className="w-4 h-4" />
                  <span>{dict.welcome.newSiteBtn}</span>
                </button>
                <button
                  onClick={() => void handleImport()}
                  className="ftpgo-btn-secondary h-9 px-4 rounded-lg text-xs font-medium flex items-center gap-1.5 cursor-pointer"
                >
                  <Download className="w-3.5 h-3.5" />
                  <span>{dict.welcome.importBtn}</span>
                </button>
              </div>
            </div>
          </div>
        ) : layoutMode === "list" ? (
          <div className="space-y-4">
            {/* Table Column Header */}
            <div
              className="grid grid-cols-12 items-center px-3 py-1.5 text-[11px] font-medium border-b"
              style={{ borderColor: "var(--border-color)", color: "var(--text-muted)" }}
            >
              <div className="col-span-4">{dict.sitesView.colName}</div>
              <div className="col-span-3">{dict.sitesView.colAddress}</div>
              <div className="col-span-1">{dict.sitesView.colProtocol}</div>
              <div className="col-span-1">{dict.sitesView.colTag}</div>
              <div className="col-span-2">{dict.sitesView.colDefaultDir}</div>
              <div className="col-span-1 text-right">{dict.sitesView.colStatus}</div>
            </div>

            {groupedSections.map((sec) => {
              const collapsed = !!collapsedGroups[sec.id];
              return (
                <div key={sec.id} className="space-y-1">
                  {/* Group Row */}
                  <div className="group flex items-center justify-between px-2 py-1.5 rounded-lg hover:bg-black/[0.03] dark:hover:bg-white/[0.03]">
                    <button
                      type="button"
                      onClick={() =>
                        setCollapsedGroups((prev) => ({ ...prev, [sec.id]: !prev[sec.id] }))
                      }
                      className="flex items-center gap-2 text-[13px] font-semibold cursor-pointer"
                    >
                      {collapsed ? (
                        <ChevronRight className="w-3.5 h-3.5 opacity-60" />
                      ) : (
                        <ChevronDown className="w-3.5 h-3.5 opacity-60" />
                      )}
                      <Folder className="w-4 h-4" style={{ color: "var(--folder)" }} />
                      <span>{sec.name}</span>
                      <span className="text-xs font-normal tabular-nums" style={{ color: "var(--text-muted)" }}>
                        ({sec.items.length})
                      </span>
                    </button>
                    {!sec.isSystem && (
                      <button
                        type="button"
                        onClick={async () => {
                          await SiteService.deleteGroup(sec.id);
                          await refreshSites();
                        }}
                        title={dict.sidebar.deleteGroup}
                        className="opacity-0 group-hover:opacity-70 hover:opacity-100 p-1 rounded cursor-pointer"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    )}
                  </div>

                  {/* Site Rows */}
                  {!collapsed &&
                    sec.items.map((site) => {
                      const isOnline = connectedSiteIds.has(site.id);
                      return (
                        <div
                          key={site.id}
                          onDoubleClick={() => void connectSiteInTab(site, {}, true)}
                          onContextMenu={(e) => {
                            e.preventDefault();
                            setSiteMenu({ site, x: e.clientX, y: e.clientY });
                          }}
                          className="group grid grid-cols-12 items-center px-3 py-2.5 rounded-xl cursor-pointer transition-colors hover:bg-black/[0.035] dark:hover:bg-white/[0.04]"
                        >
                          <div className="col-span-4 flex items-center gap-3 min-w-0 pr-3">
                            <div
                              className="w-9 h-9 rounded-xl flex items-center justify-center shrink-0 text-white shadow-xs"
                              style={{ backgroundColor: site.color || "var(--primary)" }}
                            >
                              <Server className="w-4 h-4" />
                            </div>
                            <div className="min-w-0">
                              <div className="font-medium text-[13.5px] truncate">{site.name}</div>
                              <div className="text-xs truncate" style={{ color: "var(--text-muted)" }}>
                                {site.username || "anonymous"}
                              </div>
                            </div>
                          </div>

                          <div className="col-span-3 font-mono text-[12.5px] truncate pr-2">
                            {siteEndpoint(site)}
                          </div>

                          <div className="col-span-1">{renderProtoPill(site.protocol)}</div>

                          <div className="col-span-1">
                            {site.envTag === "prod" ? (
                              <span className="px-1.5 py-0.5 rounded text-[10px] font-bold bg-red-500/15 text-red-600 dark:text-red-400">
                                PROD
                              </span>
                            ) : site.envTag ? (
                              <span
                                className="px-1.5 py-0.5 rounded text-[10px] font-semibold uppercase"
                                style={{ backgroundColor: "var(--bg-subtle)", color: "var(--text-secondary)" }}
                              >
                                {site.envTag}
                              </span>
                            ) : null}
                          </div>

                          <div
                            className="col-span-2 font-mono text-xs truncate pr-2"
                            style={{ color: "var(--text-secondary)" }}
                          >
                            {site.defaultRemoteDir || "/"}
                          </div>

                          <div className="col-span-1 flex items-center justify-end gap-2">
                            <div className="flex items-center gap-1 opacity-0 group-hover:opacity-100 transition-opacity">
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  void connectSiteInTab(site, {}, true);
                                }}
                                title={dict.topBar.connect}
                                className="p-1.5 rounded-md hover:bg-black/8 dark:hover:bg-white/10 cursor-pointer"
                              >
                                <Play className="w-3.5 h-3.5" style={{ color: "var(--primary)" }} />
                              </button>
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  openSiteModal(site);
                                }}
                                title={dict.common.edit}
                                className="p-1.5 rounded-md hover:bg-black/8 dark:hover:bg-white/10 cursor-pointer"
                              >
                                <Pencil className="w-3.5 h-3.5" />
                              </button>
                            </div>
                            <span
                              className="group-hover:hidden inline-flex items-center gap-1.5 text-xs"
                              style={{ color: isOnline ? "var(--upload)" : "var(--text-muted)" }}
                            >
                              <span
                                className="w-1.5 h-1.5 rounded-full"
                                style={{ backgroundColor: isOnline ? "var(--upload)" : "var(--text-muted)" }}
                              />
                              <span>{isOnline ? dict.sitesView.connected : dict.sitesView.disconnected}</span>
                            </span>
                          </div>
                        </div>
                      );
                    })}
                </div>
              );
            })}
          </div>
        ) : (
          /* Card Grid Mode */
          <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3">
            {filteredSites.map((site) => {
              const isOnline = connectedSiteIds.has(site.id);
              return (
                <div
                  key={site.id}
                  onDoubleClick={() => void connectSiteInTab(site, {}, true)}
                  onContextMenu={(e) => {
                    e.preventDefault();
                    setSiteMenu({ site, x: e.clientX, y: e.clientY });
                  }}
                  className="group rounded-xl border p-4 space-y-3 cursor-pointer transition-all hover:border-[var(--border-strong)]"
                  style={{ backgroundColor: "var(--bg-app)", borderColor: "var(--border-color)" }}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex items-center gap-3 min-w-0">
                      <div
                        className="w-9 h-9 rounded-xl flex items-center justify-center shrink-0 text-white"
                        style={{ backgroundColor: site.color || "var(--primary)" }}
                      >
                        <Server className="w-4 h-4" />
                      </div>
                      <div className="min-w-0">
                        <div className="font-semibold text-sm truncate">{site.name}</div>
                        <div className="text-xs font-mono truncate" style={{ color: "var(--text-secondary)" }}>
                          {site.username ? `${site.username}@` : ""}
                          {siteEndpoint(site)}
                        </div>
                      </div>
                    </div>
                    {renderProtoPill(site.protocol)}
                  </div>
                  <div className="flex items-center justify-between pt-2 border-t text-xs" style={{ borderColor: "var(--border-color)" }}>
                    <span style={{ color: isOnline ? "var(--upload)" : "var(--text-muted)" }}>
                      ● {isOnline ? dict.sitesView.connected : dict.sitesView.disconnected}
                    </span>
                    <div className="flex items-center gap-1">
                      <button
                        type="button"
                        onClick={() => openSiteModal(site)}
                        className="ftpgo-btn-secondary px-2.5 h-7 rounded-md text-xs cursor-pointer"
                      >
                        {dict.common.edit}
                      </button>
                      <button
                        type="button"
                        onClick={() => void connectSiteInTab(site, {}, true)}
                        className="ftpgo-btn-ink px-3 h-7 rounded-md text-xs font-medium cursor-pointer"
                      >
                        {dict.topBar.connect}
                      </button>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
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
    </div>
  );
};
