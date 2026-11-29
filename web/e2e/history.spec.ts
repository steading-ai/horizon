import { expect, test, type Page } from "@playwright/test";

import { horizon, horizonWith, reset } from "./control";

const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });

/** apply runs a ChangeSet through the CLI, and is the aliases it mapped. */
async function apply(mutations: object[], rationale = "") {
  const out = JSON.parse((await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), rationale, mutations }), "changes", "apply", "--file", "-")).stdout) as {
    result: { aliases?: { alias: string; resource: { id: string } }[] };
  };
  return (alias: string) => out.result.aliases?.find((a) => a.alias === alias)?.resource.id ?? "";
}

test.describe("History", () => {
  test("lists a ChangeSet once with every change in it, its writer and client apart from whom it is attributed to", async ({ page }) => {
    await reset();
    await apply(
      [
        { create_record: { alias: "a", record: { title: "Plant the beans", inquiry: { question: "When?" } } } },
        { create_record: { alias: "b", record: { title: "Build a trellis", possibility: {} } } },
        {
          add_contribution: {
            record_id: "a",
            contribution: { kind: "finding", body: "After the last frost.", tags: ["mode:explore"], provenance: { attributed_to: { name: "A garden agent", kind: "agent" } } },
          },
        },
      ],
      "One planting plan",
    );
    await page.goto("/history");
    const sets = page.locator("li.changeset");
    await expect(sets).toHaveCount(1);
    const set = sets.first();
    await expect(set).toContainText("One planting plan");
    await expect(set).toContainText(/Written by .+ \(signed in\) through cli/);
    await expect(set.locator("ul.entries > li")).toHaveCount(3);
    await expect(set).toContainText("a new resource: create record Plant the beans");
    await expect(set).toContainText("a contribution, a historical record: add contribution on Plant the beans");
    await expect(set).toContainText("attributed to A garden agent (agent)");

    // A tag filter keeps the ChangeSets that wrote contributions carrying it.
    await page.goto("/history?tag=%5B%22mode%3Adecide%22%5D");
    await expect(page.getByText("Nothing in this scope has been written with those tags.")).toBeVisible();
  });

  test("of an area holds only what concerned it", async ({ page }) => {
    await reset();
    const area = (JSON.parse((await horizon("area", "create", "--name", "Garden")).stdout) as { result: { resources: { resource: { area: { id: string } } }[] } }).result
      .resources[0]?.resource.area.id;
    await horizon("interest", "create", "--title", "Inside the garden", "--area", area ?? "");
    await horizon("interest", "create", "--title", "Somewhere else");
    await page.goto(`/history?area=${area ?? ""}`);
    await expect(page.locator("li.changeset")).toHaveCount(2);
    await expect(page.getByText("Somewhere else")).toHaveCount(0);
  });

  test("goes to a record's page from an entry, and back to where it was", async ({ page }) => {
    await reset();
    for (let i = 1; i <= 25; i++) await horizon("interest", "create", "--title", `Interest ${String(i)}`);
    await page.setViewportSize({ width: 1360, height: 600 });
    await page.goto("/history");
    const link = page.locator("li.changeset").nth(18).getByRole("link", { name: "Interest 7" });
    await link.scrollIntoViewIfNeeded();
    const canvas = page.locator(".canvas");
    const before = await canvas.evaluate((e) => e.scrollTop);
    expect(before).toBeGreaterThan(0);
    await link.click();
    await expect(page.getByRole("heading", { name: "Interest 7", level: 1 })).toBeVisible();
    await page.goBack();
    await expect(page.getByRole("heading", { name: "History", level: 1 })).toBeVisible();
    await expect.poll(() => canvas.evaluate((e) => e.scrollTop)).toBeGreaterThan(before - 5);
    await expect(link).toBeInViewport();
  });
});

