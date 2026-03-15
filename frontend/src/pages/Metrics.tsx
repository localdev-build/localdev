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
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

import { Search, BarChart3, Activity, ServerCog } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  LineChart,
  Line,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
  Legend,
  ResponsiveContainer,
} from "recharts";
import { useProjectStore } from "@/stores/projectStore";

// Mock metric types
interface MetricData {
  timestamp: number;
  value: number;
}

interface Metric {
  id: string;
  name: string;
  type: "counter" | "gauge" | "histogram";
  unit: string;
  description: string;
  service: string;
  data: MetricData[];
}


// Metric type definitions for generating mock data
const METRIC_TYPES = [
  { name: "CPU Usage", type: "gauge" as const, unit: "%" },
  { name: "Memory Usage", type: "gauge" as const, unit: "MB" },
  { name: "Request Count", type: "counter" as const, unit: "requests" },
  { name: "Response Time", type: "histogram" as const, unit: "ms" },
  { name: "Error Rate", type: "gauge" as const, unit: "%" },
  { name: "Active Connections", type: "gauge" as const, unit: "connections" },
  { name: "Disk I/O", type: "gauge" as const, unit: "MB/s" },
  { name: "Network Throughput", type: "gauge" as const, unit: "MB/s" },
  { name: "Database Queries", type: "counter" as const, unit: "queries" },
  { name: "Cache Hit Rate", type: "gauge" as const, unit: "%" },
];

// Generate mock metrics data for given services
function generateMockMetrics(services: string[]): Metric[] {
  const metrics: Metric[] = [];
  let id = 0;

  // Generate metrics for each service
  services.forEach((service) => {
    METRIC_TYPES.forEach((metric) => {
      metrics.push({
        id: `metric-${id++}`,
        name: metric.name,
        type: metric.type,
        unit: metric.unit,
        description: `Tracks ${metric.name.toLowerCase()} for ${service}`,
        service: service,
        data: generateTimeSeriesData(metric.type),
      });
    });
  });

  return metrics;
}

function generateTimeSeriesData(type: "counter" | "gauge" | "histogram"): MetricData[] {
  const now = Date.now();
  const data: MetricData[] = [];
  const points = 30;

  for (let i = points; i >= 0; i--) {
    const timestamp = now - i * 60000; // 1 minute intervals
    let value: number;

    switch (type) {
      case "counter":
        value = Math.floor(Math.random() * 1000) + 500;
        break;
      case "gauge":
        value = Math.random() * 100;
        break;
      case "histogram":
        value = Math.random() * 500 + 100;
        break;
    }

    data.push({ timestamp, value });
  }

  return data;
}

