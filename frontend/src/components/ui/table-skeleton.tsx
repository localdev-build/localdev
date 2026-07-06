import { Skeleton } from "@/components/ui/skeleton";

// A placeholder that mirrors the DataTable's framed look while the first batch
// of rows is still loading, so the layout doesn't jump when data arrives.
export function TableSkeleton({ rows = 8, columns = 4 }: { rows?: number; columns?: number }) {
  return (
    <div className="relative rounded-md border h-full flex flex-col overflow-hidden">
      <div className="flex gap-4 border-b px-4 py-3">
        {Array.from({ length: columns }).map((_, i) => (
          <Skeleton key={i} className="h-4 flex-1" />
        ))}
      </div>
      <div className="flex-1 overflow-hidden">
        {Array.from({ length: rows }).map((_, r) => (
          <div key={r} className="flex gap-4 px-4 py-3 border-b border-border/60">
            {Array.from({ length: columns }).map((_, c) => (
              <Skeleton key={c} className="h-4 flex-1" style={{ opacity: 1 - r * 0.08 }} />
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}
