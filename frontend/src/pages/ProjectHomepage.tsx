import { useLocation } from 'react-router';
import { useState, useMemo, useEffect } from 'react';

import {
    ToolSidebar,
    ToolSidebarProvider,
    ToolSidebarContent,
    ToolSidebarTrigger,
    ToolSidebarGroup,
    ToolSidebarGroupLabel,
    ToolSidebarGroupContent,
    ToolSidebarMenu,
    ToolSidebarMenuItem,
    ToolSidebarMenuButton,
} from '@/components/tool-sidebar'
import { Input } from '@/components/ui/input'
import { ScrollArea } from '@/components/ui/scroll-area'
import { type ProjectState, useProjectStore } from '@/stores/projectStore'
import { NavLink } from 'react-router';
import {
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
  CardContent,
} from "@/components/ui/card"
import {
  Table,
  TableBody,
  TableCell,
  TableRow,
} from "@/components/ui/table"
import { Server, Database, CheckCircle, XCircle, AlertCircle, ArrowLeft, FileText, Compass } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Binary, type CollectorConfig } from '@/models/models';
import { EnvVariablesEditor } from '@/components/ui/env-variables-editor';
import { Pill } from '@/components/ui/pill';
import { PageHeader } from '@/components/page-header';
import type { StatusTone } from '@/lib/status';

function getCollectorStatusTone(status: CollectorConfig["status"] | undefined): StatusTone {
  switch (status) {
    case "running":
      return "emerald";
    case "crashed":
      return "orange";
    case "stopped":
    default:
      return "red";
  }
}

function CollectorStatusPill({ status }: { status: CollectorConfig["status"] | undefined }) {
  if (!status) {
    return <span className="text-muted-foreground">Unknown</span>;
  }

  const Icon = status === "running" ? CheckCircle : status === "crashed" ? AlertCircle : XCircle;
  const label = status.charAt(0).toUpperCase() + status.slice(1);

  return (
    <Pill tone={getCollectorStatusTone(status)}>
      <Icon className="h-3.5 w-3.5" />
      {label}
    </Pill>
  );
}


