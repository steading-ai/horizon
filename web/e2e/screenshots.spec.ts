import { expect, test, type Page } from "@playwright/test";

import { horizon, horizonWith, reset } from "./control";

// The principal views, from the fictional demo, at desktop and narrow
// widths, for docs/screenshots. `make screenshots` runs this; an ordinary
// run of the suite skips it.

const out = "test-results/screenshots";
const sizes = { desktop: { width: 1280, height: 860 }, narrow: { width: 390, height: 844 } } as const;

async function demoId(type: string, key: string): Promise<string> {
  const res = JSON.parse((await horizon("lookup", type, "horizon.demo.v1", key)).stdout) as { resource: Record<string, { id: string } | undefined> };
  return Object.values(res.resource).find((r) => r?.id)?.id ?? "";
}

async function settled(page: Page) {
  await expect(page.locator("#view-title, main h1").first()).toBeVisible();
  await expect(page.getByText(/^(Loading|Reading)…$/)).toHaveCount(0, { timeout: 15_000 });
  // Let the live data's first refresh land.
  await page.waitForTimeout(600);
}

async function shoot(page: Page, name: string, path: string, sizesWanted: (keyof typeof sizes)[] = ["desktop", "narrow"]) {
  for (const size of sizesWanted) {
    await page.setViewportSize(sizes[size]);
    await page.goto(path);
    await settled(page);
    await page.screenshot({ path: `${out}/${name}-${size}.png` });
  }
}

test.describe("Screenshots", () => {
  test.skip(!process.env.HORIZON_SCREENSHOTS, "taken by make screenshots");

  test("of the principal views", async ({ page }) => {
    test.setTimeout(300_000);
    await reset({ demo: true });
    const steading = await demoId("area", "area-steading");
    const adoption = await demoId("record", "outcome-adoption");
    const recoverability = await demoId("record", "outcome-recoverability");
    await shoot(page, "overview-global", "/");
    await shoot(page, "overview-area", `/?area=${steading}&descendants=true`);
    await shoot(page, "roadmap", `/roadmap?area=${steading}&descendants=true`);
    await shoot(page, "exploration", "/exploration");
    await shoot(page, "inquiries", "/inquiries");
    await shoot(page, "portfolio", "/portfolio");
    await shoot(page, "history", "/history");
    await shoot(page, "search", "/search?q=adoption");
    await shoot(page, "outcome", `/?record=${adoption}`);
    await shoot(page, "maintenance-outcome", `/records/${recoverability}`);
    await shoot(page, "strategy-comparison", `/compare?outcome=${adoption}`);
    await shoot(page, "return-context", "/context");
    await shoot(page, "areas", "/areas");

    // A conflict: a draft kept while someone else's edit lands first.
    await page.setViewportSize(sizes.desktop);
    await page.goto(`/?record=${adoption}`);
    const panel = page.getByRole("complementary", { name: "Record" });
    await panel.getByRole("button", { name: "Edit record" }).click();
    const form = panel.getByRole("form", { name: "Edit the record" });
    await form.getByLabel("Desired condition").fill("A draft kept through a conflict");
    const current = JSON.parse((await horizon("record", "get", adoption)).stdout) as { resource: { record: { meta: { revision: string } } } };
    await horizonWith(
      JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { record_id: adoption, expected_revision: Number(current.resource.record.meta.revision), patch: { title: "Retitled in another session" }, update_mask: "title" } }),
      "record",
      "update",
      "--file",
      "-",
    );
    await form.getByRole("button", { name: "Save" }).click();
    await expect(form.getByRole("alert")).toBeVisible();
    await page.screenshot({ path: `${out}/conflict-desktop.png` });

    // An empty instance.
    await reset();
    await shoot(page, "empty", "/");
  });
});
