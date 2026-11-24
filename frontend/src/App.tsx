import "./App.css";
import { Suspense, useCallback, useEffect, useState } from "react";
import { NavLink, Outlet, useLocation } from "react-router";
import { Toaster, toast } from "sonner";

import { APIError, GetVersion } from "@/api/api";
import { ThemeProvider } from "@/components/theme-provider";
import { useCrashNotifications } from "@/hooks/use-crash-notifications";
import { useTheme } from "@/hooks/use-theme";
import { Icon, type IconName } from "@/components/icon";
import { Logo } from "@/components/logo";
import { useProjectStore } from "@/stores/projectStore";

const NAV_ITEMS: ReadonlyArray<{ to: string; label: string; icon: IconName; end?: boolean }> = [
  { to: "/", label: "Overview", icon: "home", end: true },
  { to: "/logs", label: "Logs", icon: "logs" },
  { to: "/metrics", label: "Metrics", icon: "metrics" },
  { to: "/traces", label: "Traces", icon: "traces" },
  { to: "/project", label: "Project", icon: "project" },
];

const STATUS_POLL_MS = 3000;
const NAV_COLLAPSED_KEY = "localdev-nav-collapsed";

function currentSectionLabel(pathname: string): string {
  if (pathname === "/") return "Overview";
  const item = NAV_ITEMS.find(
    (nav) => nav.to !== "/" && (pathname === nav.to || pathname.startsWith(`${nav.to}/`)),
  );
  return item?.label ?? "Overview";
}

function useResolvedTheme(): "dark" | "light" {
  const { theme } = useTheme();
  if (theme !== "system") return theme;
  return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

// useLdevVersion returns ldev's version once the backend has answered, and null until then.
function useLdevVersion(): string | null {
  const [version, setVersion] = useState<string | null>(null);
  useEffect(() => {
    let cancelled = false;
    GetVersion()
      .then((result) => {
        if (!cancelled && !(result instanceof APIError) && result) setVersion(result);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);
  return version;
}

function AppShell() {
  const { setTheme } = useTheme();
  const resolvedTheme = useResolvedTheme();
  const location = useLocation();
  const version = useLdevVersion();
  const loading = useProjectStore((state) => state.loading);
  const loaded = useProjectStore((state) => state.loaded);
  const error = useProjectStore((state) => state.error);
  const [navCollapsed, setNavCollapsed] = useState(
    () => localStorage.getItem(NAV_COLLAPSED_KEY) === "1",
  );

  const reload = useCallback(() => {
    useProjectStore
      .getState()
      .load()
      .catch((err: unknown) => {
        toast.error("Could not load project", {
          id: "project-load-error",
          description:
            err instanceof Error ? err.message : "The Localdev backend may be unreachable.",
        });
      });
  }, []);

  useEffect(() => {
    reload();
  }, [reload]);

  useCrashNotifications();

  // Services can crash or exit at any time; keep their status current. Skipped while the tab is
  // hidden.
  useEffect(() => {
    const id = window.setInterval(() => {
      if (!document.hidden) void useProjectStore.getState().refreshStatus();
    }, STATUS_POLL_MS);
    return () => window.clearInterval(id);
  }, []);

  function toggleNav() {
    setNavCollapsed((collapsed) => {
      localStorage.setItem(NAV_COLLAPSED_KEY, collapsed ? "0" : "1");
      return !collapsed;
    });
  }

  const connection = error
    ? { className: "offline", label: "Backend unreachable", detail: "Backend unreachable" }
    : !loaded
      ? { className: "paused", label: "Connecting…", detail: "Connecting…" }
      : { className: "", label: "Connected", detail: "Connected locally" };

  return (
    <div className={`app${navCollapsed ? " nav-collapsed" : ""}`}>
      <aside className="sidebar">
        <div className="sidebar-head">
          <Logo />
          <button
            className="collapse-button"
            onClick={toggleNav}
            aria-label={navCollapsed ? "Expand navigation" : "Collapse navigation"}
            title={navCollapsed ? "Expand navigation" : "Collapse navigation"}
          >
            <Icon name="chevron" size={16} />
          </button>
        </div>
        <nav aria-label="Main">
          {NAV_ITEMS.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.end}
              className="nav-item"
              aria-label={item.label}
              title={navCollapsed ? item.label : undefined}
            >
              <Icon name={item.icon} />
              <span>{item.label}</span>
            </NavLink>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className={`connection ${connection.className}`}>
            <span />
            <div>
              <b>Local workspace</b>
              <small>{connection.detail}</small>
              {version && <small className="version">ldev v{version}</small>}
            </div>
          </div>
          <span className="avatar" aria-hidden="true">
            <Icon name="terminal" size={13} />
          </span>
        </div>
      </aside>
      <main className="main">
        <header className="topbar">
          <div className="breadcrumb">
            <span>localdev</span>
            <Icon name="chevron" size={13} />
            <b>{currentSectionLabel(location.pathname)}</b>
          </div>
          <div className="top-actions">
            <button
              className="theme-toggle"
              onClick={() => setTheme(resolvedTheme === "dark" ? "light" : "dark")}
              aria-label={resolvedTheme === "dark" ? "Switch to light theme" : "Switch to dark theme"}
              title="Toggle color scheme"
            >
              <Icon name={resolvedTheme === "dark" ? "moon" : "sun"} size={16} />
            </button>
            <span className="divider" />
            <span className={`runtime ${connection.className}`} role="status">
              <i />
              {connection.label}
            </span>
            <button
              className="button secondary"
              onClick={reload}
              disabled={loading}
              aria-label="Reload project"
            >
              <Icon name="refresh" size={15} />
              Reload project
            </button>
          </div>
        </header>
        <Suspense fallback={<div className="page page-loading">Loading…</div>}>
          <Outlet />
        </Suspense>
      </main>
      <Toaster theme={resolvedTheme} richColors closeButton position="bottom-right" />
    </div>
  );
}

function App() {
  return (
    <ThemeProvider defaultTheme="dark" storageKey="localdev-theme">
      <AppShell />
    </ThemeProvider>
  );
}

export default App;
