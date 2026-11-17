import type { PillTone } from "@/components/status-pill";
import { capitalize } from "@/lib/format";
import type { ProcessStatus } from "@/models/models";

export function processStatusTone(status: ProcessStatus | undefined): PillTone {
  switch (status) {
    case "running":
      return "success";
    case "crashed":
    case "failed":
      return "danger";
    case "stopped":
      return "warning";
    default:
      return "neutral";
  }
}

export function processStatusLabel(status: ProcessStatus | undefined): string {
  switch (status) {
    case undefined:
    case "unknown":
      return "Unknown";
    case "invalid":
      return "Not started";
    default:
      return capitalize(status);
  }
}

// isDown reports a process that should be running but isn't because of an error.
export function isDown(status: ProcessStatus | undefined): boolean {
  return status === "crashed" || status === "failed";
}
