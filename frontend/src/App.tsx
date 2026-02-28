import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useState,
  type CSSProperties,
} from "react";
import {
  Braces,
  Database,
  Layers3,
  LayoutDashboard,
  Network,
  TerminalSquare,
  ArrowUpRight,
} from "lucide-react";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
  useSidebar,
} from "@/components/ui/sidebar";
import { TooltipProvider } from "@/components/ui/tooltip";
import { Separator } from "@/components/ui/separator";
import { Toaster } from "@/components/ui/sonner";
import { ConfirmProvider } from "@/components/workbench";
import { api, size, type Statistics } from "@/lib/api";
import { Explorer } from "@/features/explorer";
const Overview = lazy(() =>
  import("@/features/overview").then((m) => ({ default: m.Overview })),
);
const Storage = lazy(() =>
  import("@/features/storage").then((m) => ({ default: m.Storage })),
);
import { Console } from "@/features/console";
const Architecture = lazy(() =>
  import("@/features/architecture").then((m) => ({ default: m.Architecture })),
);

const navigation = [
  { id: "overview", label: "Overview", icon: LayoutDashboard },
  { id: "explorer", label: "Key Explorer", icon: Braces },
  { id: "storage", label: "Storage Inspector", icon: Layers3 },
  { id: "console", label: "Developer Console", icon: TerminalSquare },
  { id: "architecture", label: "Architecture", icon: Network },
];
function useHash() {
  const [hash, setHash] = useState(location.hash);
  useEffect(() => {
    const update = () => setHash(location.hash);
    window.addEventListener("hashchange", update);
    return () => window.removeEventListener("hashchange", update);
  }, []);
  return hash;
}
function Navigation({ view }: { view: string }) {
  const { setOpenMobile, isMobile } = useSidebar();
  return (
    <SidebarMenu>
      {navigation.map((item) => (
        <SidebarMenuItem key={item.id}>
          <SidebarMenuButton
            asChild
            isActive={view === item.id}
            tooltip={item.label}
          >
            <a
              href={`#${item.id}`}
              aria-current={view === item.id ? "page" : undefined}
              onClick={() => {
                if (isMobile) setOpenMobile(false);
              }}
            >
              <item.icon />
              <span>{item.label}</span>
            </a>
          </SidebarMenuButton>
        </SidebarMenuItem>
      ))}
    </SidebarMenu>
  );
}
export default function App() {
  const hash = useHash(),
    [route, query] = hash.slice(1).split("?"),
    view = navigation.some((n) => n.id === route) ? route : "explorer";
  const [stats, setStats] = useState<Statistics | null>(null),
    [connection, setConnection] = useState("connecting");
  const refreshStats = useCallback(async () => {
    const value = await api<Statistics>("stats");
    setStats(value);
    return value;
  }, []);
  useEffect(() => {
    const listener = (event: Event) =>
      setConnection((event as CustomEvent<string>).detail);
    window.addEventListener("studio:connection", listener);
    return () => window.removeEventListener("studio:connection", listener);
  }, []);
  useEffect(() => {
    void refreshStats().catch(() => {});
    document.title = `${navigation.find((n) => n.id === view)?.label} · EmberKV Studio`;
  }, [view, refreshStats]);
  return (
    <TooltipProvider delayDuration={250}>
      <ConfirmProvider>
        <SidebarProvider
          style={{ "--sidebar-width": "12.5rem" } as CSSProperties}
        >
          <a className="skip-link" href="#workspace">
            Skip to workspace
          </a>
          <Sidebar collapsible="icon">
            <SidebarHeader className="px-3 py-5">
              <a
                className="brand"
                href="#explorer"
                aria-label="EmberKV Studio home"
              >
                <span className="brand-symbol">
                  <Database className="size-4" />
                </span>
                <span className="group-data-[collapsible=icon]:hidden">
                  EmberKV<span className="brand-edition">STUDIO</span>
                </span>
              </a>
            </SidebarHeader>
            <SidebarContent>
              <SidebarGroup>
                <SidebarGroupLabel>Workspace</SidebarGroupLabel>
                <Navigation view={view} />
              </SidebarGroup>
            </SidebarContent>
            <SidebarFooter className="p-3">
              <div className="instance-label group-data-[collapsible=icon]:hidden">
                <span
                  className={`connection-dot ${connection === "connected" ? "online" : "offline"}`}
                />
                <span>
                  {connection === "connected"
                    ? "Local instance"
                    : connection === "connecting"
                      ? "Connecting…"
                      : "Connection unavailable"}
                </span>
                <span className="ml-auto text-muted-foreground">
                  <ArrowUpRight className="size-3" />
                </span>
              </div>
              <div className="sidebar-meta group-data-[collapsible=icon]:hidden">
                <span>Embedded Go engine</span>
                <span>Format v2</span>
              </div>
            </SidebarFooter>
            <SidebarRail />
          </Sidebar>
          <SidebarInset className="min-w-0">
            <header className="app-header">
              <SidebarTrigger />
              <Separator orientation="vertical" className="mx-1 h-4!" />
              <span className="hidden text-muted-foreground sm:inline">
                Database
              </span>
              <span className="hidden text-muted-foreground/50 sm:inline">
                /
              </span>
              <h1>{navigation.find((n) => n.id === view)?.label}</h1>
              <div className="ml-auto flex items-center gap-3">
                <span className="host-label">{location.host}</span>
                <span className="header-status">
                  <span
                    className={`connection-dot ${connection === "connected" ? "online" : "offline"}`}
                  />
                  {connection === "connected"
                    ? "Connected"
                    : connection === "connecting"
                      ? "Connecting"
                      : "Unavailable"}
                </span>
              </div>
            </header>
            <main id="workspace" tabIndex={-1} className="workspace-main">
              <div hidden={view !== "explorer"} className="persistent-page">
                <Explorer
                  active={view === "explorer"}
                  initialPrefix={new URLSearchParams(query).get("prefix")}
                  refreshStats={refreshStats}
                />
              </div>
              <div hidden={view !== "console"} className="persistent-page">
                <Console
                  active={view === "console"}
                  refreshStats={refreshStats}
                />
              </div>
              <Suspense
                fallback={
                  <div className="p-6 text-muted-foreground" role="status">
                    Loading section…
                  </div>
                }
              >
                {view === "overview" && (
                  <Overview stats={stats} refreshStats={refreshStats} />
                )}
                {view === "storage" && (
                  <Storage stats={stats} refreshStats={refreshStats} />
                )}
                {view === "architecture" && <Architecture />}
              </Suspense>
            </main>
            <footer className="app-footer">
              <span>
                <span className="connection-dot" />
                LOCAL WORKSPACE
              </span>
              <span>
                {stats
                  ? `${stats.live_keys.toLocaleString()} live keys · ${size(stats.log_bytes)} on disk`
                  : "Statistics unavailable"}
              </span>
              <span className="ml-auto hidden sm:inline">
                All operations use the same database
              </span>
            </footer>
          </SidebarInset>
        </SidebarProvider>
        <Toaster position="bottom-right" closeButton />
      </ConfirmProvider>
    </TooltipProvider>
  );
}
