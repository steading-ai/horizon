import { expect, test, type Page } from "@playwright/test";

import { horizon, horizonWith, reset } from "./control";

const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });
const section = (page: Page, name: string) => panel(page).locator("section.detail-section").filter({ has: page.getByRole("heading", { name, exact: true }) });

/** created is the ID of the record a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: { record: { id: string } } }[] } };
  const id = out.result.resources[0]?.resource.record.id;
  expect(id).toBeTruthy();
  return id ?? "";
}

interface Read {
  title: string;
  meta: { revision: string | number };
  outcome?: { desired_condition: string; state: string; criteria?: { id: string; description: string }[] };
  strategy?: { state: string };
  commitment?: { state: string };
}

/** read is a record as the CLI reads it now. */
async function read(id: string): Promise<Read> {
  const out = JSON.parse((await horizonWith(JSON.stringify({ ref: { type: "record", id } }), "get", "--file", "-", "-o", "json")).stdout) as { resource: { record: Read } };
  return out.resource.record;
}

/** apply runs a ChangeSet through the CLI. */
async function apply(mutations: object[]) {
  return horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutations }), "changes", "apply", "--file", "-");
}

/** goal creates a pursuing outcome with one criterion, and a selected strategy advancing it. */
async function goal() {
  const out = JSON.parse(
    (
      await apply([
        {
          create_record: {
            alias: "o",
            record: {
              title: "A quiet street",
              outcome: { desired_condition: "Traffic is calm", criteria: [{ id: "speed", description: "Most cars are slow", unit: "km/h", target: { operator: "lte", decimal_value: "30" } }] },
            },
          },
        },
        { create_record: { alias: "s", record: { title: "Speed bumps", strategy: { approach: "Build two speed bumps" } } } },
        { create_record: { alias: "t", record: { title: "A school zone", strategy: { approach: "Ask for a school zone" } } } },
        { create_relation: { relation: { kind: "advances", source: { type: "record", id: "s" }, target: { type: "record", id: "o" } } } },
        { create_relation: { relation: { kind: "advances", source: { type: "record", id: "t" }, target: { type: "record", id: "o" } } } },
        { transition_record: { record_id: "o", expected_revision: 0, to: { outcome: "pursuing" } } },
        { transition_record: { record_id: "s", expected_revision: 0, to: { strategy: "selected" } } },
      ])
    ).stdout,
  ) as { result: { aliases: { alias: string; resource: { id: string } }[] } };
  const id = (a: string) => out.result.aliases.find((m) => m.alias === a)?.resource.id ?? "";
  return { outcome: id("o"), bumps: id("s"), school: id("t") };
}

