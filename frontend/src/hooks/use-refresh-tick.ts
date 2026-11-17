import { useEffect, useState } from "react";

// useRefreshTick returns a number that changes every intervalMs while the tab is visible, and as
// soon as a hidden tab becomes visible again; data loaded with it as a dependency reloads then.
// A null interval turns automatic refreshing off. refreshNow changes it immediately.
export function useRefreshTick(intervalMs: number | null): [tick: number, refreshNow: () => void] {
  const [tick, setTick] = useState(0);
  useEffect(() => {
    if (intervalMs === null) return;
    const refresh = () => {
      if (!document.hidden) setTick((t) => t + 1);
    };
    const id = window.setInterval(refresh, intervalMs);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      window.clearInterval(id);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [intervalMs]);
  return [tick, () => setTick((t) => t + 1)];
}
