import React, { useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  ArrowDown,
  ArrowUp,
  ChevronDown,
  ChevronUp,
  Copy,
  FolderOpen,
  Pause,
  Play,
  RotateCcw,
  Terminal,
  Trash2,
  X,
} from "lucide-react";
import { LocalFSService, TransferService, TransferTask } from "../mygo";
import { useI18n } from "../i18n";
import { formatBytes, formatETA, formatSpeed } from "../utils/format";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";
import { useTransferStore } from "../stores/useTransferStore";
import { Select } from "./Select";

interface BottomDrawerProps {
  fullPage?: boolean;
  forcedTab?: "queue" | "logs";
}

type QueueRow =
  | { kind: "header"; key: string; label: string; count: number }
  | { kind: "task"; key: string; task: TransferTask };

export const BottomDrawer: React.FC<BottomDrawerProps> = ({ fullPage = false, forcedTab }) => {
  const dict = useI18n();
  const { drawerOpen, drawerTab, setDrawerOpen, setDrawerTab, addToast } = useAppStore();
  const activeTab = forcedTab ?? drawerTab;
  const isOpen = fullPage || drawerOpen;
  const { tabs } = useTabsStore();
  const { tasks, logs, logSessionFilter, setLogSessionFilter, clearLogs } = useTransferStore();
  const [logLevelFilter, setLogLevelFilter] = useState<string>("all");
  const queueScrollRef = useRef<HTMLDivElement>(null);

  const stats = useMemo(() => {
    const connectedSessions = tabs.filter((t) => t.status === "connected").length;
    const activeTasks = tasks.filter(
      (t) =>
        t.status === "running" ||
        t.status === "queued" ||
        t.status === "scanning" ||
        t.status === "conflict"
    );
    const totalSpeed = tasks.reduce(
      (sum, t) => (t.status === "running" ? sum + (t.speedBps || 0) : sum),
      0
    );
    const remainingBytes = activeTasks.reduce(
      (sum, t) =>
        t.status === "scanning"
          ? sum
          : sum + Math.max(0, (t.totalBytes || 0) - (t.transferredBytes || 0)),
      0
    );
    const eta = totalSpeed > 0 ? remainingBytes / totalSpeed : 0;
    return {
      connectedSessions,
      activeCount: activeTasks.length,
      totalSpeed,
      eta,
    };
  }, [tabs, tasks]);

  const filteredLogs = useMemo(() => {
    return logs.filter((l) => {
      if (logSessionFilter !== "all" && l.sessionId !== logSessionFilter) return false;
      if (logLevelFilter !== "all" && l.level !== logLevelFilter) return false;
      return true;
    });
  }, [logs, logSessionFilter, logLevelFilter]);

  const flatRows = useMemo<QueueRow[]>(() => {
    const active: TransferTask[] = [];
    const attention: TransferTask[] = [];
    const finished: TransferTask[] = [];
    for (const t of tasks) {
      if (
        t.status === "running" ||
        t.status === "queued" ||
        t.status === "scanning" ||
        t.status === "paused"
      ) {
        active.push(t);
      } else if (t.status === "conflict" || t.status === "failed") {
        attention.push(t);
      } else {
        finished.push(t);
      }
    }
    const rows: QueueRow[] = [];
    const pushGroup = (key: string, label: string, items: TransferTask[]) => {
      if (items.length === 0) return;
      rows.push({ kind: "header", key: `hdr-${key}`, label, count: items.length });
      for (const task of items) {
        rows.push({ kind: "task", key: task.id, task });
      }
    };
    pushGroup("active", dict.drawer.groupRunning, active);
    pushGroup("attention", dict.drawer.groupFailed, attention);
    pushGroup("finished", dict.drawer.groupFinished, finished);
    return rows;
  }, [tasks, dict.drawer.groupRunning, dict.drawer.groupFailed, dict.drawer.groupFinished]);

  const queueVirtualizer = useVirtualizer({
    count: flatRows.length,
    getScrollElement: () => queueScrollRef.current,
    estimateSize: (idx) => (flatRows[idx]?.kind === "header" ? 26 : 36),
    overscan: 10,
  });

  const handleCopyLogs = async () => {
    const text = filteredLogs
      .map(
        (l) =>
          `[${new Date(l.timestamp).toLocaleTimeString()}] [${l.protocol.toUpperCase()}] ${l.message}`
      )
      .join("\n");
    try {
      await navigator.clipboard.writeText(text);
      addToast("success", dict.common.copied);
    } catch {
      // ignore clipboard errors
    }
  };

  return (
    <section
      className={`${fullPage ? "flex-1 h-full" : "border-t shrink-0"} flex flex-col`}
      style={{
        backgroundColor: "var(--bg-surface)",
        borderColor: "var(--border-color)",
      }}
    >
      {/* Header Bar */}
      <div
        className={`flex items-center justify-between px-4 ${fullPage ? "h-12" : "h-9"} border-b text-xs`}
        style={{ backgroundColor: fullPage ? "var(--bg-surface)" : "var(--bg-sidebar)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-center gap-1.5">
          {!forcedTab ? (
            <>
              <button
                onClick={() => setDrawerTab("queue")}
                className="px-2.5 h-6 rounded-md font-medium transition-colors cursor-pointer"
                style={{
                  backgroundColor: isOpen && activeTab === "queue" ? "var(--bg-surface)" : "transparent",
                  boxShadow: isOpen && activeTab === "queue" ? "var(--shadow-card)" : "none",
                  color: isOpen && activeTab === "queue" ? "var(--primary)" : "var(--text-secondary)",
                }}
              >
                {dict.drawer.queueTab} ({tasks.length})
              </button>
              <button
                onClick={() => setDrawerTab("logs")}
                className="flex items-center gap-1.5 px-2.5 h-6 rounded-md font-medium transition-colors cursor-pointer"
                style={{
                  backgroundColor: isOpen && activeTab === "logs" ? "var(--bg-surface)" : "transparent",
                  boxShadow: isOpen && activeTab === "logs" ? "var(--shadow-card)" : "none",
                  color: isOpen && activeTab === "logs" ? "var(--primary)" : "var(--text-secondary)",
                }}
              >
                <Terminal className="w-3 h-3" />
                <span>
                  {dict.drawer.logsTab} ({logs.length})
                </span>
              </button>
            </>
          ) : (
            <div className="flex items-center gap-2 text-sm font-semibold">
              {activeTab === "logs" && <Terminal className="w-4 h-4 opacity-75" />}
              <span>
                {activeTab === "queue"
                  ? `${dict.drawer.queueTab} (${tasks.length})`
                  : `${dict.drawer.logsTab} (${logs.length})`}
              </span>
            </div>
          )}
        </div>

        <div className="flex items-center gap-3">
          <div className="flex items-center gap-2 text-[11px] tabular-nums" style={{ color: "var(--text-secondary)" }}>
            <span
              className="w-1.5 h-1.5 rounded-full"
              style={{
                backgroundColor: stats.activeCount > 0 ? "var(--upload)" : stats.connectedSessions > 0 ? "var(--primary)" : "var(--text-muted)",
              }}
            />
            <span>
              {dict.drawer.activeSummary
                .replace("{sessions}", String(stats.connectedSessions))
                .replace("{active}", String(stats.activeCount))
                .replace("{speed}", formatSpeed(stats.totalSpeed))
                .replace("{eta}", formatETA(stats.eta))}
            </span>
          </div>
          {!fullPage && (
            <button
              onClick={() => setDrawerOpen(!drawerOpen)}
              className="p-1 rounded-md hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
            >
              {drawerOpen ? <ChevronDown className="w-4 h-4" /> : <ChevronUp className="w-4 h-4" />}
            </button>
          )}
        </div>
      </div>

      {/* Body */}
      {isOpen && (
        <div className={`${fullPage ? "flex-1" : "h-44"} flex flex-col overflow-hidden`}>
          {activeTab === "queue" ? (
            <>
              <div
                className="flex items-center justify-end gap-1.5 px-3 py-1.5 border-b text-xs"
                style={{ borderColor: "var(--border-color)" }}
              >
                <button
                  onClick={() => void TransferService.pauseAll()}
                  className="flex items-center gap-1 px-2.5 py-1 rounded-md hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <Pause className="w-3 h-3" />
                  <span>{dict.drawer.pauseAll}</span>
                </button>
                <button
                  onClick={() => void TransferService.resumeAll()}
                  className="flex items-center gap-1 px-2.5 py-1 rounded-md hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <Play className="w-3 h-3" />
                  <span>{dict.drawer.resumeAll}</span>
                </button>
                <button
                  onClick={async () => {
                    await TransferService.clearFinished();
                    await useTransferStore.getState().loadTasks();
                  }}
                  className="flex items-center gap-1 px-2.5 py-1 rounded-md hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <Trash2 className="w-3 h-3" />
                  <span>{dict.drawer.clearFinished}</span>
                </button>
              </div>
              <div ref={queueScrollRef} className="flex-1 overflow-y-auto relative">
                {tasks.length === 0 ? (
                  <div className="h-full flex items-center justify-center text-xs" style={{ color: "var(--text-muted)" }}>
                    {dict.drawer.emptyQueue}
                  </div>
                ) : (
                  <div style={{ height: `${queueVirtualizer.getTotalSize()}px`, position: "relative", width: "100%" }}>
                    {queueVirtualizer.getVirtualItems().map((vRow) => {
                      const row = flatRows[vRow.index];
                      if (!row) return null;

                      if (row.kind === "header") {
                        return (
                          <div
                            key={row.key}
                            className="absolute top-0 left-0 w-full h-[26px] flex items-center px-3.5 text-[10.5px] font-semibold uppercase tracking-wider border-b"
                            style={{
                              transform: `translateY(${vRow.start}px)`,
                              backgroundColor: "var(--bg-sidebar)",
                              borderColor: "var(--border-color)",
                              color: "var(--text-muted)",
                            }}
                          >
                            {row.label} ({row.count})
                          </div>
                        );
                      }

                      const task = row.task;
                      const isScanning = task.status === "scanning";
                      const pct = isScanning
                        ? 0
                        : task.totalBytes > 0
                        ? Math.min(100, Math.round((task.transferredBytes / task.totalBytes) * 100))
                        : task.status === "completed"
                        ? 100
                        : 0;
                      const statusLabel =
                        dict.drawer.status[task.status as keyof typeof dict.drawer.status] || task.status;

                      return (
                        <div
                          key={row.key}
                          className="absolute top-0 left-0 w-full h-[36px] flex items-center gap-3 px-3.5 text-xs border-b hover:bg-black/[0.02] dark:hover:bg-white/[0.025]"
                          style={{
                            transform: `translateY(${vRow.start}px)`,
                            borderColor: "var(--border-color)",
                          }}
                        >
                          {task.direction === "upload" ? (
                            <ArrowUp className="w-3.5 h-3.5 shrink-0" style={{ color: "var(--upload)" }} />
                          ) : (
                            <ArrowDown className="w-3.5 h-3.5 shrink-0" style={{ color: "var(--download)" }} />
                          )}
                          <div className="w-44 truncate font-medium" title={task.remotePath}>
                            {task.fileName}
                          </div>
                          <div className="flex-1 flex items-center gap-2 min-w-[160px]">
                            <div className="flex-1 h-1.5 rounded-full overflow-hidden" style={{ backgroundColor: "var(--bg-subtle)" }}>
                              <div
                                className={`h-full rounded-full transition-all ${isScanning ? "animate-pulse w-full opacity-50" : ""}`}
                                style={{
                                  width: isScanning ? "100%" : `${pct}%`,
                                  backgroundColor:
                                    task.status === "failed"
                                      ? "var(--danger)"
                                      : task.direction === "upload"
                                      ? "var(--upload)"
                                      : "var(--download)",
                                }}
                              />
                            </div>
                            <span className="w-10 text-right tabular-nums text-[11px]">
                              {isScanning ? "..." : `${pct}%`}
                            </span>
                          </div>
                          <div className="w-28 text-right tabular-nums text-[11px]" style={{ color: "var(--text-secondary)" }}>
                            {isScanning
                              ? `${task.transferredBytes} files`
                              : `${formatBytes(task.transferredBytes)} / ${formatBytes(task.totalBytes)}`}
                          </div>
                          <div className="w-24 text-right text-[11px]" style={{ color: "var(--text-secondary)" }}>
                            {task.status === "running" ? formatSpeed(task.speedBps) : statusLabel}
                          </div>
                          <div className="flex items-center gap-1 w-24 justify-end">
                            {(task.status === "running" || task.status === "queued") && (
                              <button
                                onClick={() => void TransferService.pauseTask(task.id)}
                                title={dict.drawer.pause}
                                className="p-1 rounded hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                              >
                                <Pause className="w-3.5 h-3.5" />
                              </button>
                            )}
                            {(task.status === "paused" || task.status === "failed") && (
                              <button
                                onClick={() =>
                                  void (task.status === "failed"
                                    ? TransferService.retryTask(task.id)
                                    : TransferService.resumeTask(task.id))
                                }
                                title={task.status === "failed" ? dict.drawer.retry : dict.drawer.resume}
                                className="p-1 rounded hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                              >
                                {task.status === "failed" ? (
                                  <RotateCcw className="w-3.5 h-3.5" />
                                ) : (
                                  <Play className="w-3.5 h-3.5" />
                                )}
                              </button>
                            )}
                            {task.status === "completed" && task.direction === "download" && (
                              <button
                                onClick={() => void LocalFSService.revealInFileManager(task.localPath)}
                                title={dict.drawer.reveal}
                                className="p-1 rounded hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                              >
                                <FolderOpen className="w-3.5 h-3.5" />
                              </button>
                            )}
                            {task.status !== "completed" && task.status !== "canceled" && (
                              <button
                                onClick={() => void TransferService.cancelTask(task.id)}
                                title={dict.drawer.cancel}
                                className="p-1 rounded hover:bg-red-500/10 text-red-500 cursor-pointer"
                              >
                                <X className="w-3.5 h-3.5" />
                              </button>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            </>
          ) : (
            <>
              <div
                className="flex items-center justify-between px-3 py-1.5 border-b text-xs"
                style={{ borderColor: "var(--border-color)" }}
              >
                <div className="flex items-center gap-2">
                  <div className="w-36">
                    <Select
                      size="sm"
                      value={logSessionFilter}
                      onChange={setLogSessionFilter}
                      options={[
                        { value: "all", label: dict.drawer.allSessions },
                        ...tabs
                          .filter((t) => t.sessionId)
                          .map((t) => ({ value: t.sessionId, label: t.title })),
                      ]}
                    />
                  </div>
                  <div className="w-32">
                    <Select
                      size="sm"
                      value={logLevelFilter}
                      onChange={setLogLevelFilter}
                      options={[
                        { value: "all", label: dict.drawer.allLevels },
                        { value: "info", label: "INFO" },
                        { value: "command", label: "COMMAND" },
                        { value: "response", label: "RESPONSE" },
                        { value: "error", label: "ERROR" },
                      ]}
                    />
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => void handleCopyLogs()}
                    className="flex items-center gap-1 px-2.5 py-1 rounded-md hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                  >
                    <Copy className="w-3 h-3" />
                    <span>{dict.drawer.copyLogs}</span>
                  </button>
                  <button
                    onClick={clearLogs}
                    className="flex items-center gap-1 px-2.5 py-1 rounded-md hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                  >
                    <Trash2 className="w-3 h-3" />
                    <span>{dict.drawer.clearLogs}</span>
                  </button>
                </div>
              </div>
              <div className="flex-1 overflow-y-auto px-3.5 py-2 font-mono text-[11.5px] space-y-1 selectable-text">
                {filteredLogs.length === 0 ? (
                  <div
                    className="h-full flex items-center justify-center font-sans text-xs"
                    style={{ color: "var(--text-muted)" }}
                  >
                    {dict.drawer.emptyLogs}
                  </div>
                ) : (
                  filteredLogs.map((entry) => {
                    const badgeColor =
                      entry.level === "error"
                        ? "bg-red-500/15 text-red-600 dark:text-red-400"
                        : entry.level === "command"
                        ? "bg-blue-500/15 text-blue-600 dark:text-blue-400"
                        : entry.level === "response"
                        ? "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
                        : "bg-slate-500/15 text-slate-600 dark:text-slate-300";
                    return (
                      <div key={entry.id} className="flex items-baseline gap-2">
                        <span className="opacity-50 shrink-0 text-[10.5px]">
                          {new Date(entry.timestamp).toLocaleTimeString()}
                        </span>
                        <span className={`px-1.5 py-0.2 rounded text-[10px] font-semibold uppercase shrink-0 ${badgeColor}`}>
                          {entry.protocol}
                        </span>
                        <span className="break-all" style={{ color: entry.level === "error" ? "var(--danger)" : "var(--text-primary)" }}>
                          {entry.message}
                        </span>
                      </div>
                    );
                  })
                )}
              </div>
            </>
          )}
        </div>
      )}
    </section>
  );
};
