// Formatting and parsing helpers shared across pages.

export function formatUptime(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return "—";
  const seconds = Math.floor(ms / 1000);
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);

  if (days > 0) return `${days}d ${hours % 24}h`;
  if (hours > 0) return `${hours}h ${minutes % 60}m`;
  if (minutes > 0) return `${minutes}m`;
  return `${seconds}s`;
}

// formatDuration formats a duration in milliseconds: 420µs, 7.6ms, 120ms, 1.25s, 2.5min.
export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms)) return "—";
  if (ms === 0) return "0";
  if (ms < 1) return `${Math.round(ms * 1000)}µs`;
  if (ms < 10) return `${ms.toFixed(1)}ms`;
  if (ms < 1000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(2)}s`;
  return `${(ms / 60_000).toFixed(1)}min`;
}

const LOCAL_DATE_TIME = /^(\d{4}-\d{2}-\d{2}) (\d{2}:\d{2}:\d{2}(?:\.\d+)?)$/;

// The backend formats log timestamps as "YYYY-MM-DD HH:MM:SS" without a zone,
// in the backend's local time. The backend runs on the developer's machine, so
// the value is interpreted as local time. Converting to the ISO "T" form makes
// the parse well-defined in every browser (the space-separated form is not).
export function parseBackendTimestamp(value: unknown): number {
  if (typeof value === "number") return value;
  if (typeof value !== "string") return NaN;
  const match = LOCAL_DATE_TIME.exec(value.trim());
  if (match) return new Date(`${match[1]}T${match[2]}`).getTime();
  return Date.parse(value);
}

export function formatClock(time: number): string {
  if (!Number.isFinite(time)) return "—";
  return new Date(time).toTimeString().slice(0, 8);
}

export function formatShortDate(time: number): string {
  if (!Number.isFinite(time)) return "";
  return new Date(time).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
  });
}

export function formatIso(time: number): string {
  if (!Number.isFinite(time)) return "—";
  return new Date(time).toISOString();
}

export function formatDateTime(date: Date | undefined): string {
  if (!date || Number.isNaN(date.getTime())) return "Unknown";
  return date.toLocaleString();
}

export function isSameDay(a: Date, b: Date): boolean {
  return (
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  );
}

export function capitalize(value: string): string {
  return value.charAt(0).toUpperCase() + value.slice(1);
}

export function pluralize(count: number, singular: string, plural = `${singular}s`): string {
  return `${count} ${count === 1 ? singular : plural}`;
}
