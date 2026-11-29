import type { Interceptor } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";

/**
 * identify asserts that requests come from the web UI, which the server
 * records on each ChangeSet as the client and never uses for authorization.
 */
export const identify: Interceptor = (next) => (req) => {
  req.header.set("Horizon-Client-Kind", "ui");
  req.header.set("Horizon-Client-Label", "web");
  return next(req);
};

/**
 * newTransport talks to the service at the page's own origin, in binary
 * protobuf (docs/adrs/004-wire-formats-and-error-details.md).
 */
export function newTransport(baseUrl: string = window.location.origin) {
  return createConnectTransport({ baseUrl, useBinaryFormat: true, interceptors: [identify] });
}
