import { create } from "zustand";
import { LogEntry, TransferService, TransferTask } from "../mygo";

interface TransferState {
  tasks: TransferTask[];
  logs: LogEntry[];
  logSessionFilter: string;

  loadTasks: () => Promise<void>;
  upsertBatch: (incoming: TransferTask[], removedIds?: string[]) => void;
  appendLog: (entry: LogEntry) => void;
  appendLogs: (entries: LogEntry[]) => void;
  clearLogs: () => void;
  setLogSessionFilter: (sessionId: string) => void;
}

export const useTransferStore = create<TransferState>((set) => ({
  tasks: [],
  logs: [],
  logSessionFilter: "all",

  loadTasks: async () => {
    const tasks = await TransferService.listTasks();
    set({ tasks: tasks ?? [] });
  },

  upsertBatch: (incoming, removedIds = []) => {
    if (incoming.length === 0 && removedIds.length === 0) return;
    set((s) => {
      const map = new Map(s.tasks.map((t) => [t.id, t]));
      for (const id of removedIds) {
        map.delete(id);
      }
      for (const item of incoming) {
        map.set(item.id, item);
      }
      return { tasks: Array.from(map.values()) };
    });
  },

  appendLog: (entry) => {
    set((s) => ({
      logs: [...s.logs.slice(-499), entry],
    }));
  },

  appendLogs: (entries) => {
    if (entries.length === 0) return;
    set((s) => {
      const merged = s.logs.concat(entries);
      return { logs: merged.length > 500 ? merged.slice(-500) : merged };
    });
  },

  clearLogs: () => set({ logs: [] }),
  setLogSessionFilter: (sessionId) => set({ logSessionFilter: sessionId }),
}));