export default function ProjectHomepage() {
    const location = useLocation();
    const store = useProjectStore();
    const [serviceSearchQuery, setServiceSearchQuery] = useState("");
    const [selectedService, setSelectedService] = useState<string | null>(null);

    const binaries: Binary[] = useMemo(() => {
      const result: Binary[] = [];
      if (store.project.binaries) {
        // Handle both Map and plain object (after JSON serialization from persist)

        if (store.project.binaries instanceof Map) {
          for (const [name, binary] of store.project.binaries.entries()) {
            // Ensure the binary has a name property set from the Map key
            result.push(new Binary({ ...binary, name: name }));
          }
        }
        else if (typeof store.project.binaries === "object") {
            for (const [name, binary] of Object.entries(store.project.binaries)) {
              result.push(new Binary({ ...binary as object, name: name }));
            }
        }
      }

      // Add collector as a service if it exists and isn't already in binaries
      const collectorConfig = store.project.collectorConfig;
      if (collectorConfig && collectorConfig.arguments) {
        const collectorName = "collector";
        const collectorExists = result.some(b => b.name === collectorName);
        if (!collectorExists) {
          result.push(new Binary({
            name: collectorName,
            commandLine: collectorConfig.arguments.join(" "),
            binaryPath: collectorConfig.location,
            environment: collectorConfig.env,
            startTime: store.project.startedAt,
          }));
        }
      }

      return result;
    }, [store.project.binaries, store.project.collectorConfig, store.project.startedAt]);

    const filteredBinaries = useMemo(() => {
      if (!serviceSearchQuery) return binaries;
      const query = serviceSearchQuery.toLowerCase();
      return binaries.filter(b => b.name && b.name.toLowerCase().includes(query));
    }, [binaries, serviceSearchQuery]);

    return (
        <ToolSidebarProvider>
        <div className="flex flex-col w-full h-screen">
            <PageHeader title="Project Configuration" leading={<ToolSidebarTrigger />} />
            <div className="flex flex-row flex-1 overflow-hidden">
            <ToolSidebar className="relative">
                <ToolSidebarContent>
                    <ToolSidebarGroup>
                        <ToolSidebarGroupLabel>
                          <div className="flex items-center gap-2">
                            <Compass className="h-3.5 w-3.5" />
                            Navigation
                          </div>
                        </ToolSidebarGroupLabel>
                        <ToolSidebarGroupContent>
                            <div className="flex flex-col pl-2 py-2">
                                <div className="flex flex-row flex-1 mt-2 gap-2">
                                  <ToolSidebarMenu>
                                    <ToolSidebarMenuItem>
                                      <ToolSidebarMenuButton asChild>
                                       <NavLink to="/project" > Overview </NavLink>
                                      </ToolSidebarMenuButton>
                                      <ToolSidebarMenuButton asChild>
                                        <NavLink to="/project/collector"> Collector </NavLink>
                                      </ToolSidebarMenuButton>
                                    </ToolSidebarMenuItem>
                                  </ToolSidebarMenu>
                                </div>
                            </div>
                            </ToolSidebarGroupContent>
                        </ToolSidebarGroup>
                    <ToolSidebarGroup>
                        <ToolSidebarGroupLabel>
                          <div className="flex items-center gap-2">
                            <Server className="h-3.5 w-3.5" />
                            Services ({binaries.length})
                          </div>
                        </ToolSidebarGroupLabel>
                        <ToolSidebarGroupContent>
                            <div className="flex flex-col pl-2 py-2">
                                <div className="gap-2">
                                    <Input
                                      placeholder="Search services..."
                                      value={serviceSearchQuery}
                                      onChange={(e) => setServiceSearchQuery(e.target.value)}
                                    />
                                </div>
                                <div className="flex flex-row flex-1 mt-2">
                                    <ScrollArea className="w-full max-h-[400pt]">
                                    <div className="flex flex-col gap-1 pr-2">
                                        {filteredBinaries.length === 0 ? (
                                          <p className="text-sm text-muted-foreground px-2">No services found</p>
                                        ) : (
                                          filteredBinaries.map((binary) => (
                                            <button
                                              key={binary.name}
                                              onClick={() => {
                                                setSelectedService(binary.name);
                                              }}
                                              className={`w-full text-left text-sm px-2 py-1.5 rounded-md hover:bg-accent hover:text-accent-foreground transition-colors ${
                                                selectedService === binary.name ? 'bg-accent text-accent-foreground' : ''
                                              }`}
                                            >
                                              {binary.name}
                                            </button>
                                          ))
                                        )}
                                    </div>
                                    </ScrollArea>
                                </div>
                            </div>
                            </ToolSidebarGroupContent>
                        </ToolSidebarGroup>
                    </ToolSidebarContent>
                </ToolSidebar>
                <div className="flex-1 overflow-hidden">
                  <ScrollArea className="h-full">
                  <div className="flex flex-col gap-4 p-4">
                      { selectedService ? (
                          <ServiceDetails
                            service={selectedService}
                            binaries={binaries}
                            onBack={() => setSelectedService(null)}
                          />
                      ) : location.pathname === "/project" ? (
                          <ProjectInformation project={store} binaries={binaries} />
                      ) : location.pathname === "/project/collector" ? (
                          <CollectorInformation project={store} />
                      ) : (
                          <div></div>
                      )}
                    </div>
                  </ScrollArea>
                </div>
                </div>
        </div>
        </ToolSidebarProvider>
    )
}

function ServiceDetails({ service, binaries, onBack }: { service: string; binaries: Binary[]; onBack: () => void }) {
  const binary = binaries.find(b => b.name === service);

  // Convert environment variables to Map for the editor
  const initialEnvMap = useMemo(() => {
    if (!binary) {
      return new Map<string, string>();
    }
    return binary.environment;
  }, [binary]);

  const [envVariables, setEnvVariables] = useState<Map<string, string>>(initialEnvMap);

  // Update local state when binary changes
  useEffect(() => { setEnvVariables(initialEnvMap); }, [initialEnvMap]);

  const handleEnvChange = (newEnv: Map<string, string>) => {
    setEnvVariables(newEnv);
    // Frontend-only: changes are stored in local state
    console.log(`Environment variables updated for ${service}:`, Object.fromEntries(newEnv));
  };

  if (!binary) {
    return (
      <Card>
        <CardContent className="py-8">
          <p className="text-center text-muted-foreground">Service not found.</p>
        </CardContent>
      </Card>
    );
  }

  return (
    <>
      <div className="flex items-center gap-2 mb-4">
        <Button
          variant="ghost"
          size="sm"
          onClick={onBack}
          className="gap-2"
        >
          <ArrowLeft className="h-4 w-4" />
          Back to Overview
        </Button>
      </div>
      <Card>
        <CardHeader>
          <div className="flex items-center gap-2">
            <Server className="h-5 w-5" />
            <CardTitle>{binary.name}</CardTitle>
          </div>
          <CardDescription>
            Started: {binary.startTime ? new Date(binary.startTime).toLocaleString() : "Unknown"}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className="space-y-4">
            {/* Binary Path */}
            {binary.binaryPath && (
              <div>
                <h3 className="text-sm font-semibold text-muted-foreground mb-2">Binary Path</h3>
                <div className="bg-muted/50 p-3 rounded-md">
                  <code className="font-mono text-sm break-all">{binary.binaryPath}</code>
                </div>
              </div>
            )}

            {/* Command Line */}
            <div>
              <h3 className="text-sm font-semibold text-muted-foreground mb-2">Command Line</h3>
              <div className="bg-muted/50 p-3 rounded-md">
                <code className="font-mono text-sm break-all">{binary.commandLine}</code>
              </div>
            </div>

            {/* Environment Variables */}
            <div>
              <h3 className="text-sm font-semibold text-muted-foreground mb-2">
                Environment Variables
                {envVariables.size > 0 && (
                  <span className="ml-1 text-xs font-normal">({envVariables.size})</span>
                )}
              </h3>
              <EnvVariablesEditor
                variables={envVariables}
                onChange={handleEnvChange}
              />
            </div>
          </div>
        </CardContent>
      </Card>
    </>
  );
}

