import { useQuery } from "@connectrpc/connect-query";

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
