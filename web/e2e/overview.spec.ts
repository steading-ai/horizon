import { expect, test, type Locator, type Page } from "@playwright/test";

import { horizon, reset } from "./control";

const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });
// A section's heading may carry its count, as "Interests (20)".
const section = (page: Page, name: string) =>
  page.locator(".section").filter({ has: page.getByRole("heading", { name: new RegExp(`^${name}( \\(\\d+\\))?$`) }) });
const row = (where: Locator, title: string) => where.getByRole("listitem").filter({ has: where.page().getByRole("link", { name: title, exact: true }) }).first();

/** created is the ID of the record a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: { record: { id: string } } }[] } };
  const id = out.result.resources[0]?.resource.record.id;
  expect(id).toBeTruthy();
  return id ?? "";
}

/** areaId is the ID of the area with a name. */
async function areaId(name: string): Promise<string> {
  const out = JSON.parse((await horizon("area", "list", "-o", "json")).stdout) as { areas: { area: { id: string; name: string } }[] };
  const found = out.areas.find((e) => e.area.name === name);
  expect(found, `an area named ${name}`).toBeTruthy();
  return found?.area.id ?? "";
}

/** titles are the overview's row titles, top to bottom. */
async function titles(page: Page): Promise<string[]> {
  return page.locator(".direction-row .row-title").allTextContents();
}

test.describe("The overview", () => {
  test("names what is pursued, selected, committed, assessed, and decided, from the overview alone", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");

    const pinned = section(page, "Pinned direction");
    await expect(pinned.getByRole("link", { name: "Enable independent adoption", exact: true })).toBeVisible();
    await expect(pinned.getByRole("link", { name: "Use Horizon to recover and change direction", exact: true })).toBeVisible();
    const pursuing = section(page, "Pursuing outcomes");
    await expect(pursuing.getByRole("link", { name: "Demonstrate an unattended restore", exact: true })).toBeVisible();

    // The latest assessment sits beside its outcome, against the criterion's target.
    const adoption = row(pinned, "Enable independent adoption");
    await expect(adoption).toContainText("Latest assessment: partly met");
    await expect(adoption).toContainText("2 users observed; target at least 10 users");
    await expect(adoption).toContainText("Platform · Community");
    await expect(adoption).toContainText("Committed: Invest in independent adoption through Prioritize a hosted entry point");

    await expect(section(page, "Selected approaches").getByRole("link", { name: "Verify restores before automating them", exact: true })).toBeVisible();
    const investments = section(page, "Active investments");
    for (const t of ["Invest in independent adoption", "Rehearse a recovery path", "Exercise the complete Horizon concept"]) {
      await expect(investments.locator(".direction").first().getByRole("link", { name: t, exact: true })).toBeVisible();
    }
    await expect(investments.getByRole("heading", { name: "Paused" })).toBeVisible();
    await expect(row(investments, "Investigate representation tradeoffs")).toContainText("paused");
    await expect(section(page, "Recent decisions")).toContainText("Replace the personally operated approach with a hosted starting point.");

    // An outcome nothing is committed to says so plainly.
    await expect(row(pinned, "Keep household records recoverable")).toContainText("Unallocated: no active or paused commitment");

    // In an area, an outcome invested in through a strategy that lies in another area is still allocated.
    await page.goto(`/?area=${await areaId("Community")}`);
    await expect(row(section(page, "Pinned direction"), "Enable independent adoption")).toContainText(
      "Committed: Invest in independent adoption through Prioritize a hosted entry point",
    );

    // Narrowed to an area with its descendants, an inquiry opens without losing the area.
    const steading = await areaId("Steading");
    await page.goto(`/?area=${steading}&descendants=true`);
    await expect(page.getByTestId("scope-name")).toHaveText("Steading");
    await expect(section(page, "Pursuing outcomes").getByRole("link", { name: "A composable agent engineering ecosystem", exact: true })).toBeVisible();
    await expect(page.getByRole("link", { name: "Keep household records recoverable", exact: true })).toHaveCount(0);
    await page.locator("details.exploration summary").click();
    await page.locator("details.exploration").getByRole("link", { name: "Representing exploration and direction", exact: true }).click();
    await expect(panel(page).getByRole("heading", { name: "Representing exploration and direction" })).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`area=${steading}.*descendants=true|descendants=true.*area=${steading}`));
    await expect(page.getByTestId("scope-name")).toHaveText("Steading");
  });

  test("never shows a proposed commitment as active, nor a possibility as an action item", async ({ page }) => {
    await reset();
    const outcome = created((await horizon("outcome", "create", "--title", "Keep the garden watered", "--desired-condition", "The beds stay moist")).stdout);
    await horizon("commitment", "create", "--title", "Install a drip line", "--target-id", outcome, "--scope", "Lay and test the line");
    await horizon("possibility", "create", "--title", "A rain barrel");
    await page.goto("/");

    const investments = section(page, "Active investments");
    await expect(investments).toContainText("No commitment is active in this scope.");
    await expect(page.getByRole("link", { name: "Install a drip line", exact: true }).and(page.locator(".row-title"))).toHaveCount(0);
    await expect(row(page.locator(".section"), "Keep the garden watered")).toContainText("Unallocated");

    const exploration = page.locator("details.exploration");
    await expect(exploration).toContainText("kept for considering, not for finishing");
    await exploration.locator("summary").click();
    const possibility = row(exploration, "A rain barrel");
    await expect(possibility).toContainText("possibility");
    await expect(possibility).toContainText("open");
    await expect(possibility.getByRole("button")).toHaveCount(0);
    await expect(possibility.getByRole("checkbox")).toHaveCount(0);
  });

  test("still counts an archived active commitment, and says it is archived", async ({ page }) => {
    await reset({ demo: true });
    const listed = JSON.parse((await horizon("context", "--sections", "commitments", "-o", "json")).stdout) as {
      sections: { items: { resource: { record: { id: string; title: string; meta: { revision: string | number } } } }[] }[];
    };
    const invest = listed.sections[0]?.items.map((i) => i.resource.record).find((r) => r.title === "Invest in independent adoption");
    expect(invest).toBeTruthy();
    await horizon("record", "archive", "--record-id", invest?.id ?? "", "--expected-revision", String(invest?.meta.revision ?? ""));
    await page.goto("/");
    const kept = row(section(page, "Active investments"), "Invest in independent adoption");
    await expect(kept).toContainText("archived, still counted");
    await expect(row(section(page, "Pinned direction"), "Enable independent adoption")).toContainText("Committed: Invest in independent adoption");

    // The return context lists and flags it the same way.
    await page.goto("/context");
    await expect(row(section(page, "Commitments"), "Invest in independent adoption")).toContainText("archived, still counted");
  });

  test("orders its rows the same way on every load of the same data", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "Pinned direction" })).toBeVisible();
    const first = await titles(page);
    expect(first.length).toBeGreaterThan(10);
    for (let i = 0; i < 2; i++) {
      await page.reload();
      await expect(page.getByRole("heading", { name: "Pinned direction" })).toBeVisible();
      expect(await titles(page)).toEqual(first);
    }
  });

  test("opens a row beside itself without losing its place", async ({ page }) => {
    await reset({ demo: true });
    await page.setViewportSize({ width: 1360, height: 640 });
    await page.goto("/");
    // A row well down the overview, which the panel's arrival would rewrap and move.
    const target = section(page, "Active investments").getByRole("link", { name: "Rehearse a recovery path", exact: true });
    await target.scrollIntoViewIfNeeded();
    expect(await page.locator(".canvas").evaluate((e) => e.scrollTop)).toBeGreaterThan(0);
    const before = (await target.boundingBox())?.y ?? -1;
    await target.click();
    await expect(panel(page).getByRole("heading", { name: "Rehearse a recovery path" })).toBeVisible();
    await expect(target).toBeInViewport();
    expect(Math.abs(((await target.boundingBox())?.y ?? -100) - before)).toBeLessThanOrEqual(2);
  });
});

