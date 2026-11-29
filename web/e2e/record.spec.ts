import { expect, test, type Locator, type Page } from "@playwright/test";

import { horizon, horizonWith, reset } from "./control";

const panel = (page: Page) => page.getByRole("complementary", { name: "Record" });

/** created is the ID of the record a CLI create printed. */
function created(stdout: string): string {
  const out = JSON.parse(stdout) as { result: { resources: { resource: { record: { id: string } } }[] } };
  const id = out.result.resources[0]?.resource.record.id;
  expect(id).toBeTruthy();
  return id ?? "";
}

async function openRecord(page: Page, id: string) {
  await page.goto(`/?record=${id}`);
  await expect(panel(page).getByRole("heading", { level: 2 })).toBeVisible();
}

/** createInDialog makes a record of a kind from the header's New dialog. */
async function createInDialog(page: Page, kind: string, title: string, fields: Record<string, string> = {}) {
  await page.getByRole("button", { name: /^New / }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Kind").selectOption(kind);
  await dialog.getByLabel("Title").fill(title);
  for (const [label, value] of Object.entries(fields)) {
    const field = dialog.getByLabel(label);
    if ((await field.evaluate((e) => e.tagName)) === "SELECT") await field.selectOption({ label: value });
    else await field.fill(value);
  }
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog).toBeHidden();
  await expect(panel(page).getByRole("heading", { name: title })).toBeVisible();
}

async function edit(page: Page, fill: (form: Locator) => Promise<void>) {
  await panel(page).getByRole("button", { name: "Edit record" }).click();
  const form = panel(page).getByRole("form", { name: "Edit the record" });
  await fill(form);
  await form.getByRole("button", { name: "Save" }).click();
  await expect(form).toBeHidden();
}

