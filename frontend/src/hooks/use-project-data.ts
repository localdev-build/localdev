import { useEffect, useMemo, useState } from "react";

import { useProjectStore } from "@/stores/projectStore";

const SEPARATOR = "\u0000";

// Names of the services configured in the project. The returned array keeps its
// identity across project reloads as long as the set of services is unchanged,
// so pages can safely use it as an effect dependency.
export function useServiceNames(): string[] {
  const binaries = useProjectStore((state) => state.project.binaries);
  const key = Array.from(binaries.keys()).join(SEPARATOR);
  return useMemo(() => (key ? key.split(SEPARATOR) : []), [key]);
}

// Current time, refreshed every `intervalMs` milliseconds.
export function useNow(intervalMs = 1000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs]);
  return now;
}
