import { expect, test, type Page } from "@playwright/test";

import { horizon, horizonWith, reset } from "./control";

const tree = (page: Page) => page.getByRole("tree", { name: "Scope" });
const treeItem = (page: Page, name: string) => tree(page).getByRole("treeitem", { name, exact: true });
const treeNames = (page: Page) => tree(page).getByRole("treeitem").allTextContents();
const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });
const manage = (page: Page, name: string) => page.getByRole("group", { name: `Manage ${name}` });

/** created is the ID of the resource a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: { record?: { id: string }; area?: { id: string } } }[] } };
  const r = out.result.resources[0]?.resource;
  const id = r?.record?.id ?? r?.area?.id;
  expect(id).toBeTruthy();
  return id ?? "";
}

interface AreaJSON {
  area: { id: string; name: string; parent_id?: string; archived?: boolean };
}

/** areas are the instance's areas in tree order, archived ones included, as the CLI reads them. */
async function areas(): Promise<AreaJSON["area"][]> {
  const out = JSON.parse((await horizon("area", "list", "--archive", "include")).stdout) as { areas: AreaJSON[] };
  return out.areas.map((a) => a.area);
}

/** record is a record as the CLI reads it. */
async function record(id: string): Promise<{ area_ids?: string[]; archived?: boolean; meta: { revision: string } }> {
  const out = JSON.parse((await horizon("record", "get", id)).stdout) as { resource: { record: { area_ids?: string[]; archived?: boolean; meta: { revision: string } } } };
  return out.resource.record;
}

interface RoadmapJSON {
  entries?: { subject: { id: string }; source?: string; placement?: { id: string; horizon?: string; meta: { revision: string } } }[];
}

/** roadmapEntry is a subject's entry on one roadmap: global, or one area's. */
async function roadmapEntry(subject: string, area?: string) {
  const args = area ? ["--area", area, "--descendants"] : ["--global"];
  const out = JSON.parse((await horizon("roadmap", "show", ...args)).stdout) as RoadmapJSON;
  return out.entries?.find((e) => e.subject.id === subject);
}

/** place puts a subject on a roadmap under a horizon, as a new placement. */
async function place(subject: string, horizonLabel: string, area?: string) {
  const scope = area ? { area_id: area } : { global: {} };
  await horizonWith(JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { subject_id: subject, scope, create_if_absent: {}, horizon: horizonLabel } }), "roadmap", "place", "--file", "-");
}

/** newestChangeSet is the mutations of the latest ChangeSet, in order. */
async function newestChangeSet(): Promise<string[]> {
  const out = JSON.parse((await horizon("changes", "list", "--newest-first", "--page-size", "1")).stdout) as { changesets: { entries: { mutation: string }[] }[] };
  return out.changesets[0]?.entries.map((e) => e.mutation) ?? [];
}

