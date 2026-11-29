import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Follower, headEvery, type LiveState } from "./live";

function changes(cursor: bigint, count: number) {
  return { changesets: Array.from({ length: count }, () => ({})), nextCursor: cursor, hasMore: false };
}

function follower(client: object) {
  const onChange = vi.fn();
  const states: LiveState[] = [];
  const f = new Follower(client as never, onChange, (s) => states.push(s));
  // Polls run by hand here; start only marks it running.
  (f as unknown as { stopped: boolean }).stopped = false;
  return { f, onChange, states };
}

describe("following the change log", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("refreshes once at the head, then whenever ChangeSets arrive after it", async () => {
    vi.useFakeTimers();
    const listChanges = vi.fn().mockResolvedValueOnce(changes(5n, 0)).mockResolvedValueOnce(changes(5n, 0)).mockResolvedValueOnce(changes(7n, 2));
    const { f, onChange, states } = follower({ getChangeHead: vi.fn().mockResolvedValue({ cursor: 5n }), listChanges });

    await f.poll();
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(states.at(-1)).toEqual({ status: "live", cursor: 5n });
    await f.poll();
    expect(onChange).toHaveBeenCalledTimes(1);
    await f.poll();
    expect(onChange).toHaveBeenCalledTimes(2);
    expect(listChanges).toHaveBeenLastCalledWith({ afterCursor: 5n, pageSize: 100 });
    expect(states.at(-1)).toEqual({ status: "live", cursor: 7n });
    f.stop();
  });

  it("marks the page stale, says whether the service answered, and recovers", async () => {
    vi.useFakeTimers();
    const client = {
      getChangeHead: vi.fn().mockResolvedValue({ cursor: 1n }),
      listChanges: vi
        .fn()
        .mockResolvedValueOnce(changes(1n, 0))
        .mockRejectedValueOnce(new ConnectError("unavailable", Code.Unavailable))
        .mockRejectedValueOnce(new ConnectError("denied", Code.PermissionDenied))
        .mockResolvedValue(changes(1n, 0)),
    };
    const { f, onChange, states } = follower(client);
    await f.poll();
    await f.poll();
    const first = states.at(-1);
    expect(first).toMatchObject({ status: "stale", operation: "ListChanges", message: "unavailable", unreachable: true });
    await f.poll();
    expect(states.at(-1)).toMatchObject({ status: "stale", message: "denied", unreachable: false });
    expect((states.at(-1) as { since: Date }).since).toBe((first as { since: Date }).since);
    await f.poll();
    expect(states.at(-1)).toEqual({ status: "live", cursor: 1n });
    expect(onChange).toHaveBeenCalledTimes(2);
    f.stop();
  });

  it("follows a head that falls behind its cursor, as after a restore", async () => {
    vi.useFakeTimers();
    const getChangeHead = vi.fn().mockResolvedValueOnce({ cursor: 9n }).mockResolvedValue({ cursor: 3n });
    const listChanges = vi.fn().mockResolvedValue(changes(9n, 0));
    const { f, onChange } = follower({ getChangeHead, listChanges });
    for (let i = 0; i < headEvery; i++) await f.poll();
    expect(getChangeHead).toHaveBeenCalledTimes(2);
    expect(onChange).toHaveBeenCalledTimes(2);
    expect(listChanges).toHaveBeenLastCalledWith({ afterCursor: 3n, pageSize: 100 });
    f.stop();
  });

  it("runs one poll at a time, however often retry is pressed", async () => {
    let release: (v: unknown) => void = () => undefined;
    const listChanges = vi.fn().mockImplementation(() => new Promise((r) => (release = () => { r(changes(1n, 0)); })));
    const { f } = follower({ getChangeHead: vi.fn().mockResolvedValue({ cursor: 1n }), listChanges });
    const first = f.poll();
    await Promise.resolve();
    await Promise.resolve();
    f.retry();
    f.retry();
    expect(listChanges).toHaveBeenCalledTimes(1);
    release(undefined);
    await first;
    f.stop();
  });
});
