import { test, expect } from '@playwright/test';
import pg from 'pg';

const token = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
const uuid = '11111111-1111-4111-8111-111111111111';
const mockURL = `http://localhost:${process.env.E2E_EXTERNAL_APIS_MOCK_PORT ?? 3199}`;

test.afterEach(async () => {
  const db = new pg.Client({ connectionString: process.env.E2E_DATABASE_URL });
  await db.connect();
  try {
    const sources = await db.query(`SELECT ps.id,ps.project_id FROM project_sources ps JOIN integration_sources s ON s.id=ps.source_id WHERE s.instance_id='e2e-dt' AND ps.external_uuid=$1`, [uuid]);
    for (const source of sources.rows) {
      await db.query('DELETE FROM project_sync_runs WHERE project_source_id=$1', [source.id]);
      await db.query('DELETE FROM project_sources WHERE id=$1', [source.id]);
      await db.query('DELETE FROM projects WHERE id=$1', [source.project_id]);
    }
    await db.query('DELETE FROM libraries WHERE purl LIKE $1', [`pkg:maven/com.e2e-dt-${token}/%`]);
  } finally { await db.end(); }
});

test('selects DT project, synchronizes and updates it, preserves report on failure, confirms empty inventory', async ({ page, request }) => {
  test.setTimeout(90_000);
  await request.post(`${mockURL}/__dt-test/config`, { data: { token, mode: 'full' } });
  await page.goto('/dependency-track');
  const available = page.getByRole('heading', { name: 'Available projects' }).locator('..');
  const row = available.getByRole('listitem').filter({ hasText: uuid });
  await expect(row).toBeVisible();
  await row.getByRole('button', { name: 'Select project' }).click();
  const selected = page.getByRole('heading', { name: 'Selected projects' }).locator('..');
  await selected.getByRole('button', { name: 'Synchronize', exact: true }).click();
  await expect(selected.getByText(/Inventory: succeeded/)).toBeVisible({ timeout: 20_000 });
  await selected.getByRole('link', { name: 'Open report' }).click();
  await expect(page.getByRole('row').filter({ hasText: `com.e2e-dt-${token}` })).toHaveCount(2);
  await expect(page.getByRole('cell', { name: 'Unknown', exact: true })).toHaveCount(2);
  await expect(page.getByRole('button', { name: 'Delete project' })).toHaveCount(0);
  await expect(page.getByText(/Source: Dependency-Track/)).toBeVisible();
  await expect(page.getByRole('link', { name: 'Open source project' })).toHaveAttribute('href', `https://dt-ui.example.test/projects/${uuid}`);

  await request.post(`${mockURL}/__dt-test/config`, { data: { mode: 'changed' } });
  await page.goto('/dependency-track');
  await page.getByRole('button', { name: 'Synchronize', exact: true }).click();
  await expect(page.getByText(/Inventory: succeeded/)).toBeVisible({ timeout: 20_000 });
  await expect(page.getByRole('heading', { level: 3, name: `DT E2E ${token} · 2.0` })).toBeVisible();
  await page.getByRole('link', { name: 'Open report' }).click();
  await expect(page.getByRole('row').filter({ hasText: 'http-new' })).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: 'http-old' })).toHaveCount(0);

  await request.post(`${mockURL}/__dt-test/config`, { data: { mode: 'fail' } });
  await page.goto('/dependency-track');
  await page.getByRole('button', { name: 'Synchronize', exact: true }).click();
  await expect(page.getByText(/Inventory: failed/)).toBeVisible({ timeout: 20_000 });
  await expect(page.getByText(/Dependency-Track rejected the integration key\. The last successful inventory is retained/)).toBeVisible();
  await page.screenshot({ path: '/tmp/shelfmark-dt-integration.png', fullPage: true });
  await page.getByRole('link', { name: 'Open report' }).click();
  await expect(page.getByRole('row').filter({ hasText: 'http-new' })).toBeVisible();

  await request.post(`${mockURL}/__dt-test/config`, { data: { mode: 'empty' } });
  await page.goto('/dependency-track');
  await page.getByRole('button', { name: 'Synchronize', exact: true }).click();
  await expect(page.getByRole('button', { name: /Accept empty inventory for/ })).toBeVisible({ timeout: 20_000 });
  await page.getByRole('button', { name: /Accept empty inventory for/ }).click();
  await expect(page.getByText(/Inventory: succeeded/)).toBeVisible({ timeout: 20_000 });
  await page.getByRole('link', { name: 'Open report' }).click();
  await expect(page.getByText('No libraries recorded for this project.')).toBeVisible();
});
