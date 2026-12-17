import { expect, test } from "@playwright/test";

// Alice is the platform admin the dev stack bootstraps. Registering a service needs a running
// connector service, which the stack does not have; these cover what an admin does without one.
test("an admin creates a registration token, which is shown once, and is told when a service does not answer", async ({
  page,
}) => {
  await page.goto("/m/ingestion/connectors");
  await expect(page.getByRole("heading", { name: "Services" })).toBeVisible();
  await expect(page.getByText(/No services yet/)).toBeVisible();
  await expect(page.getByText(/Approve a service above first/)).toBeVisible();
  await expect(page.getByRole("button", { name: /Add connector/ })).toBeDisabled();

  await page.getByRole("button", { name: "Create registration token" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Label").fill("browser test");
  await dialog.getByRole("button", { name: "Create token" }).click();
  await expect(dialog.getByLabel("Registration token")).not.toHaveValue("");
  await dialog.getByRole("button", { name: "Done" }).click();
  await page.getByRole("button", { name: "Create registration token" }).click();
  await expect(page.getByRole("dialog").getByLabel("Registration token")).toHaveCount(0);
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: /Add service by URL/ }).click();
  await dialog.getByLabel("Service URL").fill("http://127.0.0.1:9");
  await dialog.getByLabel(/Allow http/).check();
  await dialog.getByRole("button", { name: "Add service" }).click();
  await expect(dialog.getByRole("alert").or(dialog.locator("[id$=url-err]"))).toBeVisible();
});
