import { expect, test, type Locator, type Page } from "@playwright/test";

import { horizon, horizonWith, reset } from "./control";

const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });
const totals = (page: Page, state: string) => page.getByRole("table", { name: `Totals for ${state} commitments, by resource, unit, intent, and effective period` });
const rowOf = (where: Locator, title: string) => where.locator("li.direction-row").filter({ has: where.page().getByRole("link", { name: title, exact: true }) });

/** created is the ID of the record a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: { record: { id: string } } }[] } };
  const id = out.result.resources[0]?.resource.record.id;
  expect(id).toBeTruthy();
  return id ?? "";
}

/** demoCommitment is the ID and revision of a demo commitment, by title. */
async function demoCommitment(title: string): Promise<{ id: string; revision: string }> {
  const out = JSON.parse((await horizon("portfolio", "show", "-o", "json")).stdout) as {
    commitments: { commitment: { id: string; title: string; meta: { revision: string | number } } }[];
  };
  const c = out.commitments.find((x) => x.commitment.title === title)?.commitment;
  expect(c, title).toBeTruthy();
  return { id: c?.id ?? "", revision: String(c?.meta.revision ?? "") };
}

test.describe("The portfolio", () => {
  test("totals the demo's active investment by resource, unit, intent, and period, exactly as stored", async ({ page }) => {
    await reset({ demo: true });
    await page.goto("/portfolio");
    const active = totals(page, "active");
    await expect(active.getByRole("row", { name: /agent-compute/ })).toContainText("3,000,000 tokens");
    await expect(active.getByRole("row", { name: /agent-compute/ })).toContainText("limit");
    await expect(active.getByRole("row", { name: /hosting-spend/ })).toContainText("30 USD");
    await expect(active.getByRole("row", { name: /human-attention/ })).toContainText("4 hours");
    await expect(active.getByRole("row", { name: /human-attention/ })).toContainText("target");
    for (const r of await active.getByRole("row").all()) {
      if ((await r.getByRole("cell").count()) > 0) await expect(r).toContainText("Unspecified period");
    }
    await expect(active.locator('data[value="3000000"]')).toHaveText("3,000,000");

    // Paused ones are their own group, a filter away.
    await expect(totals(page, "paused")).toHaveCount(0);
    await page.getByLabel("paused").check();
    await expect(totals(page, "paused")).toContainText("250,000 tokens");
    await expect(totals(page, "active")).toContainText("3,000,000 tokens");
  });

  test("keeps an archived active commitment in the totals, its row flagged", async ({ page }) => {
    await reset({ demo: true });
    const invest = await demoCommitment("Invest in independent adoption");
    await horizon("record", "archive", "--record-id", invest.id, "--expected-revision", invest.revision);
    await page.goto("/portfolio");
    await expect(totals(page, "active").getByRole("row", { name: /agent-compute/ })).toContainText("3,000,000 tokens");
    await expect(rowOf(page.locator("ul.portfolio"), "Invest in independent adoption")).toContainText("archived, still counted");
  });

  test("shows recorded usage as dated, sourced evidence, not live accounting", async ({ page }) => {
    await reset({ demo: true });
    const invest = await demoCommitment("Invest in independent adoption");
    const usage = {
      idempotency_key: crypto.randomUUID(),
      mutations: [
        { create_reference: { alias: "bill", reference: { uri: "https://example.invalid/usage/november", label: "November usage report", source_time: "2026-11-27T00:00:00Z" } } },
        {
          add_contribution: {
            record_id: invest.id,
            contribution: { kind: "observation", body: "1,200,000 tokens used so far.", provenance: { sources: [{ reference_id: "bill" }] } },
          },
        },
      ],
    };
    await horizonWith(JSON.stringify(usage), "changes", "apply", "--file", "-");
    await page.goto("/portfolio");
    const row = rowOf(page.locator("ul.portfolio"), "Invest in independent adoption");
    await expect(row).toContainText("Recorded usage: external evidence as recorded, not live accounting");
    await expect(row).toContainText("1,200,000 tokens used so far.");
    await expect(row).toContainText("November usage report");
    await expect(row).toContainText("the source is dated");
    // Nothing is subtracted from what is declared.
    await expect(totals(page, "active").getByRole("row", { name: /agent-compute/ })).toContainText("3,000,000 tokens");
  });
});

