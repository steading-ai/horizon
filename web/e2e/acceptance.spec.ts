import { expect, test, type Locator, type Page } from "@playwright/test";

import { horizon, horizonWith, reset, startServer, stopServer } from "./control";

// The UI portions of the acceptance scenarios (docs/acceptance.md), each
// walked through in the order the scenario gives, against the seeded demo
// or an empty instance. Setup a person would do elsewhere goes through the
// CLI; what the scenario does in the UI is done here, by role and label.
// tests/acceptance/scenarios.md maps every scenario to its proofs.

const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });
const section = (page: Page, name: string) => panel(page).locator("section.detail-section").filter({ has: page.getByRole("heading", { name, exact: true }) });
const tree = (page: Page) => page.getByRole("tree", { name: "Scope" });
const treeItem = (page: Page, name: string) => tree(page).getByRole("treeitem", { name, exact: true });

/** created is the ID of the resource a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: Record<string, { id: string } | undefined> }[] } };
  const id = Object.values(out.result.resources[0]?.resource ?? {}).find((r) => r?.id)?.id ?? "";
  expect(id).toBeTruthy();
  return id;
}

interface RecordJSON {
  title: string;
  archived?: boolean;
  area_ids?: string[];
  meta: { revision: string };
  outcome?: { state: string; desired_condition: string };
  inquiry?: { state: string };
  possibility?: { state: string };
  commitment?: { state: string };
}

/** read is a record as the CLI reads it. */
async function read(id: string): Promise<RecordJSON> {
  return (JSON.parse((await horizon("record", "get", id, "-o", "json")).stdout) as { resource: { record: RecordJSON } }).resource.record;
}

/** demoId is a demo record's ID, by its stable key. */
async function demoId(key: string): Promise<string> {
  const out = JSON.parse((await horizon("lookup", "record", "horizon.demo.v1", key, "-o", "json")).stdout) as { resource: { record: { id: string } } };
  return out.resource.record.id;
}

/** act presses a state action's button, and its dialog's when it asks. */
async function act(page: Page, name: string) {
  await panel(page).getByRole("button", { name, exact: true }).click();
  const dialog = page.getByRole("dialog");
  const asks = await dialog.waitFor({ timeout: 1500 }).then(
    () => true,
    () => false,
  );
  if (asks) await dialog.getByRole("button", { name, exact: true }).click();
}

const totals = (page: Page) => page.getByRole("table", { name: "Totals for active commitments, by resource, unit, intent, and effective period" });
const rowsOf = (where: Locator) => where.locator("tbody tr");

