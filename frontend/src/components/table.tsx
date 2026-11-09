import {  useState } from "react";
import { cn } from "@/lib/utils";
import {
  type ColumnDef,
  type ColumnResizeMode,
  type ColumnResizeDirection,
  flexRender,
  getCoreRowModel,
  useReactTable,
  type OnChangeFn,
  type RowSelectionState,
} from "@tanstack/react-table";

import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";

interface DataTableProps<TData, TValue> {
  className: string | undefined;
  columns: ColumnDef<TData, TValue>[];
  data: TData[];
  onRowSelected?: OnChangeFn<RowSelectionState>;
  onRowClick?: (row: TData) => void;
}

export function DataTable<TData, TValue>({
  className,
  columns,
  data,
  onRowSelected,
  onRowClick,
}: DataTableProps<TData, TValue>) {
  const [columnResizeMode] = useState<ColumnResizeMode>("onChange");
  const [columnResizeDirection] = useState<ColumnResizeDirection>("ltr");

  const table = useReactTable({
    data,
    columns,
    defaultColumn: {
      minSize: 80,
      maxSize: 800,
    },
    getCoreRowModel: getCoreRowModel(),
    columnResizeMode: columnResizeMode,
    columnResizeDirection: columnResizeDirection,
    enableColumnResizing: true,
    onRowSelectionChange: onRowSelected,
  });

  // const columnSizeVars = useMemo(() => {
  //   const headers = table.getFlatHeaders();
  //   const colSizes: { [key:string]: number } = {}

  //   for (let i = 0; i < headers.length; i++) {
  //     const header = headers[i];
  //     colSizes[`--header-${header.id}-size`] = header.getSize();
  //     colSizes[`--col-${header.column.id}-size`] = header.column.getSize();
  //   }
  //   return colSizes;
  // }, [table.getState().columnSizingInfo, table.getState().columnSizing]);

  return (
    <div
      className={cn("relative rounded-md border h-full flex flex-col overflow-hidden", className)}
    >
      <div className="overflow-auto flex-1">
        <Table className="w-full">
          <TableHeader className="sticky top-0 z-10 bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/75 shadow-sm">
            {table.getHeaderGroups().map((headerGroup) => (
              <TableRow key={headerGroup.id} style={{ display:"flex"}}>
                {headerGroup.headers.map((header) => {
                  return (
                    <TableHead
                      style={{
                        width: header.getSize(),
                        position: "relative",
                      }}
                      colSpan={header.colSpan}
                      key={header.id}
                      className="px-2 py-2 align-middle"
                    >
                      <div className="flex items-center h-full">
                        {header.isPlaceholder ? null
                          : flexRender(header.column.columnDef.header, header.getContext())}
                        {header.column.getCanResize() && (
                          <div
                            onDoubleClick={() => header.column.resetSize()}
                            onMouseDown={header.getResizeHandler()}
                            onTouchStart={header.getResizeHandler()}
                            className={
                              `table-resizer cursor-col-resize table-resize-${table.options.columnResizeDirection}
                              ${header.column.getIsResizing() ? "table-is-resizing" : ""}`}
                            style={{
                              transform: header.column.getIsResizing()
                                ? `translateX(${
                                    (table.options.columnResizeDirection === 'rtl' ? -1 : 1) *
                                    (table.getState().columnSizingInfo.deltaOffset ?? 0)
                                  }px)` : "",
                              }}
                          />
                        )}
                      </div>
                    </TableHead>
                  );
                })}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {table.getRowModel().rows?.length ? (
              table.getRowModel().rows.map((row) => (
                <TableRow
                  key={row.id}
                  data-state={row.getIsSelected() && "selected"}
                  style={{  display: "flex" }}
                  onClick={() => onRowClick?.(row.original)}
                  tabIndex={onRowClick ? 0 : undefined}
                  role={onRowClick ? "button" : undefined}
                  onKeyDown={
                    onRowClick
                      ? (e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            onRowClick(row.original);
                          }
                        }
                      : undefined
                  }
                  className={
                    onRowClick
                      ? "cursor-pointer hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
                      : ""
                  }
                  >
                  {row.getVisibleCells().map((cell) => {
                    return (
                      <TableCell
                        key={cell.id}
                        style={{ width: cell.column.getSize() }}
                        className="px-2 py-2"
                      >
                        {flexRender(
                          cell.column.columnDef.cell,
                          cell.getContext(),
                        )}
                      </TableCell>
                    );
                  })}
                </TableRow>
              ))
            ) : (
              <TableRow>
                <TableCell colSpan={columns.length} className="h-24 text-center">
                  No results.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}
