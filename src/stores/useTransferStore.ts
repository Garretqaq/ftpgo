import { create } from "zustand";
import { LogEntry, TransferService, TransferTask } from "../mygo";

interface TransferState {
  tasks: TransferTask[];
  logs: LogEntry[];
  logSessionFilter: string;

  loadTasks: () => Promise<void>;
  upsertBatch: (incoming: TransferTask[]) => void;
  appendLog: (entry: LogEntry) => void;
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

  upsertBatch: (incoming) => {
    set((s) => {
      const map = new Map(s.tasks.map((t) => [t.id, t]));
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

  clearLogs: () => set({ logs: [] }),
  setLogSessionFilter: (sessionId) => set({ logSessionFilter: sessionId }),
}));