test.describe("Acceptance walkthroughs", () => {
  test("AC01 keeps a record created in the UI, read the same through the CLI before and after a restart", async ({ page }) => {
    await reset();
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "Nothing here yet" })).toBeVisible();
    await page.getByRole("button", { name: "Create an outcome" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Title").fill("Made in the browser");
    await dialog.getByLabel("Desired condition").fill("It persists");
    await dialog.getByRole("button", { name: /^Create/ }).click();
    await expect(panel(page).getByRole("heading", { name: "Made in the browser" })).toBeVisible();
    const id = new URL(page.url()).searchParams.get("record") ?? "";
    const before = await read(id);
    expect(before.title).toBe("Made in the browser");

    await stopServer();
    await startServer();
    expect(await read(id)).toEqual(before);
    await page.reload();
    await expect(panel(page).getByRole("heading", { name: "Made in the browser" })).toBeVisible();
  });

  test("AC02 recovers the big picture from the populated overview, and keeps the area while opening an inquiry", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");
    for (const heading of ["Pinned direction", "Pursuing outcomes", "Selected approaches", "Active investments", "Recent decisions"]) {
      await expect(page.getByRole("heading", { name: heading, exact: true })).toBeVisible();
    }
    await expect(page.getByText(/Latest assessment: partly met/).first()).toBeVisible();
    await expect(page.getByText(/Unallocated: no active or paused commitment/).first()).toBeVisible();

    // Steading with its descendants, chosen in the drawer.
    await treeItem(page, "Steading").click();
    await page.getByRole("checkbox", { name: "with descendants" }).check();
    await expect(page).toHaveURL(/descendants=true/);
    const area = new URL(page.url()).searchParams.get("area");
    await page.getByRole("navigation", { name: "Views" }).getByRole("link", { name: "Inquiries" }).click();
    await page.locator("main .row-title").first().click();
    await expect(panel(page).getByRole("heading", { level: 2 })).toBeVisible();
    expect(new URL(page.url()).searchParams.get("area")).toBe(area);
    expect(new URL(page.url()).searchParams.get("descendants")).toBe("true");
  });

  test("AC03 organizes areas without changing what a record means", async ({ page }) => {
    await reset();
    const parent = created((await horizon("area", "create", "--name", "Home", "-o", "json")).stdout);
    const kitchen = created((await horizon("area", "create", "--name", "Kitchen", "--parent-id", parent, "-o", "json")).stdout);
    const garden = created((await horizon("area", "create", "--name", "Garden", "--parent-id", parent, "-o", "json")).stdout);
    const q = created((await horizon("inquiry", "create", "--title", "Where does the water go?", "--question", "Where?", "--area", kitchen, "--area", garden, "-o", "json")).stdout);
    const loose = created((await horizon("interest", "create", "--title", "Bread", "-o", "json")).stdout);
    const before = await read(q);

    // Reorder the siblings by keyboard.
    await page.goto("/areas");
    await treeItem(page, "Garden").focus();
    await page.keyboard.press("Alt+ArrowUp");
    await expect.poll(() => tree(page).getByRole("treeitem").allTextContents()).toEqual(["Global", "Unassigned", "Home", "Garden", "Kitchen"]);

    // The parent with descendants lists the twice-placed inquiry once; without, not at all.
    await page.goto(`/inquiries?area=${parent}&descendants=true`);
    await expect(page.locator("main .row-title", { hasText: "Where does the water go?" })).toHaveCount(1);
    await page.goto(`/inquiries?area=${parent}`);
    await expect(page.locator("main .row-title", { hasText: "Where does the water go?" })).toHaveCount(0);
    // The unassigned record is findable.
    await page.goto("/exploration?unassigned=true");
    await expect(page.getByText("Bread").first()).toBeVisible();

    // Move Garden under Kitchen and rename it: identities and memberships survive, and nothing about the record changes.
    await page.goto("/areas");
    await page.getByRole("button", { name: "Manage Garden" }).click();
    const manage = page.getByRole("group", { name: "Manage Garden" });
    await manage.getByLabel("Move Garden under").selectOption({ label: "Home / Kitchen" });
    await manage.getByRole("button", { name: "Move", exact: true }).click();
    await expect(treeItem(page, "Garden")).toHaveAttribute("aria-level", "3");
    await manage.getByLabel("Name").fill("Vegetable garden");
    await manage.getByRole("button", { name: "Save name and description" }).click();
    await expect(treeItem(page, "Vegetable garden")).toBeVisible();
    const after = await read(q);
    expect(after.meta.revision).toBe(before.meta.revision);
    expect(after.inquiry?.state).toBe(before.inquiry?.state);
    expect(after.area_ids?.sort()).toEqual([kitchen, garden].sort());

    // Archiving an area archives nothing else.
    await page.getByRole("button", { name: "Manage Kitchen" }).click();
    await page.getByRole("group", { name: "Manage Kitchen" }).getByRole("button", { name: "Archive Kitchen" }).click();
    await expect(treeItem(page, "Kitchen")).toHaveCount(0);
    const areas = JSON.parse((await horizon("area", "list", "--archive", "include", "-o", "json")).stdout) as { areas: { area: { id: string; archived?: boolean } }[] };
    expect(areas.areas.find((x) => x.area.id === kitchen)?.area.archived).toBe(true);
    expect(areas.areas.find((x) => x.area.id === garden)?.area.archived).toBeFalsy();
    const kept = await read(q);
    expect(kept.archived).toBeFalsy();
    expect(kept.area_ids?.sort()).toEqual([kitchen, garden].sort());
    expect((await read(loose)).archived).toBeFalsy();
  });

  test("AC04 edits one roadmap with several scopes, and keeps the outcome's own fields its own", async ({ page }) => {
    await reset();
    const a = created((await horizon("area", "create", "--name", "Platform", "-o", "json")).stdout);
    const b = created((await horizon("area", "create", "--name", "Community", "-o", "json")).stdout);
    const o = created((await horizon("outcome", "create", "--title", "Independent adoption", "--desired-condition", "Others run it", "--area", a, "--area", b, "-o", "json")).stdout);
    await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { subject_id: o, scope: { global: {} }, create_if_absent: {}, horizon: "Next" } }), "roadmap", "place", "--file", "-");

    // An area with no override shows the global placement, and says so.
    await page.goto(`/roadmap?area=${a}`);
    const row = page.locator("li.roadmap-row").filter({ hasText: "Independent adoption" });
    await expect(row).toContainText("Global placement");
    // Arranged here, by keyboard: this area's own placement, Now.
    await row.getByRole("button", { name: "Arrange Independent adoption" }).focus();
    await page.keyboard.press("Enter");
    await page.getByRole("group", { name: "Arrange Independent adoption in this view" }).getByRole("button", { name: "Move to Now" }).click();
    await expect(page.locator("section.horizon").filter({ has: page.getByRole("heading", { name: /^Now / }) })).toContainText("This area");

    // The global view and the other area still show Next.
    await page.goto("/roadmap");
    await expect(page.locator("section.horizon").filter({ has: page.getByRole("heading", { name: /^Next / }) })).toContainText("Independent adoption");
    await page.goto(`/roadmap?area=${b}`);
    await expect(page.locator("section.horizon").filter({ has: page.getByRole("heading", { name: /^Next / }) })).toContainText("Global placement");

    // Reset the override, and the global placement shows again.
    await page.goto(`/roadmap?area=${a}`);
    await row.getByRole("button", { name: "Arrange Independent adoption" }).click();
    await page.getByRole("button", { name: "Reset to the global placement" }).click();
    await expect(row).toContainText("Global placement");

    // Editing the outcome itself changes it everywhere.
    await page.goto(`/roadmap?area=${b}&record=${o}`);
    await panel(page).getByRole("button", { name: "Edit record" }).click();
    const form = panel(page).getByRole("form", { name: "Edit the record" });
    await form.getByLabel("Desired condition").fill("Others run it without help");
    await form.getByRole("button", { name: "Save" }).click();
    // Saved once the server confirms it and the editor closes.
    await expect(panel(page).getByRole("button", { name: "Edit record" })).toBeVisible();
    await page.goto(`/roadmap?area=${a}&record=${o}`);
    await expect(panel(page)).toContainText("Others run it without help");
    const portfolio = JSON.parse((await horizon("portfolio", "show", "-o", "json")).stdout) as { commitments?: unknown[] };
    expect(portfolio.commitments).toBeUndefined();
  });

  test("AC05 changes the demo's adoption direction in one change, and leaves the rest alone", async ({ page }) => {
    await reset({ demo: true });
    const adoption = await demoId("outcome-adoption");
    const recoverability = await demoId("outcome-recoverability");
    const digest = await demoId("possibility-digest");
    const untouched = [(await read(recoverability)).meta.revision, (await read(digest)).meta.revision];

    await page.goto(`/?record=${adoption}`);
    await panel(page).getByRole("button", { name: "Change direction…" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Desired condition").fill("Others operate their own deployments without the creator's help");
    await dialog.getByLabel("Supersede a selected strategy").selectOption({ label: "Supersede Prioritize a hosted entry point" });
    await dialog.getByLabel("Replacement strategy").fill("Document one reproducible deployment");
    await dialog.getByLabel("Its approach").fill("Write and test one deployment path end to end");
    await dialog.getByLabel("Rationale").fill("Deployments, not users, show independence.");
    await dialog.getByRole("button", { name: "Apply the change" }).click();
    await expect(dialog).toBeHidden();

    // The new direction shows at once in the detail, the overview, and the roadmap.
    await expect(section(page, "Decisions")).toContainText("Deployments, not users, show independence.");
    await expect(section(page, "Strategies").getByRole("link", { name: "Document one reproducible deployment" })).toBeVisible();
    await page.goto("/");
    await expect(page.getByText("Others operate their own deployments without the creator's help").first()).toBeVisible();
    await page.goto(`/roadmap?record=${adoption}`);
    await expect(panel(page)).toContainText("Others operate their own deployments without the creator's help");
    // Another area and an unrelated exploration are unchanged.
    expect([(await read(recoverability)).meta.revision, (await read(digest)).meta.revision]).toEqual(untouched);
  });

  test("AC07 explores without adopting a project, then adopts and keeps the possibility whole", async ({ page }) => {
    await reset();
    const a = created((await horizon("area", "create", "--name", "Research", "-o", "json")).stdout);
    const b = created((await horizon("area", "create", "--name", "Household", "-o", "json")).stdout);
    const q = created((await horizon("inquiry", "create", "--title", "How do we read briefs?", "--question", "On paper?", "-o", "json")).stdout);

    // Capture with only a title, and leave it in no area.
    await page.goto("/exploration");
    await page.getByRole("button", { name: "New possibility" }).click();
    const create = page.getByRole("dialog");
    await create.getByLabel("Title").fill("A printed digest");
    await create.getByRole("button", { name: /^Create/ }).click();
    await expect(panel(page).getByRole("heading", { name: "A printed digest" })).toBeVisible();
    const p = new URL(page.url()).searchParams.get("record") ?? "";

    // Connect it to the inquiry, and put it in two areas.
    const relations = section(page, "Relations");
    await relations.getByRole("button", { name: "Add a relation" }).click();
    await relations.getByLabel("The other record: choose one").selectOption({ label: "How do we read briefs? (inquiry)" });
    await relations.getByLabel("Relation", { exact: true }).selectOption({ label: "Related to" });
    await relations.getByRole("button", { name: "Add relation" }).click();
    await expect(relations).toContainText("How do we read briefs?");
    await panel(page).getByRole("button", { name: "Edit areas" }).click();
    await panel(page).getByLabel("Research").check();
    await panel(page).getByLabel("Household").check();
    await panel(page).getByRole("button", { name: "Save areas" }).click();
    await expect(panel(page).getByRole("link", { name: "Household" })).toBeVisible();
    await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: p, contribution: { kind: "observation", body: "Paper slows the reading down." } } }), "contribution", "add", "--file", "-");

    // Set it aside, with no deadline, metric, commitment, or estimate asked for.
    await page.goto(`/exploration?area=${a}`);
    const row = page.getByRole("region", { name: "Possibilities" }).locator("li").filter({ hasText: "A printed digest" });
    await row.getByRole("button", { name: "Set aside A printed digest" }).click();
    await expect(row).toContainText("set aside");

    // Adopt it as an inquiry: its ID, meaning, contributions, and provenance stay.
    await row.getByRole("button", { name: "Adopt A printed digest" }).click();
    const adopt = page.getByRole("dialog");
    await adopt.getByLabel("Or create a new record for it to become").selectOption({ label: "A new inquiry" });
    await adopt.getByLabel("Title of the new inquiry").fill("Would a digest help returning?");
    await adopt.getByLabel("Question").fill("Does paper help?");
    await adopt.getByRole("button", { name: /Adopt/ }).click();
    await expect(adopt).toBeHidden();
    const kept = await read(p);
    expect(kept.title).toBe("A printed digest");
    expect(kept.possibility?.state).toBe("adopted");
    expect(kept.area_ids?.sort()).toEqual([a, b].sort());
    const contributions = JSON.parse((await horizon("contribution", "list", "--record-id", p, "-o", "json")).stdout) as { contributions: { body: string }[] };
    expect(contributions.contributions.map((c) => c.body)).toContain("Paper slows the reading down.");
    const commitments = JSON.parse((await horizon("record", "list", "--kinds", "commitment", "-o", "json")).stdout) as { records?: unknown[] };
    expect(commitments.records).toBeUndefined();
    expect((await read(q)).meta.revision).toBe("1");
  });

  test("AC10 commits to exploration, keeps exact totals through archive and restore, and pauses only when asked", async ({ page }) => {
    await reset();
    const a = created((await horizon("area", "create", "--name", "Research", "-o", "json")).stdout);
    const b = created((await horizon("area", "create", "--name", "Platform", "-o", "json")).stdout);
    const q = created((await horizon("inquiry", "create", "--title", "Which model fits?", "--question", "Which?", "-o", "json")).stdout);
    const c = created(
      (
        await horizonWith(
          JSON.stringify({
            idempotency_key: crypto.randomUUID(),
            mutation: {
              record: {
                title: "A month of model research",
                area_ids: [a, b],
                commitment: {
                  target_id: q,
                  scope: "Compare three models",
                  review_condition: "Review when the month ends",
                  period: { start: "2026-12-01T00:00:00Z", end: "2027-01-01T00:00:00Z" },
                  allocations: [{ resource: "agent-compute", amount: "1500000.5", unit: "tokens", intent: "limit" }],
                },
              },
            },
          }),
          "record",
          "create",
          "--file",
          "-",
          "-o",
          "json",
        )
      ).stdout,
    );

    // Activate with the person's own decision as its basis.
    await page.goto(`/?record=${c}`);
    await panel(page).getByRole("button", { name: "Activate commitment…" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Decided by").fill("A researcher");
    await dialog.getByLabel("Why this is authorized").fill("Our own time and budget.");
    await dialog.getByLabel("My decision, recorded now with the activation").check();
    await dialog.getByLabel("Its rationale").fill("The question is worth a month.");
    await dialog.getByRole("button", { name: "Activate commitment" }).click();
    await expect(dialog).toBeHidden();

    // A second allocation, in another unit, with its own period.
    await panel(page).getByRole("button", { name: "Edit record" }).click();
    await panel(page).getByRole("button", { name: "Add an allocation" }).click();
    await panel(page).getByLabel("Allocation 2 resource").fill("hosting-spend");
    await panel(page).getByLabel("Allocation 2 amount").fill("12.50");
    await panel(page).getByLabel("Allocation 2 unit").fill("USD");
    await panel(page).getByLabel("Allocation 2 period starts").fill("2026-12-10T00:00");
    await panel(page).getByLabel("Allocation 2 period ends before").fill("2026-12-20T00:00");
    await panel(page).getByRole("button", { name: "Save" }).click();
    await expect(panel(page).getByRole("button", { name: "Edit record" })).toBeVisible();

    await page.goto("/portfolio");
    await expect(rowsOf(totals(page))).toHaveCount(2);
    await expect(totals(page).getByRole("row", { name: /agent-compute/ })).toContainText("1,500,000.5 tokens");
    const shown = await rowsOf(totals(page)).allTextContents();

    // Archived, it still counts, flagged; restored, it is as before.
    await page.goto(`/?record=${c}`);
    await act(page, "Archive");
    await page.goto("/portfolio");
    expect(await rowsOf(totals(page)).allTextContents()).toEqual(shown);
    await expect(page.locator("ul.portfolio")).toContainText("archived");
    await page.goto(`/records/${c}`);
    await page.getByRole("button", { name: "Restore" }).click();
    await expect(page.getByText("This record is archived")).toBeHidden();
    await page.goto("/portfolio");
    expect(await rowsOf(totals(page)).allTextContents()).toEqual(shown);
    await expect(page.locator("ul.portfolio")).not.toContainText("archived");

    // Usage is recorded as sourced, dated evidence, and pauses nothing.
    const bill = created(
      (await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { reference: { uri: "https://example.invalid/usage/december", label: "December usage export" } } }), "reference", "create", "--file", "-", "-o", "json")).stdout,
    );
    await horizonWith(
      JSON.stringify({
        idempotency_key: crypto.randomUUID(),
        mutation: {
          record_id: c,
          contribution: { kind: "observation", body: "Used 1,400,000 tokens so far.", provenance: { origin: "direct_statement", sources: [{ reference_id: bill, source_time: "2026-12-15T00:00:00Z" }] } },
        },
      }),
      "contribution",
      "add",
      "--file",
      "-",
    );
    expect((await read(c)).commitment?.state).toBe("active");

    // Pausing is explicit, and leaves the inquiry as it was.
    await page.goto(`/?record=${c}`);
    await act(page, "Pause commitment");
    await expect(panel(page)).toContainText("paused");
    expect((await read(q)).inquiry?.state).toBe("open");
    expect((await read(q)).meta.revision).toBe("1");
  });

  test("AC12 assesses an outcome on evidence, achieves it only when asked, and leaves another unknown", async ({ page }) => {
    await reset();
    const o = created(
      (
        await horizonWith(
          JSON.stringify({
            idempotency_key: crypto.randomUUID(),
            mutation: {
              record: {
                title: "Restores work unattended",
                outcome: {
                  desired_condition: "A restore needs no repair",
                  criteria: [
                    { id: "rehearsed", description: "A rehearsal restores the library" },
                    { id: "documented", description: "The steps are written down" },
                  ],
                },
              },
            },
          }),
          "record",
          "create",
          "--file",
          "-",
          "-o",
          "json",
        )
      ).stdout,
    );
    await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: o, expected_revision: 1, to: { outcome: "pursuing" } } }), "record", "transition", "--file", "-");
    const other = created((await horizon("outcome", "create", "--title", "A tidy shed", "--desired-condition", "Tools findable", "-o", "json")).stdout);
    // External work marked complete, linked, establishes nothing by itself.
    const ref = created((await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { reference: { uri: "skift:restore#9", label: "Restore script: done" } } }), "reference", "create", "--file", "-", "-o", "json")).stdout);
    await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { relation: { kind: "informs", source: { type: "reference", id: ref }, target: { type: "record", id: o } } } }), "relation", "create", "--file", "-");
    expect((await read(o)).outcome?.state).toBe("pursuing");

    // An assessment, criterion by criterion, with different findings for each.
    await page.goto(`/?record=${o}`);
    const assessments = section(page, "Assessments");
    await assessments.getByRole("button", { name: "Record assessment" }).click();
    await assessments.getByLabel("Judgment").selectOption({ label: "partly met" });
    await assessments.getByLabel("What was observed: A rehearsal restores the library").fill("Restored with one manual fix");
    await assessments.getByLabel("What was observed: The steps are written down").fill("Written and checked");
    await assessments.getByRole("button", { name: "Record assessment" }).click();
    await expect(assessments.locator("li.assessment").first()).toContainText("Restored with one manual fix");
    await expect(assessments.locator("li.assessment").first()).toContainText("Written and checked");
    expect((await read(o)).outcome?.state).toBe("pursuing");

    // A later assessment, then the achievement, explicitly.
    await assessments.getByRole("button", { name: "Record assessment" }).click();
    await assessments.getByLabel("Judgment").selectOption({ label: "met" });
    await assessments.getByLabel("What was observed: A rehearsal restores the library").fill("Restored with no repair");
    await assessments.getByRole("button", { name: "Record assessment" }).click();
    await expect(assessments.locator("li.assessment")).toHaveCount(2);
    await act(page, "Mark outcome achieved");
    await expect(panel(page)).toContainText("achieved");
    await expect(assessments.locator("li.assessment").nth(1)).toContainText("Restored with one manual fix");

    // The other outcome, without evidence, reads unknown rather than zero.
    await page.goto(`/?record=${other}`);
    await expect(section(page, "Assessments")).toContainText("Unknown is not zero");
  });

  test("AC18 labels demo content wherever it appears, and follows a history entry and back by keyboard", async ({ page }) => {
    await reset({ demo: true });
    for (const p of ["/", "/roadmap", "/exploration", "/inquiries", "/portfolio", "/history", "/search?q=adoption", "/context", "/areas"]) {
      await page.goto(p);
      await expect(page.getByRole("note").filter({ hasText: "fictional demo content" }), p).toBeVisible();
    }
    await page.goto("/history");
    const entry = page.locator("li.changeset .entries a").first();
    // The link names its record once the title is read.
    await expect(entry).toHaveText(/\w{3}/);
    const name = ((await entry.textContent()) ?? "").trim();
    await entry.focus();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
    await page.goBack();
    await expect(page.locator("#view-title")).toHaveText("History");
  });
});