function CollectorInformation({ project }: { project: ProjectState }) {
  const collectorConfig = project.project.collectorConfig;

  const handleEnvChange = (newEnv: Map<string, string>) => {
    // TODO: Implement API call to update environment variables
    console.log("Environment variables updated:", newEnv);
  };

  return (
    <>
      {/* Collector Configuration */}
      <Card>
        <CardHeader>
          <div className="flex items-center gap-2">
            <Database className="h-5 w-5" />
            <CardTitle>Collector Configuration</CardTitle>
          </div>
          <CardDescription>Configuration details for the data collector</CardDescription>
        </CardHeader>
        <CardContent>
          <div className="space-y-4">
            {/* Status */}
            {collectorConfig?.status && (
              <div>
                <h3 className="text-sm font-semibold text-muted-foreground mb-2">Status</h3>
                <CollectorStatusPill status={collectorConfig.status} />
              </div>
            )}

            {/* Location (Binary Path) */}
            {collectorConfig?.location && (
              <div>
                <h3 className="text-sm font-semibold text-muted-foreground mb-2">Binary Location</h3>
                <div className="bg-muted/50 p-3 rounded-md">
                  <code className="font-mono text-sm break-all">{collectorConfig.location}</code>
                </div>
              </div>
            )}

            {/* Arguments */}
            {collectorConfig?.arguments && collectorConfig.arguments.length > 0 && (
              <div>
                <h3 className="text-sm font-semibold text-muted-foreground mb-2">Arguments</h3>
                <div className="bg-muted/50 p-3 rounded-md">
                  <code className="font-mono text-sm break-all">{collectorConfig.arguments.join(" ")}</code>
                </div>
              </div>
            )}

            {/* Log File */}
            {collectorConfig?.logFile && (
              <div>
                <h3 className="text-sm font-semibold text-muted-foreground mb-2">
                  <div className="flex items-center gap-2">
                    <FileText className="h-4 w-4" />
                    Log File
                  </div>
                </h3>
                <div className="bg-muted/50 p-3 rounded-md">
                  <code className="font-mono text-sm break-all">{collectorConfig.logFile}</code>
                </div>
              </div>
            )}

            {/* Environment Variables */}
            <div>
              {(() => {
                const envMap: Map<string, string> | null = collectorConfig?.env instanceof Map
                  ? collectorConfig.env
                  : collectorConfig?.env && typeof collectorConfig.env === "object"
                    ? new Map(Object.entries(collectorConfig.env).map(([k, v]) => [k, String(v)]))
                    : null;

                return (
                  <>
                    <h3 className="text-sm font-semibold text-muted-foreground mb-2">
                      Environment Variables
                      {envMap && envMap.size > 0 && (
                        <span className="ml-1 text-xs font-normal">({envMap.size})</span>
                      )}
                    </h3>
                    {envMap ? (
                      <EnvVariablesEditor
                        variables={envMap}
                        onChange={handleEnvChange}
                      />
                    ) : (
                      <p className="text-sm text-muted-foreground">No environment variables configured.</p>
                    )}
                  </>
                );
              })()}
            </div>

            {!collectorConfig && (
              <p className="text-sm text-muted-foreground">No collector configuration available.</p>
            )}
          </div>
        </CardContent>
      </Card>
    </>
  );
}