test.describe("The return context", () => {
  test("states its scope, snapshot, evidence dates, and what changed since a date", async ({ page }) => {
    await reset({ demo: true });
    const sketching = await areaId("Sketching");
    await page.goto(`/?area=${sketching}`);
    await page.getByRole("link", { name: "Return to this area" }).click();
    await expect(page.getByRole("heading", { name: "Return to this area", level: 1 })).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`/context\\?.*area=${sketching}`));

    const facts = page.locator(".context-facts");
    await expect(facts).toContainText("Sketching");
    await expect(facts).toContainText(/Read at\s*change \d+/);
    await expect(facts).toContainText("Up to 20 items a section");
    await expect(page.getByText("nothing was left out")).toBeVisible();

    // The paused inquiry comes back with its question, and the agent's synthesis as an attributed interpretation.
    const questions = section(page, "Unresolved questions");
    await expect(row(questions, "Finding a useful sketching practice")).toContainText("paused");
    const interpretations = section(page, "Interpretations");
    await expect(interpretations).toContainText("By demo-agent (agent)");
    await expect(interpretations).toContainText("Fictional strategy review");
    await expect(section(page, "References")).toContainText("source dated");

    // What changed since a date, including a change made after the page opened.
    const yesterday = new Date(Date.now() - 24 * 3600 * 1000);
    const date = `${String(yesterday.getFullYear())}-${String(yesterday.getMonth() + 1).padStart(2, "0")}-${String(yesterday.getDate()).padStart(2, "0")}`;
    await page.getByLabel("Show what changed since").fill(date);
    await page.getByRole("button", { name: "Show changes" }).click();
    await expect(page).toHaveURL(new RegExp(`since=${date}`));
    await expect(facts).toContainText("Changes since");
    const changed = section(page, "What changed");
    await expect(changed).toContainText("Seed the fictional demo");
    await horizon("interest", "create", "--title", "Watercolour washes", "--area", sketching, "--rationale", "A new interest after the pause");
    await expect(changed).toContainText("A new interest after the pause");
    await expect(section(page, "Interests").getByRole("link", { name: "Watercolour washes" })).toBeVisible();

    await page.getByRole("button", { name: "Stop showing changes" }).click();
    await expect(page.getByRole("heading", { name: "What changed" })).toHaveCount(0);
  });

  test("says what its budget left out", async ({ page }) => {
    await reset();
    for (let i = 1; i <= 21; i++) await horizon("interest", "create", "--title", `Interest ${String(i)}`);
    await page.goto("/context");
    await expect(page.getByRole("note")).toContainText("a section held more than its item budget");
    const interests = section(page, "Interests");
    await expect(interests.getByRole("listitem")).toHaveCount(20);
    await expect(interests).toContainText("One more item was left out by the budget.");
  });
});
