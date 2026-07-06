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
import { Card, CardContent } from "@/components/ui/card";
import {
  ResizablePanelGroup,
  ResizablePanel,
  ResizableHandle,
} from "@/components/ui/resizable";
import { Pill } from "@/components/ui/pill";
import { PageHeader } from "@/components/page-header";
import { EmptyState } from "@/components/ui/empty-state";
import type { StatusTone } from "@/lib/status";

import { DataTable } from "@/components/table";
import {
  RotateCw,
  Search,
  ServerCog,
  AlertCircle,
  CheckCircle2,
  XCircle,
  Workflow,
  Layers,
  X,
} from "lucide-react";

import { type ColumnDef } from "@tanstack/react-table";
import { useEffect, useMemo, useState } from "react";
import { useProjectStore } from "@/stores/projectStore";

type SpanStatus = "ok" | "error";

interface MockSpan {
  id: string;
  traceId: string;
  parentId: string | null;
  depth: number;
  service: string;
  operation: string;
  startTime: number;
  duration: number;
  status: SpanStatus;
  attributes: Record<string, string>;
}

interface MockTrace {
  id: string;
  rootService: string;
  rootOperation: string;
  startTime: number;
  duration: number;
  spanCount: number;
  status: SpanStatus;
  spans: MockSpan[];
}

const SERVICE_POOL = [
  "api-gateway",
  "auth-service",
  "user-service",
  "order-service",
  "payment-service",
  "inventory-service",
  "notification-service",
  "search-service",
];

const HTTP_OPS = [
  "GET /api/users/:id",
  "POST /api/orders",
  "GET /api/products",
  "PUT /api/cart",
  "DELETE /api/session",
  "GET /api/search",
];

const DB_OPS = [
  "SELECT * FROM users",
  "INSERT INTO orders",
  "UPDATE inventory SET qty",
  "SELECT * FROM products WHERE id = ?",
  "DELETE FROM sessions",
];

const CACHE_OPS = ["redis.GET", "redis.SET", "cache.invalidate"];
const MQ_OPS = ["kafka.Publish", "kafka.Consume", "rabbitmq.Publish"];
const RPC_OPS = [
  "grpc.Call AuthService/Validate",
  "grpc.Call PaymentService/Charge",
  "grpc.Call InventoryService/Reserve",
];

function pick<T>(arr: T[]): T {
  return arr[Math.floor(Math.random() * arr.length)];
}

function randInt(min: number, max: number): number {
  return Math.floor(Math.random() * (max - min + 1)) + min;
}

function randFloat(min: number, max: number): number {
  return Math.random() * (max - min) + min;
}

function pickOperation(depth: number): string {
  if (depth === 0) return pick(HTTP_OPS);
  const kind = pick(["db", "cache", "mq", "rpc", "internal"]);
  switch (kind) {
    case "db":
      return pick(DB_OPS);
    case "cache":
      return pick(CACHE_OPS);
    case "mq":
      return pick(MQ_OPS);
    case "rpc":
      return pick(RPC_OPS);
    default:
      return "internal.process";
  }
}

function hashString(value: string): number {
  let hash = 0;
  for (let i = 0; i < value.length; i++) {
    hash = (hash << 5) - hash + value.charCodeAt(i);
    hash |= 0;
  }
  return Math.abs(hash);
}

const SERVICE_DOT_COLORS = [
  "bg-blue-500",
  "bg-emerald-500",
  "bg-amber-500",
  "bg-violet-500",
  "bg-pink-500",
  "bg-cyan-500",
  "bg-orange-500",
  "bg-teal-500",
];

function serviceDotColor(service: string): string {
  return SERVICE_DOT_COLORS[hashString(service) % SERVICE_DOT_COLORS.length];
}

