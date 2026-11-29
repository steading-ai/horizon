import { useParams } from "@tanstack/react-router";

import { RecordDetail } from "./RecordDetail";

/** RecordPage is a record at its own stable URL. */
export function RecordPage() {
  const { recordId } = useParams({ from: "/records/$recordId" });
  return (
    <section className="view">
      <RecordDetail id={recordId} headingLevel={1} />
    </section>
  );
}
