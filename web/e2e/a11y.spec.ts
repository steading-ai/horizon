import AxeBuilder from "@axe-core/playwright";
import { expect, test, type Page } from "@playwright/test";

import { horizon, horizonWith, reset, startServer, stopServer } from "./control";

// docs/ux.md §6 and §7, and AC18: every view is checked by axe against
// WCAG 2.2 A and AA, with the demo and with an empty instance, at desktop
// and narrow widths and in both colour schemes; every state §6 names is
// rendered and checked; and every view's main task is done at 390 pixels.

const desktop = { width: 1280, height: 900 };
const narrow = { width: 390, height: 844 };
const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });

/** demoId is the ID of a demo resource, by its stable key in the demo namespace. */
async function demoId(type: string, key: string): Promise<string> {
  const out = JSON.parse((await horizon("lookup", type, "horizon.demo.v1", key)).stdout) as { resource: Record<string, { id: string } | undefined> };
  const id = Object.values(out.resource).find((r) => r?.id)?.id ?? "";
  expect(id, `${type} ${key}`).toBeTruthy();
  return id;
}

/** apply runs a ChangeSet through the CLI. */
async function apply(mutations: object[]) {
  await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutations }), "changes", "apply", "--file", "-");
}

/** created is the ID of the resource a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: { record?: { id: string } } }[] } };
  return out.result.resources[0]?.resource.record?.id ?? "";
}

/** settled waits for a view to finish its first reads. */
async function settled(page: Page) {
  await expect(page.locator("#view-title, main h1").first()).toBeVisible();
  await expect(page.getByText(/^(Loading|Reading)…$/)).toHaveCount(0, { timeout: 15_000 });
}

/** accessible asserts axe finds nothing serious or critical against WCAG 2.2 A and AA. */
async function accessible(page: Page, where: string) {
  const r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"]).analyze();
  const found = r.violations
    .filter((v) => v.impact === "serious" || v.impact === "critical")
    .map((v) => `${v.id} (${v.impact ?? ""}): ${v.help} at ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`);
  expect(found, where).toEqual([]);
}

/** fits asserts the page does not scroll sideways: narrow screens stack, they do not shrink a desktop canvas. */
async function fits(page: Page, where: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), where).toBeLessThanOrEqual(0);
  // Nor does any region that scrolls on its own: the canvas, the drawer, or the record panel.
  const regions = await page.evaluate(() =>
    [...document.querySelectorAll("main, .drawer, .panel")].filter((e) => e.scrollWidth - e.clientWidth > 1).map((e) => `${e.className || e.tagName} by ${String(e.scrollWidth - e.clientWidth)}px`),
  );
  expect(regions, where).toEqual([]);
}

