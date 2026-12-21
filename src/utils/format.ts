export const isMacOS =
  typeof navigator !== "undefined" && /Mac|iPod|iPhone|iPad/i.test(navigator.platform);

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "--";
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let value = bytes / 1024;
  let idx = 0;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx++;
  }
  return `${value >= 100 ? value.toFixed(0) : value.toFixed(1)} ${units[idx]}`;
}

export function formatSpeed(bps: number): string {
  if (!Number.isFinite(bps) || bps <= 0) return "--";
  return `${formatBytes(bps)}/s`;
}

export function formatETA(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "--";
  if (seconds < 60) return `${Math.ceil(seconds)}s`;
  const m = Math.floor(seconds / 60);
  const s = Math.floor(seconds % 60);
  if (m < 60) return `${m}m ${s}s`;
  const h = Math.floor(m / 60);
  return `${h}h ${m % 60}m`;
}

export function formatDateTime(iso: string): string {
  if (!iso) return "--";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 1971) return "--";
  return d.toLocaleString(undefined, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function joinRemotePath(base: string, name: string): string {
  const cleanBase = base === "" || base === "/" ? "" : base.replace(/\/+$/, "");
  const cleanName = name.replace(/^\/+/, "");
  return `${cleanBase}/${cleanName}` || "/";
}

export function parentRemotePath(p: string): string {
  if (!p || p === "/") return "/";
  const trimmed = p.replace(/\/+$/, "");
  const idx = trimmed.lastIndexOf("/");
  if (idx <= 0) return "/";
  return trimmed.slice(0, idx);
}

export function joinLocalPath(base: string, name: string): string {
  const sep = base.includes("\\") ? "\\" : "/";
  const trimmed = base.replace(/[\\/]+$/, "");
  if (!trimmed) return sep === "\\" ? `${name}` : `/${name}`;
  return `${trimmed}${sep}${name}`;
}

export function parentLocalPath(p: string): string {
  if (!p || p === "/") return "/";
  const winDriveRoot = /^[A-Za-z]:\\?$/.test(p);
  if (winDriveRoot) return p.endsWith("\\") ? p : `${p}\\`;
  const sep = p.includes("\\") ? "\\" : "/";
  const trimmed = p.replace(/[\\/]+$/, "");
  const idx = trimmed.lastIndexOf(sep);
  if (idx < 0) return p;
  if (idx === 0) return "/";
  const parent = trimmed.slice(0, idx);
  if (/^[A-Za-z]:$/.test(parent)) return `${parent}\\`;
  return parent;
}

export function splitPathSegments(p: string, isRemote: boolean): { label: string; fullPath: string }[] {
  if (!p) return [{ label: "/", fullPath: "/" }];
  if (!isRemote && /^[A-Za-z]:/.test(p)) {
    const normalized = p.replace(/\//g, "\\");
    const drive = normalized.slice(0, 2) + "\\";
    const rest = normalized.slice(2).split("\\").filter(Boolean);
    const out = [{ label: drive, fullPath: drive }];
    let acc = drive.replace(/\\$/, "");
    for (const seg of rest) {
      acc = `${acc}\\${seg}`;
      out.push({ label: seg, fullPath: acc });
    }
    return out;
  }
  const parts = p.split("/").filter(Boolean);
  const out = [{ label: "/", fullPath: "/" }];
  let acc = "";
  for (const seg of parts) {
    acc = `${acc}/${seg}`;
    out.push({ label: seg, fullPath: acc });
  }
  return out;
}

export function buildRemoteURL(
  protocol: string,
  username: string,
  host: string,
  port: number,
  remotePath: string
): string {
  const userPart = username ? `${encodeURIComponent(username)}@` : "";
  const portPart = port > 0 ? `:${port}` : "";
  const cleanPath = remotePath.startsWith("/") ? remotePath : `/${remotePath}`;
  return `${protocol}://${userPart}${host}${portPart}${cleanPath}`;
}

export interface WebdavEndpoint {
  host: string;
  port: number;
}

// Single source of truth for deriving host/port from a WebDAV base URL, shared
// by the site form and the quick-connect strip. The Go side normalises the same
// URL again before saving, so this is display/validation only.
export function parseWebdavEndpoint(raw: string): WebdavEndpoint {
  try {
    const u = new URL(raw.trim());
    return {
      host: u.hostname,
      port: Number(u.port) || (u.protocol === "http:" ? 80 : 443),
    };
  } catch {
    return { host: "", port: 443 };
  }
}
