// import { useState } from 'react'
import "./App.css";
import { ThemeProvider } from "@/components/theme-provider";
import { MainSidebar } from "./components/sidebar";
import { useProjectStore } from "./stores/projectStore";
import { useEffect } from "react";

function App({ page }: { page: React.ReactNode }) {
  useEffect(() => {
    useProjectStore.getState().load();
  }, []);

  return (
    <ThemeProvider defaultTheme="dark" storageKey="vite-ui-theme">
      <main>
        <div className="flex h-screen">
          <div className="flex flex-col items-center">
            <MainSidebar />
          </div>
          <div className="flex flex-col w-full">{page}</div>
        </div>
      </main>
    </ThemeProvider>
  );
}

export default App;