test.describe("Each kind", () => {
  test("is created with only its minimum content, then fully edited", async ({ page }) => {
    await reset();
    await page.goto("/");

    await createInDialog(page, "interest", "Bird song");
    await edit(page, async (f) => {
      await f.getByLabel("Focus").fill("Dawn chorus");
      await f.getByLabel("Tags").fill("sound, mornings");
    });
    await expect(panel(page).getByText("Dawn chorus")).toBeVisible();
    await expect(panel(page).getByText("Tags: sound, mornings")).toBeVisible();

    await createInDialog(page, "inquiry", "How do restores fail?", { Question: "What breaks a restore?" });
    await edit(page, async (f) => {
      await f.getByRole("button", { name: "Add an open question" }).click();
      await f.getByLabel("Open question 1").fill("Does the schema matter?");
    });
    await expect(panel(page).getByText("Does the schema matter?")).toBeVisible();

    await createInDialog(page, "outcome", "Restores are rehearsed", { "Desired condition": "A restore is rehearsed each quarter" });
    await edit(page, async (f) => {
      await f.getByLabel("Mode").selectOption({ label: "maintain" });
      await f.getByLabel("Scale").selectOption({ label: "goal" });
      await f.getByLabel("Target date").fill("2027-03-31");
      await f.getByLabel("Review condition").fill("After each restore");
      await f.getByRole("button", { name: "Add a criterion" }).click();
      await f.getByLabel("Criterion 1", { exact: true }).fill("Restore time");
      await f.getByLabel("Criterion 1 target").selectOption({ label: "at most" });
      await f.getByLabel("Criterion 1 value").fill("30");
      await f.getByLabel("Criterion 1 unit").fill("minutes");
    });
    await expect(panel(page).getByText("maintain").first()).toBeVisible();
    await expect(panel(page).getByText("Restore time")).toBeVisible();
    await expect(panel(page).getByText("(at most 30 minutes)")).toBeVisible();
    await expect(panel(page).getByText("2027-03-31")).toBeVisible();

    await createInDialog(page, "strategy", "Rehearse by hand", { Approach: "Run the restore manually each quarter" });
    await edit(page, async (f) => {
      await f.getByRole("button", { name: "Add an assumption" }).click();
      await f.getByLabel("Assumption 1").fill("A quarter is often enough");
      await f.getByRole("button", { name: "Add a review condition" }).click();
      await f.getByLabel("Review condition 1").fill("A restore fails");
    });
    await expect(panel(page).getByText("A quarter is often enough")).toBeVisible();
    await expect(panel(page).getByText("A restore fails")).toBeVisible();

    await createInDialog(page, "possibility", "Automate the restore");
    await expect(panel(page).getByRole("button", { name: "Adopt possibility…" })).toBeVisible();

    await createInDialog(page, "commitment", "Spend time on restores", { Target: "Restores are rehearsed", Scope: "Two rehearsals" });
    await edit(page, async (f) => {
      await f.getByLabel("Owner", { exact: true }).fill("The household");
      await f.getByLabel("From").fill("2027-01-01");
      await f.getByLabel("Until").fill("2027-06-30");
      await f.getByLabel("Scope").fill("Two rehearsals and a write-up");
    });
    await expect(panel(page).getByText("Two rehearsals and a write-up")).toBeVisible();
    await expect(panel(page).getByText("The household")).toBeVisible();
    await expect(panel(page).getByText("2027-01-01 to 2027-06-30")).toBeVisible();
  });

  test("shows a refused field's error beside it, and keeps the draft", async ({ page }) => {
    await reset();
    const id = created((await horizon("outcome", "create", "--title", "Keep it", "--desired-condition", "It holds", "-o", "json")).stdout);
    await openRecord(page, id);
    await panel(page).getByRole("button", { name: "Edit record" }).click();
    const form = panel(page).getByRole("form", { name: "Edit the record" });
    await form.getByLabel("Desired condition").fill("");
    await form.getByLabel("Title").fill("Keep it, edited");
    await form.getByRole("button", { name: "Save" }).click();
    const field = form.getByLabel("Desired condition");
    await expect(field).toHaveAttribute("aria-invalid", "true");
    await expect(form.getByRole("alert")).toContainText("The field concerned is marked above.");
    await expect(field).toBeFocused();
    await expect(form.getByLabel("Title")).toHaveValue("Keep it, edited");
  });
});

test.describe("A stale edit", () => {
  test("is not lost", async ({ page }) => {
    await reset();
    const id = created((await horizon("outcome", "create", "--title", "Recoverable archive", "--desired-condition", "Restores work", "-o", "json")).stdout);
    await openRecord(page, id);
    // Given a draft edit to an outcome's desired condition
    await panel(page).getByRole("button", { name: "Edit record" }).click();
    const form = panel(page).getByRole("form", { name: "Edit the record" });
    await form.getByLabel("Desired condition").fill("Restores work, and are rehearsed");
    // And another client saves a new revision of that outcome
    await horizonWith(
      JSON.stringify({ mutation: { patch: { outcome: { desired_condition: "Restores work within an hour" } }, update_mask: ["outcome.desired_condition"] } }),
      "record", "update", id, "--expected-revision", "1", "--file", "-",
    );
    // When the draft is saved
    await form.getByRole("button", { name: "Save" }).click();
    // Then the UI shows both versions and keeps the draft for a deliberate retry
    const conflict = form.getByRole("region", { name: /Someone else saved this record/ });
    await expect(conflict).toBeVisible();
    const row = conflict.getByRole("row", { name: /Desired condition/ });
    await expect(row).toContainText("Restores work within an hour");
    await expect(row).toContainText("Restores work, and are rehearsed");
    await expect(form.getByLabel("Desired condition")).toHaveValue("Restores work, and are rehearsed");

    await conflict.getByRole("button", { name: /Keep editing my draft against revision 2/ }).click();
    await form.getByRole("button", { name: "Save" }).click();
    await expect(form).toBeHidden();
    await expect(panel(page).getByText("Restores work, and are rehearsed")).toBeVisible();
    await expect(panel(page).getByText(/^Revision 3/)).toBeVisible();
  });
});

