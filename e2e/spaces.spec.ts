import { expect, test } from '@playwright/test'

/**
 * Sidebar spaces and the page tree (implementation-plan M1-T10a done-when):
 * create a space, nest pages, and keep them across a reload.
 *
 * Setup is one-shot per database, so this spec runs the wizard only when
 * needed and signs in otherwise (auth.spec.ts consumes it first).
 */
test('create space, nest pages, reload keeps the tree', async ({ page }) => {
  const status = await page.request.get('/api/v1/setup')
  const { required } = (await status.json()) as { required: boolean }

  if (required) {
    await page.goto('/setup')
    await page.getByLabel('Workspace name').fill('Homelab')
    await page.getByRole('button', { name: 'Continue' }).click()
    await page.getByLabel('Email').fill('ann@example.com')
    await page.getByLabel('Username').fill('ann')
    await page.getByLabel('Display name').fill('Ann')
    await page.getByLabel('Password').fill('correct horse battery')
    await page.getByRole('button', { name: 'Finish setup' }).click()
    await expect(page.getByTestId('user-menu')).toBeVisible()
  } else {
    await page.goto('/login')
    await page.getByLabel('Email or username').fill('ann')
    await page.getByLabel('Password').fill('correct horse battery')
    await page.getByRole('button', { name: 'Log in' }).click()
    await expect(page.getByTestId('user-menu')).toBeVisible()
  }
  await page.goto('/')

  // No spaces yet: the empty home offers the first one.
  await expect(page.getByTestId('first-space')).toBeVisible()
  await page.getByTestId('first-space').click()
  await page.getByLabel('Name').fill('Homelab wiki')
  await page.getByRole('button', { name: 'Create' }).click()

  // Lands on the space home; the sidebar lists the space.
  await expect(page).toHaveURL('/s/homelab-wiki')
  await expect(page.getByTestId('space-title')).toHaveText('Homelab wiki')

  // Create a root page with the space row's +.
  await page.getByRole('button', { name: 'New page in Homelab wiki' }).click()
  let rows = page.locator('[data-page-id]')
  await expect(rows).toHaveCount(1)

  // Nest a child under it with the row's +; the parent expands.
  await rows.first().hover()
  await page.getByRole('button', { name: 'New page under Untitled' }).click()
  await expect(rows).toHaveCount(2)

  // Rename the root page through the ⋯ menu.
  await rows.first().hover()
  await page.getByRole('button', { name: 'Actions for Untitled' }).first().click()
  await page.getByRole('menuitem', { name: 'Rename' }).click()
  await page.getByTestId('rename-input').fill('Network')
  await page.getByTestId('rename-input').press('Enter')
  await expect(rows.first()).toContainText('Network')

  // Reload: structure and expansion survive (localStorage + server order).
  await page.reload()
  await expect(page.getByTestId('spaces-list')).toContainText('Homelab wiki')
  rows = page.locator('[data-page-id]')
  await expect(rows).toHaveCount(2)
  await expect(rows.first()).toContainText('Network')
})