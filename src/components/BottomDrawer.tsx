import React, { useMemo, useState } from "react";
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
import { LocalFSService, TransferService } from "../mygo";
import { useI18n } from "../i18n";
import { formatBytes, formatETA, formatSpeed } from "../utils/format";
import { useAppStore } from "../stores/useAppStore";
import { useTabsStore } from "../stores/useTabsStore";
import { useTransferStore } from "../stores/useTransferStore";

export const BottomDrawer: React.FC = () => {
  const dict = useI18n();
  const { drawerOpen, drawerTab, setDrawerOpen, setDrawerTab, addToast } = useAppStore();
  const { tabs } = useTabsStore();
  const { tasks, logs, logSessionFilter, setLogSessionFilter, clearLogs } = useTransferStore();
  const [logLevelFilter, setLogLevelFilter] = useState<string>("all");

  const stats = useMemo(() => {
    const connectedSessions = tabs.filter((t) => t.status === "connected").length;
    const activeTasks = tasks.filter(
      (t) => t.status === "running" || t.status === "queued" || t.status === "scanning" || t.status === "conflict"
    );
    const totalSpeed = tasks.reduce((sum, t) => (t.status === "running" ? sum + (t.speedBps || 0) : sum), 0);
    const remainingBytes = activeTasks.reduce(
      (sum, t) => sum + Math.max(0, (t.totalBytes || 0) - (t.transferredBytes || 0)),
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

  const groupedTasks = useMemo(() => {
    const active = tasks.filter(
      (t) => t.status === "running" || t.status === "queued" || t.status === "scanning" || t.status === "paused"
    );
    const attention = tasks.filter((t) => t.status === "conflict" || t.status === "failed");
    const finished = tasks.filter((t) => t.status === "completed" || t.status === "canceled");
    return [
      { key: "active", label: dict.drawer.groupRunning, items: active },
      { key: "attention", label: dict.drawer.groupFailed, items: attention },
      { key: "finished", label: dict.drawer.groupFinished, items: finished },
    ].filter((g) => g.items.length > 0);
  }, [tasks, dict.drawer.groupRunning, dict.drawer.groupFailed, dict.drawer.groupFinished]);

  const handleCopyLogs = async () => {
    const text = filteredLogs
      .map((l) => `[${new Date(l.timestamp).toLocaleTimeString()}] [${l.protocol.toUpperCase()}] ${l.message}`)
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
      className="border-t flex flex-col shrink-0"
      style={{
        backgroundColor: "var(--bg-surface)",
        borderColor: "var(--border-color)",
      }}
    >
      {/* Header Bar (Always Visible Summary) */}
      <div
        className="flex items-center justify-between px-3 h-8 border-b text-xs"
        style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
      >
        <div className="flex items-center gap-1">
          <button
            onClick={() => setDrawerTab("queue")}
            className="px-2.5 py-1 rounded font-medium cursor-pointer"
            style={{
              backgroundColor: drawerOpen && drawerTab === "queue" ? "var(--bg-surface)" : "transparent",
              color: drawerOpen && drawerTab === "queue" ? "var(--primary)" : "var(--text-secondary)",
            }}
          >
            {dict.drawer.queueTab} ({tasks.length})
          </button>
          <button
            onClick={() => setDrawerTab("logs")}
            className="flex items-center gap-1 px-2.5 py-1 rounded font-medium cursor-pointer"
            style={{
              backgroundColor: drawerOpen && drawerTab === "logs" ? "var(--bg-surface)" : "transparent",
              color: drawerOpen && drawerTab === "logs" ? "var(--primary)" : "var(--text-secondary)",
            }}
          >
            <Terminal className="w-3 h-3" />
            <span>
              {dict.drawer.logsTab} ({logs.length})
            </span>
          </button>
        </div>

        <div className="flex items-center gap-3">
          <span className="text-[11px]" style={{ color: "var(--text-secondary)" }}>
            {dict.drawer.activeSummary
              .replace("{sessions}", String(stats.connectedSessions))
              .replace("{active}", String(stats.activeCount))
              .replace("{speed}", formatSpeed(stats.totalSpeed))
              .replace("{eta}", formatETA(stats.eta))}
          </span>
          <button
            onClick={() => setDrawerOpen(!drawerOpen)}
            className="p-1 rounded hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
          >
            {drawerOpen ? <ChevronDown className="w-4 h-4" /> : <ChevronUp className="w-4 h-4" />}
          </button>
        </div>
      </div>

      {/* Body */}
      {drawerOpen && (
        <div className="h-44 flex flex-col overflow-hidden">
          {drawerTab === "queue" ? (
            <>
              <div
                className="flex items-center justify-end gap-2 px-3 py-1 border-b text-xs"
                style={{ borderColor: "var(--border-color)" }}
              >
                <button
                  onClick={() => void TransferService.pauseAll()}
                  className="flex items-center gap-1 px-2 py-0.5 rounded hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <Pause className="w-3 h-3" />
                  <span>{dict.drawer.pauseAll}</span>
                </button>
                <button
                  onClick={() => void TransferService.resumeAll()}
                  className="flex items-center gap-1 px-2 py-0.5 rounded hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <Play className="w-3 h-3" />
                  <span>{dict.drawer.resumeAll}</span>
                </button>
                <button
                  onClick={async () => {
                    await TransferService.clearFinished();
                    await useTransferStore.getState().loadTasks();
                  }}
                  className="flex items-center gap-1 px-2 py-0.5 rounded hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                >
                  <Trash2 className="w-3 h-3" />
                  <span>{dict.drawer.clearFinished}</span>
                </button>
              </div>
              <div className="flex-1 overflow-y-auto divide-y" style={{ borderColor: "var(--border-color)" }}>
                {tasks.length === 0 ? (
                  <div className="h-full flex items-center justify-center text-xs" style={{ color: "var(--text-muted)" }}>
                    {dict.drawer.emptyQueue}
                  </div>
                ) : (
                  groupedTasks.map((grp) => (
                    <React.Fragment key={grp.key}>
                      <div
                        className="px-3 py-1 text-[11px] font-semibold"
                        style={{ backgroundColor: "var(--bg-subtle)", color: "var(--text-secondary)" }}
                      >
                        {grp.label} ({grp.items.length})
                      </div>
                      {grp.items.map((task) => {
                        const pct =
                          task.totalBytes > 0
                            ? Math.min(100, Math.round((task.transferredBytes / task.totalBytes) * 100))
                            : task.status === "completed"
                            ? 100
                            : 0;
                        const statusLabel =
                          dict.drawer.status[task.status as keyof typeof dict.drawer.status] || task.status;
                        return (
                          <div key={task.id} className="flex items-center gap-3 px-3 py-1.5 text-xs">
                            {task.direction === "upload" ? (
                              <ArrowUp className="w-3.5 h-3.5 shrink-0" style={{ color: "var(--upload)" }} />
                            ) : (
                              <ArrowDown className="w-3.5 h-3.5 shrink-0" style={{ color: "var(--download)" }} />
                            )}
                            <div className="w-44 truncate font-medium" title={task.remotePath}>
                              {task.fileName}
                            </div>
                            <div className="flex-1 flex items-center gap-2 min-w-[160px]">
                              <div className="flex-1 h-2 rounded-full overflow-hidden" style={{ backgroundColor: "var(--bg-subtle)" }}>
                                <div
                                  className="h-full transition-all"
                                  style={{
                                    width: `${pct}%`,
                                    backgroundColor:
                                      task.status === "failed"
                                        ? "var(--danger)"
                                        : task.direction === "upload"
                                        ? "var(--upload)"
                                        : "var(--download)",
                                  }}
                                />
                              </div>
                              <span className="w-10 text-right tabular-nums text-[11px]">{pct}%</span>
                            </div>
                            <div className="w-28 text-right tabular-nums text-[11px]" style={{ color: "var(--text-secondary)" }}>
                              {formatBytes(task.transferredBytes)} / {formatBytes(task.totalBytes)}
                            </div>
                            <div className="w-24 text-right text-[11px]" style={{ color: "var(--text-secondary)" }}>
                              {task.status === "running"
                                ? `${formatSpeed(task.speedBps)}`
                                : statusLabel}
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
                    </React.Fragment>
                  ))
                )}
              </div>
            </>
          ) : (
            <>
              <div
                className="flex items-center justify-between px-3 py-1 border-b text-xs"
                style={{ borderColor: "var(--border-color)" }}
              >
                <div className="flex items-center gap-2">
                  <select
                    value={logSessionFilter}
                    onChange={(e) => setLogSessionFilter(e.target.value)}
                    className="px-2 py-0.5 rounded border outline-none text-xs"
                    style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
                  >
                    <option value="all">{dict.drawer.allSessions}</option>
                    {tabs
                      .filter((t) => t.sessionId)
                      .map((t) => (
                        <option key={t.sessionId} value={t.sessionId}>
                          {t.title}
                        </option>
                      ))}
                  </select>
                  <select
                    value={logLevelFilter}
                    onChange={(e) => setLogLevelFilter(e.target.value)}
                    className="px-2 py-0.5 rounded border outline-none text-xs"
                    style={{ backgroundColor: "var(--bg-subtle)", borderColor: "var(--border-color)" }}
                  >
                    <option value="all">{dict.drawer.allLevels}</option>
                    <option value="info">INFO</option>
                    <option value="command">COMMAND</option>
                    <option value="response">RESPONSE</option>
                    <option value="error">ERROR</option>
                  </select>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => void handleCopyLogs()}
                    className="flex items-center gap-1 px-2 py-0.5 rounded hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                  >
                    <Copy className="w-3 h-3" />
                    <span>{dict.drawer.copyLogs}</span>
                  </button>
                  <button
                    onClick={clearLogs}
                    className="flex items-center gap-1 px-2 py-0.5 rounded hover:bg-black/5 dark:hover:bg-white/5 cursor-pointer"
                  >
                    <Trash2 className="w-3 h-3" />
                    <span>{dict.drawer.clearLogs}</span>
                  </button>
                </div>
              </div>
              <div className="flex-1 overflow-y-auto px-3 py-1.5 font-mono text-[11px] space-y-0.5 selectable-text">
                {filteredLogs.length === 0 ? (
                  <div className="h-full flex items-center justify-center font-sans text-xs" style={{ color: "var(--text-muted)" }}>
                    {dict.drawer.emptyLogs}
                  </div>
                ) : (
                  filteredLogs.map((entry) => {
                    const color =
                      entry.level === "error"
                        ? "#ef4444"
                        : entry.level === "command"
                        ? "var(--primary)"
                        : entry.level === "response"
                        ? "var(--upload)"
                        : "var(--text-secondary)";
                    return (
                      <div key={entry.id} style={{ color }}>
                        <span className="opacity-60 mr-2">
                          {new Date(entry.timestamp).toLocaleTimeString()}
                        </span>
                        <span className="uppercase font-semibold mr-2">[{entry.protocol}]</span>
                        <span>{entry.message}</span>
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
