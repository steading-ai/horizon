import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it } from "vitest";

import { ErrorDetailSchema, ErrorReason } from "../gen/horizon/v1/errors_pb";
import { failureOf, fieldKey } from "./errors";

function refused(detail: Parameters<typeof create<typeof ErrorDetailSchema>>[1]) {
  return new ConnectError("refused", Code.FailedPrecondition, undefined, [
    { desc: ErrorDetailSchema, value: create(ErrorDetailSchema, detail) },
  ]);
}

describe("a refused request", () => {
  it("names the field it concerns as an editor knows it", () => {
    expect(fieldKey("patch.outcome.desired_condition")).toBe("outcome.desired_condition");
    expect(fieldKey("record.title")).toBe("title");
    expect(fieldKey("mutation.patch.tags")).toBe("tags");
    expect(fieldKey("patch.outcome.criteria[0].target.decimal_value")).toBe("outcome.criteria[0]");
    const f = failureOf(refused({ reason: ErrorReason.INVALID_FIELD, fieldPath: "patch.outcome.desired_condition" }));
    expect(f).toMatchObject({ reason: "invalid_field", field: "outcome.desired_condition", conflict: false, unconfirmed: false });
  });

  it("tells a revision conflict, with the current revision", () => {
    const f = failureOf(refused({ reason: ErrorReason.REVISION_CONFLICT, expectedRevision: 2n, currentRevision: 3n }));
    expect(f.conflict).toBe(true);
    expect(f.currentRevision).toBe(3n);
  });

  it("is unconfirmed when the service did not answer", () => {
    expect(failureOf(new ConnectError("down", Code.Unavailable)).unconfirmed).toBe(true);
    expect(failureOf(new Error("Failed to fetch")).unconfirmed).toBe(true);
  });
});