test.describe("Areas", () => {
  test("are created and nested, reordered by keyboard, and another session sees the order", async ({ page, browser }) => {
    await reset();
    await page.goto("/areas");
    const form = page.getByRole("form", { name: "New area" });
    for (const [name, under] of [
      ["Home", ""],
      ["Kitchen", "Home"],
      ["Garden", "Home"],
    ] as const) {
      await form.getByLabel("New area").fill(name);
      if (under) await form.getByLabel("Under").selectOption({ label: under });
      else await form.getByLabel("Under").selectOption({ index: 0 });
      await form.getByRole("button", { name: "Create area" }).click();
      await expect(treeItem(page, name)).toBeVisible();
    }
    await expect(treeItem(page, "Kitchen")).toHaveAttribute("aria-level", "2");
    expect((await treeNames(page)).slice(2)).toEqual(["Home", "Kitchen", "Garden"]);

    // Alt with Up moves Garden above Kitchen, keyboard alone.
    await treeItem(page, "Garden").focus();
    await page.keyboard.press("Alt+ArrowUp");
    await expect.poll(() => treeNames(page)).toEqual(["Global", "Unassigned", "Home", "Garden", "Kitchen"]);
    await expect(treeItem(page, "Garden")).toBeFocused();

    // The settings view's Move down is the menu equivalent.
    await page.getByRole("button", { name: "Manage Kitchen" }).click();
    await manage(page, "Kitchen").getByRole("button", { name: "Move up" }).click();
    await expect.poll(() => treeNames(page)).toEqual(["Global", "Unassigned", "Home", "Kitchen", "Garden"]);
    await manage(page, "Kitchen").getByRole("button", { name: "Move down" }).click();
    await expect.poll(() => treeNames(page)).toEqual(["Global", "Unassigned", "Home", "Garden", "Kitchen"]);

    // A second browser session, and the CLI, read the saved order.
    const other = await browser.newContext();
    const second = await other.newPage();
    await second.goto("/");
    await expect.poll(() => treeNames(second)).toEqual(["Global", "Unassigned", "Home", "Garden", "Kitchen"]);
    await other.close();
    expect((await areas()).map((a) => a.name)).toEqual(["Home", "Garden", "Kitchen"]);

    // Renaming keeps the identity; describing it shows in the list.
    const kitchen = (await areas()).find((a) => a.name === "Kitchen")?.id ?? "";
    await manage(page, "Kitchen").getByLabel("Name").fill("Pantry");
    await manage(page, "Kitchen").getByLabel("Description").fill("What is stored");
    await manage(page, "Kitchen").getByRole("button", { name: "Save name and description" }).click();
    await expect(treeItem(page, "Pantry")).toBeVisible();
    expect((await areas()).find((a) => a.id === kitchen)?.name).toBe("Pantry");

    // An edit made elsewhere while this one is drafted is refused, not overwritten.
    await manage(page, "Pantry").getByLabel("Name").fill("Larder");
    const current = JSON.parse((await horizon("area", "get", kitchen)).stdout) as { resource: { area: { meta: { revision: string } } } };
    await horizonWith(
      JSON.stringify({
        idempotency_key: crypto.randomUUID(),
        mutation: { area_id: kitchen, expected_revision: Number(current.resource.area.meta.revision), patch: { description: "Kept by the other session" }, update_mask: "description" },
      }),
      "area",
      "update",
      "--file",
      "-",
    );
    await manage(page, "Pantry").getByRole("button", { name: "Save name and description" }).click();
    await expect(manage(page, "Pantry").getByRole("alert")).toContainText("changed since this was shown");
    expect((await areas()).find((a) => a.id === kitchen)?.name).toBe("Pantry");
    await manage(page, "Pantry").getByRole("button", { name: "Start again from the current version" }).click();
    await expect(manage(page, "Pantry").getByLabel("Description")).toHaveValue("Kept by the other session");
    await manage(page, "Pantry").getByLabel("Name").fill("Larder");
    await manage(page, "Pantry").getByRole("button", { name: "Save name and description" }).click();
    await expect(treeItem(page, "Larder")).toBeVisible();
    const larder = (await areas()).find((a) => a.id === kitchen) as AreaJSON["area"] & { description?: string };
    expect(larder.description).toBe("Kept by the other session");
  });

  test("refuses a move that a concurrent one makes a cycle, explains it, and leaves the tree as it stands", async ({ page }) => {
    await reset();
    const a = created((await horizon("area", "create", "--name", "Alpha")).stdout);
    const b = created((await horizon("area", "create", "--name", "Beta")).stdout);
    await page.goto("/areas");
    await page.getByRole("button", { name: "Manage Alpha" }).click();
    await manage(page, "Alpha").getByLabel("Move Alpha under").selectOption({ label: "Beta" });

    // Another client moves Beta under Alpha while this page still shows
    // the tree from before: its updates are held back.
    await page.route("**/horizon.v1.HorizonService/ListChanges", (r) => r.abort());
    await horizon("area", "move", "--area-id", b, "--expected-revision", "1", "--parent-id", a);
    await manage(page, "Alpha").getByRole("button", { name: "Move", exact: true }).click();

    await expect(manage(page, "Alpha").getByRole("alert")).toContainText("That would put Alpha inside itself, so nothing moved");
    await page.unroute("**/horizon.v1.HorizonService/ListChanges");
    const now = await areas();
    expect(now.find((x) => x.id === a)?.parent_id).toBeUndefined();
    expect(now.find((x) => x.id === b)?.parent_id).toBe(a);
    // The page shows the tree as it stands, and no longer offers the cycle.
    await expect(treeItem(page, "Beta")).toHaveAttribute("aria-level", "2");
    await expect(manage(page, "Alpha").getByLabel("Move Alpha under").locator("option", { hasText: "Beta" })).toHaveCount(0);
  });

  test("a membership change that strands a placement asks first: cancel applies nothing, resolving applies everything at once", async ({ page }) => {
    await reset();
    const writing = created((await horizon("area", "create", "--name", "Writing")).stdout);
    const garden = created((await horizon("area", "create", "--name", "Garden")).stdout);
    const o = created((await horizon("outcome", "create", "--title", "Finish the book", "--desired-condition", "Printed", "--area", writing, "--area", garden)).stdout);
    await place(o, "Now", writing);
    await place(o, "Later");
    const placed = await roadmapEntry(o, writing);
    expect(placed?.source).toBe("exact");

    await page.goto(`/?record=${o}`);
    await panel(page).getByRole("button", { name: "Edit areas" }).click();
    await panel(page).getByLabel("Writing").uncheck();
    await panel(page).getByRole("button", { name: "Save areas" }).click();

    const dialog = page.getByRole("dialog", { name: "Placements this change would strand" });
    await expect(dialog).toBeVisible();
    const choices = dialog.getByRole("group", { name: "Finish the book: Now, on Writing's roadmap" });
    await expect(choices.getByLabel("Remove this placement")).toBeEnabled();
    // The global roadmap holds it already, so that move is not offered.
    await expect(choices.getByLabel(/Move it to the global roadmap/)).toBeDisabled();
    await expect(choices).toContainText("not available: it already has a placement there");
    await expect(choices.getByLabel(/Move it to Garden's roadmap/)).toBeEnabled();
    await expect(dialog.getByRole("button", { name: "Apply the change and these choices" })).toBeDisabled();

    // Cancelling applies nothing at all, and forgets the choice made.
    await choices.getByLabel("Remove this placement").check();
    await dialog.getByRole("button", { name: "Cancel, change nothing" }).click();
    await expect(dialog).toBeHidden();
    expect((await record(o)).area_ids?.sort()).toEqual([writing, garden].sort());
    expect((await roadmapEntry(o, writing))?.placement?.id).toBe(placed?.placement?.id);

    // Resolving applies the membership change and the choice together.
    await panel(page).getByRole("button", { name: "Save areas" }).click();
    await expect(choices.getByLabel("Remove this placement")).not.toBeChecked();
    await choices.getByLabel(/Move it to Garden's roadmap/).check();
    await dialog.getByRole("button", { name: "Apply the change and these choices" }).click();
    await expect(dialog).toBeHidden();
    await expect(panel(page).getByRole("button", { name: "Edit areas" })).toBeVisible();
    expect((await record(o)).area_ids).toEqual([garden]);
    const moved = await roadmapEntry(o, garden);
    expect(moved?.source).toBe("exact");
    expect(moved?.placement?.horizon).toBe("Now");
    expect((await roadmapEntry(o))?.placement?.horizon).toBe("Later");
    expect(await newestChangeSet()).toEqual(["set_record_areas", "remove_planning_placement", "set_planning_placement"]);
  });

  test("an area move that strands a placement keeps the choices through a stale revision, and applies nothing until resolved", async ({ page }) => {
    await reset();
    const steading = created((await horizon("area", "create", "--name", "Steading")).stdout);
    const community = created((await horizon("area", "create", "--name", "Community", "--parent-id", steading)).stdout);
    const o = created((await horizon("outcome", "create", "--title", "A shared tool library", "--desired-condition", "Lending", "--area", community)).stdout);
    await place(o, "Next", steading);

    await page.goto("/areas");
    await page.getByRole("button", { name: "Manage Community" }).click();
    await manage(page, "Community").getByLabel("Move Community under").selectOption({ index: 0 });
    await manage(page, "Community").getByRole("button", { name: "Move", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "Placements this change would strand" });
    const choices = dialog.getByRole("group", { name: "A shared tool library: Next, on Steading's roadmap" });
    await choices.getByLabel("Remove this placement").check();

    // Someone relabels the placement meanwhile: applying meets a stale revision.
    const before = await roadmapEntry(o, steading);
    await horizonWith(
      JSON.stringify({ idempotency_key: crypto.randomUUID(), mutation: { subject_id: o, scope: { area_id: steading }, expected_revision: Number(before?.placement?.meta.revision), horizon: "Later" } }),
      "roadmap",
      "place",
      "--file",
      "-",
    );
    await dialog.getByRole("button", { name: "Apply the change and these choices" }).click();
    await expect(dialog).toBeHidden();
    await expect(manage(page, "Community").getByRole("alert")).toContainText("nothing was changed");
    expect((await areas()).find((x) => x.id === community)?.parent_id).toBe(steading);
    expect((await roadmapEntry(o, steading))?.placement?.horizon).toBe("Later");

    // Trying again starts from the choice already made.
    await manage(page, "Community").getByRole("button", { name: "Move", exact: true }).click();
    const again = page.getByRole("dialog", { name: "Placements this change would strand" });
    await expect(again.getByRole("group", { name: "A shared tool library: Later, on Steading's roadmap" }).getByLabel("Remove this placement")).toBeChecked();
    await again.getByRole("button", { name: "Apply the change and these choices" }).click();
    await expect(again).toBeHidden();
    expect((await areas()).find((x) => x.id === community)?.parent_id).toBeUndefined();
    expect((await roadmapEntry(o, steading))?.source).not.toBe("exact");
    expect(await newestChangeSet()).toEqual(["move_area", "remove_planning_placement"]);
  });

  test("two placements of one subject cannot both be moved to the same roadmap", async ({ page }) => {
    await reset();
    const writing = created((await horizon("area", "create", "--name", "Writing")).stdout);
    const garden = created((await horizon("area", "create", "--name", "Garden")).stdout);
    const o = created((await horizon("outcome", "create", "--title", "Plant a hedge", "--desired-condition", "Grown", "--area", writing, "--area", garden)).stdout);
    await place(o, "Now", writing);
    await place(o, "Next", garden);

    await page.goto(`/?record=${o}`);
    await panel(page).getByRole("button", { name: "Edit areas" }).click();
    await panel(page).getByLabel("Writing").uncheck();
    await panel(page).getByLabel("Garden").uncheck();
    await panel(page).getByRole("button", { name: "Save areas" }).click();
    const dialog = page.getByRole("dialog", { name: "Placements this change would strand" });
    const first = dialog.getByRole("group", { name: "Plant a hedge: Now, on Writing's roadmap" });
    const second = dialog.getByRole("group", { name: "Plant a hedge: Next, on Garden's roadmap" });
    await expect(second.getByLabel(/Move it to the global roadmap/)).toBeEnabled();
    await first.getByLabel(/Move it to the global roadmap/).check();
    await expect(second.getByLabel(/Move it to the global roadmap/)).toBeDisabled();
    await expect(second).toContainText("not available: its other placement is moving there");
    await second.getByLabel("Remove this placement").check();
    await dialog.getByRole("button", { name: "Apply the change and these choices" }).click();
    await expect(dialog).toBeHidden();
    expect((await record(o)).area_ids ?? []).toEqual([]);
    expect((await roadmapEntry(o))?.placement?.horizon).toBe("Now");
  });

  test("archiving an area archives none of its records or children, and an explicit control reaches it", async ({ page }) => {
    await reset();
    const home = created((await horizon("area", "create", "--name", "Home")).stdout);
    const kitchen = created((await horizon("area", "create", "--name", "Kitchen", "--parent-id", home)).stdout);
    const r = created((await horizon("interest", "create", "--title", "Keep bees", "--area", home)).stdout);

    await page.goto("/areas");
    await page.getByRole("button", { name: "Manage Home" }).click();
    await expect(manage(page, "Home")).toContainText("Its child area stays as it is, and its records keep their memberships");
    await manage(page, "Home").getByRole("button", { name: "Archive Home" }).click();
    await expect(treeItem(page, "Home")).toHaveCount(0);
    // Its child stays in the drawer, saying where it sits.
    await expect(treeItem(page, "Kitchen in an archived area")).toBeVisible();

    const now = await areas();
    expect(now.find((a) => a.id === home)?.archived).toBe(true);
    expect(now.find((a) => a.id === kitchen)?.archived).toBeFalsy();
    const bees = await record(r);
    expect(bees.archived).toBeFalsy();
    expect(bees.area_ids).toEqual([home]);

    // The record names its archived area, and can leave it.
    await page.goto(`/?record=${r}`);
    await expect(panel(page).getByRole("link", { name: "Home" })).toBeVisible();
    await expect(panel(page)).toContainText("(archived)");
    await page.goto("/areas");

    // The drawer's explicit control shows it, and its records are there.
    await page.getByLabel("Show archived areas").first().check();
    await treeItem(page, "Home archived").click();
    await page.goto(`/exploration?area=${home}`);
    await expect(page.getByRole("link", { name: "Keep bees" }).first()).toBeVisible();

    // Restoring puts it back.
    await page.goto("/areas");
    await page.getByRole("main").getByLabel("Show archived areas").check();
    await page.getByRole("button", { name: "Manage Home" }).click();
    await manage(page, "Home").getByRole("button", { name: "Restore Home" }).click();
    await expect.poll(async () => (await areas()).find((a) => a.id === home)?.archived ?? false).toBe(false);
  });
});
