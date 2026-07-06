import * as React from "react";

import { cn } from "@/lib/utils";
import { ThemeToggle } from "@/components/ui/theme-toggle";

// Shared top bar used by every page so the app chrome stays identical as you
// navigate. `leading` is for a sidebar trigger (omitted on pages without a tool
// sidebar); `children` holds page-specific controls, rendered to the right of
// the title. The theme toggle is always appended so it lives in one place.
export function PageHeader({
  title,
  leading,
  children,
  className,
}: {
  title: React.ReactNode;
  leading?: React.ReactNode;
  children?: React.ReactNode;
  className?: string;
}) {
  return (
    <header
      className={cn(
        "flex flex-row items-center gap-3 h-16 px-4 border-b bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/60 shrink-0",
        className
      )}
    >
      {leading}
      <h1 className="text-xl font-semibold">{title}</h1>
      <div className="flex-1" />
      {children}
      <ThemeToggle />
    </header>
  );
}