test.describe("State actions", () => {
  test("a maintenance outcome cannot be marked achieved", async ({ page }) => {
    await reset();
    // Given a maintain-mode outcome in pursuing
    const id = created((await horizon("outcome", "create", "--title", "Records stay recoverable", "--desired-condition", "Restores work", "--mode", "maintain", "-o", "json")).stdout);
    await horizonWith(JSON.stringify({ mutation: { to: { outcome: "pursuing" } } }), "record", "transition", id, "--expected-revision", "1", "--file", "-");
    // When its detail opens
    await openRecord(page, id);
    await expect(panel(page).getByText("pursuing").first()).toBeVisible();
    // Then no "Mark achieved" action is offered
    await expect(panel(page).getByRole("button", { name: "Pause outcome" })).toBeVisible();
    await expect(panel(page).getByRole("button", { name: /achieved/i })).toHaveCount(0);
  });

  test("offer only allowed moves, say nothing related changes, and explain a refusal without losing the reason", async ({ page }) => {
    await reset();
    const id = created((await horizon("strategy", "create", "--title", "Do it by hand", "--approach", "Manually", "-o", "json")).stdout);
    await openRecord(page, id);
    const actions = panel(page).getByRole("group", { name: "State" });
    await expect(actions.getByRole("button")).toHaveText(["Select strategy", "Mark strategy superseded…", "Retire strategy", "Archive"]);

    // Superseding needs a replacement, so it asks for one; a refusal keeps what was entered.
    await actions.getByRole("button", { name: "Mark strategy superseded…" }).click();
    const dialog = page.getByRole("dialog", { name: "Supersede Do it by hand" });
    await expect(dialog).toContainText("No outcome's state and no commitment changes.");
    await dialog.getByLabel("Reason").fill("A better way exists");
    await dialog.getByRole("button", { name: "Supersede strategy" }).click();
    await expect(dialog.getByRole("alert")).toContainText("The replacement needs a title and an approach.");
    await expect(dialog.getByLabel("Reason")).toHaveValue("A better way exists");
    await dialog.getByRole("button", { name: "Cancel" }).click();

    await actions.getByRole("button", { name: "Select strategy" }).click();
    await page.getByRole("dialog", { name: "Select strategy" }).getByRole("button", { name: "Select strategy" }).click();
    await expect(panel(page).getByText("selected").first()).toBeVisible();
    await expect(actions.getByRole("button", { name: "Select strategy" })).toHaveCount(0);
    await expect(actions.getByRole("button", { name: "Return strategy to proposed" })).toBeVisible();
  });

  test("a closed commitment offers no move at all", async ({ page }) => {
    await reset();
    const target = created((await horizon("outcome", "create", "--title", "Target", "--desired-condition", "x", "-o", "json")).stdout);
    const id = created((await horizon("commitment", "create", "--title", "Not now", "--target-id", target, "--scope", "Some", "-o", "json")).stdout);
    await horizonWith(JSON.stringify({ mutation: { to: { commitment: "withdrawn" } } }), "record", "transition", id, "--expected-revision", "1", "--file", "-");
    await openRecord(page, id);
    await expect(panel(page).getByRole("group", { name: "State" }).getByRole("button")).toHaveText(["Archive"]);
  });
});

test.describe("An archived record", () => {
  test("deep-links, shows that it is archived, and offers restore", async ({ page }) => {
    await reset();
    const id = created((await horizon("interest", "create", "--title", "Old interest", "-o", "json")).stdout);
    await horizon("record", "archive", id, "--expected-revision", "1");
    await page.goto(`/records/${id}`);
    await expect(page.getByRole("heading", { level: 1, name: "Old interest" })).toBeVisible();
    await expect(page.getByText("This record is archived")).toBeVisible();
    await page.getByRole("button", { name: "Restore" }).click();
    await expect(page.getByText("This record is archived")).toBeHidden();
    await expect(page.getByRole("button", { name: "Archive" })).toBeVisible();
  });
});

