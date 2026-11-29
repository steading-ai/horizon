import { expect, test, type Locator, type Page } from "@playwright/test";

import { horizon, horizonWith, reset } from "./control";

/** created is the ID of the resource a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: { record?: { id: string }; area?: { id: string } } }[] } };
  const r = out.result.resources[0]?.resource;
  const id = r?.record?.id ?? r?.area?.id;
  expect(id).toBeTruthy();
  return id ?? "";
}

/** placeGlobally puts a subject on the global roadmap under a horizon. */
async function placeGlobally(subject: string, horizonLabel: string) {
  const request = { idempotency_key: crypto.randomUUID(), mutation: { subject_id: subject, scope: { global: {} }, create_if_absent: {}, horizon: horizonLabel } };
  await horizonWith(JSON.stringify(request), "roadmap", "place", "--file", "-");
}

const horizonOf = (page: Page, label: string) => page.locator("section.horizon").filter({ has: page.getByRole("heading", { name: new RegExp(`^${label} \\(\\d+\\)$`) }) });
const rowOf = (where: Locator, title: string) => where.locator("li.roadmap-row").filter({ has: where.page().getByRole("link", { name: title, exact: true }) });
const titlesIn = (where: Locator) => where.locator("li.roadmap-row .row-title").allTextContents();

