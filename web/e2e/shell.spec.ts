import { expect, test, type Page } from "@playwright/test";

import { horizon, reset, startServer, stopServer } from "./control";

const tree = (page: Page) => page.getByRole("tree", { name: "Scope" });
const treeItem = (page: Page, name: string) => tree(page).getByRole("treeitem", { name, exact: true });
const scopeName = (page: Page) => page.getByTestId("scope-name");

test.describe("An empty instance", () => {
  test("invites a first step", async ({ page }) => {
    // Given an instance with no records
    await reset();
    // When the overview opens
    await page.goto("/");
    // Then it offers to create an area, an outcome, or an inquiry, and explains how to load the demo
    await expect(page.getByRole("heading", { name: "Nothing here yet" })).toBeVisible();
    for (const what of ["Create an area", "Create an outcome", "Create an inquiry"]) {
      await expect(page.getByRole("button", { name: what })).toBeVisible();
    }
    await expect(page.getByText("horizon demo seed")).toBeVisible();
    await expect(page.getByText("fictional demo content")).toHaveCount(0);
  });

  test("creates an area only once the server confirms it, and selects it", async ({ page }) => {
    await reset();
    await page.goto("/");
    await page.getByRole("button", { name: "Create an area" }).click();
    const dialog = page.getByRole("dialog", { name: "New area" });
    await dialog.getByLabel("Name").fill("Made in the browser");
    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(dialog).toBeHidden();
    await expect(treeItem(page, "Made in the browser")).toHaveAttribute("aria-selected", "true");
    await expect(scopeName(page)).toHaveText("Made in the browser");
    const listed = await horizon("area", "list", "-o", "json");
    expect(listed.stdout).toContain("Made in the browser");
  });
});

test.describe("The scope", () => {
  test("survives a reload", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");
    // Given the Steading area is selected with descendants
    await treeItem(page, "Steading").click();
    await page.getByLabel("with descendants").check();
    await expect(page).toHaveURL(/area=[0-9A-Z]{26}.*descendants=true/);
    // When the page is reloaded
    await page.reload();
    // Then the scope is still Steading with descendants
    await expect(scopeName(page)).toHaveText("Steading");
    await expect(page.getByLabel("with descendants")).toBeChecked();
    await expect(treeItem(page, "Steading")).toHaveAttribute("aria-selected", "true");
  });

  test("an area, its descendants, and an open record live in the URL through back and forward", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");
    await treeItem(page, "Household").click();
    await expect(scopeName(page)).toHaveText("Household");
    const household = page.url();

    await page.getByLabel("with descendants").check();
    await expect(page).toHaveURL(/descendants=true/);
    const row = page.getByRole("table", { name: "Records changed most recently in this scope" }).getByRole("link").first();
    const title = await row.textContent();
    await row.click();
    await expect(page).toHaveURL(/record=[0-9A-Z]{26}/);
    const panel = page.getByRole("complementary", { name: "Record" });
    await expect(panel.getByRole("heading", { name: title ?? "" })).toBeVisible();

    await page.reload();
    await expect(panel.getByRole("heading", { name: title ?? "" })).toBeVisible();

    await page.getByRole("link", { name: "Roadmap" }).click();
    await expect(page).toHaveURL(/\/roadmap\?.*area=/);
    await expect(scopeName(page)).toHaveText("Household");

    await page.goBack();
    await expect(panel.getByRole("heading", { name: title ?? "" })).toBeVisible();
    await expect(scopeName(page)).toHaveText("Household");
    await page.goBack();
    await expect(panel).toBeHidden();
    await expect(page.getByLabel("with descendants")).toBeChecked();
    await expect(treeItem(page, "Household")).toHaveAttribute("aria-selected", "true");
    await page.goBack();
    await expect(page.getByLabel("with descendants")).not.toBeChecked();
    await expect(scopeName(page)).toHaveText("Household");
    expect(page.url()).toBe(household);
    await page.goBack();
    await expect(scopeName(page)).toHaveText("Global");
    await expect(treeItem(page, "Global")).toHaveAttribute("aria-selected", "true");
    await page.goForward();
    await expect(scopeName(page)).toHaveText("Household");
    await expect(treeItem(page, "Household")).toHaveAttribute("aria-selected", "true");
    await page.goForward();
    await page.goForward();
    await expect(page.getByLabel("with descendants")).toBeChecked();
    await expect(panel.getByRole("heading", { name: title ?? "" })).toBeVisible();
  });
});

