import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, createRoute, createRouter } from "@tanstack/react-router";

import { parseSearch, type ShellSearch } from "./lib/scope";
import { queryOf } from "./shell/search";
import { Shell } from "./shell/Shell";
import { Overview } from "./views/Overview";
import { RecordPage } from "./views/RecordPage";
import { ReturnContext, sinceOf, type ContextViewSearch } from "./views/ReturnContext";
import { History } from "./views/History";
import { KindView } from "./views/KindView";
import { SearchView } from "./views/SearchView";

// Every view carries the scope in its URL, and moving between views keeps
// it (docs/ux.md §2): the rail's links carry it explicitly, since a
// retaining middleware would also put back a scope being cleared. The record open in the detail panel is a parameter
// too, so a link to it lands with it open.

const rootRoute = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  validateSearch: (raw: Record<string, unknown>): ShellSearch => parseSearch(raw),
  component: Shell,
});

const overview = createRoute({ getParentRoute: () => rootRoute, path: "/", component: Overview });

const roadmap = createRoute({
  getParentRoute: () => rootRoute,
  path: "/roadmap",
  component: () => (
    <KindView title="Roadmap" kinds={["outcome", "strategy"]} purpose="Outcomes and the strategies toward them in this scope." />
  ),
});

const exploration = createRoute({
  getParentRoute: () => rootRoute,
  path: "/exploration",
  component: () => (
    <KindView title="Exploration" kinds={["interest", "possibility"]} purpose="Interests and possibilities kept for reconsidering." />
  ),
});

const inquiries = createRoute({
  getParentRoute: () => rootRoute,
  path: "/inquiries",
  component: () => <KindView title="Inquiries" kinds={["inquiry"]} purpose="Questions being developed, with their findings." />,
});

const portfolio = createRoute({
  getParentRoute: () => rootRoute,
  path: "/portfolio",
  component: () => (
    <KindView title="Portfolio" kinds={["commitment"]} purpose="Commitments: what has been chosen, and what is declared for it." />
  ),
});

const history = createRoute({ getParentRoute: () => rootRoute, path: "/history", component: History });

export interface SearchViewSearch {
  q?: string;
}

const search = createRoute({
  getParentRoute: () => rootRoute,
  path: "/search",
  validateSearch: (raw: Record<string, unknown>): SearchViewSearch => {
    const q = queryOf(raw);
    return q ? { q } : {};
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

const record = createRoute({ getParentRoute: () => rootRoute, path: "/records/$recordId", component: RecordPage });

const routeTree = rootRoute.addChildren([overview, roadmap, exploration, inquiries, portfolio, history, search, context, record]);

export function newRouter(queryClient: QueryClient) {
  return createRouter({ routeTree, context: { queryClient }, defaultPreload: false, scrollRestoration: true });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof newRouter>;
  }
}
