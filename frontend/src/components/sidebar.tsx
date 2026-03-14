import { SidebarButton } from "./ui/sidebar-button"
import { Home, FileText, BarChart3, Settings } from "lucide-react"

export function MainSidebar() {
    return (
        <div className="flex flex-col h-full w-full">
            <div className="flex flex-col gap-2 p-2">
                <SidebarButton variant="ghost" size="lg" to="https://localdev-project.dev">
                    Localdev
                </SidebarButton>
            </div>

            <div className="flex flex-col gap-1 p-2">
                <SidebarButton variant="ghost" to="/">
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

                <SidebarButton variant="ghost" to="/project">
                    <Settings className="h-5 w-5" />
                    Project
                </SidebarButton>
            </div>
        </div>
    )
}