test.describe("A commitment", () => {
  test("cannot be activated without a basis, and activating on the person's own decision records it", async ({ page }) => {
    await reset();
    const q = created((await horizon("inquiry", "create", "--title", "Which heat pump?", "--question", "Which one suits the house?")).stdout);
    const c = created((await horizon("commitment", "create", "--title", "Research heat pumps", "--target-id", q, "--scope", "Read and compare three models")).stdout);
    await page.goto(`/?record=${c}`);
    await panel(page).getByRole("button", { name: "Activate commitment…" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Decided by").fill("A householder");
    await dialog.getByLabel("Why this is authorized").fill("It is our own time.");
    await dialog.getByLabel("A decision or reference already recorded").check();
    await dialog.getByRole("button", { name: "Activate commitment" }).click();
    await expect(dialog.getByRole("alert")).toContainText("An activation rests on a basis");
    expect(JSON.parse((await horizonWith(JSON.stringify({ ref: { type: "record", id: c } }), "get", "--file", "-", "-o", "json")).stdout)).toMatchObject({
      resource: { record: { commitment: { state: "proposed" } } },
    });

    await dialog.getByLabel("My decision, recorded now with the activation").check();
    await dialog.getByLabel("Its rationale").fill("Winter is coming.");
    await dialog.getByRole("button", { name: "Activate commitment" }).click();
    await expect(dialog).toBeHidden();
    await expect(panel(page)).toContainText("active");
    const decisions = panel(page).locator("section.detail-section").filter({ has: page.getByRole("heading", { name: "Decisions", exact: true }) });
    await expect(decisions).toContainText("Activate Research heat pumps");
    await expect(decisions).toContainText("Decided by A householder (person)");
  });

  test("edits allocations with their own periods, shown exactly, and pauses explicitly", async ({ page }) => {
    await reset({ demo: true });
    const invest = await demoCommitment("Invest in independent adoption");
    await page.goto(`/?record=${invest.id}`);
    await panel(page).getByRole("button", { name: "Edit record" }).click();
    await panel(page).getByRole("button", { name: "Add an allocation" }).click();
    await panel(page).getByLabel("Allocation 2 resource").fill("hosting-spend");
    await panel(page).getByLabel("Allocation 2 amount").fill("0.10");
    await panel(page).getByLabel("Allocation 2 unit").fill("USD");
    // November in Berlin, an hour ahead of UTC: the zone first, then its wall-clock times.
    await panel(page).getByLabel("Allocation 2 period time zone").selectOption("Europe/Berlin");
    await panel(page).getByLabel("Allocation 2 period starts").fill("2026-11-01T00:00");
    await panel(page).getByLabel("Allocation 2 period ends before").fill("2026-12-01T00:00");
    await panel(page).getByRole("button", { name: "Save" }).click();
    await expect(panel(page).getByRole("button", { name: "Edit record" })).toBeVisible();

    await page.goto("/portfolio");
    const row = rowOf(page.locator("ul.portfolio"), "Invest in independent adoption");
    await expect(row).toContainText("hosting-spend: 0.10 USD (limit), 2026-10-31 23:00 to before 2026-11-30 23:00 (UTC) · its own period");
    // Its own period is its own bucket, never added to the undated one.
    const active = totals(page, "active");
    await expect(active.getByRole("row", { name: /hosting-spend.*2026-10-31 23:00/ })).toContainText("0.10 USD");
    await expect(active.getByRole("row", { name: /hosting-spend.*Unspecified period/ })).toContainText("30 USD");

    await page.goto(`/?record=${invest.id}`);
    await panel(page).getByRole("button", { name: "Pause commitment" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Pause commitment" }).click();
    await expect(panel(page)).toContainText("paused");
    await page.goto("/portfolio");
    await expect(totals(page, "active").getByRole("row", { name: /agent-compute/ })).toContainText("1,000,000 tokens");
  });
});