test.describe("Accessibility", () => {
  test("every view with the demo, at desktop and narrow widths, in light and dark", async ({ page }) => {
    test.setTimeout(300_000);
    await reset({ demo: true });
    const adoption = await demoId("record", "outcome-adoption");
    const steading = await demoId("area", "area-steading");
    const paths = [
      "/",
      `/?area=${steading}&descendants=true`,
      "/roadmap",
      `/roadmap?area=${steading}&descendants=true`,
      "/exploration",
      "/exploration/activity",
      "/inquiries",
      "/portfolio",
      "/history",
      "/search?q=adoption",
      "/context",
      `/compare?outcome=${adoption}`,
      `/records/${adoption}`,
      `/?record=${adoption}`,
      "/areas",
    ];
    for (const [size, scheme] of [
      [desktop, "light"],
      [narrow, "light"],
      [desktop, "dark"],
    ] as const) {
      await page.setViewportSize(size);
      await page.emulateMedia({ colorScheme: scheme });
      for (const p of paths) {
        await page.goto(p);
        await settled(page);
        await accessible(page, `${p} at ${String(size.width)} in ${scheme}`);
        await fits(page, `${p} at ${String(size.width)}`);
      }
    }
  });

  test("every view of an empty instance, and a dialog", async ({ page }) => {
    test.setTimeout(120_000);
    await reset();
    for (const p of ["/", "/roadmap", "/exploration", "/exploration/activity", "/inquiries", "/portfolio", "/history", "/search?q=nothing", "/context", "/areas"]) {
      await page.goto(p);
      await settled(page);
      await accessible(page, `empty ${p}`);
    }
    await page.goto("/");
    await page.getByRole("button", { name: /^New/ }).first().click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await accessible(page, "the create dialog");
  });

  test("the states docs/ux.md §6 names render as it says, and stay accessible", async ({ page }) => {
    test.setTimeout(180_000);
    await reset({ demo: true });
    const adoption = await demoId("record", "outcome-adoption");

    // An empty filtered view names the scope and filters, and resets them.
    await page.goto('/search?q=adoption&kinds=["commitment"]&states=["paused"]');
    await expect(page.getByText(/Nothing matches in any area with these filters/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Clear the filters" })).toBeVisible();
    await accessible(page, "an empty filtered view");

    // A neighbourhood cut short says so, and offers the way on, at either width.
    const mutations: object[] = [{ create_record: { alias: "hub", record: { title: "The busy hub", interest: {} } } }];
    for (let i = 0; i < 30; i++) {
      mutations.push({ create_record: { alias: `n${String(i)}`, record: { title: `Spoke ${String(i)}`, interest: {} } } });
      mutations.push({ create_relation: { relation: { kind: "relates_to", source: { type: "record", id: "hub" }, target: { type: "record", id: `n${String(i)}` } } } });
    }
    await apply(mutations);
    for (const size of [desktop, narrow]) {
      await page.setViewportSize(size);
      await page.goto("/search?q=busy");
      await settled(page);
      const hit = page.getByRole("list", { name: "Results" }).locator("li").first();
      await hit.getByRole("button", { name: "Show its neighborhood of The busy hub" }).click();
      const note = hit.getByRole("note");
      await expect(note).toContainText("This is not the whole neighborhood: it stopped at 25 resources");
      await expect(note.getByRole("button", { name: "Continue from where it stopped" })).toBeVisible();
      await accessible(page, `a truncated neighbourhood at ${String(size.width)}`);
      await fits(page, `a truncated neighbourhood at ${String(size.width)}`);
    }
    await page.setViewportSize(desktop);

    // Zero, unknown, and unspecified read differently: no assessment is not
    // an unknown one, and a period not given is said to be unspecified.
    await page.goto("/");
    await settled(page);
    await expect(page.getByText("No assessment yet.").first()).toBeVisible();
    await expect(page.getByText(/Latest assessment: unknown, as of/).first()).toBeVisible();
    await page.goto("/portfolio");
    await settled(page);
    await expect(page.getByRole("cell", { name: "Unspecified period" }).first()).toBeVisible();

    // A rejected change explains itself beside the field and keeps the draft.
    await page.goto(`/?record=${adoption}`);
    await panel(page).getByRole("button", { name: "Edit record" }).click();
    const form = panel(page).getByRole("form", { name: "Edit the record" });
    await form.getByLabel("Desired condition").fill("");
    await form.getByRole("button", { name: "Save" }).click();
    await expect(form.getByLabel("Desired condition")).toHaveAttribute("aria-invalid", "true");
    await accessible(page, "a rejected change");

    // A stale edit keeps the draft and shows the conflict.
    await form.getByLabel("Desired condition").fill("Kept through a conflict");
    const current = JSON.parse((await horizon("record", "get", adoption)).stdout) as { resource: { record: { meta: { revision: string } } } };
    await horizonWith(
      JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: adoption, expected_revision: Number(current.resource.record.meta.revision), patch: { title: "Changed elsewhere" }, update_mask: "title" } }),
      "record",
      "update",
      "--file",
      "-",
    );
    await form.getByRole("button", { name: "Save" }).click();
    await expect(form.getByRole("alert")).toBeVisible();
    await expect(form.getByLabel("Desired condition")).toHaveValue("Kept through a conflict");
    // The conflict is announced; focus is not taken from where the person was.
    expect(await form.evaluate((f) => f.contains(document.activeElement))).toBe(true);
    await accessible(page, "a version conflict");
    await fits(page, "a version conflict");

    // An archived record keeps its link, says it is archived, and offers restore.
    const old = created((await horizon("interest", "create", "--title", "An old interest")).stdout);
    await horizon("record", "archive", old, "--expected-revision", "1");
    await page.goto(`/records/${old}`);
    await expect(page.getByText("This record is archived")).toBeVisible();
    await expect(page.getByRole("button", { name: "Restore" })).toBeVisible();
    await accessible(page, "an archived record");

    // An unsupported URI scheme is copyable text, not a link.
    await page.goto(`/records/${old}`);
    const refs = page.locator("section").filter({ has: page.getByRole("heading", { name: "References" }) }).first();
    await refs.getByRole("button", { name: "Add a reference" }).click();
    await refs.getByLabel("URI (required)").fill("skift:horizon#3");
    await refs.getByLabel("Label").fill("A work order elsewhere");
    await refs.getByRole("button", { name: "Add reference" }).click();
    await expect(refs.getByText("A work order elsewhere")).toBeVisible();
    await expect(refs.locator('a[href^="skift:"]')).toHaveCount(0);
    await expect(refs.locator("code", { hasText: "skift:horizon#3" })).toBeVisible();
    await accessible(page, "an unsupported URI");

    // A disconnected service leaves what was shown, marked stale, with a retry.
    await page.goto("/");
    await settled(page);
    await stopServer();
    const stale = page.getByRole("alert").filter({ hasText: "horizon is not answering" });
    await expect(stale).toBeVisible();
    await expect(stale.getByRole("button", { name: "Retry" })).toBeVisible();
    await accessible(page, "a disconnected service");
    await startServer();
    await stale.getByRole("button", { name: "Retry" }).click();
    await expect(stale).toBeHidden();
  });
});

