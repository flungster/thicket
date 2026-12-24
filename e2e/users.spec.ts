import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";

/**
 * Users admin, invites and signup (implementation-plan M4-T01 done-when):
 * an admin invites a new user, the new user signs up through the invite
 * link in a fresh browser context and sees their own personal space — and
 * no one else's private space.
 */
test("admin invites a user who signs up into their own space", async ({
  browser,
}) => {
  // Ann (the setup admin) creates an invite through /settings/users.
  const adminContext = await browser.newContext();
  const admin = await adminContext.newPage();
  await signIn(admin);

  await admin.goto("/settings/users");
  await expect(admin.getByTestId("users-page")).toBeVisible();
  await expect(admin.getByTestId("user-ann")).toBeVisible();

  await admin.getByTestId("invite-button").click();
  await admin.getByRole("button", { name: "Create invite" }).click();
  await expect(admin.getByTestId("invite-link")).toBeVisible();
  const link = (await admin.getByTestId("invite-link").textContent()) ?? "";
  const token = link.split("invite=")[1];
  expect(token).toBeTruthy();
  await admin.getByRole("button", { name: "Done" }).click();
  await adminContext.close();

  // The new user signs up through the link in a fresh context.
  const newUserContext = await browser.newContext();
  const newUser = await newUserContext.newPage();
  await newUser.goto(`/signup?invite=${token}`);
  await expect(newUser.getByTestId("signup-form")).toBeVisible();

  await newUser.getByLabel("Email").fill("cara@example.com");
  await newUser.getByLabel("Username").fill("cara");
  await newUser.getByLabel("Display name").fill("Cara");
  await newUser.getByLabel("Password").fill("correct horse battery");
  await newUser.getByRole("button", { name: "Sign up" }).click();

  // Signed in: the sidebar lists her personal space, created at signup.
  await expect(newUser.getByTestId("user-menu")).toBeVisible({
    timeout: 15_000,
  });
  await expect(newUser.getByTestId("spaces-list")).toContainText(
    "Cara's space",
  );

  // Ann's private space is not visible to Cara.
  await expect(newUser.getByTestId("spaces-list")).not.toContainText(
    "Ann's space",
  );

  await newUserContext.close();
});
