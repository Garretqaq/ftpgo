import React from "react";
import { ArrowUpDown, Columns2, Server, Settings, Terminal } from "lucide-react";
import { useI18n } from "../i18n";
import { NavSection, useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";
import { useTransferStore } from "../stores/useTransferStore";

export const Sidebar: React.FC = () => {
  const dict = useI18n();
  const { activeNav, setActiveNav, sidebarOpen, sites } = useAppStore();
  const tabs = useTabsStore((s) => s.tabs);
  const tasks = useTransferStore((s) => s.tasks);

  if (!sidebarOpen) return null;

  const connectedCount = tabs.filter((t) => t.status === "connected").length;
  const activeTransfers = tasks.filter(
    (t) =>
      t.status === "running" ||
      t.status === "queued" ||
      t.status === "scanning" ||
      t.status === "conflict"
  ).length;

  const navItems: {
    id: NavSection;
    label: string;
    icon: React.ReactNode;
    badge?: number;
  }[] = [
    {
      id: "sites",
      label: dict.nav.sites,
      icon: <Server className="w-4 h-4 shrink-0" />,
      badge: sites.length > 0 ? sites.length : undefined,
    },
    {
      id: "workspace",
      label: dict.nav.workspace,
      icon: <Columns2 className="w-4 h-4 shrink-0" />,
      badge: connectedCount > 0 ? connectedCount : undefined,
    },
    {
      id: "transfers",
      label: dict.nav.transfers,
      icon: <ArrowUpDown className="w-4 h-4 shrink-0" />,
      badge: activeTransfers > 0 ? activeTransfers : undefined,
    },
    {
      id: "logs",
      label: dict.nav.logs,
      icon: <Terminal className="w-4 h-4 shrink-0" />,
    },
  ];

  const renderItem = (
    id: NavSection,
    label: string,
    icon: React.ReactNode,
    badge?: number
  ) => {
    const active = activeNav === id;
    return (
      <button
        key={id}
        type="button"
        onClick={() => setActiveNav(id)}
        className="w-full flex items-center justify-between gap-2.5 px-3 h-9 rounded-lg text-[13px] transition-colors cursor-pointer"
        style={{
          backgroundColor: active ? "var(--bg-hover)" : "transparent",
          color: active ? "var(--text-primary)" : "var(--text-secondary)",
          fontWeight: active ? 600 : 500,
        }}
      >
        <span className="flex items-center gap-2.5 min-w-0">
          <span className={active ? "opacity-100" : "opacity-75"}>{icon}</span>
          <span className="truncate">{label}</span>
        </span>
        {badge !== undefined && (
          <span
            className="px-1.5 py-0.2 rounded-full text-[11px] tabular-nums font-medium"
            style={{
              backgroundColor: active ? "var(--bg-surface)" : "var(--bg-hover)",
              color: "var(--text-secondary)",
            }}
          >
            {badge}
          </span>
        )}
      </button>
    );
  };

  return (
    <aside
      className="w-52 shrink-0 flex flex-col border-r h-full select-none"
      style={{
        backgroundColor: "var(--bg-sidebar)",
        borderColor: "var(--border-color)",
      }}
    >
      {/* Brand Lockup (Motty style) */}
      <div className="flex items-center gap-2.5 px-4 pt-4 pb-3">
        <img src="/icon.png" alt="FtpGo" className="w-7 h-7 rounded-lg object-cover shadow-sm" />
        <span className="text-[17px] font-bold tracking-tight" style={{ color: "var(--navy)" }}>
          FtpGo
        </span>
      </div>

      {/* Primary Nav */}
      <nav className="flex-1 px-2.5 py-1 space-y-0.5 overflow-y-auto">
        {navItems.map((item) => renderItem(item.id, item.label, item.icon, item.badge))}
      </nav>

      {/* Bottom Settings Pin */}
      <div className="p-2.5 border-t" style={{ borderColor: "var(--border-color)" }}>
        {renderItem(
          "settings",
          dict.nav.settings,
          <Settings className="w-4 h-4 shrink-0" />
        )}
      </div>
    </aside>
  );
};
