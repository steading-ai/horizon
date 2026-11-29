import { useQuery } from "@connectrpc/connect-query";
import { Link, Outlet, useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";

import { CreateDialog, type CreateKind } from "../components/CreateDialog";
import {
  ExpandIcon,
  ExplorationIcon,
  HistoryIcon,
  InquiryIcon,
  OverviewIcon,
  PanelIcon,
  PortfolioIcon,
  RoadmapIcon,
  SearchIcon,
} from "../components/icons";
import { HorizonService } from "../gen/horizon/v1/service_pb";
import { ResourceType } from "../gen/horizon/v1/resources_pb";
import { scopeOf, scopeParams, searchFor } from "../lib/scope";
import { RecordPanel } from "../views/RecordPanel";
import { AreaDrawer } from "./AreaDrawer";
import { DemoBanner, StaleBanner } from "./Banners";
import { announcerId } from "./announce";
import { LiveProvider } from "./live";
import { useKeptPlace } from "./place";
import { useAreas } from "./areas";
import { useShellSearch } from "./search";

const views = [
  { to: "/", label: "Overview", icon: OverviewIcon, create: "outcome" },
  { to: "/roadmap", label: "Roadmap", icon: RoadmapIcon, create: "outcome" },
  { to: "/exploration", label: "Exploration", icon: ExplorationIcon, create: "possibility" },
  { to: "/inquiries", label: "Inquiries", icon: InquiryIcon, create: "inquiry" },
  { to: "/portfolio", label: "Portfolio", icon: PortfolioIcon, create: "commitment" },
  { to: "/history", label: "History", icon: HistoryIcon, create: "outcome" },
  { to: "/search", label: "Search", icon: SearchIcon, create: "outcome" },
] as const satisfies readonly { to: string; label: string; icon: unknown; create: CreateKind }[];

/** remembered reads a layout preference this browser keeps. */
function remembered(key: string, fallback: boolean): boolean {
  try {
    const v = localStorage.getItem(key);
    return v === null ? fallback : v === "1";
  } catch {
    return fallback;
  }
}

function remember(key: string, value: boolean) {
  try {
    localStorage.setItem(key, value ? "1" : "0");
  } catch {
    // A browser that keeps nothing simply forgets the preference.
  }
}

export function Shell() {
  return (
    <LiveProvider>
      <ShellLayout />
    </LiveProvider>
  );
}

function ShellLayout() {
  const search = useShellSearch();
  const location = useLocation();
  const navigate = useNavigate();
  // On a narrow screen the drawer covers the canvas, so it starts closed
  // there and closes once a scope is chosen (docs/ux.md §7).
  const narrow = () => window.matchMedia("(max-width: 900px)").matches;
  const [drawerOpen, setDrawerOpen] = useState(() => !narrow() && remembered("horizon.drawer", true));
  const [railOpen, setRailOpen] = useState(() => remembered("horizon.rail", false));
  const [creating, setCreating] = useState<CreateKind | null>(null);
  const current = views.find((v) => (v.to === "/" ? location.pathname === "/" : location.pathname.startsWith(v.to))) ?? views[0];
  const canvas = useKeptPlace(search.record);

  // Focus follows the drawer's toggle, so the keyboard is never left on a
  // control that has gone.
  const showButton = useRef<HTMLButtonElement>(null);
  const focusNext = useRef<"show" | "tree" | null>(null);
  useEffect(() => {
    const next = focusNext.current;
    focusNext.current = null;
    if (next === "show") showButton.current?.focus();
    if (next === "tree") document.querySelector<HTMLElement>('[role="treeitem"][tabindex="0"]')?.focus();
  }, [drawerOpen]);
  const setDrawer = (open: boolean) => {
    focusNext.current = open ? "tree" : "show";
    setDrawerOpen(open);
    remember("horizon.drawer", open);
  };

  return (
    <div className="shell">
      <div className="shell-banners">
        <DemoBanner />
        <StaleBanner />
      </div>
      <nav className={railOpen ? "rail open" : "rail"} aria-label="Views">
        {views.map((v) => (
          <Link key={v.to} to={v.to} search={scopeParams(search)} className="rail-link" aria-label={v.label} title={v.label} activeOptions={{ exact: v.to === "/", includeSearch: false }}>
            <v.icon />
            {railOpen ? <span>{v.label}</span> : null}
          </Link>
        ))}
        <div className="rail-spacer" />
        <button
          type="button"
          className="rail-link icon-button"
          style={{ width: "100%" }}
          aria-expanded={railOpen}
          aria-label={railOpen ? "Hide view names" : "Show view names"}
          title={railOpen ? "Hide view names" : "Show view names"}
          onClick={() => {
            setRailOpen(!railOpen);
            remember("horizon.rail", !railOpen);
          }}
        >
          <PanelIcon />
          {railOpen ? <span>Hide names</span> : null}
        </button>
      </nav>
      {drawerOpen ? (
        <AreaDrawer
          onCollapse={() => {
            setDrawer(false);
          }}
          onSelect={() => {
            if (narrow()) {
              focusNext.current = "show";
              setDrawerOpen(false);
            }
          }}
        />
      ) : (
        <div />
      )}
      <main className="main">
        <header className="header">
          {!drawerOpen ? (
            <button ref={showButton} type="button" className="icon-button" onClick={() => { setDrawer(true); }} aria-label="Show the area drawer" title="Show the area drawer">
              <ExpandIcon />
            </button>
          ) : null}
          <ScopeHeading />
          <div className="header-spacer" />
          <form
            className="search-form"
            role="search"
            onSubmit={(e) => {
              e.preventDefault();
              const q = new FormData(e.currentTarget).get("q");
              void navigate({ to: "/search", search: (prev) => ({ ...prev, ...(typeof q === "string" && q.trim() ? { q: q.trim() } : {}) }) });
            }}
          >
            <label className="visually-hidden" htmlFor="header-search">
              Search
            </label>
            <input key={search.q ?? ""} id="header-search" name="q" className="input" type="search" placeholder="Search" defaultValue={search.q ?? ""} />
          </form>
          <button type="button" className="button primary" onClick={() => { setCreating(current.create); }}>
            New <span className="new-kind">{current.create}</span>
          </button>
        </header>
        <div className="canvas" ref={canvas}>
          <Outlet />
        </div>
      </main>
      {search.record ? <RecordPanel id={search.record} /> : <div />}
      {creating ? <CreateDialog initialKind={creating} onClose={() => { setCreating(null); }} /> : null}
      <div id={announcerId} role="status" aria-live="polite" className="visually-hidden" />
    </div>
  );
}

/**
 * ScopeHeading names the current scope in the header, so it stays plain
 * when the drawer is collapsed, with the descendants toggle for an area.
 */
function ScopeHeading() {
  const search = useShellSearch();
  const navigate = useNavigate();
  const scope = scopeOf(search);
  // The drawer has listed the areas already; only an area it does not hold,
  // such as an archived one, is read on its own.
  const areas = useAreas();
  const listed = scope.kind === "area" ? areas.entries?.find((e) => e.area?.id === scope.areaId)?.area : undefined;
  const area = useQuery(
    HorizonService.method.getResource,
    scope.kind === "area" ? { selector: { case: "ref", value: { type: ResourceType.AREA, id: scope.areaId } } } : undefined,
    { enabled: scope.kind === "area" && areas.complete && !listed },
  );
  const name =
    scope.kind === "global"
      ? "Global"
      : scope.kind === "unassigned"
        ? "Unassigned"
        : listed
          ? listed.name
          : area.data?.resource?.resource.case === "area"
            ? area.data.resource.resource.value.name
            : area.isError
              ? "An area that is not available"
              : "…";
  return (
    <div className="scope" aria-live="polite">
      <span className="visually-hidden">Scope:</span>
      <span className="scope-name" data-testid="scope-name">
        {name}
      </span>
      {scope.kind === "area" ? (
        <label className="toggle">
          <input
            type="checkbox"
            checked={scope.descendants}
            onChange={(e) => void navigate({ to: ".", search: (prev) => searchFor({ ...scope, descendants: e.target.checked }, prev) })}
          />
          with descendants
        </label>
      ) : null}
    </div>
  );
}