test.describe("The area drawer", () => {
  test("works by keyboard alone, and collapsing it keeps the scope in view", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");
    await expect(treeItem(page, "Steading")).toBeVisible();
    await page.getByRole("button", { name: "Collapse the area drawer" }).focus();
    await page.keyboard.press("Tab");
    await expect(treeItem(page, "Global")).toBeFocused();
    await page.keyboard.press("ArrowDown");
    await expect(treeItem(page, "Unassigned")).toBeFocused();
    await page.keyboard.press("ArrowDown");
    await expect(treeItem(page, "Steading")).toBeFocused();

    await page.keyboard.press("ArrowRight");
    await expect(treeItem(page, "Platform")).toBeFocused();
    await page.keyboard.press("ArrowLeft");
    await expect(treeItem(page, "Steading")).toBeFocused();
    await page.keyboard.press("ArrowLeft");
    await expect(treeItem(page, "Steading")).toHaveAttribute("aria-expanded", "false");
    await expect(treeItem(page, "Platform")).toHaveCount(0);
    await page.keyboard.press("ArrowRight");
    await expect(treeItem(page, "Platform")).toBeVisible();

    await page.keyboard.press("Enter");
    await expect(scopeName(page)).toHaveText("Steading");
    await expect(page).toHaveURL(/area=/);
    await page.keyboard.press("End");
    await page.keyboard.press("Space");
    await expect(scopeName(page)).toHaveText("Unexplored area");
    await page.keyboard.press("Home");
    await expect(treeItem(page, "Global")).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(scopeName(page)).toHaveText("Global");
    await expect(page).not.toHaveURL(/area=/);
    await page.keyboard.press("End");
    await page.keyboard.press("Enter");

    await page.getByRole("button", { name: "Collapse the area drawer" }).focus();
    await page.keyboard.press("Enter");
    await expect(tree(page)).toBeHidden();
    await expect(scopeName(page)).toHaveText("Unexplored area");
    await expect(page.getByRole("button", { name: "Show the area drawer" })).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(tree(page)).toBeVisible();
    await expect(treeItem(page, "Unexplored area")).toBeFocused();
  });
});

test.describe("Live data", () => {
  test("a change made through the CLI appears without a reload", async ({ page }) => {
    await reset();
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "Nothing here yet" })).toBeVisible();
    await horizon("area", "create", "--name", "Made by the CLI");
    await expect(treeItem(page, "Made by the CLI")).toBeVisible();
    await horizon("outcome", "create", "--title", "An outcome from the CLI", "--desired-condition", "It shows up");
    await expect(page.getByRole("link", { name: "An outcome from the CLI" }).first()).toBeVisible();
  });

  test("a stopped server leaves what was shown marked stale, with a retry, and no pretended success", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");
    const recovery = page.getByRole("link", { name: "Rehearse a recovery path" }).first();
    await expect(recovery).toBeVisible();
    await expect(page.getByRole("note")).toContainText("fictional demo content");

    await stopServer();
    const stale = page.getByRole("alert").filter({ hasText: "horizon is not answering" });
    await expect(stale).toBeVisible();
    await expect(recovery).toBeVisible();
    await stale.getByRole("button", { name: "Retry" }).click();
    await expect(stale).toBeVisible();

    await page.getByRole("button", { name: /^New / }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Kind").selectOption("area");
    await dialog.getByLabel("Name").fill("Written while the server was down");
    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(dialog.getByRole("alert")).toContainText("Could not confirm it was saved");
    await expect(dialog.getByLabel("Name")).toHaveValue("Written while the server was down");
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(treeItem(page, "Written while the server was down")).toHaveCount(0);

    await startServer();
    await stale.getByRole("button", { name: "Retry" }).click();
    await expect(stale).toBeHidden();
    await expect(recovery).toBeVisible();
  });
});

test.describe("The create dialog", () => {
  test("returns focus to what opened it, and announces what it created", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");
    const open = page.getByRole("button", { name: /^New / });
    await open.click();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toBeHidden();
    await expect(open).toBeFocused();

    await open.click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Kind").selectOption("area");
    await dialog.getByLabel("Name").fill("Announced area");
    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole("status").filter({ hasText: "Created the area Announced area." })).toBeAttached();
    await expect(open).toBeFocused();
  });

  test("says why the server refused, and keeps the draft", async ({ page }) => {
    await reset();
    await page.goto("/");
    await page.getByRole("button", { name: "Create an area" }).click();
    const dialog = page.getByRole("dialog", { name: "New area" });
    await dialog.getByLabel("Name").fill("   ");
    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(dialog.getByRole("alert")).toContainText("Not saved");
    await expect(dialog).toBeVisible();
  });
});

test.describe("A narrow screen", () => {
  test.use({ viewport: { width: 390, height: 800 } });

  test("keeps the scope in view, with nothing to scroll sideways", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");
    await expect(tree(page)).toBeHidden();
    await expect(scopeName(page)).toHaveText("Global");
    expect((await scopeName(page).boundingBox())?.width ?? 0).toBeGreaterThan(20);
    await expect(page.getByRole("button", { name: "New outcome" }), "the kind leaves the button's face, not its name").toBeVisible();
    await page.getByRole("button", { name: "Show the area drawer" }).click();
    await treeItem(page, "Household").click();
    await expect(tree(page)).toBeHidden();
    await expect(scopeName(page)).toHaveText("Household");
    await expect(page.getByRole("button", { name: "Show the area drawer" })).toBeFocused();
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);
  });
});

test.describe("A URL that names nothing", () => {
  test("is read as the parts that are well formed", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/roadmap?area=garbage&record=nope&descendants=yes&foo=1");
    await expect(scopeName(page)).toHaveText("Global");
    await expect(page.getByRole("complementary", { name: "Record" })).toBeHidden();
    await expect(page.getByRole("heading", { name: "Roadmap" })).toBeVisible();
  });

  test("an area that is not there offers the way back, and the tree keeps a tab stop", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/?area=01ARZ3NDEKTSV4RRFFQ69G5FAV");
    await expect(page.getByText("This area is not available.")).toBeVisible();
    await expect(tree(page).locator('[role="treeitem"][tabindex="0"]')).toHaveCount(1);
    await page.getByRole("button", { name: "Show everything instead" }).click();
    await expect(scopeName(page)).toHaveText("Global");
    await expect(page.getByRole("link", { name: "Rehearse a recovery path" }).first()).toBeVisible();
  });
});