function ServiceCard({ binary }: { binary: Binary }) {
  // Convert environment variables to Map for the editor
  const initialEnvMap = useMemo(() => {
    if (binary.environment instanceof Map) {
      return new Map(binary.environment);
    }
    if (binary.environment && typeof binary.environment === "object") {
      return new Map(Object.entries(binary.environment).map(([k, v]) => [k, String(v)]));
    }
    return new Map<string, string>();
  }, [binary.environment]);

  const [envVariables, setEnvVariables] = useState<Map<string, string>>(initialEnvMap);

  // Update local state when binary changes
  useEffect(() => {
    setEnvVariables(initialEnvMap);
  }, [initialEnvMap]);

  const handleEnvChange = (newEnv: Map<string, string>) => {
    setEnvVariables(newEnv);
    // Frontend-only: changes are stored in local state
    console.log(`Environment variables updated for ${binary.name}:`, Object.fromEntries(newEnv));
  };

  return (
    <Card id={`service-${binary.name}`}>
      <CardHeader>
        <CardTitle>{binary.name}</CardTitle>
        <CardDescription>
          Started: {binary.startTime ? new Date(binary.startTime).toLocaleString() : "Unknown"}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <div className="space-y-4">
          {/* Binary Path */}
          {binary.binaryPath && (
            <div>
              <h3 className="text-sm font-semibold text-muted-foreground mb-2">Binary Path</h3>
              <div className="bg-muted/50 p-3 rounded-md">
                <code className="font-mono text-sm break-all">{binary.binaryPath}</code>
              </div>
            </div>
          )}

          {/* Command Line */}
          <div>
            <h3 className="text-sm font-semibold text-muted-foreground mb-2">Command Line</h3>
            <div className="bg-muted/50 p-3 rounded-md">
              <code className="font-mono text-sm break-all">{binary.commandLine}</code>
            </div>
          </div>

          {/* Environment Variables */}
          <div>
            <h3 className="text-sm font-semibold text-muted-foreground mb-2">
              Environment Variables
              {envVariables.size > 0 && (
                <span className="ml-1 text-xs font-normal">({envVariables.size})</span>
              )}
            </h3>
            <EnvVariablesEditor
              variables={envVariables}
              onChange={handleEnvChange}
            />
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

function ProjectInformation({ project, binaries }: { project: ProjectState; binaries: Binary[] }) {
  const startedAt = project.project.startedAt
    ? new Date(project.project.startedAt).toLocaleString()
    : "Unknown";

  const collectorConfig = project.project.collectorConfig;

  // Project-scoped environment variables. Handle both Map and plain object
  // (the latter after JSON deserialization), mirroring the collector section.
  const initialProjectEnv = useMemo(() => {
    const env = project.project.environment;
    if (env instanceof Map) {
      return new Map(env);
    }
    if (env && typeof env === "object") {
      return new Map(Object.entries(env).map(([k, v]) => [k, String(v)]));
    }
    return new Map<string, string>();
  }, [project.project.environment]);

  const [projectEnv, setProjectEnv] = useState<Map<string, string>>(initialProjectEnv);

  useEffect(() => {
    setProjectEnv(initialProjectEnv);
  }, [initialProjectEnv]);

  const handleProjectEnvChange = (newEnv: Map<string, string>) => {
    setProjectEnv(newEnv);
    // Frontend-only: changes are stored in local state
    console.log("Project environment variables updated:", Object.fromEntries(newEnv));
  };

  return (
    <>
      {/* Project Overview */}
      <Card>
        <CardHeader>
          <CardTitle>Project Overview</CardTitle>
          <CardDescription>General information about the current project</CardDescription>
        </CardHeader>
        <CardContent>
          <Table>
            <TableBody>
              <TableRow>
                <TableCell className="w-[200px] font-medium">Started At</TableCell>
                <TableCell>{startedAt}</TableCell>
              </TableRow>
              <TableRow>
                <TableCell className="font-medium">Total Services</TableCell>
                <TableCell>{binaries.length}</TableCell>
              </TableRow>
              <TableRow>
                <TableCell className="font-medium">Collector Status</TableCell>
                <TableCell>
                  <CollectorStatusPill status={collectorConfig?.status} />
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      {/* Project Environment Variables */}
      <Card>
        <CardHeader>
          <CardTitle>
            Environment Variables
            {projectEnv.size > 0 && (
              <span className="ml-1 text-sm font-normal text-muted-foreground">({projectEnv.size})</span>
            )}
          </CardTitle>
          <CardDescription>Variables applied to every service at the project scope</CardDescription>
        </CardHeader>
        <CardContent>
          <EnvVariablesEditor variables={projectEnv} onChange={handleProjectEnvChange} />
        </CardContent>
      </Card>

      {/* Services Configuration */}
      <div className="space-y-4">
        <div className="flex items-center gap-2">
          <Server className="h-5 w-5" />
          <h2 className="text-xl font-semibold">Services Configuration</h2>
        </div>

        {binaries.length === 0 ? (
          <Card>
            <CardContent className="py-8">
              <p className="text-center text-muted-foreground">No services found.</p>
            </CardContent>
          </Card>
        ) : (
          binaries.map((binary) => (
            <ServiceCard key={binary.name} binary={binary} />
          ))
        )}
      </div>
    </>
  );
}