test.describe("The keyboard", () => {
  test("shows where focus is at every stop, in order through the shell and the view", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/");
    await settled(page);
    const seen: string[] = [];
    for (let i = 0; i < 40; i++) {
      await page.keyboard.press("Tab");
      // Focus must change how the element looks: its outline or shadow
      // focused is compared with the same element unfocused, so a shadow
      // it always has, such as the selection bar, proves nothing. Blurring
      // leaves the next Tab to continue from it.
      const stop = await page.evaluate(() => {
        const e = document.activeElement;
        if (!(e instanceof HTMLElement) || e === document.body) return null;
        // The ring may be drawn on the element or, for a tree item, on its row.
        const target = e.getAttribute("role") === "treeitem" ? (e.querySelector(".tree-row") ?? e) : e;
        const look = () => {
          const s = getComputedStyle(target);
          return `${s.outlineStyle} ${s.outlineWidth} ${s.outlineColor} | ${s.boxShadow}`;
        };
        const focused = look();
        e.blur();
        const unfocused = look();
        return { name: `${e.tagName.toLowerCase()} ${(e.getAttribute("aria-label") ?? e.textContent).trim().slice(0, 40)}`, inView: e.closest("main") !== null, ring: focused !== unfocused };
      });
      if (!stop) continue;
      seen.push(stop.inView ? `in view: ${stop.name}` : stop.name);
      expect(stop.ring, `focus is visible on ${stop.name}`).toBe(true);
    }
    // It went through the rail, the drawer, the header, and into the view.
    expect(seen.length).toBeGreaterThan(20);
    expect(seen.some((n) => n.includes("Collapse the area drawer"))).toBe(true);
    expect(seen.some((n) => n.startsWith("li Global"))).toBe(true);
    expect(seen.some((n) => n.startsWith("in view: a "))).toBe(true);
  });
});

