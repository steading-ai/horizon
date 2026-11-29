import { useQuery } from "@connectrpc/connect-query";

import { HorizonService } from "../gen/horizon/v1/service_pb";
import { useLive } from "./live";

const clock = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit", timeZoneName: "short" });

/**
 * StaleBanner says when the service stopped answering: what is shown is
 * what was last loaded, and nothing done since is pretended to have
 * happened (docs/ux.md §6).
 */
export function StaleBanner() {
  const { state, retry } = useLive();
  if (state.status !== "stale") return null;
  return (
    <div className="banner stale" role="alert">
      <span>
        {state.unreachable ? "horizon is not answering" : "horizon refused to report its changes"}, so this is what was loaded before{" "}
        <time dateTime={state.since.toISOString()}>{clock.format(state.since)}</time>. {state.operation} failed: {state.message}
      </span>
      <button type="button" className="button" onClick={retry}>
        Retry
      </button>
    </div>
  );
}

/**
 * DemoBanner shows on every screen while the instance holds fictional demo
 * content (docs/adrs/009-demo-data-through-the-public-api.md).
 */
export function DemoBanner() {
  const caps = useQuery(HorizonService.method.getCapabilities, {});
  if (!caps.data?.demoContent) return null;
  return (
    <div className="banner demo" role="note">
      <span>
        This instance holds fictional demo content, marked <span className="demo-tag">demo</span> wherever it appears. It is example data, not anyone's direction.
      </span>
    </div>
  );
}
