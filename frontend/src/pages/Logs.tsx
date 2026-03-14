"use client";

import {
  ToolSidebar,
  ToolSidebarProvider,
  ToolSidebarContent,
  ToolSidebarTrigger,
  ToolSidebarGroup,
  ToolSidebarGroupLabel,
  ToolSidebarGroupContent,
} from "@/components/tool-sidebar";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Card,
  CardContent,
} from "@/components/ui/card";

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

import { DataTable } from "@/components/table";
import { RotateCw, Play, CircleStop, Search, Filter, AlertCircle, ServerCog, X } from "lucide-react";
import {
  Drawer,
  DrawerContent,
  DrawerHeader,
  DrawerTitle,
  DrawerDescription,
  DrawerClose,
} from "@/components/ui/drawer";

import { type ColumnDef } from "@tanstack/react-table";
import { useProjectStore } from "@/stores/projectStore";
import { useEffect, useMemo, useState } from "react";
import { Log } from "@/models/models";
import { ListLogs, ListLogsOpts } from "@/api/api";

function getLogLevelColor(level: string): string {
  switch (level.toLowerCase()) {
    case "error":
    case "fatal":
      return "text-red-600 bg-red-50 dark:bg-red-950/30 dark:text-red-400";
    case "warn":
      return "text-yellow-600 bg-yellow-50 dark:bg-yellow-950/30 dark:text-yellow-400";
    case "info":
      return "text-blue-600 bg-blue-50 dark:bg-blue-950/30 dark:text-blue-400";
    case "debug":
      return "text-purple-600 bg-purple-50 dark:bg-purple-950/30 dark:text-purple-400";
    case "trace":
      return "text-gray-600 bg-gray-50 dark:bg-gray-950/30 dark:text-gray-400";
    default:
      return "text-gray-600 bg-gray-50 dark:bg-gray-950/30 dark:text-gray-400";
  }
}

const columns: ColumnDef<Log>[] = [
  {
    header: () => <span className="font-semibold">Timestamp</span>,
    accessorKey: "timestamp",
    size: 180,
    minSize: 150,
    maxSize: 250,
    cell: ({ row }) => {
      const t = row.getValue("timestamp");
      const ts = Date.parse(t as string);
      const d = new Date(ts);
      const date = d.toISOString().split("T")[0];
      const time = d.toTimeString().split(" ")[0];

      return (
        <span className="font-mono text-xs">
          {date} {time}
        </span>
      );
    },
  },
  {
    header: () => <span className="font-semibold">Level</span>,
    accessorKey: "level",
    size: 100,
    minSize: 80,
    maxSize: 120,
    cell: ({ row }) => {
      const level = row.getValue("level") as string;
      return (
        <span
          className={`inline-flex items-center px-2 py-1 rounded-md text-xs font-medium uppercase ${getLogLevelColor(level)}`}
        >
          {level}
        </span>
      );
    },
  },
  {
    header: () => <span className="font-semibold">Service</span>,
    accessorKey: "service",
    size: 150,
    minSize: 120,
    maxSize: 250,
    cell: ({ row }) => {
      return (
        <span className="font-mono text-xs font-medium bg-accent/50 px-2 py-1 rounded">
          {row.getValue("service")}
        </span>
      );
    },
  },
  {
    header: () => <span className="font-semibold">Message</span>,
    accessorKey: "message",
    size: 600,
    minSize: 300,
    maxSize: 1000,
    cell: ({ row }) => {
      const message = row.getValue("message") as string;
      return (
        <div className="font-mono text-xs leading-relaxed max-w-full overflow-hidden text-ellipsis">
          {message}
        </div>
      );
    },
  },
];

// const chartData = [];
// let t = new Date();
// for (let i = 0; i < 30; i ++) {
//     let newT = t;
//     newT.setHours(newT.getMinutes() + i);
//     chartData.push({ time: newT, debug: 186 * Math.random(), info: 186 * Math.random(), warn: 200 * Math.random(), error: 20 * Math.random(), fatal: 1 });
// }

// const chartConfig = {
//     debug: {
//         label: "Debug",
//         color: "#2563eb",
//     },
//     info: {
//         label: "Info",
//         color: "#4c81f1ff",
//     },
//     warn: {
//         label: "Warning",
//         color: "#4899f0ff",
//     },
//     error: {
//         label: "Error",
//         color: "#25c7ebff",
//     },
//     fatal: {
//         label: "Fatal",
//         color: "#23bffdff",
//     },
// } satisfies ChartConfig;

