import { test, expect } from '@playwright/test';

test('admin downloads, previews and activates signed knowledge; report shows provenance', async ({ page }) => {
  test.skip(!process.env.PUBLIC_CATALOG_E2E_URL, 'Start tools/catalog-server/organization_smoke.py to provision real servers and credentials');
  const password = process.env.PUBLIC_CATALOG_E2E_PASSWORD!;
  await page.request.post('/api/login', { data: { email: 'admin@cache.example.test', password } });
  await page.goto('/public-catalog');
  await page.getByRole('button', { name: 'Download latest for preview' }).click();
  await expect(page.getByText('Verified snapshot retained for preview. Reports have not been changed.')).toBeVisible();
  await page.getByRole('button', { name: 'Preview release-1' }).click();
  await expect(page.getByText(/1 library category sets change/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Activate release' })).toBeDisabled();
  await page.getByLabel('Activation reason').fill('Synthetic E2E impact reviewed');
  await page.getByRole('button', { name: 'Activate release' }).click();
  await expect(page.getByText(/Catalog activated/)).toBeVisible();
  await page.request.post('/api/login', { data: { email: 'architect@cache.example.test', password } });
  await page.goto(`/redundancy?project=${process.env.PUBLIC_CATALOG_E2E_PROJECT}`);
  await expect(page.getByText('Public catalog: release-1', { exact: true })).toBeVisible();
  await page.goto('/public-catalog');
  await expect(page.getByRole('button', { name: 'Download latest for preview' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Preview release-1' }).click();
  await expect(page.getByRole('heading', { name: 'Activation preview: release-1' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Activate release' })).toHaveCount(0);
});
