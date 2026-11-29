import { Link, useNavigate } from "@tanstack/react-router";

import { CloseIcon } from "../components/icons";
import { RecordDetail } from "./RecordDetail";

/** RecordPanel shows the record the URL names beside the view. */
export function RecordPanel({ id }: { id: string }) {
  const navigate = useNavigate();
  return (
    <aside className="panel" aria-label="Record">
      <div className="panel-head">
        <Link to="/records/$recordId" params={{ recordId: id }} search={(prev) => ({ ...prev, record: undefined })}>
          Open as a page
        </Link>
        <button
          type="button"
          className="icon-button"
          aria-label="Close the record"
          title="Close the record"
          onClick={() => void navigate({ to: ".", resetScroll: false, search: (prev) => ({ ...prev, record: undefined }) })}
        >
          <CloseIcon />
        </button>
      </div>
      <div className="panel-body">
        <RecordDetail id={id} headingLevel={2} />
      </div>
    </aside>
  );
}