test.describe("At 390 pixels", () => {
  test.use({ viewport: narrow });

  test("each view's main task can be done", async ({ page }) => {
    test.setTimeout(180_000);
    await reset({ demo: true });

    // Navigation: the drawer opens over the view, chooses a scope, and gets
    // out of the way, returning focus; the rail moves between views,
    // keeping the scope; the header searches.
    await page.goto("/");
    await settled(page);
    await page.getByRole("button", { name: "Show the area drawer" }).click();
    const tree = page.getByRole("tree", { name: "Scope" });
    await expect(tree.locator('[role="treeitem"][tabindex="0"]')).toBeFocused();
    await accessible(page, "the drawer at 390");
    await tree.getByRole("treeitem", { name: "Steading", exact: true }).click();
    await expect(page.getByTestId("scope-name")).toHaveText("Steading");
    await expect(tree).toBeHidden();
    await expect(page.getByRole("button", { name: "Show the area drawer" })).toBeFocused();
    await page.getByRole("navigation", { name: "Views" }).getByRole("link", { name: "Roadmap" }).click();
    await expect(page.locator("#view-title")).toHaveText("Roadmap");
    await expect(page.getByTestId("scope-name")).toHaveText("Steading");
    await page.getByRole("search").getByRole("searchbox").fill("ecosystem");
    await page.getByRole("search").getByRole("searchbox").press("Enter");
    await expect(page.getByRole("list", { name: "Results" })).toContainText("A composable agent engineering ecosystem");
    await fits(page, "search from the header");

    // The create dialog fits, reads, and gives focus back.
    await page.goto("/exploration");
    await settled(page);
    const create = page.getByRole("button", { name: "New possibility" });
    await create.click();
    const dialog = page.getByRole("dialog");
    await expect(dialog).toBeVisible();
    await accessible(page, "the create dialog at 390");
    await fits(page, "the create dialog");
    await page.emulateMedia({ colorScheme: "dark" });
    await accessible(page, "the create dialog at 390 in dark");
    await page.emulateMedia({ colorScheme: "light" });
    // Exploration's task: capture a possibility with only a title.
    await dialog.getByLabel("Title").fill("Captured on a phone");
    await dialog.getByRole("button", { name: /^Create/ }).click();
    await expect(panel(page).getByRole("heading", { name: "Captured on a phone" })).toBeVisible();
    await fits(page, "a captured possibility");
    await panel(page).getByRole("button", { name: "Close the record" }).click();

    // Portfolio's task: read what is invested, each figure saying what it is.
    await page.goto("/portfolio");
    await settled(page);
    const labels = await page.locator("table.totals tbody tr").first().evaluate((tr) =>
      [...tr.querySelectorAll("td[data-label]")].map((td) => getComputedStyle(td, "::before").content),
    );
    expect(labels).toEqual(['"As a: "', '"Effective period: "', '"Commitments: "']);
    await fits(page, "the portfolio");

    // Overview and Inquiries: open a record from the list, and close it again.
    for (const p of ["/", "/inquiries"]) {
      await page.goto(p);
      await settled(page);
      const row = page.locator("main .row-title").first();
      const title = ((await row.textContent()) ?? "").trim();
      await row.click();
      await expect(panel(page).getByRole("heading", { name: title, exact: true })).toBeVisible();
      await fits(page, `${p} with a record open`);
      await panel(page).getByRole("button", { name: "Close the record" }).click();
      await expect(panel(page)).toBeHidden();
    }

    // Roadmap: move a subject to another horizon, without dragging.
    await page.goto("/roadmap");
    await settled(page);
    const arrange = page.getByRole("button", { name: /^Arrange / }).first();
    const subject = ((await arrange.textContent()) ?? "").replace(/^Arrange\s*/, "").trim();
    await arrange.click();
    const moveTo = page.getByRole("group", { name: `Arrange ${subject} in this view` }).getByRole("button", { name: /^Move to / }).first();
    const target = ((await moveTo.textContent()) ?? "").replace(/^Move to /, "").trim();
    await moveTo.click();
    await expect(page.locator("section.horizon").filter({ has: page.getByRole("heading", { name: new RegExp(`^${target} \\(`) }) })).toContainText(subject);
    await fits(page, "the roadmap");

    // History: follow an entry to its record's page, and come back.
    await page.goto("/history");
    await settled(page);
    const entry = page.locator("li.changeset .entries a").first();
    // The link names its record once the title is read.
    await expect(entry).toHaveText(/\w{3}/);
    const named = ((await entry.textContent()) ?? "").trim();
    await entry.click();
    await expect(page.getByRole("heading", { level: 1, name: named })).toBeVisible();
    await fits(page, "a record's page");
    await page.goBack();
    await expect(page.locator("#view-title")).toHaveText("History");

    // Search: find, and open what was found.
    await page.goto("/search?q=adoption");
    await settled(page);
    await page.getByRole("list", { name: "Results" }).getByRole("link").first().click();
    await expect(panel(page)).toBeVisible();
    await fits(page, "search");

    // A record: edit and save.
    const adoption = await demoId("record", "outcome-adoption");
    await page.goto(`/?record=${adoption}`);
    await panel(page).getByRole("button", { name: "Edit record" }).click();
    const form = panel(page).getByRole("form", { name: "Edit the record" });
    await form.getByLabel("Title").fill("Adoption, edited on a phone");
    await form.getByRole("button", { name: "Save" }).click();
    await expect(panel(page).getByRole("heading", { name: "Adoption, edited on a phone" })).toBeVisible();
    await fits(page, "editing a record");

    // Areas: reorder one without dragging.
    await page.goto("/areas");
    await settled(page);
    const names = () => page.locator(".area-list .row-title").allTextContents();
    const before = await names();
    expect(before.indexOf("Platform")).toBeLessThan(before.indexOf("Research"));
    await page.getByRole("button", { name: "Manage Platform" }).click();
    await page.getByRole("group", { name: "Order of Platform among its siblings" }).getByRole("button", { name: "Move down" }).click();
    await expect.poll(async () => { const n = await names(); return n.indexOf("Platform") > n.indexOf("Research"); }).toBe(true);
    await fits(page, "areas");

    // Context reads whole.
    await page.goto("/context");
    await settled(page);
    await expect(page.locator("#view-title")).toHaveText(/^Return to/);
    await fits(page, "the return context");

    // Compare names each strategy, by link and beside each of its values.
    await page.goto(`/compare?outcome=${adoption}`);
    await settled(page);
    const strategies = page.getByRole("list", { name: "The strategies compared" });
    await expect(strategies.getByRole("link")).toHaveCount(2);
    const titles = await strategies.getByRole("link").allTextContents();
    const cells = await page.locator("table.strategy-compare tbody tr").first().evaluate((tr) =>
      [...tr.querySelectorAll("td")].map((td) => getComputedStyle(td, "::before").content),
    );
    expect(cells).toEqual(titles.map((n) => JSON.stringify(n)));
    await accessible(page, "compare at 390");
    await fits(page, "compare");
  });
});
