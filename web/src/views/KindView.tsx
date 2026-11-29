import { RecordList } from "./RecordList";
import { useScopedRecords, type KindName } from "./scoped";

/**
 * KindView lists the records a view is about, in the URL's scope. The
 * views' own anatomy (docs/ux.md §4) builds on it.
 */
export function KindView({ title, kinds, purpose }: { title: string; kinds: KindName[]; purpose: string }) {
  const list = useScopedRecords(kinds);
  return (
    <section className="view" aria-labelledby="view-title">
      <div className="view-head">
        <h1 id="view-title" tabIndex={-1}>
          {title}
        </h1>
        <p>{purpose}</p>
      </div>
      <RecordList list={list} caption={title} empty={`No ${kinds.join(" or ")} records in this scope.`} />
    </section>
  );
}
