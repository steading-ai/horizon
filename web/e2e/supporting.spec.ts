import { expect, test, type Page } from "@playwright/test";

import { horizon, reset } from "./control";

const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });
const section = (page: Page, name: string) => panel(page).locator("section.detail-section").filter({ has: page.getByRole("heading", { name, exact: true }) });

/** created is the ID of the record a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: { record: { id: string } } }[] } };
  const id = out.result.resources[0]?.resource.record.id;
  expect(id).toBeTruthy();
  return id ?? "";
}

async function open(page: Page, id: string) {
  await page.goto(`/?record=${id}`);
  await expect(panel(page).getByRole("heading", { level: 2 })).toBeVisible();
}

test.describe("A record's relations", () => {
  test("offer only the kinds the endpoints allow, and one added in the UI is in the CLI's list", async ({ page }) => {
    await reset();
    const s = created((await horizon("strategy", "create", "--title", "Teach by example", "--approach", "Show, then explain")).stdout);
    await horizon("inquiry", "create", "--title", "How do people learn this?", "--question", "What works?");
    await open(page, s);
    const relations = section(page, "Relations");
    await relations.getByRole("button", { name: "Add a relation" }).click();
    const kind = relations.getByLabel("Relation", { exact: true });
    await expect(kind).toBeDisabled();
    await relations.getByLabel("The other record: choose one").selectOption({ label: "How do people learn this? (inquiry)" });
    await expect(kind).toBeEnabled();

    // A strategy may not advance an inquiry, nor precede one: those are not offered.
    const offered = await kind.locator("option").allTextContents();
    expect(offered).toEqual(["Choose a relation", "Related to", "Inspires"]);
    await kind.selectOption({ label: "Inspires" });
    await relations.getByLabel("Rationale (optional)").fill("The question came from teaching.");
    await relations.getByRole("button", { name: "Add relation" }).click();
    await expect(relations.getByRole("heading", { name: "Inspires" })).toBeVisible();
    await expect(relations).toContainText("The question came from teaching.");

    const listed = JSON.parse((await horizon("relation", "list", "--type", "record", "--id", s, "-o", "json")).stdout) as {
      relations: { kind: string; rationale: string }[];
    };
    expect(listed.relations).toEqual([expect.objectContaining({ kind: "inspires", rationale: "The question came from teaching." })]);

    // Retracting keeps it in view, as retracted.
    await relations.getByRole("button", { name: "Retract this relation" }).click();
    await relations.getByRole("button", { name: "Retract", exact: true }).click();
    await expect(relations.getByText("Retracted (1)")).toBeVisible();
    await relations.getByText("Retracted (1)").click();
    await expect(relations.locator("li.relation.removed")).toContainText("How do people learn this?");
  });
});

test.describe("A record's references", () => {
  test("show a non-HTTP URI as copyable text that is not a link, and an HTTP one as a link", async ({ page, context }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await reset();
    const o = created((await horizon("outcome", "create", "--title", "Ship the release", "--desired-condition", "Shipped")).stdout);
    await open(page, o);
    const refs = section(page, "References");
    for (const [uri, label] of [
      ["ssh://git.example.invalid/release.git", "The release repository"],
      ["skift:horizon#3", "The work order"],
      ["https://example.invalid/notes", "Release notes"],
    ] as const) {
      await refs.getByRole("button", { name: "Add a reference" }).click();
      await refs.getByLabel("URI (required)").fill(uri);
      await refs.getByLabel("Label").fill(label);
      await refs.getByRole("button", { name: "Add reference" }).click();
      await expect(refs.getByText(label)).toBeVisible();
    }
    for (const uri of ["ssh://git.example.invalid/release.git", "skift:horizon#3"]) {
      await expect(refs.locator("code", { hasText: uri })).toBeVisible();
      await expect(refs.locator(`a[href="${uri}"]`)).toHaveCount(0);
    }
    await expect(refs.getByRole("link", { name: "https://example.invalid/notes" })).toBeVisible();

    await refs.getByRole("button", { name: "Copy skift:horizon#3" }).click();
    await expect(refs.getByRole("button", { name: "Copied skift:horizon#3" })).toBeVisible();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe("skift:horizon#3");
  });
});

test.describe("Adding a reference", () => {
  test("reuses the reference with the same URI and locator, and keeps the keyboard with the form", async ({ page }) => {
    await reset();
    const ids = [];
    for (const t of ["First", "Second", "Third"]) ids.push(created((await horizon("outcome", "create", "--title", t, "--desired-condition", t)).stdout));
    const uri = "https://example.invalid/shared-notes";
    const attach = async (id: string, locator: string) => {
      await open(page, id);
      const refs = section(page, "References");
      await refs.getByRole("button", { name: "Add a reference" }).click();
      await expect(refs.getByLabel("URI (required)")).toBeFocused();
      await refs.getByLabel("URI (required)").fill(uri);
      await refs.getByLabel("Locator").fill(locator);
      await refs.getByRole("button", { name: "Add reference" }).click();
      await expect(refs.locator("li.reference")).toHaveCount(1);
      await expect(refs.getByRole("button", { name: "Add a reference" })).toBeFocused();
    };
    // The located reference is the older one; an exact match must still be found past it.
    await attach(ids[0] ?? "", "section 2");
    await attach(ids[1] ?? "", "");
    await attach(ids[2] ?? "", "");
    const listed = JSON.parse((await horizon("reference", "list", "--uri", uri, "-o", "json")).stdout) as { references: { locator?: string }[] };
    expect(listed.references.map((r) => r.locator ?? "").sort()).toEqual(["", "section 2"]);

    // Cancelling returns focus to what opened the form.
    const refs = section(page, "References");
    await refs.getByRole("button", { name: "Add a reference" }).click();
    await refs.getByRole("button", { name: "Cancel" }).click();
    await expect(refs.getByRole("button", { name: "Add a reference" })).toBeFocused();
  });
});

test.describe("A record's contributions and decisions", () => {
  test("keep a superseded contribution visible as superseded, linked to its replacement", async ({ page }) => {
    await reset();
    const q = created((await horizon("inquiry", "create", "--title", "Which paint lasts?", "--question", "Which?")).stdout);
    await open(page, q);
    const contributions = section(page, "Contributions");
    await contributions.getByRole("button", { name: "Add a contribution" }).click();
    await contributions.getByLabel("Text (Markdown, required)").fill("Oil paint lasts **ten** years.");
    await contributions.getByLabel("Tags, separated by commas").fill("mode:explore");
    await contributions.getByRole("button", { name: "Add contribution" }).click();
    await expect(contributions.locator("strong", { hasText: "ten" })).toBeVisible();

    await contributions.getByRole("button", { name: "Supersede this finding" }).click();
    await contributions.getByLabel("Corrected text (Markdown, required)").fill("Oil paint lasts about seven years.");
    await contributions.getByLabel("Why it is replaced (optional)").fill("A better source");
    await contributions.getByRole("button", { name: "Supersede", exact: true }).click();

    const original = contributions.locator("li.contribution.superseded");
    await expect(original).toContainText("superseded");
    await expect(original).toContainText("Oil paint lasts ten years.");
    await original.getByRole("button", { name: "See its replacement" }).click();
    const replacement = contributions.locator("li.contribution:not(.superseded)");
    await expect(replacement).toBeFocused();
    await expect(replacement).toContainText("about seven years");
    await expect(replacement.getByRole("button", { name: "Replaces an earlier contribution" })).toBeVisible();
  });

  test("record a decision with its decision-maker, and keep it when superseded", async ({ page }) => {
    await reset();
    const o = created((await horizon("outcome", "create", "--title", "Fix the roof", "--desired-condition", "Dry attic")).stdout);
    await open(page, o);
    const decisions = section(page, "Decisions");
    await decisions.getByRole("button", { name: "Record a decision" }).click();
    await decisions.getByLabel("Choice (required)").fill("Hire a roofer");
    await decisions.getByLabel("Rationale (Markdown)").fill("Too steep to do *safely* ourselves.");
    await decisions.getByLabel("Decision-maker (left empty, it is not stated)").fill("A householder");
    await decisions.getByRole("button", { name: "Record decision" }).click();
    await expect(decisions).toContainText("Hire a roofer");
    await expect(decisions.locator("em", { hasText: "safely" })).toBeVisible();
    await expect(decisions).toContainText("Decided by A householder (person)");

    await decisions.getByRole("button", { name: "Supersede this decision" }).click();
    await decisions.getByLabel("Choice (required)").fill("Hire a roofer in spring");
    await decisions.getByRole("button", { name: "Supersede", exact: true }).click();
    await expect(decisions.locator("li.decision.superseded")).toContainText("Hire a roofer");
    await expect(decisions.locator("li.decision:not(.superseded)")).toContainText("Hire a roofer in spring");
  });
});

test.describe("Markdown in a body", () => {
  test("renders raw HTML and a javascript: link inert", async ({ page }) => {
    await reset();
    const body = 'Plain **bold**.\n\n<img src="https://example.invalid/x.png" onerror="window.pwned=1"><script>window.pwned=2</script>\n\n[click me](javascript:window.pwned=3) and [a page](https://example.invalid/page)';
    const o = created((await horizon("outcome", "create", "--title", "Careful text", "--desired-condition", "x", "--body", body)).stdout);
    await open(page, o);
    const rendered = panel(page).locator(".markdown.body");
    await expect(rendered.locator("strong", { hasText: "bold" })).toBeVisible();
    await expect(rendered.locator("img, script")).toHaveCount(0);
    await expect(rendered).toContainText('<img src="https://example.invalid/x.png"');
    await expect(rendered.locator('a[href^="javascript"]')).toHaveCount(0);
    await expect(rendered).toContainText("[click me](javascript:window.pwned=3)");
    await expect(rendered.getByRole("link", { name: "a page" })).toHaveAttribute("href", "https://example.invalid/page");
    expect(await page.evaluate(() => (window as unknown as { pwned?: number }).pwned)).toBeUndefined();
  });
});
