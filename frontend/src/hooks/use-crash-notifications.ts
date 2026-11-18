import { useEffect } from "react";
import { useNavigate } from "react-router";
import { toast } from "sonner";

import { isDown } from "@/lib/process-status";
import type { ProcessState } from "@/models/models";
import { useProjectStore } from "@/stores/projectStore";

// useCrashNotifications shows a toast when a service or the collector goes down (crashes, or
// fails to start) while the UI is watching. Processes that were already down when the UI first
// loaded aren't announced; the dashboard shows them. Toasts stay until dismissed, and a service
// that goes down again replaces its previous toast, and one that is running again removes it.
export function useCrashNotifications() {
  const navigate = useNavigate();

  useEffect(
    () =>
      useProjectStore.subscribe((state, previous) => {
        if (state.status === previous.status) return;

        for (const [name, current] of state.status.services) {
          if (isDown(previous.status.services.get(name)?.status) && current.status === "running") {
            toast.dismiss(`process-down-${name}`);
          }
          if (wentDown(previous.status.services.get(name), current)) {
            toast.error(current.status === "failed" ? `${name} could not start` : `${name} crashed`, {
              id: `process-down-${name}`,
              description: describe(current),
              duration: Infinity,
              action: {
                label: "View logs",
                onClick: () => navigate(`/logs?service=${encodeURIComponent(name)}`),
              },
            });
          }
        }

        if (wentDown(previous.status.collector, state.status.collector)) {
          toast.error("The collector crashed", {
            id: "process-down-collector",
            description: `${describe(state.status.collector)} Telemetry is no longer being collected.`,
            duration: Infinity,
            action: { label: "Details", onClick: () => navigate("/project/collector") },
          });
        }
      }),
    [navigate],
  );
}

// wentDown reports a process that was known to be up (or at least not down) and now is down.
function wentDown(previous: ProcessState | undefined, current: ProcessState): boolean {
  if (!previous || previous.status === "unknown") return false; // first status seen
  return !isDown(previous.status) && isDown(current.status);
}

function describe(state: ProcessState): string {
  const reason = state.error ?? "Exited unexpectedly";
  return state.pid ? `${reason} (PID ${state.pid}).` : `${reason}.`;
}

