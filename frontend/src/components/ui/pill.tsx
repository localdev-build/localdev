import * as React from "react";
import { cn } from "@/lib/utils";
import { STATUS_TONES, type StatusTone } from "@/lib/status";

function Pill({
  tone,
  size = "sm",
  className,
  children,
}: {
  tone: StatusTone;
  size?: "sm" | "md";
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <span
      data-slot="pill"
      className={cn(
        "inline-flex items-center gap-1.5 rounded-md font-medium",
        size === "sm" ? "px-2 py-1 text-xs" : "px-3 py-1.5 text-sm",
        STATUS_TONES[tone].pill,
        className
      )}
    >
      {children}
    </span>
  );
}

export { Pill };
