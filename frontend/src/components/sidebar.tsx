import { SidebarButton } from "./ui/sidebar-button"
import { Home, FileText, BarChart3, Settings, Workflow } from "lucide-react"
import logo from "@/assets/logo.png"

export function MainSidebar() {
    return (
        <div className="flex flex-col h-full w-full bg-sidebar text-sidebar-foreground border-r border-sidebar-border">
            <div className="flex flex-col gap-2 p-2">
                <a
                    href="https://localdev.build"
                    target="_blank"
                    rel="noreferrer noopener"
                    aria-label="Localdev website"
                    className="flex items-center justify-center rounded-md p-1 transition-colors hover:bg-sidebar-accent"
                >
                    <img src={logo} alt="Localdev" className="h-16 w-16" />
                </a>
            </div>

            <div className="flex flex-col gap-1 p-2">
                <SidebarButton variant="ghost" to="/" end>
                    <Home className="h-5 w-5" />
                    Home
                </SidebarButton>

                <SidebarButton variant="ghost" to="/logs">
                    <FileText className="h-5 w-5" />
                    Logs
                </SidebarButton>

                <SidebarButton variant="ghost" to="/metrics">
                    <BarChart3 className="h-5 w-5" />
                    Metrics
                </SidebarButton>

                <SidebarButton variant="ghost" to="/traces">
                    <Workflow className="h-5 w-5" />
                    Traces
                </SidebarButton>

                <SidebarButton variant="ghost" to="/project">
                    <Settings className="h-5 w-5" />
                    Project
                </SidebarButton>
            </div>
        </div>
    )
}