test.describe("The detail panel", () => {
  test("edits areas without copying the record, and shows provenance", async ({ page }) => {
    await reset({ demo: true });
    const id = created((await horizon("interest", "create", "--title", "Two homes", "-o", "json")).stdout);
    await openRecord(page, id);
    const p = panel(page);
    await expect(p.getByText("Unassigned.")).toBeVisible();
    await p.getByRole("button", { name: "Edit areas" }).click();
    await p.getByPlaceholder("Find an area").fill("ou");
    await p.getByLabel("Household").check();
    await p.getByPlaceholder("Find an area").fill("");
    await p.getByLabel("Writing").check();
    await p.getByRole("button", { name: "Save areas" }).click();
    await expect(p.getByRole("link", { name: "Household" })).toBeVisible();
    await expect(p.getByRole("link", { name: "Writing" })).toBeVisible();
    const listed = await horizon("record", "list", "-o", "json");
    expect(listed.stdout.split("Two homes").length - 1).toBe(1);

    await expect(p.getByText("Written by")).toBeVisible();
    await expect(p.locator("dd").filter({ hasText: /^ui \(web\)$/ })).toBeVisible();
  });

  test("works by keyboard alone, and names every control", async ({ page }) => {
    await reset();
    const id = created((await horizon("interest", "create", "--title", "Keyboard only", "-o", "json")).stdout);
    await openRecord(page, id);
    const p = panel(page);
    await p.getByRole("button", { name: "Edit record" }).focus();
    await page.keyboard.press("Enter");
    await expect(p.getByLabel("Title")).toBeFocused();
    await page.keyboard.press("End");
    await page.keyboard.type(", typed");
    await p.getByRole("button", { name: "Save" }).focus();
    await page.keyboard.press("Enter");
    await expect(p.getByRole("heading", { name: "Keyboard only, typed" })).toBeVisible();

    await p.getByRole("button", { name: "Edit record" }).focus();
    await page.keyboard.press("Enter");
    const tree = await p.ariaSnapshot();
    const unnamed = tree.split("\n").filter((l) => /^\s*- (button|textbox|combobox|checkbox|link)\s*$/.test(l) || /^\s*- (button|textbox|combobox|checkbox|link):/.test(l));
    expect(unnamed, tree).toEqual([]);
  });
});

test.describe("Retrying after a conflict", () => {
  test("keeps what someone else saved to the fields the draft did not touch", async ({ page }) => {
    await reset();
    const id = created((await horizon("outcome", "create", "--title", "Original title", "--desired-condition", "It holds", "-o", "json")).stdout);
    await openRecord(page, id);
    await panel(page).getByRole("button", { name: "Edit record" }).click();
    const form = panel(page).getByRole("form", { name: "Edit the record" });
    await form.getByLabel("Title").fill("My title");
    await horizonWith(JSON.stringify({ mutation: { patch: { body: "Their new body" }, update_mask: ["body"] } }), "record", "update", id, "--expected-revision", "1", "--file", "-");
    await form.getByRole("button", { name: "Save" }).click();
    await expect(form.getByText("They changed none of the fields you changed")).toBeVisible();
    const keep = form.getByRole("button", { name: /Keep editing my draft against revision 2/ });
    await expect(keep).toBeFocused();
    await keep.click();
    await expect(form.getByLabel("Body")).toHaveValue("Their new body");
    await form.getByRole("button", { name: "Save" }).click();
    await expect(form).toBeHidden();
    await expect(panel(page).getByRole("heading", { name: "My title" })).toBeVisible();
    await expect(panel(page).getByText("Their new body")).toBeVisible();
    await expect(panel(page).getByRole("button", { name: "Edit record" })).toBeFocused();
  });
});

