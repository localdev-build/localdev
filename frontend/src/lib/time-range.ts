// Time range and refresh interval choices shared by the Metrics and Traces pages.

export const RANGE_OPTIONS = [
  { value: "15", label: "Last 15 minutes" },
  { value: "30", label: "Last 30 minutes" },
  { value: "60", label: "Last 1 hour" },
  { value: "180", label: "Last 3 hours" },
  { value: "360", label: "Last 6 hours" },
  { value: "720", label: "Last 12 hours" },
] as const;
export type RangeValue = (typeof RANGE_OPTIONS)[number]["value"];

// "last 30 minutes", for sentences like "No metrics in the last 30 minutes".
export function rangeLabel(minutes: number): string {
  return RANGE_OPTIONS.find((option) => Number(option.value) === minutes)?.label.toLowerCase() ?? "";
}

// Services export telemetry every few seconds (traces, logs) to every minute (metrics), so
// refreshing faster than every 5 s would only re-read the same data.
export const REFRESH_OPTIONS = [
  { value: "-1", label: "No refresh" },
  { value: "5", label: "Every 5s" },
  { value: "10", label: "Every 10s" },
  { value: "15", label: "Every 15s" },
  { value: "30", label: "Every 30s" },
  { value: "60", label: "Every 1m" },
] as const;
export type RefreshValue = (typeof REFRESH_OPTIONS)[number]["value"];
