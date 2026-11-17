import { StatusPill } from "@/components/status-pill";
import { processStatusLabel, processStatusTone } from "@/lib/process-status";
import type { ProcessState } from "@/models/models";

// ProcessStatusPill shows the live status of a service or the collector. Hovering a crashed or
// failed one shows why it isn't running.
export function ProcessStatusPill({ state }: { state: ProcessState | undefined }) {
  return (
    <span title={state?.error}>
      <StatusPill tone={processStatusTone(state?.status)}>{processStatusLabel(state?.status)}</StatusPill>
    </span>
  );
}
