import { useQuery } from "@connectrpc/connect-query";
import { Link } from "@tanstack/react-router";

import { ResourceType } from "../../gen/horizon/v1/resources_pb";
import { HorizonService } from "../../gen/horizon/v1/service_pb";

/** useRecord reads one record, current, with the states it can move to. */
export function useRecord(id: string) {
  return useQuery(HorizonService.method.getResource, { selector: { case: "ref", value: { type: ResourceType.RECORD, id } } });
}

/** RecordTitle names a record by its title. */
export function RecordTitle({ id }: { id: string }) {
  const res = useRecord(id);
  const r = res.data?.resource?.resource;
  return <>{r?.case === "record" ? r.value.title : res.isError ? `a record that is not available (${id})` : "…"}</>;
}

/** RecordLink names a record by its title and opens it in the panel, leaving the view scrolled where it was. */
export function RecordLink({ id }: { id: string }) {
  return (
    <Link to="." resetScroll={false} search={(prev) => ({ ...prev, record: id })}>
      <RecordTitle id={id} />
    </Link>
  );
}
