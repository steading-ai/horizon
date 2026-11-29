import { createClient } from "@connectrpc/connect";
import { useTransport } from "@connectrpc/connect-query";
import { useQueryClient } from "@tanstack/react-query";
import { createContext, useContext, useEffect, useMemo, useRef, useState } from "react";

import { HorizonService } from "../gen/horizon/v1/service_pb";
import { Follower, type LiveState } from "../lib/live";

interface Live {
  state: LiveState;
  retry: () => void;
}

const LiveContext = createContext<Live>({ state: { status: "connecting" }, retry: () => undefined });

/**
 * LiveProvider follows the change log for the whole page: a ChangeSet made
 * anywhere, by the CLI, an agent, or this page, refreshes what is shown.
 */
export function LiveProvider({ children }: { children: React.ReactNode }) {
  const transport = useTransport();
  const queryClient = useQueryClient();
  const [state, setState] = useState<LiveState>({ status: "connecting" });
  const follower = useRef<Follower | null>(null);

  useEffect(() => {
    const f = new Follower(
      createClient(HorizonService, transport),
      () => void queryClient.invalidateQueries(),
      setState,
    );
    follower.current = f;
    f.start();
    // A hidden page stops polling, and catches up when it is shown again.
    const visibility = () => {
      if (document.hidden) f.stop();
      else f.start();
    };
    document.addEventListener("visibilitychange", visibility);
    return () => {
      document.removeEventListener("visibilitychange", visibility);
      f.stop();
    };
  }, [transport, queryClient]);

  const live = useMemo<Live>(
    () => ({
      state,
      retry: () => {
        follower.current?.retry();
        void queryClient.refetchQueries({ type: "active" });
      },
    }),
    [state, queryClient],
  );
  return <LiveContext.Provider value={live}>{children}</LiveContext.Provider>;
}

export function useLive(): Live {
  return useContext(LiveContext);
}
