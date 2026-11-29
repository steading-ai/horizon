import { Code, ConnectError } from "@connectrpc/connect";

import { ErrorDetailSchema, ErrorReason } from "../gen/horizon/v1/errors_pb";
import type { ResourceRef } from "../gen/horizon/v1/resources_pb";

/** Failure is a server's answer to a refused request, as the UI uses it. */
export interface Failure {
  message: string;
  /** reason is the structured reason, by its short name. */
  reason: string;
  /**
   * field is the field it concerns, as an update mask names it: relative
   * to the patch or the record, so an editor can show it beside the field.
   */
  field?: string;
  currentRevision?: bigint;
  allowed: string[];
  /** affected are the other resources the refusal concerns, such as the placements a change would strand. */
  affected: ResourceRef[];
  /** unconfirmed is true when the service may not have heard the request. */
  unconfirmed: boolean;
  conflict: boolean;
}

const unconfirmedCodes = [Code.Unavailable, Code.Unknown, Code.DeadlineExceeded, Code.Canceled, Code.Aborted, Code.Internal];

/**
 * fieldKey is a field path relative to what an editor edits. A path into a
 * list names its row, outcome.criteria[2], which is as fine as a form shows
 * an error.
 */
export function fieldKey(path: string): string {
  const relative = path.replace(/^(mutation\.)?(patch|record|to)\./, "");
  const row = /^([a-z_.]+\[\d+\])/.exec(relative);
  return row?.[1] ?? relative;
}

/** failureOf reads the structured detail a refused request carries (docs/adrs/004). */
export function failureOf(err: unknown): Failure {
  const e = ConnectError.from(err);
  const [detail] = e.findDetails(ErrorDetailSchema);
  // A reason this build does not know reads back as nothing.
  const name: string | undefined = detail ? (ErrorReason as unknown as Record<number, string | undefined>)[detail.reason] : undefined;
  const reason = name?.toLowerCase() ?? "";
  return {
    message: e.rawMessage,
    reason,
    ...(detail?.fieldPath ? { field: fieldKey(detail.fieldPath) } : {}),
    ...(detail?.currentRevision !== undefined ? { currentRevision: detail.currentRevision } : {}),
    allowed: detail?.allowed ?? [],
    affected: detail?.affected ?? [],
    unconfirmed: !detail && unconfirmedCodes.includes(e.code),
    conflict: detail?.reason === ErrorReason.REVISION_CONFLICT,
  };
}
