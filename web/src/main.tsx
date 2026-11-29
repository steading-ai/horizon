import { TransportProvider } from "@connectrpc/connect-query";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import { newTransport } from "./lib/transport";
import { newRouter } from "./router";
import "./styles/tokens.css";
import "./styles/app.css";

// What the page shows is the server's, never a guess: no query writes ahead
// of a confirmed response, and data already shown stays shown, marked
// stale, when the service stops answering.
const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: 1, refetchOnWindowFocus: false, staleTime: Infinity },
    mutations: { retry: false },
  },
});
const transport = newTransport();
const router = newRouter(queryClient);

const root = document.getElementById("root");
if (!root) throw new Error("index.html has no #root");
createRoot(root).render(
  <StrictMode>
    <TransportProvider transport={transport}>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </TransportProvider>
  </StrictMode>,
);