/** keyboardArrange opens a subject's Arrange controls and presses a button in them, by keyboard alone. */
async function keyboardArrange(page: Page, title: string, button: string) {
  await page.getByRole("button", { name: `Arrange ${title}` }).focus();
  await page.keyboard.press("Enter");
  const panel = page.getByRole("group", { name: `Arrange ${title} in this view` });
  await expect(panel).toBeVisible();
  const target = panel.getByRole("button", { name: button, exact: true });
  // Tab until the button has focus, as a keyboard user would.
  for (let i = 0; i < 20 && !(await target.evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press("Tab");
  await expect(target).toBeFocused();
  await page.keyboard.press("Enter");
}

test.describe("The roadmap", () => {
  test("moves and reorders by keyboard alone, and another session sees it without a reload", async ({ page, browser }) => {
    await reset();
    const a = created((await horizon("outcome", "create", "--title", "Alpha", "--desired-condition", "a")).stdout);
    const b = created((await horizon("outcome", "create", "--title", "Bravo", "--desired-condition", "b")).stdout);
    await placeGlobally(a, "Now");
    await placeGlobally(b, "Now");
    const other = await (await browser.newContext()).newPage();
    await other.goto("/roadmap");
    await expect.poll(() => titlesIn(horizonOf(other, "Now"))).toEqual(["Alpha", "Bravo"]);

    await page.goto("/roadmap");
    await keyboardArrange(page, "Bravo", "Move up");
    await expect.poll(() => titlesIn(horizonOf(page, "Now"))).toEqual(["Bravo", "Alpha"]);
    await expect(page.getByRole("button", { name: "Arrange Bravo" })).toBeFocused();

    await keyboardArrange(page, "Alpha", "Move to Next");
    await expect(rowOf(horizonOf(page, "Next"), "Alpha")).toBeVisible();

    // The other session follows the change log; it never reloads.
    await expect(rowOf(horizonOf(other, "Next"), "Alpha")).toBeVisible();
    await expect.poll(() => titlesIn(horizonOf(other, "Now"))).toEqual(["Bravo"]);

    await page.reload();
    await expect(rowOf(horizonOf(page, "Next"), "Alpha")).toBeVisible();
  });

  test("pins first, and reorders below a pin among what is not pinned", async ({ page }) => {
    await reset();
    for (const t of ["Alpha", "Bravo", "Charlie"]) {
      await placeGlobally(created((await horizon("outcome", "create", "--title", t, "--desired-condition", t)).stdout), "Now");
    }
    await page.goto("/roadmap");
    await expect.poll(() => titlesIn(horizonOf(page, "Now"))).toEqual(["Alpha", "Bravo", "Charlie"]);
    await keyboardArrange(page, "Charlie", "Pin");
    await expect.poll(() => titlesIn(horizonOf(page, "Now"))).toEqual(["Charlie", "Alpha", "Bravo"]);
    await expect(rowOf(horizonOf(page, "Now"), "Charlie")).toContainText("Pinned");
    // Bravo crosses Alpha, not the pinned Charlie above it.
    await keyboardArrange(page, "Bravo", "Move up");
    await expect.poll(() => titlesIn(horizonOf(page, "Now"))).toEqual(["Charlie", "Bravo", "Alpha"]);
    await keyboardArrange(page, "Charlie", "Unpin");
    await expect.poll(() => titlesIn(horizonOf(page, "Now"))).toEqual(["Bravo", "Alpha", "Charlie"]);

    // Escape closes the controls and puts focus back on their button.
    await page.getByRole("button", { name: "Arrange Alpha" }).click();
    await page.getByRole("group", { name: "Arrange Alpha in this view" }).getByRole("button", { name: "Pin", exact: true }).focus();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("group", { name: "Arrange Alpha in this view" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Arrange Alpha" })).toBeFocused();
  });

  test("arranges a parent's own roadmap when its view includes descendants", async ({ page }) => {
    await reset();
    const parent = created((await horizon("area", "create", "--name", "Parent")).stdout);
    const child = created((await horizon("area", "create", "--name", "Child", "--parent-id", parent)).stdout);
    const o = created((await horizon("outcome", "create", "--title", "In the child", "--desired-condition", "x", "--area", child)).stdout);
    await placeGlobally(o, "Later");
    await page.goto(`/roadmap?area=${parent}&descendants=true`);
    const row = rowOf(horizonOf(page, "Later"), "In the child");
    await expect(row).toContainText("Global placement");
    await row.getByRole("button", { name: "Arrange In the child" }).click();
    await expect(page.getByRole("group", { name: "Arrange In the child in this view" })).toContainText("To reorder it, choose Arrange here first");
    await page.getByRole("button", { name: "Move to Now" }).click();
    await expect(rowOf(horizonOf(page, "Now"), "In the child")).toContainText("This area");
    // The placement is the parent's: the child's own view still follows the global one.
    await page.goto(`/roadmap?area=${child}`);
    await expect(rowOf(horizonOf(page, "Later"), "In the child")).toContainText("Global placement");
  });

  test("says whose placement each subject shows, and resetting an override reveals the global one", async ({ page }) => {
    await reset();
    const writing = created((await horizon("area", "create", "--name", "Writing")).stdout);
    const garden = created((await horizon("area", "create", "--name", "Garden")).stdout);
    const o = created((await horizon("outcome", "create", "--title", "Finish the essay", "--desired-condition", "Published", "--area", writing, "--area", garden)).stdout);
    await placeGlobally(o, "Next");

    // An area with no placement of its own shows the global one, and says so.
    await page.goto(`/roadmap?area=${writing}`);
    let row = rowOf(horizonOf(page, "Next"), "Finish the essay");
    await expect(row).toContainText("Global placement");

    // Arranging it in this area makes it the area's own, and leaves the global roadmap and the other area alone.
    await keyboardArrange(page, "Finish the essay", "Move to Now");
    row = rowOf(horizonOf(page, "Now"), "Finish the essay");
    await expect(row).toContainText("This area");
    await page.goto("/roadmap");
    await expect(rowOf(horizonOf(page, "Next"), "Finish the essay")).toBeVisible();
    await page.goto(`/roadmap?area=${garden}`);
    await expect(rowOf(horizonOf(page, "Next"), "Finish the essay")).toContainText("Global placement");

    // Reset removes the override, and the global placement shows again.
    await page.goto(`/roadmap?area=${writing}`);
    await keyboardArrange(page, "Finish the essay", "Reset to the global placement");
    await expect(rowOf(horizonOf(page, "Next"), "Finish the essay")).toContainText("Global placement");
  });

  test("warns that a global change moves it in every area that follows the global roadmap", async ({ page }) => {
    await reset();
    const o = created((await horizon("outcome", "create", "--title", "Shared goal", "--desired-condition", "x")).stdout);
    await placeGlobally(o, "Later");
    await page.goto("/roadmap");
    await page.getByRole("button", { name: "Arrange Shared goal" }).click();
    await expect(page.getByRole("group", { name: "Arrange Shared goal in this view" })).toContainText(
      "every area without its own placement for this follows it",
    );
  });

  test("edits a target date as the outcome's own, in every view, without arranging anything", async ({ page }) => {
    await reset();
    const area = created((await horizon("area", "create", "--name", "Home")).stdout);
    const o = created((await horizon("outcome", "create", "--title", "Paint the fence", "--desired-condition", "Painted", "--area", area)).stdout);
    await placeGlobally(o, "Next");
    await page.goto("/roadmap");
    const row = rowOf(horizonOf(page, "Next"), "Paint the fence");
    await row.getByRole("button", { name: /Edit the outcome's date/ }).click();
    await expect(row).toContainText("Editing the outcome itself");
    await row.getByLabel("Target date of Paint the fence").fill("2027-05-01");
    await row.getByRole("button", { name: "Save date" }).click();
    await expect(row).toContainText("Target date: 2027-05-01");

    // The record changed everywhere; the placement and the commitments did not.
    await page.goto(`/roadmap?area=${area}`);
    const there = rowOf(horizonOf(page, "Next"), "Paint the fence");
    await expect(there).toContainText("Target date: 2027-05-01");
    await expect(there).toContainText("Global placement");
    const portfolio = JSON.parse((await horizon("portfolio", "show", "-o", "json")).stdout) as { commitments?: unknown[] };
    expect(portfolio.commitments ?? []).toHaveLength(0);
  });

  test("drags a subject between horizons as a shortcut for the same move", async ({ page }) => {
    await reset();
    const o = created((await horizon("outcome", "create", "--title", "Dragged", "--desired-condition", "x")).stdout);
    await placeGlobally(o, "Later");
    await page.goto("/roadmap");
    await rowOf(horizonOf(page, "Later"), "Dragged").locator(".drag-handle").dragTo(horizonOf(page, "Now"));
    await expect(rowOf(horizonOf(page, "Now"), "Dragged")).toBeVisible();
  });

  test("makes one move of a double press, and asks for Arrange here before a fallback is dragged within its horizon", async ({ page }) => {
    await reset();
    const area = created((await horizon("area", "create", "--name", "Yard")).stdout);
    for (const t of ["First", "Second"]) {
      await placeGlobally(created((await horizon("outcome", "create", "--title", t, "--desired-condition", t, "--area", area)).stdout), "Later");
    }
    await page.goto("/roadmap");
    await page.getByRole("button", { name: "Arrange Second" }).click();
    const up = page.getByRole("group", { name: "Arrange Second in this view" }).getByRole("button", { name: "Move up" });
    await up.focus();
    await page.keyboard.press("Enter");
    await page.keyboard.press("Enter");
    await expect.poll(() => titlesIn(horizonOf(page, "Later"))).toEqual(["Second", "First"]);
    await expect(page.getByText("Not changed:")).toHaveCount(0);

    await page.goto(`/roadmap?area=${area}`);
    const later = horizonOf(page, "Later");
    await expect.poll(() => titlesIn(later)).toEqual(["Second", "First"]);
    await rowOf(later, "First").locator(".drag-handle").dragTo(rowOf(later, "Second"));
    await expect(page.getByRole("status").filter({ hasText: "choose Arrange here first" })).toBeVisible();
    await expect.poll(() => titlesIn(later)).toEqual(["Second", "First"]);
    await expect(rowOf(later, "First")).toContainText("Global placement");
  });

  test("lists its horizons one under another on a narrow screen", async ({ page }) => {
    await reset();
    await page.setViewportSize({ width: 420, height: 900 });
    await page.goto("/roadmap");
    const now = await horizonOf(page, "Now").boundingBox();
    const next = await horizonOf(page, "Next").boundingBox();
    expect(now && next).toBeTruthy();
    expect(Math.abs((now?.x ?? 0) - (next?.x ?? 1))).toBeLessThanOrEqual(1);
    expect(next?.y ?? 0).toBeGreaterThan((now?.y ?? 0) + (now?.height ?? 0) - 1);
  });

  test("has no roadmap for the records in no area, and says where placements live", async ({ page }) => {
    await reset();
    await page.goto("/roadmap?unassigned=true");
    await expect(page.getByText("Records in no area have no roadmap of their own")).toBeVisible();
  });
});