export default function LogsPage() {
  const [autoPull, setAutoPull] = useState(true);
  const [refresh, setRefresh] = useState(5);
  const [logs, setLogs] = useState<Log[]>([]);
  const [searchQuery, setSearchQuery] = useState("");
  const [selectedLevels, setSelectedLevels] = useState<Set<string>>(
    new Set(["trace", "debug", "info", "warn", "error", "fatal"])
  );
  const [selectedServices, setSelectedServices] = useState<Set<string>>(new Set());
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [selectedLog, setSelectedLog] = useState<Log | null>(null);
  const project = useProjectStore((state) => state.project);

  const binaries = useMemo(() => {
    const result: Array<{ name: string; id: string }> = [];
    if (project.binaries) {
      // Handle both Map and plain object (after JSON serialization from persist)
      if (project.binaries instanceof Map) {
        for (const [k] of project.binaries.entries()) {
          result.push({ name: k, id: `s-${k}` });
        }
      } else if (typeof project.binaries === "object") {
        for (const k of Object.keys(project.binaries)) {
          result.push({ name: k, id: `s-${k}` });
        }
      }
    }
    return result;
  }, [project.binaries]);

  useEffect(() => {
    // Initialize all services as selected
    if (binaries.length > 0) {
      const allServices = new Set(binaries.map((b) => b.name));
      setSelectedServices(allServices);
    }
  }, [binaries]);

  function toggleLevel(level: string) {
    setSelectedLevels((prev) => {
      const newSet = new Set(prev);
      if (newSet.has(level)) {
        newSet.delete(level);
      } else {
        newSet.add(level);
      }
      return newSet;
    });
  }

  function toggleService(service: string) {
    setSelectedServices((prev) => {
      const newSet = new Set(prev);
      if (newSet.has(service)) {
        newSet.delete(service);
      } else {
        newSet.add(service);
      }
      return newSet;
    });
  }

  function onRefreshClick() {
    const until = new Date();
    const from = new Date();
    from.setTime(from.getTime() - refresh * 1000);
    fetchAndRenderLogs(from, until);
  }

  function toggleAutoPull() {
    setAutoPull(!autoPull);
  }

  async function fetchAndRenderLogs(from: Date, until: Date) {
    const opts = new ListLogsOpts();
    opts.from = from;
    opts.until = until;

    try {
      const response = await ListLogs(opts);
      setLogs((prevLogs) => [...prevLogs, ...response.logs]);
    } catch (error) {
      console.error("Failed to fetch logs:", error);
    }
  }

  function onChangeDefaultRefresh(value: string) {
    const r = parseInt(value, 10);
    setRefresh(r);
  }

  function handleLogClick(log: Log) {
    setSelectedLog(log);
    setDrawerOpen(true);
  }

  useEffect(() => {
    if (!autoPull || refresh <= 0) return;

    // Initial fetch
    const until = new Date();
    const from = new Date();
    from.setTime(from.getTime() - refresh * 1000);
    fetchAndRenderLogs(from, until);

    // Set up interval for subsequent fetches
    const interval = setInterval(() => {
      const until = new Date();
      const from = new Date();
      from.setTime(from.getTime() - refresh * 1000);
      fetchAndRenderLogs(from, until);
    }, refresh * 1000);

    return () => clearInterval(interval);
  }, [refresh, autoPull]);

  const filteredLogs = useMemo(() => {
    return logs.filter((log) => {
      // Filter by level
      if (!selectedLevels.has(log.level.toLowerCase())) return false;

      // Filter by service (skip if no services selected yet - show all)
      if (selectedServices.size > 0 && !selectedServices.has(log.service)) return false;

      // Filter by search query
      if (searchQuery) {
        const query = searchQuery.toLowerCase();
        return (
          log.message.toLowerCase().includes(query) ||
          log.service.toLowerCase().includes(query)
        );
      }

      return true;
    });
  }, [logs, selectedLevels, selectedServices, searchQuery]);

  const columnDefinitionsMemo = useMemo(() => columns, []);

  const logStats = useMemo(() => {
    const stats = {
      total: logs.length,
      error: 0,
      warn: 0,
      info: 0,
    };
    logs.forEach((log) => {
      const level = log.level.toLowerCase();
      if (level === "error" || level === "fatal") stats.error++;
      else if (level === "warn") stats.warn++;
      else if (level === "info") stats.info++;
    });
    return stats;
  }, [logs]);

  return (
    <ToolSidebarProvider>
      <div className="flex flex-col w-full h-screen">
        {/* Header */}
        <div className="flex flex-row items-center gap-3 h-16 px-4 border-b bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/60">
          <ToolSidebarTrigger />
          <h1 className="text-xl font-semibold">Logs</h1>

          {/* Stats */}
          <div className="flex items-center gap-4 ml-4">
            {logStats.error > 0 && (
              <div className="flex items-center gap-2 text-sm">
                <span className="text-muted-foreground">Errors:</span>
                <span className="font-semibold text-red-600">{logStats.error}</span>
              </div>
            )}
            {logStats.warn > 0 && (
              <div className="flex items-center gap-2 text-sm">
                <span className="text-muted-foreground">Warnings:</span>
                <span className="font-semibold text-yellow-600">{logStats.warn}</span>
              </div>
            )}
          </div>

          <div className="flex-1" />

          {/* Controls */}
          <div className="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={onRefreshClick}
              disabled={autoPull}
            >
              <RotateCw className="h-4 w-4" />
            </Button>
            <Button
              variant={autoPull ? "default" : "outline"}
              size="sm"
              onClick={toggleAutoPull}
            >
              {autoPull ? (
                <>
                  <CircleStop className="h-4 w-4 mr-2" />
                  Stop
                </>
              ) : (
                <>
                  <Play className="h-4 w-4 mr-2" />
                  Start
                </>
              )}
            </Button>
            <Select
              onValueChange={onChangeDefaultRefresh}
              defaultValue={refresh.toString()}
            >
              <SelectTrigger className="w-[140px]">
                <SelectValue placeholder="Refresh rate" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="-1">No refresh</SelectItem>
                <SelectItem value="1">1 second</SelectItem>
                <SelectItem value="5">5 seconds</SelectItem>
                <SelectItem value="10">10 seconds</SelectItem>
                <SelectItem value="15">15 seconds</SelectItem>
                <SelectItem value="30">30 seconds</SelectItem>
                <SelectItem value="60">1 minute</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>

        {/* Main Content */}
        <div className="flex flex-row flex-1 overflow-hidden">
          {/* Sidebar */}
          <ToolSidebar className="relative">
            <ToolSidebarContent>
              <ToolSidebarGroup>
                <ToolSidebarGroupLabel>
                  <div className="flex items-center gap-2">
                    <Filter className="h-3.5 w-3.5" />
                    Log Severity
                  </div>
                </ToolSidebarGroupLabel>
                <ToolSidebarGroupContent>
                  <div className="flex flex-col gap-2.5 pl-2 pt-2">
                    {["trace", "debug", "info", "warn", "error", "fatal"].map((level) => (
                      <div key={level} className="flex items-center gap-2">
                        <Checkbox
                          id={`log-${level}`}
                          checked={selectedLevels.has(level)}
                          onCheckedChange={() => toggleLevel(level)}
                        />
                        <Label
                          htmlFor={`log-${level}`}
                          className="text-sm capitalize cursor-pointer"
                        >
                          {level}
                        </Label>
                      </div>
                    ))}
                  </div>
                </ToolSidebarGroupContent>
              </ToolSidebarGroup>

              <ToolSidebarGroup>
                <ToolSidebarGroupLabel>
                  <div className="flex items-center gap-2">
                    <ServerCog className="h-3.5 w-3.5" />
                    Services
                  </div>
                </ToolSidebarGroupLabel>
                <ToolSidebarGroupContent>
                  <div className="flex flex-col gap-2 p-2">
                    {binaries.length === 0 ? (
                      <p className="text-xs text-muted-foreground p-2">
                        No services available
                      </p>
                    ) : (
                      <ScrollArea className="h-[300px]">
                        <div className="flex flex-col gap-2.5 pr-4">
                          {binaries.map((binary) => (
                            <div
                              key={binary.id}
                              className="flex items-center gap-2"
                            >
                              <Checkbox
                                id={binary.id}
                                checked={selectedServices.has(binary.name)}
                                onCheckedChange={() => toggleService(binary.name)}
                              />
                              <Label
                                htmlFor={binary.id}
                                className="text-sm cursor-pointer"
                              >
                                {binary.name}
                              </Label>
                            </div>
                          ))}
                        </div>
                      </ScrollArea>
                    )}
                  </div>
                </ToolSidebarGroupContent>
              </ToolSidebarGroup>
            </ToolSidebarContent>
          </ToolSidebar>

          {/* Main Content Area */}
          <div className="flex-1 flex flex-col overflow-hidden">
            <div className="flex flex-col gap-4 p-4 h-full">
              {/* Search Bar */}
              <Card>
                <CardContent className="pt-6">
                  <div className="relative">
                    <Search className="absolute left-3 top-1/2 transform -translate-y-1/2 h-4 w-4 text-muted-foreground" />
                    <Input
                      placeholder="Search logs by message or service..."
                      className="pl-9"
                      value={searchQuery}
                      onChange={(e) => setSearchQuery(e.target.value)}
                    />
                  </div>
                </CardContent>
              </Card>

              {/* Logs Table */}
              <div className="flex-1 overflow-hidden">
                {filteredLogs.length === 0 ? (
                  <Card className="h-full flex items-center justify-center">
                    <CardContent className="flex flex-col items-center gap-4 py-8">
                      <AlertCircle className="h-12 w-12 text-muted-foreground" />
                      <div className="text-center">
                        <h3 className="text-lg font-semibold mb-2">No Logs Found</h3>
                        <p className="text-sm text-muted-foreground">
                          {logs.length === 0
                            ? "Start your services to see logs appear here."
                            : "Try adjusting your filters or search query."}
                        </p>
                      </div>
                    </CardContent>
                  </Card>
                ) : (
                  <DataTable
                    className="h-full"
                    columns={columnDefinitionsMemo}
                    data={filteredLogs}
                    onRowClick={handleLogClick}
                  />
                )}
              </div>
            </div>
          </div>
        </div>

        {/* Log Detail Drawer */}
        <Drawer open={drawerOpen} onOpenChange={setDrawerOpen} direction="right">
          <DrawerContent>
            <div className="flex flex-col h-full">
              <DrawerHeader className="border-b">
                <div className="flex items-center justify-between">
                  <div className="flex-1">
                    <DrawerTitle>Log Details</DrawerTitle>
                    <DrawerDescription>
                      {selectedLog && (
                        <>
                          {new Date(selectedLog.timestamp).toLocaleString()} • {selectedLog.service}
                        </>
                      )}
                    </DrawerDescription>
                  </div>
                  <DrawerClose asChild>
                    <Button variant="ghost" size="icon">
                      <X className="h-4 w-4" />
                    </Button>
                  </DrawerClose>
                </div>
              </DrawerHeader>

              {selectedLog && (
                <ScrollArea className="flex-1 p-6">
                  <div className="space-y-6">
                    {/* Level */}
                    <div>
                      <h3 className="text-sm font-semibold text-muted-foreground mb-2">Level</h3>
                      <span
                        className={`inline-flex items-center px-3 py-1.5 rounded-md text-sm font-medium uppercase ${getLogLevelColor(selectedLog.level)}`}
                      >
                        {selectedLog.level}
                      </span>
                    </div>

                    {/* Timestamp */}
                    <div>
                      <h3 className="text-sm font-semibold text-muted-foreground mb-2">Timestamp</h3>
                      <p className="font-mono text-sm">
                        {new Date(selectedLog.timestamp).toISOString()}
                      </p>
                      <p className="text-xs text-muted-foreground mt-1">
                        {new Date(selectedLog.timestamp).toLocaleString()}
                      </p>
                    </div>

                    {/* Service */}
                    <div>
                      <h3 className="text-sm font-semibold text-muted-foreground mb-2">Service</h3>
                      <span className="font-mono text-sm bg-accent/50 px-3 py-1.5 rounded">
                        {selectedLog.service}
                      </span>
                    </div>

                    {/* Message */}
                    <div>
                      <h3 className="text-sm font-semibold text-muted-foreground mb-2">Message</h3>
                      <div className="bg-muted/50 p-4 rounded-md">
                        <p className="font-mono text-sm leading-relaxed whitespace-pre-wrap break-words">
                          {selectedLog.message}
                        </p>
                      </div>
                    </div>

                    {/* Attributes */}
                    {selectedLog.attributes && selectedLog.attributes instanceof Map && selectedLog.attributes.size > 0 && (
                      <div>
                        <h3 className="text-sm font-semibold text-muted-foreground mb-2">Attributes</h3>
                        <div className="bg-muted/50 p-4 rounded-md space-y-2">
                          {Array.from(selectedLog.attributes.entries()).map(([key, value]) => (
                            <div key={key} className="flex flex-col gap-1">
                              <span className="text-xs font-semibold text-muted-foreground">{key}</span>
                              <span className="font-mono text-sm">{value}</span>
                            </div>
                          ))}
                        </div>
                      </div>
                    )}

                    {/* ID */}
                    <div>
                      <h3 className="text-sm font-semibold text-muted-foreground mb-2">Log ID</h3>
                      <p className="font-mono text-xs text-muted-foreground break-all">
                        {selectedLog.id}
                      </p>
                    </div>
                  </div>
                </ScrollArea>
              )}
            </div>
          </DrawerContent>
        </Drawer>
      </div>
    </ToolSidebarProvider>
  );
}