export default function MetricsPage() {
  const [metrics, setMetrics] = useState<Metric[]>([]);
  const [searchQuery, setSearchQuery] = useState("");
  const [selectedMetrics, setSelectedMetrics] = useState<Set<string>>(new Set());
  const [selectedServices, setSelectedServices] = useState<Set<string>>(new Set());
  const [timeRange, setTimeRange] = useState("30");
  const [showDropdown, setShowDropdown] = useState(false);
  const [focusedIndex, setFocusedIndex] = useState(-1);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const dropdownRef = useRef<HTMLDivElement>(null);

  const project = useProjectStore((state) => state.project);

  // Get services from project store (handle both Map and plain object)
  const services = useMemo(() => {
    const result: string[] = [];
    if (project.binaries) {
      if (project.binaries instanceof Map) {
        for (const [k] of project.binaries.entries()) {
          result.push(k);
        }
      } else if (typeof project.binaries === "object") {
        for (const k of Object.keys(project.binaries)) {
          result.push(k);
        }
      }
    }
    return result;
  }, [project.binaries]);

  // Generate metrics when services change
  useEffect(() => {
    if (services.length > 0) {
      const generatedMetrics = generateMockMetrics(services);
      setMetrics(generatedMetrics);
      setSelectedServices(new Set(services));
    }
  }, [services]);

  // Initialize with first few metrics selected when metrics are generated
  useEffect(() => {
    if (metrics.length > 0 && services.length > 0) {
      const firstService = services[0];
      const initialMetrics = [
        metrics.find(m => m.name === "CPU Usage" && m.service === firstService),
        metrics.find(m => m.name === "Memory Usage" && m.service === firstService),
        metrics.find(m => m.name === "Request Count" && m.service === firstService),
      ].filter(Boolean);

      const initialSelected = new Set(initialMetrics.map((m) => m!.id));
      setSelectedMetrics(initialSelected);
    }
  }, [metrics, services]);

  // Close dropdown when clicking outside
  useEffect(() => {
    function handleClickOutside(event: MouseEvent) {
      if (
        dropdownRef.current &&
        !dropdownRef.current.contains(event.target as Node) &&
        searchInputRef.current &&
        !searchInputRef.current.contains(event.target as Node)
      ) {
        setShowDropdown(false);
      }
    }

    document.addEventListener("mousedown", handleClickOutside);
    return () => document.removeEventListener("mousedown", handleClickOutside);
  }, []);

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

  function toggleMetric(metricId: string) {
    setSelectedMetrics((prev) => {
      const newSet = new Set(prev);
      if (newSet.has(metricId)) {
        newSet.delete(metricId);
      } else {
        newSet.add(metricId);
      }
      return newSet;
    });
    setShowDropdown(false);
    setSearchQuery("");
  }

  // Get search suggestions based on query
  const searchSuggestions = useMemo(() => {
    if (!searchQuery) return [];
    const query = searchQuery.toLowerCase();
    const results = metrics
      .filter((metric) => {
        if (!selectedServices.has(metric.service)) return false;
        return (
          metric.name.toLowerCase().includes(query) ||
          metric.description.toLowerCase().includes(query) ||
          metric.service.toLowerCase().includes(query)
        );
      })
      .slice(0, 8); // Limit to 8 suggestions

    console.log('Search query:', query, 'Results:', results.length);
    return results;
  }, [metrics, searchQuery, selectedServices]);

  const selectedMetricsData = useMemo(() => {
    return metrics.filter(
      (m) => selectedMetrics.has(m.id) && selectedServices.has(m.service)
    );
  }, [metrics, selectedMetrics, selectedServices]);

  const chartData = useMemo(() => {
    if (selectedMetricsData.length === 0) return [];

    // Combine data from all selected metrics
    const dataMap = new Map<number, {timestamp: number, time: string }>();

    selectedMetricsData.forEach((metric) => {
      metric.data.forEach((point) => {
        if (!dataMap.has(point.timestamp)) {
          dataMap.set(point.timestamp, {
            timestamp: point.timestamp,
            time: new Date(point.timestamp).toLocaleTimeString(),
          });
        }
        const entry = dataMap.get(point.timestamp);
        entry[`${metric.name} (${metric.service})`] = point.value;
      });
    });

    return Array.from(dataMap.values()).sort((a, b) => a.timestamp - b.timestamp);
  }, [selectedMetricsData]);

  function handleSearchFocus() {
    setShowDropdown(true);
    setFocusedIndex(-1);
  }

  function handleSearchKeyDown(e: React.KeyboardEvent) {
    if (!showDropdown || searchSuggestions.length === 0) return;

    if (e.key === "ArrowDown") {
      e.preventDefault();
      setFocusedIndex((prev) =>
        prev < searchSuggestions.length - 1 ? prev + 1 : prev
      );
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setFocusedIndex((prev) => (prev > 0 ? prev - 1 : -1));
    } else if (e.key === "Enter" && focusedIndex >= 0) {
      e.preventDefault();
      const metric = searchSuggestions[focusedIndex];
      toggleMetric(metric.id);
    } else if (e.key === "Escape") {
      setShowDropdown(false);
      setFocusedIndex(-1);
    }
  }

  return (
    <ToolSidebarProvider>
      <div className="flex flex-col w-full h-screen">
        {/* Header */}
        <div className="flex flex-row items-center gap-3 h-16 px-4 border-b bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/60">
          <ToolSidebarTrigger />
          <h1 className="text-xl font-semibold">Metrics</h1>

          <div className="flex-1" />

          {/* Controls */}
          <div className="flex items-center gap-2">
            <Select
              onValueChange={setTimeRange}
              defaultValue={timeRange}
            >
              <SelectTrigger className="w-[140px]">
                <SelectValue placeholder="Time range" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="15">Last 15 min</SelectItem>
                <SelectItem value="30">Last 30 min</SelectItem>
                <SelectItem value="60">Last 1 hour</SelectItem>
                <SelectItem value="180">Last 3 hours</SelectItem>
                <SelectItem value="360">Last 6 hours</SelectItem>
                <SelectItem value="1440">Last 24 hours</SelectItem>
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
                    <ServerCog className="h-3.5 w-3.5" />
                    Services
                  </div>
                </ToolSidebarGroupLabel>
                <ToolSidebarGroupContent>
                  <div className="flex flex-col gap-2 p-2">
                    {services.length === 0 ? (
                      <p className="text-xs text-muted-foreground p-2">
                        No services available
                      </p>
                    ) : (
                      <ScrollArea className="h-[200px]">
                        <div className="flex flex-col gap-2.5 pr-4">
                          {services.map((service) => (
                            <div
                              key={service}
                              className="flex items-center gap-2"
                            >
                              <Checkbox
                                id={`service-${service}`}
                                checked={selectedServices.has(service)}
                                onCheckedChange={() => toggleService(service)}
                              />
                              <Label
                                htmlFor={`service-${service}`}
                                className="text-sm cursor-pointer"
                              >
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
            <div className="flex flex-col gap-4 p-4 h-full overflow-auto">
              {/* Google-style Search Bar */}
              <Card>
                <CardContent className="pt-6">
                  <div className="relative">
                    <Search className="absolute left-3 top-1/2 transform -translate-y-1/2 h-4 w-4 text-muted-foreground" />
                    <Input
                      ref={searchInputRef}
                      placeholder="Search metrics by name, service, or description... (e.g., 'cpu', 'memory', 'api-server')"
                      className="pl-9"
                      value={searchQuery}
                      onChange={(e) => {
                        console.log('Search input changed:', e.target.value);
                        setSearchQuery(e.target.value);
                      }}
                      onFocus={handleSearchFocus}
                      onKeyDown={handleSearchKeyDown}
                    />

                    {/* Rich Dropdown with Suggestions */}
                    {showDropdown && searchQuery && searchSuggestions.length > 0 && (
                      <div
                        ref={dropdownRef}
                        className="absolute top-full left-0 right-0 mt-2 bg-popover border border-border rounded-lg shadow-lg z-50 max-h-[400px] overflow-y-auto"
                      >
                        {searchSuggestions.map((metric, index) => (
                          <button
                            key={metric.id}
                            onClick={() => toggleMetric(metric.id)}
                            className={`w-full text-left px-4 py-3 hover:bg-accent transition-colors border-b border-border last:border-b-0 ${
                              focusedIndex === index ? "bg-accent" : ""
                            }`}
                          >
                            <div className="flex items-start gap-3">
                              <BarChart3 className="h-5 w-5 text-muted-foreground mt-0.5 flex-shrink-0" />
                              <div className="flex-1 min-w-0">
                                <div className="flex items-center gap-2 mb-1">
                                  <span className="font-medium text-sm">
                                    {metric.name}
                                  </span>
                                  <span className="inline-flex items-center px-2 py-0.5 rounded-md text-xs bg-accent text-accent-foreground">
                                    {metric.type}
                                  </span>
                                </div>
                                <div className="flex items-center gap-2 text-xs text-muted-foreground">
                                  <span className="font-mono bg-muted px-1.5 py-0.5 rounded">
                                    {metric.service}
                                  </span>
                                  <span>•</span>
                                  <span>{metric.unit}</span>
                                </div>
                                <p className="text-xs text-muted-foreground mt-1 line-clamp-1">
                                  {metric.description}
                                </p>
                              </div>
                              {selectedMetrics.has(metric.id) && (
                                <div className="flex-shrink-0">
                                  <div className="w-5 h-5 rounded-full bg-primary flex items-center justify-center">
                                    <svg
                                      className="w-3 h-3 text-primary-foreground"
                                      fill="none"
                                      strokeLinecap="round"
                                      strokeLinejoin="round"
                                      strokeWidth="2"
                                      viewBox="0 0 24 24"
                                      stroke="currentColor"
                                    >
                                      <path d="M5 13l4 4L19 7"></path>
                                    </svg>
                                  </div>
                                </div>
                              )}
                            </div>
                          </button>
                        ))}
                      </div>
                    )}

                    {/* Empty state for search */}
                    {showDropdown && searchQuery && searchSuggestions.length === 0 && (
                      <div
                        ref={dropdownRef}
                        className="absolute top-full left-0 right-0 mt-2 bg-popover border border-border rounded-lg shadow-lg z-50 p-8 text-center"
                      >
                        <Activity className="h-12 w-12 text-muted-foreground mx-auto mb-3" />
                        <h3 className="text-sm font-semibold mb-1">No metrics found</h3>
                        <p className="text-xs text-muted-foreground">
                          Try adjusting your search or service filters
                        </p>
                      </div>
                    )}
                  </div>
                </CardContent>
              </Card>

              {/* Main Chart */}
              <Card className="flex-1">
                <CardHeader>
                  <CardTitle>Metrics Over Time</CardTitle>
                  <CardDescription>
                    {selectedMetricsData.length > 0
                      ? `Displaying ${selectedMetricsData.length} metric${selectedMetricsData.length > 1 ? 's' : ''}`
                      : "Use the search bar above to add metrics"}
                  </CardDescription>
                </CardHeader>
                <CardContent className="h-[400px]">
                  {chartData.length === 0 ? (
                    <div className="flex flex-col items-center justify-center h-full">
                      <Activity className="h-12 w-12 text-muted-foreground mb-4" />
                      <h3 className="text-lg font-semibold mb-2">No Metrics Selected</h3>
                      <p className="text-sm text-muted-foreground text-center max-w-md">
                        Use the search bar above to find and add metrics to visualize.
                      </p>
                    </div>
                  ) : (
                    <ResponsiveContainer width="100%" height="100%">
                      <LineChart data={chartData}>
                        <CartesianGrid strokeDasharray="3 3" className="stroke-muted" />
                        <XAxis
                          dataKey="time"
                          className="text-xs"
                          tick={{ fontSize: 12 }}
                        />
                        <YAxis className="text-xs" tick={{ fontSize: 12 }} />
                        <Tooltip
                          contentStyle={{
                            backgroundColor: "hsl(var(--popover))",
                            border: "1px solid hsl(var(--border))",
                            borderRadius: "var(--radius)",
                          }}
                        />
                        <Legend />
                        {selectedMetricsData.map((metric, index) => {
                          const colors = [
                            "#8884d8",
                            "#82ca9d",
                            "#ffc658",
                            "#ff7c7c",
                            "#a28dff",
                            "#ff8da1",
                            "#4ade80",
                            "#fb923c",
                            "#c084fc",
                            "#38bdf8",
                          ];
                          return (
                            <Line
                              key={metric.id}
                              type="monotone"
                              dataKey={`${metric.name} (${metric.service})`}
                              stroke={colors[index % colors.length]}
                              strokeWidth={2}
                              dot={false}
                              name={`${metric.name} (${metric.service})`}
                            />
                          );
                        })}
                      </LineChart>
                    </ResponsiveContainer>
                  )}
                </CardContent>
              </Card>
            </div>
          </div>
        </div>
      </div>
    </ToolSidebarProvider>
  );
}