test.describe("A record's history", () => {
  test("restores revision 1 as a new revision, and keeps the revisions since", async ({ page }) => {
    await reset();
    const id = (await apply([{ create_record: { alias: "o", record: { title: "First title", outcome: { desired_condition: "One" } } } }]))("o");
    for (const [rev, title] of [
      [1, "Second title"],
      [2, "Third title"],
    ] as const) {
      await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: id, expected_revision: rev, patch: { title }, update_mask: "title" } }), "record", "update", "--file", "-");
    }
    await page.goto(`/?record=${id}`);
    await panel(page).getByRole("button", { name: "Show its 3 revisions" }).click();
    const revisions = panel(page).locator("li.revision");
    await expect(revisions).toHaveCount(3);
    await expect(revisions.nth(1)).toContainText("Second title");
    await revisions.nth(2).getByRole("button", { name: "Restore this version's content (revision 1)" }).click();
    await expect(panel(page).getByRole("heading", { name: "First title" })).toBeVisible();
    await expect(revisions).toHaveCount(4);
    await expect(revisions.first()).toContainText("Revision 4");
    await expect(revisions.first()).toContainText("Restored the content of revision 1");
    await expect(revisions.nth(1)).toContainText("Revision 3");
    await expect(revisions.nth(2)).toContainText("Revision 2");
  });

  test("shows what a payload edit and a state change changed, before and after", async ({ page }) => {
    await reset();
    const id = (await apply([{ create_record: { alias: "o", record: { title: "A goal", outcome: { desired_condition: "One" } } } }]))("o");
    await horizonWith(
      JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: id, expected_revision: 1, patch: { outcome: { desired_condition: "Two" } }, update_mask: "outcome.desired_condition" } }),
      "record",
      "update",
      "--file",
      "-",
    );
    await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: id, expected_revision: 2, to: { outcome: "pursuing" } } }), "record", "transition", "--file", "-");
    await page.goto(`/?record=${id}`);
    await panel(page).getByRole("button", { name: "Show its 3 revisions" }).click();
    const revisions = panel(page).locator("li.revision");
    await expect(revisions.nth(0).getByRole("row", { name: /State/ })).toContainText("proposedpursuing");
    await expect(revisions.nth(1).getByRole("row", { name: /Desired condition/ })).toContainText("OneTwo");
    await expect(revisions.nth(1).getByRole("cell", { name: "changed", exact: true })).toHaveCount(0);
  });
});

test.describe("Search", () => {
  test("finds by words and filters, and a neighborhood says when it is cut short and goes on", async ({ page }) => {
    await reset();
    const mutations: object[] = [{ create_record: { alias: "hub", record: { title: "The busy hub", interest: {} } } }];
    for (let i = 0; i < 30; i++) {
      mutations.push({ create_record: { alias: `n${String(i)}`, record: { title: `Spoke ${String(i)}`, interest: {} } } });
      mutations.push({ create_relation: { relation: { kind: "relates_to", source: { type: "record", id: "hub" }, target: { type: "record", id: `n${String(i)}` } } } });
    }
    await apply(mutations);
    await page.goto("/search?q=busy");
    const hit = page.getByRole("list", { name: "Results" }).locator("li").first();
    await expect(hit).toContainText("The busy hub");
    await expect(hit).toContainText("title:");
    await hit.getByRole("button", { name: "Show its neighborhood of The busy hub" }).click();
    const note = hit.getByRole("note");
    await expect(note).toContainText("This is not the whole neighborhood: it stopped at 25 resources");
    const shown = hit.locator(".neighborhood li");
    const first = await shown.count();
    await note.getByRole("button", { name: "Continue from where it stopped" }).click();
    await expect.poll(() => shown.count()).toBeGreaterThan(first);
    const second = await shown.count();
    // A change elsewhere refreshes the results, and the walk stays as it was.
    await horizon("interest", "create", "--title", "Unrelated");
    await page.waitForTimeout(2500);
    expect(await shown.count()).toBe(second);

    // A kind filter that excludes it leaves nothing, and says how to clear it.
    await page.goto('/search?q=busy&kinds=["outcome"]');
    await expect(page.getByText(/Nothing matches in any area with these filters/)).toBeVisible();
    await page.getByRole("button", { name: "Clear the filters" }).click();
    await expect(page.getByRole("list", { name: "Results" })).toContainText("The busy hub");
    // One kind offers its states; a non-record type sets the record filters aside.
    await page.getByLabel("interest").check();
    await page.getByLabel("dormant").check();
    await expect(page.getByText(/Nothing matches/)).toBeVisible();
    await page.getByLabel("contributions").check();
    await expect(page.getByLabel("outcome")).toBeDisabled();
  });
});
