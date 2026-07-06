// import { useState } from 'react'
import "./App.css";
import { ThemeProvider, useTheme } from "@/components/theme-provider";
import { MainSidebar } from "./components/sidebar";
import { useProjectStore } from "./stores/projectStore";
import { useEffect } from "react";
import { Toaster, toast } from "sonner";

function AppShell({ page }: { page: React.ReactNode }) {
  const { theme } = useTheme();

  useEffect(() => {
    useProjectStore
      .getState()
      .load()
      .catch((error) => {
        toast.error("Could not load project", {
          description:
            error instanceof Error ? error.message : "The Localdev backend may be unreachable.",
        });
      });
  }, []);

  return (
    <>
      <main>
        <div className="flex h-screen">
          <div className="flex flex-col items-center">
            <MainSidebar />
          </div>
          <div className="flex flex-col w-full">{page}</div>
        </div>
      </main>
      <Toaster theme={theme} richColors closeButton position="bottom-right" />
    </>
  );
}

function App({ page }: { page: React.ReactNode }) {
  return (
    <ThemeProvider defaultTheme="dark" storageKey="vite-ui-theme">
      <AppShell page={page} />
    </ThemeProvider>
  );
}

export default App;
