import { expect, test } from "@playwright/test";
import { CREDENTIALS, runSql, signIn } from "./helpers";

/**
 * Presence banner (implementation-plan M3-T08b done-when): two browser
 * contexts on the same page see each other. The second user does not exist
 * yet in M3 (signup/invites are M4), so the spec seeds her directly with
 * the setup admin's password hash — the same helper history.spec.ts uses.
 */

const BOB = { user: "bob", password: CREDENTIALS.password, displayName: "Bob" };

/** Seeds Bob with the admin's password hash and EDITOR on the space. */
function seedBob(spaceId: string) {
  runSql(
    `INSERT INTO users (email, username, display_name, password_hash, role_key)
     SELECT 'bob@example.com', 'bob', 'Bob', password_hash, 'MEMBER'
     FROM users WHERE username = 'ann'
       AND NOT EXISTS (SELECT 1 FROM users WHERE username = 'bob')`,
  );
  runSql(
    `INSERT INTO space_members (space_id, user_id, role_key)
     SELECT '${spaceId}', id, 'EDITOR' FROM users WHERE username = 'bob'
       AND NOT EXISTS (SELECT 1 FROM space_members WHERE space_id = '${spaceId}'
         AND user_id = (SELECT id FROM users WHERE username = 'bob'))`,
  );
}

test("two users on a page see who is typing", async ({ browser }) => {
  // Ann creates the space and page through the API.
  const annContext = await browser.newContext();
  const ann = await annContext.newPage();
  await signIn(ann);
  const space = await ann.request.post("/api/v1/spaces", {
    data: { name: "Presence test" },
  });
  expect(space.ok()).toBeTruthy();
  const { id: spaceId } = (await space.json()) as { id: string };
  const created = await ann.request.post("/api/v1/pages", {
    data: { spaceId, title: "Shared doc", contentMd: "hi\n" },
  });
  expect(created.ok()).toBeTruthy();
  const { id: pageId } = (await created.json()) as { id: string };
  seedBob(spaceId);

  // Ann opens the page: her first heartbeat lands immediately.
  await ann.goto(`/p/${pageId}`);
  await expect(ann.getByTestId("page-screen")).toBeVisible();
  // Ann types; wait for the heartbeat that reports it.
  const editingBeat = ann.waitForResponse(
    (response) =>
      response.url().endsWith("/presence") &&
      response.request().postDataJSON().editing === true,
    { timeout: 40_000 },
  );
  await ann.getByTestId("page-title").fill("Shared doc, edited");
  await editingBeat;

  // Bob signs in through the login form and opens the same page.
  const bobContext = await browser.newContext();
  const bob = await bobContext.newPage();
  await bob.goto("/login");
  await bob.getByLabel("Email or username").fill(BOB.user);
  await bob.getByLabel("Password").fill(BOB.password);
  await bob.getByRole("button", { name: "Log in" }).click();
  await expect(bob.getByTestId("user-menu")).toBeVisible();

  await bob.goto(`/p/${pageId}`);
  // Bob's own beat is immediate; Ann's landed before Bob even opened the
  // page, so his first response already lists her.
  await expect(bob.getByTestId("presence-banner")).toContainText(
    "is also editing",
    {
      timeout: 30_000,
    },
  );
  await expect(bob.getByTestId("presence-indicators")).toBeVisible();

  // Ann sees Bob once his heartbeat lands (20 s cadence). He is only
  // reading, so he gets an indicator but no banner.
  await expect(
    ann.getByTestId("presence-indicators").getByTitle("Bob"),
  ).toBeVisible({ timeout: 40_000 });
  await expect(ann.getByTestId("presence-banner")).toBeHidden();

  await annContext.close();
  await bobContext.close();
});
