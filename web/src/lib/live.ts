import { Code, ConnectError, type Client } from "@connectrpc/connect";

import type { HorizonService } from "../gen/horizon/v1/service_pb";

/** LiveState is whether what the page shows is current. */
export type LiveState =
  | { status: "connecting" }
  | { status: "live"; cursor: bigint }
  | {
      status: "stale";
      operation: string;
      message: string;
      since: Date;
      /** unreachable is true when the service did not answer, rather than refused. */
      unreachable: boolean;
    };

/** Poll timing, in milliseconds, and how often the head is checked. */
export const pollInterval = 1500;
export const staleInterval = 5000;
export const headEvery = 20;

const unreachableCodes = [Code.Unavailable, Code.Unknown, Code.DeadlineExceeded, Code.Canceled, Code.Aborted];

/**
 * Follower follows the change log: it reads the head, refreshes once, then
 * polls ListChanges from its cursor. Each batch of new ChangeSets calls
 * onChange, which refreshes what the page shows. Now and then it reads the
 * head again, so a database restored behind its cursor is noticed. A
 * failure marks the page stale until a poll succeeds; it never pretends a
 * write happened. One poll runs at a time.
 */
export class Follower {
  private cursor: bigint | null = null;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private stopped = true;
  private inFlight = false;
  private again = false;
  private polls = 0;
  private state: LiveState = { status: "connecting" };

  constructor(
    private readonly client: Pick<Client<typeof HorizonService>, "getChangeHead" | "listChanges">,
    private readonly onChange: () => void,
    private readonly onState: (state: LiveState) => void,
  ) {}

  /** start begins following, or resumes after stop. */
  start(): void {
    this.stopped = false;
    this.retry();
  }

  /** stop pauses following: for a hidden page, or for good. */
  stop(): void {
    this.stopped = true;
    clearTimeout(this.timer);
  }

  /** retry polls now, or as soon as the poll in flight ends. */
  retry(): void {
    if (this.inFlight) {
      this.again = true;
      return;
    }
    clearTimeout(this.timer);
    void this.poll();
  }

  /** poll reads the changes after the cursor once, then schedules the next. */
  async poll(): Promise<void> {
    if (this.stopped || this.inFlight) return;
    this.inFlight = true;
    let operation = "ListChanges";
    try {
      this.polls++;
      if (this.cursor === null || this.polls % headEvery === 0) {
        operation = "GetChangeHead";
        const head = await this.client.getChangeHead({});
        // The first read, a head behind the cursor (a restored or reset
        // database), and a recovery all refresh what is shown: anything may
        // have changed since it was read.
        if (this.cursor === null || head.cursor < this.cursor || this.state.status === "stale") {
          this.cursor = head.cursor;
          this.onChange();
        }
        operation = "ListChanges";
      }
      for (;;) {
        const res = await this.client.listChanges({ afterCursor: this.cursor, pageSize: 100 });
        if (res.changesets.length > 0) {
          this.cursor = res.nextCursor;
          this.onChange();
        } else if (this.state.status === "stale") {
          this.onChange();
        }
        if (!res.hasMore) break;
      }
      this.set({ status: "live", cursor: this.cursor });
    } catch (err) {
      const since = this.state.status === "stale" ? this.state.since : new Date();
      const e = ConnectError.from(err);
      this.set({ status: "stale", operation, message: e.rawMessage, since, unreachable: unreachableCodes.includes(e.code) });
    } finally {
      this.inFlight = false;
    }
    if (this.isStopped()) return;
    if (this.again) {
      this.again = false;
      void this.poll();
      return;
    }
    this.timer = setTimeout(() => void this.poll(), this.state.status === "stale" ? staleInterval : pollInterval);
  }

  // stop may have been called while the poll awaited the service.
  private isStopped(): boolean {
    return this.stopped;
  }

  private set(state: LiveState): void {
    this.state = state;
    this.onState(state);
  }
}
