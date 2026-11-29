import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, createRoute, createRouter } from "@tanstack/react-router";

import { parseSearch, type ShellSearch } from "./lib/scope";
import { queryOf } from "./shell/search";
import { Shell } from "./shell/Shell";
import { Activity, activitySearchOf, type ActivitySearch } from "./views/Activity";
import { Areas } from "./views/Areas";
import { Exploration } from "./views/Exploration";
import { Inquiries } from "./views/Inquiries";
import { Compare, compareSearchOf, type CompareSearch } from "./views/Compare";
import { Overview } from "./views/Overview";
import { Portfolio, portfolioSearchOf, type PortfolioSearch } from "./views/Portfolio";
import { RecordPage } from "./views/RecordPage";
import { Roadmap } from "./views/Roadmap";
import { ReturnContext, sinceOf, type ContextViewSearch } from "./views/ReturnContext";
import { History, historySearchOf, type HistorySearch } from "./views/History";
import { SearchView, searchFiltersOf, type SearchViewSearch } from "./views/SearchView";

// Every view carries the scope in its URL, and moving between views keeps
// it (docs/ux.md §2): the rail's links carry it explicitly, since a
// retaining middleware would also put back a scope being cleared. The record open in the detail panel is a parameter
// too, so a link to it lands with it open.

const rootRoute = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  validateSearch: (raw: Record<string, unknown>): ShellSearch => parseSearch(raw),
  component: Shell,
});

const overview = createRoute({ getParentRoute: () => rootRoute, path: "/", component: Overview });

const roadmap = createRoute({ getParentRoute: () => rootRoute, path: "/roadmap", component: Roadmap });

const exploration = createRoute({ getParentRoute: () => rootRoute, path: "/exploration", component: Exploration });

const activity = createRoute({
  getParentRoute: () => rootRoute,
  path: "/exploration/activity",
  validateSearch: (raw: Record<string, unknown>): ActivitySearch => activitySearchOf(raw),
  component: Activity,
});

const inquiries = createRoute({ getParentRoute: () => rootRoute, path: "/inquiries", component: Inquiries });

const portfolio = createRoute({
  getParentRoute: () => rootRoute,
  path: "/portfolio",
  validateSearch: (raw: Record<string, unknown>): PortfolioSearch => portfolioSearchOf(raw),
  component: Portfolio,
});

const history = createRoute({
  getParentRoute: () => rootRoute,
  path: "/history",
  validateSearch: (raw: Record<string, unknown>): HistorySearch => historySearchOf(raw),
  component: History,
});

const search = createRoute({
  getParentRoute: () => rootRoute,
  path: "/search",
  validateSearch: (raw: Record<string, unknown>): SearchViewSearch => {
    const q = queryOf(raw);
    return { ...(q ? { q } : {}), ...searchFiltersOf(raw) };
  },
  component: SearchView,
});

const context = createRoute({
  getParentRoute: () => rootRoute,
  path: "/context",
  validateSearch: (raw: Record<string, unknown>): ContextViewSearch => {
    const since = sinceOf(raw);
    return since ? { since } : {};
  },
  component: ReturnContext,
});

const compare = createRoute({
  getParentRoute: () => rootRoute,
  path: "/compare",
  validateSearch: (raw: Record<string, unknown>): CompareSearch => compareSearchOf(raw),
  component: Compare,
});

const record = createRoute({ getParentRoute: () => rootRoute, path: "/records/$recordId", component: RecordPage });

const areas = createRoute({ getParentRoute: () => rootRoute, path: "/areas", component: Areas });

const routeTree = rootRoute.addChildren([overview, roadmap, exploration, activity, inquiries, portfolio, history, search, context, compare, record, areas]);

export function newRouter(queryClient: QueryClient) {
  return createRouter({ routeTree, context: { queryClient }, defaultPreload: false, scrollRestoration: true });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof newRouter>;
  }
}
