import { useQuery } from "@connectrpc/connect-query";

import { useState } from "react";

import { CreateDialog, type CreateKind } from "../components/CreateDialog";
import { ArchiveFilter, HorizonService } from "../gen/horizon/v1/service_pb";
import { RecordList } from "./RecordList";
import { useScopedRecords } from "./scoped";

/**
 * Overview recovers the current direction in the scope. An instance with
 * nothing in it yet invites a first step instead (docs/ux.md §6).
 */
export function Overview() {
  const list = useScopedRecords();
  // An instance is empty only when it holds nothing at all, archived or not.
  const anyRecord = useQuery(HorizonService.method.listRecords, { archive: ArchiveFilter.INCLUDE, pageSize: 1 });
  const anyArea = useQuery(HorizonService.method.listAreas, { archive: ArchiveFilter.INCLUDE, pageSize: 1 });
  const [creating, setCreating] = useState<CreateKind | null>(null);

  const empty = list.scope.kind === "global" && anyRecord.data?.records.length === 0 && anyArea.data?.areas.length === 0;
  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          Overview
        </h1>
        <p>What you are pursuing, exploring, and investing in, in this scope.</p>
      </div>
      {empty ? (
        <div className="empty">
          <h2>Nothing here yet</h2>
          <p>Start with an area to organize by, an outcome you want to achieve or maintain, or an inquiry you are working through.</p>
          <div className="actions">
            <button type="button" className="button" onClick={() => { setCreating("area"); }}>
              Create an area
            </button>
            <button type="button" className="button" onClick={() => { setCreating("outcome"); }}>
              Create an outcome
            </button>
            <button type="button" className="button" onClick={() => { setCreating("inquiry"); }}>
              Create an inquiry
            </button>
          </div>
          <p className="muted">
            To look around first, load the fictional demo with <code>horizon demo seed</code>. It is labeled as demo content wherever it appears, and leaves anything of yours untouched.
          </p>
        </div>
      ) : (
        <div className="section">
          <h2>Recently changed</h2>
          <RecordList list={list} caption="Records in this scope" empty="No records in this scope." />
        </div>
      )}
      {creating ? <CreateDialog initialKind={creating} onClose={() => { setCreating(null); }} /> : null}
    </section>
  );
}
