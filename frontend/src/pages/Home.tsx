import { useEffect, useState } from "react";
import { useNavigate } from "react-router";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { PageHeader } from "@/components/page-header";
import { EmptyState } from "@/components/ui/empty-state";
import { useProjectStore } from "@/stores/projectStore";
import { Binary } from "@/models/models";
import { STATUS_TONES } from "@/lib/status";
import {
  Activity,
  PlayCircle,
  FileText,
  BarChart3,
  ServerCog,
  CheckCircle2,
  XCircle,
  Clock
} from "lucide-react";

export default function HomePage() {
  const navigate = useNavigate();
  const project = useProjectStore((state) => state.project);
  const loading = useProjectStore((state) => state.loading);
  const [binariesArray, setBinariesArray] = useState<Array<{ name: string; binary: Binary }>>([]);

  useEffect(() => {
    if (project?.binaries) {
      const binaries: Array<{ name: string; binary: Binary }> = [];
      for (const [name, binary] of Object.entries(project.binaries)) {
        binaries.push({ name, binary: binary as Binary });
      }
      setBinariesArray(binaries);
    }
  }, [project]);

  const runningBinaries = binariesArray.length;
  const projectUptime = project?.startedAt
    ? formatUptime(new Date().getTime() - new Date(project.startedAt).getTime())
    : "N/A";

  const showSkeleton = loading && binariesArray.length === 0;

  return (
    <div className="flex flex-col w-full h-screen">
      <PageHeader title="Dashboard" />
      <div className="flex-1 overflow-auto">
      <div className="flex flex-col gap-6 p-6">
        {/* Project Status Overview */}
        {showSkeleton ? (
          <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
            {[0, 1, 2].map((i) => (
              <Card key={i}>
                <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
                  <Skeleton className="h-4 w-28" />
                  <Skeleton className="h-9 w-9 rounded-lg" />
                </CardHeader>
                <CardContent>
                  <Skeleton className="h-9 w-16 mb-2" />
                  <Skeleton className="h-3 w-24" />
                </CardContent>
              </Card>
            ))}
          </div>
        ) : (
        <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
          <Card>
            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
              <CardTitle className="text-sm font-medium text-muted-foreground">Running Services</CardTitle>
              <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-primary/10">
                <Activity className="h-4 w-4 text-primary" />
              </div>
            </CardHeader>
            <CardContent>
              <div className="text-3xl font-bold tracking-tight">{runningBinaries}</div>
              <p className="text-xs text-muted-foreground mt-1">
                {runningBinaries === 0 ? "No services running" : "Active services"}
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
              <CardTitle className="text-sm font-medium text-muted-foreground">Project Uptime</CardTitle>
              <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-primary/10">
                <Clock className="h-4 w-4 text-primary" />
              </div>
            </CardHeader>
            <CardContent>
              <div className="text-3xl font-bold tracking-tight">{projectUptime}</div>
              <p className="text-xs text-muted-foreground mt-1">
                {project?.startedAt ? `Since ${new Date(project.startedAt).toLocaleTimeString()}` : "Not started"}
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
              <CardTitle className="text-sm font-medium text-muted-foreground">System Status</CardTitle>
              <div
                className={`flex h-9 w-9 items-center justify-center rounded-lg ${
                  runningBinaries > 0 ? STATUS_TONES.emerald.pill : "bg-muted text-muted-foreground"
                }`}
              >
                <ServerCog className="h-4 w-4" />
              </div>
            </CardHeader>
            <CardContent>
              <div className="text-3xl font-bold tracking-tight flex items-center gap-2">
                {runningBinaries > 0 ? (
                  <>
                    <CheckCircle2 className={`h-6 w-6 ${STATUS_TONES.emerald.text}`} />
                    Healthy
                  </>
                ) : (
                  <>
                    <XCircle className="h-6 w-6 text-muted-foreground" />
                    Idle
                  </>
                )}
              </div>
              <p className="text-xs text-muted-foreground mt-1">
                {runningBinaries > 0 ? "All services operational" : "Waiting for services"}
              </p>
            </CardContent>
          </Card>
        </div>
        )}

        {/* Quick Actions */}
        <Card>
          <CardHeader>
            <CardTitle>Quick Actions</CardTitle>
            <CardDescription>
              Navigate to different sections or manage your services
            </CardDescription>
          </CardHeader>
          <CardContent>
            <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-4">
              <Button
                variant="outline"
                className="h-auto flex-col items-start gap-2 p-4"
                onClick={() => navigate("/logs")}
              >
                <FileText className="h-5 w-5" />
                <div className="flex flex-col items-start gap-1">
                  <span className="font-semibold">View Logs</span>
                  <span className="text-xs text-muted-foreground">
                    Browse application logs
                  </span>
                </div>
              </Button>

              <Button
                variant="outline"
                className="h-auto flex-col items-start gap-2 p-4"
                onClick={() => navigate("/metrics")}
              >
                <BarChart3 className="h-5 w-5" />
                <div className="flex flex-col items-start gap-1">
                  <span className="font-semibold">Metrics</span>
                  <span className="text-xs text-muted-foreground">
                    View performance metrics
                  </span>
                </div>
              </Button>

              <Button
                variant="outline"
                className="h-auto flex-col items-start gap-2 p-4"
                onClick={() => navigate("/traces")}
              >
                <Activity className="h-5 w-5" />
                <div className="flex flex-col items-start gap-1">
                  <span className="font-semibold">Traces</span>
                  <span className="text-xs text-muted-foreground">
                    Analyze request traces
                  </span>
                </div>
              </Button>

              <Button
                variant="outline"
                className="h-auto flex-col items-start gap-2 p-4"
                onClick={() => navigate("/project")}
              >
                <ServerCog className="h-5 w-5" />
                <div className="flex flex-col items-start gap-1">
                  <span className="font-semibold">Project Settings</span>
                  <span className="text-xs text-muted-foreground">
                    Configure your project
                  </span>
                </div>
              </Button>
            </div>
          </CardContent>
        </Card>

        {/* Binary Status */}
        <Card>
          <CardHeader>
            <CardTitle>Binary Status</CardTitle>
            <CardDescription>
              Overview of all running binaries and services
            </CardDescription>
          </CardHeader>
          <CardContent>
            {showSkeleton ? (
              <div className="space-y-3">
                {[0, 1, 2].map((i) => (
                  <div key={i} className="flex items-center justify-between p-4 border rounded-lg">
                    <div className="flex items-center gap-3">
                      <Skeleton className="h-2 w-2 rounded-full" />
                      <div className="flex flex-col gap-1.5">
                        <Skeleton className="h-4 w-32" />
                        <Skeleton className="h-3 w-48" />
                      </div>
                    </div>
                    <Skeleton className="h-4 w-24" />
                  </div>
                ))}
              </div>
            ) : binariesArray.length === 0 ? (
              <EmptyState
                icon={PlayCircle}
                title="No Services Running"
                description="Start your development services to see them listed here. Services will appear automatically once they begin running."
              />
            ) : (
              <div className="space-y-3">
                {binariesArray.map(({ name, binary }) => (
                  <div
                    key={name}
                    className="flex items-center justify-between p-4 border rounded-lg hover:bg-accent/50 transition-colors"
                  >
                    <div className="flex items-center gap-3">
                      <div className={`h-2 w-2 rounded-full ${STATUS_TONES.emerald.dot} animate-pulse`} />
                      <div className="flex flex-col gap-1">
                        <span className="font-medium">{name}</span>
                        <span className="text-xs font-mono text-muted-foreground">
                          {binary.commandLine}
                        </span>
                      </div>
                    </div>
                    <div className="flex items-center gap-2 text-sm text-muted-foreground">
                      <Clock className="h-4 w-4" />
                      <span>
                        Started {binary.startTime
                          ? formatUptime(new Date().getTime() - new Date(binary.startTime).getTime())
                          : "recently"
                        } ago
                      </span>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      </div>
      </div>
    </div>
  );
}

function formatUptime(ms: number): string {
  const seconds = Math.floor(ms / 1000);
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);

  if (days > 0) return `${days}d ${hours % 24}h`;
  if (hours > 0) return `${hours}h ${minutes % 60}m`;
  if (minutes > 0) return `${minutes}m`;
  return `${seconds}s`;
}