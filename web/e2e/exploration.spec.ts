import { expect, test, type Locator, type Page } from "@playwright/test";

import { horizon, horizonWith, reset } from "./control";

const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });
const rowOf = (where: Locator, title: string) => where.locator("li.direction-row").filter({ has: where.page().getByRole("link", { name: title, exact: true }) });

/** created is the ID of the resource a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: { record?: { id: string }; area?: { id: string } } }[] } };
  const r = out.result.resources[0]?.resource;
  const id = r?.record?.id ?? r?.area?.id;
  expect(id).toBeTruthy();
  return id ?? "";
}

/** lastChange is the newest ChangeSet, read through the CLI. */
async function lastChange(): Promise<{ procedure: string; entries: { resource: { id: string } }[] }> {
  const head = JSON.parse((await horizon("changes", "head", "-o", "json")).stdout) as { cursor: string };
  const after = String(Number(head.cursor) - 1);
  const listed = JSON.parse((await horizon("changes", "list", "--after-cursor", after, "-o", "json")).stdout) as {
    changesets: { procedure: string; entries: { resource: { id: string } }[] }[];
  };
  const last = listed.changesets.at(-1);
  expect(last).toBeTruthy();
  return last ?? { procedure: "", entries: [] };
}

test.describe("Exploration", () => {
  test("captures a possibility with only a title, sets it aside, finds it again, and adopts it as a new inquiry, keeping its ID", async ({ page }) => {
    await reset();
    await page.goto("/exploration");
    await page.getByRole("button", { name: "New possibility" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Title").fill("A tide-pool field guide");
    await dialog.getByRole("button", { name: /^Create/ }).click();
    await expect(panel(page).getByRole("heading", { name: "A tide-pool field guide" })).toBeVisible();
    const id = new URL(page.url()).searchParams.get("record") ?? "";
    expect(id).toMatch(/^[0-9A-Z]{26}$/);

    // Unassigned is fine: it is listed, and in no area.
    const possibilities = page.getByRole("region", { name: "Possibilities" });
    const row = rowOf(possibilities, "A tide-pool field guide");
    await expect(row).toContainText("No area");
    await expect(row).toContainText("0 relations");
    // A depth-1 count stops at its depth by design; that is not a cut.
    await expect(page.getByText("some relation counts may be low")).toHaveCount(0);
    await expect(rowOf(page.locator(".section").filter({ hasText: "In no area" }), "A tide-pool field guide")).toBeVisible();

    await row.getByRole("button", { name: "Set aside A tide-pool field guide" }).click();
    await expect(row).toContainText("set aside");

    // Found again through search.
    await page.getByRole("searchbox", { name: "Search" }).fill("tide-pool");
    await page.getByRole("searchbox", { name: "Search" }).press("Enter");
    await expect(page.getByRole("link", { name: "A tide-pool field guide" })).toBeVisible();

    // Adopt as a new inquiry: created and adopted in one ChangeSet.
    await page.goto("/exploration");
    await rowOf(page.getByRole("region", { name: "Possibilities" }), "A tide-pool field guide").getByRole("button", { name: "Adopt A tide-pool field guide" }).click();
    const adopt = page.getByRole("dialog");
    await adopt.getByLabel("Or create a new record for it to become").selectOption({ label: "A new inquiry" });
    await adopt.getByLabel("Title of the new inquiry").fill("What would the guide need?");
    await adopt.getByLabel("Question").fill("Which species are worth a page?");
    await adopt.getByRole("button", { name: /Adopt/ }).click();
    await expect(adopt).toBeHidden();

    const change = await lastChange();
    expect(change.procedure).toBe("ApplyChangeSet");
    expect(change.entries).toHaveLength(2);
    await page.goto(`/?record=${id}`);
    await expect(panel(page).getByRole("heading", { name: "A tide-pool field guide" })).toBeVisible();
    await expect(panel(page)).toContainText("adopted");
    await expect(panel(page).getByRole("link", { name: "What would the guide need?" })).toBeVisible();
  });

  test("leaves nothing behind when the service refuses an adoption, and moves rows one step at a time", async ({ page }) => {
    await reset();
    const p = created((await horizon("possibility", "create", "--title", "A seed library")).stdout);
    await horizon("interest", "create", "--title", "Seed saving");
    await page.goto("/exploration");
    const ideas = page.getByRole("region", { name: "Possibilities" });
    await rowOf(ideas, "A seed library").getByRole("button", { name: "Adopt A seed library" }).click();
    const adopt = page.getByRole("dialog");
    await adopt.getByLabel("Or create a new record for it to become").selectOption({ label: "A new outcome" });
    await adopt.getByLabel("Title of the new outcome").fill("A working seed library");
    await adopt.getByLabel("Desired condition").fill("Neighbors swap seeds each spring");
    // Meanwhile it is rejected elsewhere, and a rejected possibility cannot be adopted.
    const rejected = JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: p, expected_revision: 1, to: { possibility: "rejected" } } });
    await horizonWith(rejected, "record", "transition", "--file", "-");
    await adopt.getByRole("button", { name: /Adopt/ }).click();
    await expect(adopt.getByRole("alert")).toBeVisible();
    const found = JSON.parse((await horizon("search", "A working seed library", "-o", "json")).stdout) as { hits?: unknown[] };
    expect(found.hits ?? []).toHaveLength(0);
    await adopt.getByRole("button", { name: "Cancel" }).click();

    const interests = page.getByRole("region", { name: "Interests" });
    await rowOf(interests, "Seed saving").getByRole("button", { name: "Let it rest Seed saving" }).click();
    await expect(rowOf(interests, "Seed saving")).toContainText("dormant");
    await rowOf(interests, "Seed saving").getByRole("button", { name: "Take it up again Seed saving" }).click();
    await expect(rowOf(interests, "Seed saving")).toContainText("active");
  });

  test("answers or closes an inquiry with no work created and no other record changed", async ({ page }) => {
    await reset();
    const q = created((await horizon("inquiry", "create", "--title", "Is the well water safe?", "--question", "What does the test say?")).stdout);
    const o = created((await horizon("outcome", "create", "--title", "Drink well water", "--desired-condition", "Safe to drink")).stdout);
    await page.goto(`/?record=${q}`);
    await panel(page).getByRole("button", { name: "Mark inquiry answered" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Mark inquiry answered" }).click();
    await expect(panel(page)).toContainText("answered");

    const change = await lastChange();
    expect(change.entries.map((e) => e.resource.id)).toEqual([q]);
    const outcome = JSON.parse((await horizonWith(JSON.stringify({ ref: { type: "record", id: o } }), "get", "--file", "-", "-o", "json")).stdout) as {
      resource: { record: { meta: { revision: string | number } } };
    };
    expect(String(outcome.resource.record.meta.revision)).toBe("1");
    const portfolio = JSON.parse((await horizon("portfolio", "show", "-o", "json")).stdout) as { commitments?: unknown[] };
    expect(portfolio.commitments ?? []).toHaveLength(0);

    // An answered inquiry may only reopen (docs/domain-model.md §5), so another, open one is closed.
    const q2 = created((await horizon("inquiry", "create", "--title", "Is a filter needed?", "--question", "Which one?")).stdout);
    await page.goto(`/?record=${q2}`);
    await panel(page).getByRole("button", { name: "Close inquiry" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Close inquiry" }).click();
    await expect(panel(page)).toContainText("closed");
    expect((await lastChange()).entries.map((e) => e.resource.id)).toEqual([q2]);
  });
});

/** seedThinking lays two areas' contributions, tagged by mode, with sources and source times, in one ChangeSet. */
async function seedThinking() {
  const garden = created((await horizon("area", "create", "--name", "Garden")).stdout);
  const kitchen = created((await horizon("area", "create", "--name", "Kitchen")).stdout);
  const beds = created((await horizon("inquiry", "create", "--title", "Raised beds?", "--question", "Are they worth it?", "--area", garden)).stdout);
  const oven = created((await horizon("inquiry", "create", "--title", "A new oven?", "--question", "Gas or induction?", "--area", kitchen)).stdout);
  const contribution = (record: string, kind: string, body: string, tag: string, locator: string, when: string) => ({
    add_contribution: {
      record_id: record,
      contribution: {
        kind,
        body,
        tags: [tag],
        provenance: {
          attributed_to: { name: "A helper agent", kind: "agent" },
          sources: [{ reference_id: "talk", locator, source_time: when }],
        },
      },
    },
  });
  const request = {
    idempotency_key: crypto.randomUUID(),
    mutations: [
      { create_reference: { alias: "talk", reference: { uri: "https://example.invalid/conversations/weekend", label: "A weekend conversation" } } },
      { create_reference: { alias: "notes", reference: { uri: "https://example.invalid/notes/october", label: "October notes", source_time: "2026-10-15T09:00:00Z" } } },
      {
        add_contribution: {
          record_id: beds,
          contribution: { kind: "observation", body: "The old bed rotted in a wet October.", tags: ["mode:recall"], provenance: { sources: [{ reference_id: "notes" }] } },
        },
      },
      contribution(beds, "finding", "Raised beds warm up earlier in spring.", "mode:explore", "turn 4", "2026-11-02T10:00:00Z"),
      contribution(oven, "question", "Would induction need new pans?", "mode:explore", "turn 9", "2026-11-02T10:20:00Z"),
      contribution(oven, "reflection", "Induction it is, if the pans fit.", "mode:decide", "turn 12", "2026-11-02T10:40:00Z"),
    ],
  };
  await horizonWith(JSON.stringify(request), "changes", "apply", "--file", "-");
  return { garden, kitchen, beds, oven };
}

test.describe("Activity", () => {
  test("filters contributions by a tag, globally and within one area, with their sources and both times", async ({ page }) => {
    await reset();
    const { garden } = await seedThinking();
    await page.goto("/exploration/activity?tag=mode%3Aexplore");
    const items = page.locator("ol.activity > li");
    await expect(items).toHaveCount(2);
    await expect(items.first()).toContainText("Raised beds warm up earlier in spring.");
    await expect(items.first()).toContainText("Tagged by its author:");
    await expect(items.first()).toContainText("Source: A weekend conversation");
    await expect(items.first()).toContainText("turn 4");
    await expect(items.first()).toContainText("the cited passage is dated");
    await expect(items.first()).toContainText("Recorded in horizon");
    await expect(page.getByText("Induction it is")).toHaveCount(0);

    // Within one area.
    await page.goto(`/exploration/activity?tag=mode%3Aexplore&area=${garden}`);
    await expect(items).toHaveCount(1);
    await expect(items.first()).toContainText("Raised beds");

    // A tag on an item filters by it; the subject opens from there.
    await page.goto("/exploration/activity");
    await expect(items).toHaveCount(4);
    await items.filter({ hasText: "Induction it is" }).getByRole("button", { name: "mode:decide" }).click();
    await expect(page).toHaveURL(/mode%3Adecide/);
    await expect(items).toHaveCount(1);
    await items.first().getByRole("link", { name: "A new oven?" }).click();
    await expect(panel(page).getByRole("heading", { name: "A new oven?" })).toBeVisible();
  });

  test("filters by the period a source is dated, its whole last day, by the reference's date when the citation gives none, and by subject", async ({ page }) => {
    await reset();
    await seedThinking();
    const items = page.locator("ol.activity > li");
    // The cited passages are dated 2 November; "through" that day includes all of it.
    await page.goto("/exploration/activity?from=2026-11-02&to=2026-11-02");
    await expect(items).toHaveCount(3);
    await page.goto("/exploration/activity?from=2026-11-03");
    await expect(items).toHaveCount(0);
    // The October observation's citation gives no time; its reference is dated 15 October.
    await page.goto("/exploration/activity?from=2026-10-01&to=2026-10-31");
    await expect(items).toHaveCount(1);
    await expect(items.first()).toContainText("the source is dated");
    await expect(items.first()).toContainText("Recorded in horizon");

    // A reversed range is caught before it is sent.
    await page.getByLabel("Source dated from").fill("2026-11-10");
    await page.getByLabel("through").fill("2026-11-01");
    await page.getByRole("button", { name: "Filter", exact: true }).click();
    await expect(page.getByRole("alert")).toContainText("The end date is before the start date.");

    await page.goto("/exploration/activity");
    await items.filter({ hasText: "Induction it is" }).getByRole("button", { name: /^Only this subject/ }).click();
    await expect(items).toHaveCount(2);
    await expect(page.getByText(/about A new oven\?/)).toBeVisible();
  });
});

test.describe("An inquiry page", () => {
  test("leads with the latest synthesis, labeled with its author, date, and sources, one step from every contribution", async ({ page }) => {
    await reset();
    const { oven } = await seedThinking();
    const synthesis = {
      idempotency_key: crypto.randomUUID(),
      mutation: {
        record_id: oven,
        contribution: {
          kind: "synthesis",
          body: "So far: induction, if the pans fit.",
          provenance: { attributed_to: { name: "A summarizing agent", kind: "agent" } },
        },
      },
    };
    await horizonWith(JSON.stringify(synthesis), "contribution", "add", "--file", "-");
    await page.goto(`/records/${oven}`);
    const lead = page.locator("section.inquiry-lead");
    await expect(lead.getByRole("heading", { name: "Latest synthesis" })).toBeVisible();
    await expect(lead).toContainText("An interpretation by A summarizing agent (agent), written");
    await expect(lead).toContainText("So far: induction, if the pans fit.");
    await expect(lead).toContainText("It cites no source.");

    // A later synthesis leads; superseding it, its replacement leads, and the first still stands beside it.
    const later = { ...synthesis, idempotency_key: crypto.randomUUID(), mutation: { ...synthesis.mutation, contribution: { ...synthesis.mutation.contribution, body: "Induction, decided." } } };
    const added = JSON.parse((await horizonWith(JSON.stringify(later), "contribution", "add", "--file", "-")).stdout) as {
      result: { resources: { resource: { contribution: { id: string } } }[] };
    };
    const replaced = added.result.resources[0]?.resource.contribution.id ?? "";
    const correction = {
      idempotency_key: crypto.randomUUID(),
      mutation: { contribution_id: replaced, replacement: { kind: "synthesis", body: "Induction, once the pans are checked.", provenance: { attributed_to: { name: "A careful agent", kind: "agent" } } } },
    };
    await horizonWith(JSON.stringify(correction), "contribution", "supersede", "--file", "-");
    await expect(lead).toContainText("Induction, once the pans are checked.");
    await expect(lead).toContainText("An interpretation by A careful agent (agent)");
    await expect(lead).toContainText("it replaces an earlier synthesis; one other current synthesis stands beside it");
    await lead.getByRole("button", { name: "See all 4 current contributions and 1 replaced, by kind" }).click();
    await expect(page.getByRole("heading", { name: "Contributions" })).toBeFocused();
    await expect(page.getByRole("heading", { name: "Questions (1)" })).toBeVisible();
  });
});
