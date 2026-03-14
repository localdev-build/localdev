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
import { useProjectStore } from "@/stores/projectStore";
import { Binary } from "@/models/models";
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
  const loadProject = useProjectStore((state) => state.load);
  const [binariesArray, setBinariesArray] = useState<Array<{ name: string; binary: Binary }>>([]);

  useEffect(() => {
    loadProject();
  }, [loadProject]);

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

  return (
    <div className="flex flex-col w-full min-h-screen bg-background">
      <div className="flex flex-col gap-6 p-8">
        {/* Header */}
        <div className="flex flex-col gap-2">
          <h1 className="text-4xl font-bold tracking-tight">Local Development Dashboard</h1>
          <p className="text-muted-foreground text-lg">
            Monitor and manage your local development environment
          </p>
        </div>

        {/* Project Status Overview */}
        <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
          <Card>
            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
              <CardTitle className="text-sm font-medium">Running Services</CardTitle>
              <Activity className="h-4 w-4 text-muted-foreground" />
            </CardHeader>
            <CardContent>
              <div className="text-2xl font-bold">{runningBinaries}</div>
              <p className="text-xs text-muted-foreground">
                {runningBinaries === 0 ? "No services running" : "Active services"}
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
              <CardTitle className="text-sm font-medium">Project Uptime</CardTitle>
              <Clock className="h-4 w-4 text-muted-foreground" />
            </CardHeader>
            <CardContent>
              <div className="text-2xl font-bold">{projectUptime}</div>
              <p className="text-xs text-muted-foreground">
                {project?.startedAt ? `Since ${new Date(project.startedAt).toLocaleTimeString()}` : "Not started"}
              </p>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
              <CardTitle className="text-sm font-medium">System Status</CardTitle>
              <ServerCog className="h-4 w-4 text-muted-foreground" />
            </CardHeader>
            <CardContent>
              <div className="text-2xl font-bold flex items-center gap-2">
                {runningBinaries > 0 ? (
                  <>
                    <CheckCircle2 className="h-6 w-6 text-green-500" />
                    Healthy
                  </>
                ) : (
                  <>
                    <XCircle className="h-6 w-6 text-muted-foreground" />
                    Idle
                  </>
                )}
              </div>
              <p className="text-xs text-muted-foreground">
                All services operational
              </p>
            </CardContent>
          </Card>
        </div>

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
            {binariesArray.length === 0 ? (
              <div className="flex flex-col items-center justify-center py-8 text-center">
                <PlayCircle className="h-12 w-12 text-muted-foreground mb-4" />
                <h3 className="text-lg font-semibold mb-2">No Services Running</h3>
                <p className="text-sm text-muted-foreground max-w-md">
                  Start your development services to see them listed here.
                  Services will appear automatically once they begin running.
                </p>
              </div>
            ) : (
              <div className="space-y-3">
                {binariesArray.map(({ name, binary }) => (
                  <div
                    key={name}
                    className="flex items-center justify-between p-4 border rounded-lg hover:bg-accent/50 transition-colors"
                  >
                    <div className="flex items-center gap-3">
                      <div className="h-2 w-2 rounded-full bg-green-500 animate-pulse" />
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