function formatDuration(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)}ms`;
  return `${(ms / 1000).toFixed(2)}s`;
}

function getStatusTone(status: SpanStatus): StatusTone {
  return status === "error" ? "red" : "emerald";
}

let spanIdCounter = 0;

function makeSpan(
  traceId: string,
  parentId: string | null,
  depth: number,
  service: string,
  startTime: number,
  duration: number
): MockSpan {
  spanIdCounter += 1;
  const isError = Math.random() < (depth === 0 ? 0.04 : 0.05);
  return {
    id: `span-${traceId}-${spanIdCounter}`,
    traceId,
    parentId,
    depth,
    service,
    operation: pickOperation(depth),
    startTime,
    duration,
    status: isError ? "error" : "ok",
    attributes: {
      "span.kind": depth === 0 ? "server" : pick(["client", "internal", "producer", "consumer"]),
      "net.peer.name": service,
      "thread.id": String(randInt(1, 24)),
    },
  };
}

function generateChildren(
  traceId: string,
  parentId: string,
  parentStart: number,
  parentDuration: number,
  depth: number,
  parentService: string,
  services: string[],
  out: MockSpan[]
) {
  if (depth >= 4 || parentDuration < 6) return;

  const maxChildren = Math.max(0, 3 - depth);
  const childCount = depth === 0 ? randInt(1, Math.max(2, maxChildren + 1)) : randInt(0, maxChildren);

  let cursor = parentStart + parentDuration * 0.05;
  const envelopeEnd = parentStart + parentDuration * 0.95;

  for (let i = 0; i < childCount; i++) {
    const remaining = envelopeEnd - cursor;
    if (remaining < 4) break;

    const duration = Math.max(2, remaining * randFloat(0.15, 0.6));
    const crossService = Math.random() < 0.35;
    const service = crossService ? pick(services) : parentService;

    const span = makeSpan(traceId, parentId, depth + 1, service, cursor, duration);
    out.push(span);

    generateChildren(traceId, span.id, cursor, duration, depth + 1, service, services, out);

    cursor += duration + parentDuration * 0.03;
  }
}

function generateMockTrace(services: string[], startTime: number): MockTrace {
  const traceId = Array.from({ length: 32 }, () => randInt(0, 15).toString(16)).join("");
  const rootService = pick(services);
  const rootDuration = randFloat(15, 2400);

  const rootSpan = makeSpan(traceId, null, 0, rootService, startTime, rootDuration);
  const spans: MockSpan[] = [rootSpan];
  generateChildren(traceId, rootSpan.id, startTime, rootDuration, 0, rootService, services, spans);

  const status: SpanStatus = spans.some((s) => s.status === "error") ? "error" : "ok";

  return {
    id: traceId,
    rootService,
    rootOperation: rootSpan.operation,
    startTime,
    duration: rootDuration,
    spanCount: spans.length,
    status,
    spans,
  };
}

function generateMockTraces(services: string[], count: number): MockTrace[] {
  const pool = services.length > 0 ? services : SERVICE_POOL;
  const now = Date.now();
  const traces: MockTrace[] = [];
  for (let i = 0; i < count; i++) {
    const startTime = now - randInt(0, 15 * 60 * 1000);
    traces.push(generateMockTrace(pool, startTime));
  }
  return traces.sort((a, b) => b.startTime - a.startTime);
}

// Depth-first flattening keeps parent/child rows adjacent, which reads better
// in a waterfall than a plain sort by start time.
function flattenSpans(spans: MockSpan[]): MockSpan[] {
  const byParent = new Map<string | null, MockSpan[]>();
  for (const span of spans) {
    const siblings = byParent.get(span.parentId) ?? [];
    siblings.push(span);
    byParent.set(span.parentId, siblings);
  }
  for (const siblings of byParent.values()) {
    siblings.sort((a, b) => a.startTime - b.startTime);
  }

  const result: MockSpan[] = [];
  function visit(parentId: string | null) {
    for (const span of byParent.get(parentId) ?? []) {
      result.push(span);
      visit(span.id);
    }
  }
  visit(null);
  return result;
}

function TraceWaterfall({
  trace,
  selectedSpanId,
  onSelectSpan,
}: {
  trace: MockTrace;
  selectedSpanId: string | null;
  onSelectSpan: (span: MockSpan) => void;
}) {
  const orderedSpans = useMemo(() => flattenSpans(trace.spans), [trace]);

  return (
    <div className="flex flex-col">
      {orderedSpans.map((span) => {
        const leftPct = ((span.startTime - trace.startTime) / trace.duration) * 100;
        const widthPct = Math.max(0.6, (span.duration / trace.duration) * 100);
        const isSelected = span.id === selectedSpanId;

        return (
          <button
            key={span.id}
            onClick={() => onSelectSpan(span)}
            className={`w-full text-left border-b border-border/60 px-3 py-2 hover:bg-accent/50 transition-colors ${
              isSelected ? "bg-accent" : ""
            }`}
          >
            <div
              className="flex items-center gap-2 text-xs mb-1.5"
              style={{ paddingLeft: `${span.depth * 14}px` }}
            >
              <span className={`inline-block h-2 w-2 rounded-full shrink-0 ${serviceDotColor(span.service)}`} />
              <span className="font-mono font-medium truncate">{span.operation}</span>
              <span className="text-muted-foreground shrink-0">{span.service}</span>
              {span.status === "error" && (
                <XCircle className="h-3 w-3 text-red-500 shrink-0" />
              )}
              <span className="flex-1" />
              <span className="text-muted-foreground font-mono shrink-0">
                {formatDuration(span.duration)}
              </span>
            </div>
            <div className="relative h-1.5 rounded-full bg-muted overflow-hidden">
              <div
                className={`absolute inset-y-0 rounded-full ${
                  span.status === "error" ? "bg-red-500" : serviceDotColor(span.service)
                }`}
                style={{ left: `${leftPct}%`, width: `${widthPct}%` }}
              />
            </div>
          </button>
        );
      })}
    </div>
  );
}

function SpanDetail({ span, trace }: { span: MockSpan; trace: MockTrace }) {
  return (
    <div className="space-y-6 p-4">
      <div>
        <h3 className="text-sm font-semibold text-muted-foreground mb-2">Status</h3>
        <Pill tone={getStatusTone(span.status)} size="md" className="uppercase">
          {span.status === "error" ? (
            <XCircle className="h-3.5 w-3.5" />
          ) : (
            <CheckCircle2 className="h-3.5 w-3.5" />
          )}
          {span.status}
        </Pill>
      </div>

      <div>
        <h3 className="text-sm font-semibold text-muted-foreground mb-2">Operation</h3>
        <p className="font-mono text-sm break-words">{span.operation}</p>
      </div>

      <div>
        <h3 className="text-sm font-semibold text-muted-foreground mb-2">Service</h3>
        <span className="inline-flex items-center gap-2 font-mono text-sm bg-accent/50 px-3 py-1.5 rounded">
          <span className={`inline-block h-2 w-2 rounded-full ${serviceDotColor(span.service)}`} />
          {span.service}
        </span>
      </div>

      <div className="grid grid-cols-2 gap-4">
        <div>
          <h3 className="text-sm font-semibold text-muted-foreground mb-2">Start Time</h3>
          <p className="font-mono text-xs">{new Date(span.startTime).toISOString()}</p>
        </div>
        <div>
          <h3 className="text-sm font-semibold text-muted-foreground mb-2">Duration</h3>
          <p className="font-mono text-xs">{formatDuration(span.duration)}</p>
        </div>
      </div>

      <div>
        <h3 className="text-sm font-semibold text-muted-foreground mb-2">Attributes</h3>
        <div className="bg-muted/50 p-4 rounded-md space-y-2">
          {Object.entries(span.attributes).map(([key, value]) => (
            <div key={key} className="flex flex-col gap-1">
              <span className="text-xs font-semibold text-muted-foreground">{key}</span>
              <span className="font-mono text-sm">{value}</span>
            </div>
          ))}
        </div>
      </div>

      <div>
        <h3 className="text-sm font-semibold text-muted-foreground mb-2">Span ID</h3>
        <p className="font-mono text-xs text-muted-foreground break-all">{span.id}</p>
      </div>

      <div>
        <h3 className="text-sm font-semibold text-muted-foreground mb-2">Parent Span ID</h3>
        <p className="font-mono text-xs text-muted-foreground break-all">
          {span.parentId ?? "— (root span)"}
        </p>
      </div>

      <div>
        <h3 className="text-sm font-semibold text-muted-foreground mb-2">Trace ID</h3>
        <p className="font-mono text-xs text-muted-foreground break-all">{trace.id}</p>
      </div>
    </div>
  );
}

export default function TracesPage() {
  const [traces, setTraces] = useState<MockTrace[]>([]);
  const [searchQuery, setSearchQuery] = useState("");
  const [selectedServices, setSelectedServices] = useState<Set<string>>(new Set());
  const [errorsOnly, setErrorsOnly] = useState(false);
  const [selectedTraceId, setSelectedTraceId] = useState<string | null>(null);
  const [selectedSpanId, setSelectedSpanId] = useState<string | null>(null);

  const project = useProjectStore((state) => state.project);

  const projectServices = useMemo(() => {
    const result: string[] = [];
    if (project.binaries) {
      if (project.binaries instanceof Map) {
        for (const [k] of project.binaries.entries()) result.push(k);
      } else if (typeof project.binaries === "object") {
        for (const k of Object.keys(project.binaries)) result.push(k);
      }
    }
    return result;
  }, [project.binaries]);

  function regenerate() {
    setTraces(generateMockTraces(projectServices, 60));
    setSelectedTraceId(null);
    setSelectedSpanId(null);
  }

  useEffect(() => {
    regenerate();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectServices]);

  const allServices = useMemo(() => {
    const services = new Set<string>();
    traces.forEach((t) => t.spans.forEach((s) => services.add(s.service)));
    return Array.from(services).sort();
  }, [traces]);

  useEffect(() => {
    if (allServices.length > 0) {
      setSelectedServices(new Set(allServices));
    }
  }, [allServices]);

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

  const filteredTraces = useMemo(() => {
    return traces.filter((trace) => {
      if (errorsOnly && trace.status !== "error") return false;

      const tracedServices = new Set(trace.spans.map((s) => s.service));
      const hasSelectedService = Array.from(tracedServices).some((s) => selectedServices.has(s));
      if (selectedServices.size > 0 && !hasSelectedService) return false;

      if (searchQuery) {
        const query = searchQuery.toLowerCase();
        return (
          trace.id.toLowerCase().includes(query) ||
          trace.rootOperation.toLowerCase().includes(query) ||
          trace.rootService.toLowerCase().includes(query)
        );
      }

      return true;
    });
  }, [traces, selectedServices, errorsOnly, searchQuery]);

  const selectedTrace = useMemo(
    () => traces.find((t) => t.id === selectedTraceId) ?? null,
    [traces, selectedTraceId]
  );

  const selectedSpan = useMemo(
    () => selectedTrace?.spans.find((s) => s.id === selectedSpanId) ?? null,
    [selectedTrace, selectedSpanId]
  );

  function handleTraceClick(trace: MockTrace) {
    setSelectedTraceId(trace.id);
    setSelectedSpanId(trace.spans.find((s) => s.parentId === null)?.id ?? trace.spans[0]?.id ?? null);
  }

  const columns: ColumnDef<MockTrace>[] = useMemo(
    () => [
      {
        header: () => <span className="font-semibold">Status</span>,
        accessorKey: "status",
        size: 90,
        minSize: 70,
        maxSize: 120,
        cell: ({ row }) => {
          const status = row.getValue("status") as SpanStatus;
          return (
            <Pill tone={getStatusTone(status)} className="uppercase">
              {status === "error" ? (
                <XCircle className="h-3 w-3" />
              ) : (
                <CheckCircle2 className="h-3 w-3" />
              )}
              {status}
            </Pill>
          );
        },
      },
      {
        header: () => <span className="font-semibold">Trace ID</span>,
        accessorKey: "id",
        size: 140,
        minSize: 100,
        maxSize: 220,
        cell: ({ row }) => (
          <span className="font-mono text-xs">{(row.getValue("id") as string).slice(0, 16)}…</span>
        ),
      },
      {
        header: () => <span className="font-semibold">Root Service</span>,
        accessorKey: "rootService",
        size: 150,
        minSize: 120,
        maxSize: 250,
        cell: ({ row }) => (
          <span className="inline-flex items-center gap-2 font-mono text-xs font-medium bg-accent/50 px-2 py-1 rounded">
            <span
              className={`inline-block h-2 w-2 rounded-full ${serviceDotColor(row.getValue("rootService") as string)}`}
            />
            {row.getValue("rootService") as string}
          </span>
        ),
      },
      {
        header: () => <span className="font-semibold">Root Operation</span>,
        accessorKey: "rootOperation",
        size: 300,
        minSize: 180,
        maxSize: 500,
        cell: ({ row }) => (
          <span className="font-mono text-xs">{row.getValue("rootOperation") as string}</span>
        ),
      },
      {
        header: () => <span className="font-semibold">Spans</span>,
        accessorKey: "spanCount",
        size: 80,
        minSize: 60,
        maxSize: 120,
        cell: ({ row }) => (
          <span className="font-mono text-xs">{row.getValue("spanCount") as number}</span>
        ),
      },
      {
        header: () => <span className="font-semibold">Duration</span>,
        accessorKey: "duration",
        size: 100,
        minSize: 80,
        maxSize: 140,
        cell: ({ row }) => (
          <span className="font-mono text-xs">{formatDuration(row.getValue("duration") as number)}</span>
        ),
      },
      {
        header: () => <span className="font-semibold">Start Time</span>,
        accessorKey: "startTime",
        size: 180,
        minSize: 150,
        maxSize: 250,
        cell: ({ row }) => {
          const d = new Date(row.getValue("startTime") as number);
          return (
            <span className="font-mono text-xs">
              {d.toISOString().split("T")[0]} {d.toTimeString().split(" ")[0]}
            </span>
          );
        },
      },
    ],
    []
  );

  return (
    <ToolSidebarProvider>
      <div className="flex flex-col w-full h-screen">
        <PageHeader title="Traces" leading={<ToolSidebarTrigger />}>
          <Button variant="outline" size="sm" onClick={regenerate}>
            <RotateCw className="h-4 w-4 mr-2" />
            Refresh
          </Button>
        </PageHeader>

        {/* Main Content */}
        <div className="flex flex-row flex-1 overflow-hidden">
          {/* Sidebar */}
          <ToolSidebar className="relative">
            <ToolSidebarContent>
              <ToolSidebarGroup>
                <ToolSidebarGroupLabel>
                  <div className="flex items-center gap-2">
                    <AlertCircle className="h-3.5 w-3.5" />
                    Status
                  </div>
                </ToolSidebarGroupLabel>
                <ToolSidebarGroupContent>
                  <div className="flex items-center gap-2 p-2">
                    <Checkbox
                      id="errors-only"
                      checked={errorsOnly}
                      onCheckedChange={(checked) => setErrorsOnly(checked === true)}
                    />
                    <Label htmlFor="errors-only" className="text-sm cursor-pointer">
                      Errors only
                    </Label>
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
                    {allServices.length === 0 ? (
                      <p className="text-xs text-muted-foreground p-2">No services available</p>
                    ) : (
                      <ScrollArea className="h-[260px]">
                        <div className="flex flex-col gap-2.5 pr-4">
                          {allServices.map((service) => (
                            <div key={service} className="flex items-center gap-2">
                              <Checkbox
                                id={`svc-${service}`}
                                checked={selectedServices.has(service)}
                                onCheckedChange={() => toggleService(service)}
                              />
                              <Label
                                htmlFor={`svc-${service}`}
                                className="text-sm cursor-pointer flex items-center gap-2"
                              >
                                <span className={`inline-block h-2 w-2 rounded-full ${serviceDotColor(service)}`} />
                                {service}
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
            <div className="flex flex-col gap-4 p-4 h-full overflow-hidden">
              {/* Search Bar */}
              <Card>
                <CardContent className="pt-6">
                  <div className="relative">
                    <Search className="absolute left-3 top-1/2 transform -translate-y-1/2 h-4 w-4 text-muted-foreground" />
                    <Input
                      placeholder="Search traces by trace ID, operation, or service..."
                      className="pl-9"
                      value={searchQuery}
                      onChange={(e) => setSearchQuery(e.target.value)}
                    />
                  </div>
                </CardContent>
              </Card>

              <ResizablePanelGroup direction="vertical" className="flex-1 min-h-0">
                <ResizablePanel defaultSize={45} minSize={20}>
                  {filteredTraces.length === 0 ? (
                    <Card className="h-full flex items-center justify-center">
                      <EmptyState
                        icon={Workflow}
                        title="No Traces Found"
                        description="Try adjusting your filters or search query."
                      />
                    </Card>
                  ) : (
                    <DataTable
                      className="h-full"
                      columns={columns}
                      data={filteredTraces}
                      onRowClick={handleTraceClick}
                    />
                  )}
                </ResizablePanel>

                <ResizableHandle withHandle />

                <ResizablePanel defaultSize={55} minSize={30}>
                  <Card className="h-full flex flex-col overflow-hidden">
                    {!selectedTrace ? (
                      <EmptyState
                        className="flex-1"
                        icon={Layers}
                        title="No Trace Selected"
                        description="Select a trace above to inspect its spans."
                      />
                    ) : (
                      <>
                        <div className="flex items-center justify-between border-b px-4 py-3">
                          <div className="flex items-center gap-3 min-w-0">
                            <Pill tone={getStatusTone(selectedTrace.status)} className="uppercase shrink-0">
                              {selectedTrace.status === "error" ? (
                                <XCircle className="h-3 w-3" />
                              ) : (
                                <CheckCircle2 className="h-3 w-3" />
                              )}
                              {selectedTrace.status}
                            </Pill>
                            <span className="font-mono text-sm truncate">{selectedTrace.rootOperation}</span>
                            <span className="text-xs text-muted-foreground shrink-0">
                              {selectedTrace.spanCount} spans • {formatDuration(selectedTrace.duration)}
                            </span>
                          </div>
                          <Button
                            variant="ghost"
                            size="icon"
                            onClick={() => {
                              setSelectedTraceId(null);
                              setSelectedSpanId(null);
                            }}
                          >
                            <X className="h-4 w-4" />
                          </Button>
                        </div>

                        <ResizablePanelGroup direction="horizontal" className="flex-1 min-h-0">
                          <ResizablePanel defaultSize={60} minSize={30}>
                            <ScrollArea className="h-full">
                              <TraceWaterfall
                                trace={selectedTrace}
                                selectedSpanId={selectedSpanId}
                                onSelectSpan={(span) => setSelectedSpanId(span.id)}
                              />
                            </ScrollArea>
                          </ResizablePanel>

                          <ResizableHandle withHandle />

                          <ResizablePanel defaultSize={40} minSize={25}>
                            <ScrollArea className="h-full">
                              {selectedSpan ? (
                                <SpanDetail span={selectedSpan} trace={selectedTrace} />
                              ) : (
                                <div className="flex flex-col items-center justify-center h-full py-8 text-center text-sm text-muted-foreground">
                                  Select a span to view its details.
                                </div>
                              )}
                            </ScrollArea>
                          </ResizablePanel>
                        </ResizablePanelGroup>
                      </>
                    )}
                  </Card>
                </ResizablePanel>
              </ResizablePanelGroup>
            </div>
          </div>
        </div>
      </div>
    </ToolSidebarProvider>
  );
}