test.describe("An outcome's assessments", () => {
  test("record one by criterion, and after the criteria change, keep it as history about the revision it assessed", async ({ page }) => {
    await reset();
    const { outcome } = await goal();
    await page.goto(`/?record=${outcome}`);
    const assessments = section(page, "Assessments");
    await expect(assessments).toContainText("No assessment is recorded, so how this stands is unknown. Unknown is not zero");

    await assessments.getByRole("button", { name: "Record assessment" }).click();
    await assessments.getByLabel("Judgment").selectOption({ label: "partly met" });
    await assessments.getByLabel("What was observed: Most cars are slow").fill("A count on Tuesday");
    await assessments.getByLabel("Measured value: Most cars are slow").fill("42");
    await assessments.getByLabel("Assessed by (left empty, it is not stated)").fill("A neighbor");
    await assessments.getByRole("button", { name: "Record assessment" }).click();
    const first = assessments.locator("li.assessment").first();
    await expect(first).toContainText("partly met");
    await expect(first).toContainText("Most cars are slow — 42 km/h (target at most 30 km/h) A count on Tuesday");
    await expect(first).toContainText("assessing revision 1, by A neighbor (person)");
    await expect(first).not.toContainText("historical");

    // The criterion's target changes, so it gets a new identity.
    await panel(page).getByRole("button", { name: "Change direction…" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Criterion 1 value").fill("20");
    await dialog.getByRole("button", { name: "Apply the change" }).click();
    await expect(dialog).toBeHidden();
    const now = await read(outcome);
    expect(now.outcome?.criteria?.[0]?.id).not.toBe("speed");

    await expect(first).toContainText("historical");
    await expect(first).toContainText("The criteria have changed since revision 1. This is evidence about those criteria, not progress against the current ones.");
    await page.goto("/");
    await expect(page.getByText("about revision 1; the outcome has changed since, so it may concern earlier criteria")).toBeVisible();
  });
});

test.describe("Strategies", () => {
  test("compare side by side without a recommendation", async ({ page }) => {
    await reset();
    const { outcome } = await goal();
    await page.goto(`/?record=${outcome}`);
    await section(page, "Strategies").getByRole("link", { name: "Compare the 2 side by side" }).click();
    await expect(page.getByRole("heading", { name: "Compare strategies" })).toBeVisible();
    const table = page.getByRole("table", { name: "Strategies advancing the outcome, side by side" });
    await expect(table.getByRole("columnheader")).toHaveText(["Field", "A school zone", "Speed bumps"]);
    await expect(table.getByRole("row", { name: /Approach/ })).toContainText("Ask for a school zone");
    await expect(table.getByRole("row", { name: /Approach/ })).toContainText("Build two speed bumps");
    await expect(page.getByText("This is no recommendation.")).toBeVisible();
    await expect(page.locator("main")).not.toContainText(/recommended|best|score|rank/i);
  });

  test("supersede one, with its decision, leaving the outcome and every commitment as they were", async ({ page }) => {
    await reset();
    const { outcome, bumps } = await goal();
    const pledge = created((await horizon("commitment", "create", "--title", "Fund the bumps", "--target-id", bumps, "--scope", "Pay for two bumps")).stdout);
    const before = { outcome: await read(outcome), pledge: await read(pledge) };
    await page.goto(`/?record=${bumps}`);
    await panel(page).getByRole("button", { name: /Supersede strategy…|Mark strategy superseded…/ }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Replacement title").fill("Narrower lanes");
    await dialog.getByLabel("Its approach").fill("Paint narrower lanes");
    await dialog.getByLabel("Rationale").fill("Bumps are too loud at night.");
    await dialog.getByRole("button", { name: "Supersede strategy" }).click();
    await expect(dialog).toBeHidden();
    await expect(panel(page)).toContainText("superseded");

    const after = { outcome: await read(outcome), pledge: await read(pledge) };
    expect(after.outcome.meta.revision).toEqual(before.outcome.meta.revision);
    expect(after.outcome.outcome?.state).toBe("pursuing");
    expect(after.pledge.meta.revision).toEqual(before.pledge.meta.revision);
    expect(after.pledge.commitment?.state).toBe(before.pledge.commitment?.state);
    // The decision concerns both strategies.
    await expect(section(page, "Decisions")).toContainText("Bumps are too loud at night.");
    await page.goto(`/?record=${outcome}`);
    await expect(section(page, "Strategies").getByRole("link", { name: "Narrower lanes" })).toBeVisible();
  });
});

test.describe("Changing direction", () => {
  test("applies nothing when anything in it is stale, keeps the choices, and applies them to the current versions", async ({ page }) => {
    await reset();
    const { outcome, bumps } = await goal();
    await page.goto(`/?record=${outcome}`);
    await panel(page).getByRole("button", { name: "Change direction…" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Desired condition").fill("Children can cross safely");
    await dialog.getByLabel("Supersede a selected strategy").selectOption({ label: "Supersede Speed bumps" });
    await dialog.getByLabel("Replacement strategy").fill("A crossing guard");
    await dialog.getByLabel("Its approach").fill("Ask for a crossing guard at school times");
    await dialog.getByLabel("Rationale").fill("Safety at crossings matters more than speed.");

    // Meanwhile the strategy changes elsewhere.
    const bumped = { idempotency_key: crypto.randomUUID(), mutation: { record_id: bumps, expected_revision: 1, patch: { title: "Speed bumps, two" }, update_mask: "title" } };
    await horizonWith(JSON.stringify(bumped), "record", "update", "--file", "-");
    await dialog.getByRole("button", { name: "Apply the change" }).click();
    await expect(dialog.getByRole("alert")).toContainText("nothing was applied. Everything you chose is kept.");
    expect((await read(outcome)).outcome?.desired_condition).toBe("Traffic is calm");
    expect((await read(bumps)).strategy?.state).toBe("selected");
    await expect(dialog.getByLabel("Desired condition")).toHaveValue("Children can cross safely");
    await expect(dialog.getByLabel("Replacement strategy")).toHaveValue("A crossing guard");

    await dialog.getByRole("button", { name: "Apply my changes to the current versions" }).click();
    await dialog.getByRole("button", { name: "Apply the change" }).click();
    await expect(dialog).toBeHidden();
    expect((await read(outcome)).outcome?.desired_condition).toBe("Children can cross safely");
    const old = await read(bumps);
    expect(old.strategy?.state).toBe("superseded");
    expect(old.title).toBe("Speed bumps, two");
    await expect(section(page, "Decisions")).toContainText("Safety at crossings matters more than speed.");
    await expect(section(page, "Strategies").getByRole("link", { name: "A crossing guard" })).toBeVisible();
  });
});

test.describe("Changing direction, when others changed things meanwhile", () => {
  test("asks before keeping mine where we both changed a field, and keeps theirs elsewhere", async ({ page }) => {
    await reset();
    const { outcome } = await goal();
    await page.goto(`/?record=${outcome}`);
    await panel(page).getByRole("button", { name: "Change direction…" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Desired condition").fill("Children cross safely");
    const theirs = {
      idempotency_key: crypto.randomUUID(),
      mutation: {
        record_id: outcome,
        expected_revision: 1,
        patch: { outcome: { desired_condition: "Traffic is quiet at night", review_condition: "After a year" } },
        update_mask: "outcome.desired_condition,outcome.review_condition",
      },
    };
    await horizonWith(JSON.stringify(theirs), "record", "update", "--file", "-");
    await dialog.getByRole("button", { name: "Apply the change" }).click();
    await expect(dialog.getByRole("alert")).toContainText("nothing was applied");
    await dialog.getByRole("button", { name: "Apply my changes to the current versions" }).click();
    const both = dialog.getByRole("table", { name: "Changed by both of you" });
    await expect(both).toContainText("Traffic is quiet at night");
    await expect(both).toContainText("Children cross safely");
    await dialog.getByRole("button", { name: "Keep mine for these, and theirs elsewhere" }).click();
    await dialog.getByRole("button", { name: "Apply the change" }).click();
    await expect(dialog).toBeHidden();
    const now = await read(outcome);
    expect(now.outcome?.desired_condition).toBe("Children cross safely");
    expect((now.outcome as { review_condition?: string } | undefined)?.review_condition).toBe("After a year");
  });

  test("treats a placement made elsewhere as stale, and moves it on the roadmap of the area in view too", async ({ page }) => {
    await reset();
    const yard = JSON.parse((await horizon("area", "create", "--name", "Street")).stdout) as { result: { resources: { resource: { area: { id: string } } }[] } };
    const area = yard.result.resources[0]?.resource.area.id ?? "";
    const { outcome } = await goal();
    await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: outcome, expected_revision: 1, area_ids: [area] } }), "record", "set-areas", "--file", "-");
    await page.goto(`/?area=${area}&record=${outcome}`);
    await panel(page).getByRole("button", { name: "Change direction…" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Its horizon on the global roadmap").selectOption({ label: "Move it to Next" });
    await dialog.getByLabel("Its horizon on the Street roadmap").selectOption({ label: "Move it to Now" });
    // Meanwhile it is placed globally elsewhere.
    const placed = { idempotency_key: crypto.randomUUID(), mutation: { subject_id: outcome, scope: { global: {} }, create_if_absent: {}, horizon: "Later" } };
    await horizonWith(JSON.stringify(placed), "roadmap", "place", "--file", "-");
    await dialog.getByRole("button", { name: "Apply the change" }).click();
    await expect(dialog.getByRole("alert")).toContainText("nothing was applied");
    await dialog.getByRole("button", { name: "Apply my changes to the current versions" }).click();
    await dialog.getByRole("button", { name: "Apply the change" }).click();
    await expect(dialog).toBeHidden();
    const global = JSON.parse((await horizon("roadmap", "show", "-o", "json")).stdout) as { entries: { subject: { id: string }; placement?: { horizon?: string } }[] };
    expect(global.entries.find((e) => e.subject.id === outcome)?.placement?.horizon).toBe("Next");
    const local = JSON.parse((await horizonWith(JSON.stringify({ scope: { area: { area_id: area } } }), "roadmap", "show", "--file", "-", "-o", "json")).stdout) as {
      entries: { subject: { id: string }; placement?: { horizon?: string }; source: string }[];
    };
    const mine = local.entries.find((e) => e.subject.id === outcome);
    expect(mine?.placement?.horizon).toBe("Now");
    expect(mine?.source).toBe("exact");
  });
});

test.describe("A standing responsibility", () => {
  test("is assessed over time, each assessment kept, and is never marked achieved", async ({ page }) => {
    await reset();
    const o = created((await horizon("outcome", "create", "--title", "Records stay recoverable", "--desired-condition", "A restore works", "--mode", "maintain")).stdout);
    await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: o, expected_revision: 1, to: { outcome: "pursuing" } } }), "record", "transition", "--file", "-");
    const assess = (asOf: string, judgment: string, text: string) =>
      horizonWith(
        JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { outcome_id: o, assessment: { as_of: asOf, judgment, observations: [{ text }] } } }),
        "assessment",
        "record",
        "--file",
        "-",
      );
    await assess("2026-10-01T00:00:00Z", "met", "A restore worked.");
    await assess("2026-11-01T00:00:00Z", "partly_met", "One collection failed to restore.");
    await page.goto(`/?record=${o}`);
    const assessments = section(page, "Assessments");
    await expect(assessments).toContainText("A standing condition");
    await expect(assessments.locator("li.assessment")).toHaveCount(2);
    await expect(assessments.locator("li.assessment").first()).toContainText("One collection failed to restore.");
    await expect(assessments.locator("li.assessment").last()).toContainText("A restore worked.");
    await expect(panel(page).getByRole("button", { name: "Mark outcome achieved" })).toHaveCount(0);
  });
});