test.describe("Criteria", () => {
  test("change their target and save, and catch an incomplete one on its row", async ({ page }) => {
    await reset();
    const id = created((await horizon("outcome", "create", "--title", "Fast restores", "--desired-condition", "Restores are quick", "-o", "json")).stdout);
    await openRecord(page, id);
    await edit(page, async (f) => {
      await f.getByRole("button", { name: "Add a criterion" }).click();
      await f.getByLabel("Criterion 1", { exact: true }).fill("Restore time");
      await f.getByLabel("Criterion 1 target").selectOption({ label: "at most" });
      await f.getByLabel("Criterion 1 value").fill("30");
      await f.getByLabel("Criterion 1 unit").fill("minutes");
    });
    await expect(panel(page).getByText("(at most 30 minutes)")).toBeVisible();

    await edit(page, async (f) => {
      await f.getByLabel("Criterion 1 value").fill("45");
    });
    await expect(panel(page).getByText("(at most 45 minutes)")).toBeVisible();

    await panel(page).getByRole("button", { name: "Edit record" }).click();
    const form = panel(page).getByRole("form", { name: "Edit the record" });
    await form.getByLabel("Criterion 1 value").fill("");
    await form.getByRole("button", { name: "Save" }).click();
    await expect(form.getByText("Give the target a value, or choose no numeric target.")).toBeVisible();
    await expect(form.getByLabel("Criterion 1", { exact: true })).toHaveAttribute("aria-invalid", "true");
    await expect(form.getByLabel("Criterion 1", { exact: true })).toBeFocused();
  });
});

test.describe("A refused edit", () => {
  test("says why, even when no field is to blame", async ({ page }) => {
    await reset();
    const target = created((await horizon("outcome", "create", "--title", "Target", "--desired-condition", "x", "-o", "json")).stdout);
    const id = created((await horizon("commitment", "create", "--title", "Done with", "--target-id", target, "--scope", "Some", "-o", "json")).stdout);
    await horizonWith(JSON.stringify({ mutation: { to: { commitment: "withdrawn" } } }), "record", "transition", id, "--expected-revision", "1", "--file", "-");
    await openRecord(page, id);
    await panel(page).getByRole("button", { name: "Edit record" }).click();
    const form = panel(page).getByRole("form", { name: "Edit the record" });
    await form.getByLabel("Scope").fill("More");
    await form.getByRole("button", { name: "Save" }).click();
    const alert = form.getByRole("alert");
    await expect(alert).toContainText("Not saved:");
    await expect(alert).toContainText(/withdrawn|history/);
    await expect(form.getByLabel("Scope")).toHaveValue("More");
  });
});

test.describe("What a record points at", () => {
  test("an adopted possibility shows what it became and can add more; a commitment shows its target", async ({ page }) => {
    await reset();
    const inquiry = created((await horizon("inquiry", "create", "--title", "How would it work?", "--question", "How?", "-o", "json")).stdout);
    const id = created((await horizon("possibility", "create", "--title", "Automate it", "-o", "json")).stdout);
    await openRecord(page, id);
    await panel(page).getByRole("button", { name: "Adopt possibility…" }).click();
    const dialog = page.getByRole("dialog", { name: "Adopt possibility" });
    await dialog.getByLabel("How would it work?").check();
    await dialog.getByRole("button", { name: "Adopt possibility" }).click();
    await expect(dialog).toBeHidden();
    await expect(panel(page).getByRole("link", { name: "How would it work?" })).toBeVisible();
    await expect(panel(page).getByRole("button", { name: "Add what it became…" })).toBeVisible();

    const c = created((await horizon("commitment", "create", "--title", "Look into it", "--target-id", inquiry, "--scope", "A week", "-o", "json")).stdout);
    await openRecord(page, c);
    await expect(panel(page).getByRole("link", { name: "How would it work?" })).toBeVisible();
  });
});
