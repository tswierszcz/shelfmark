import { test, expect } from '@playwright/test';

test('real Maven portfolio separates package redundancy and version drift with report navigation', async ({ page }) => {
  test.skip(!process.env.SOURCE_STUDY_E2E_URL, 'Provision real services with tools/open-source-portfolio/run.py --verify-package-signals --browser');
  const password = process.env.SOURCE_STUDY_E2E_PASSWORD!;
  await page.request.post('/api/login', { data: { email: 'architect@pilot.example.test', password } });
  await page.goto('/dashboard');
  const hotspots = page.getByRole('heading', { name: 'Redundancy hotspots' }).locator('..');
  await expect(hotspots.getByRole('listitem')).toHaveCount(1);
  await expect(hotspots.getByText('Study / HTTP client', { exact: true })).toBeVisible();
  await expect(hotspots.getByText('3 packages', { exact: true })).toBeVisible();
  const drift = page.getByRole('heading', { name: 'Version drift', exact: true }).locator('..');
  await expect(drift.getByText('commons-logging/commons-logging', { exact: true })).toBeVisible();
  await expect(drift.getByText('commons-io/commons-io', { exact: true })).toBeVisible();
  await expect(drift.getByText('org.apache.commons/commons-lang3', { exact: true })).toBeVisible();
  await expect(drift.getByText('3 versions · 3 projects', { exact: true })).toBeVisible();
  if (process.env.SOURCE_STUDY_ARTIFACTS) {
    await page.screenshot({ path: `${process.env.SOURCE_STUDY_ARTIFACTS}/dashboard.png`, fullPage: true });
  }
  await drift.getByRole('link', { name: 'Public source study / commons-dbcp', exact: true }).click();
  await expect(page).toHaveURL(/\/redundancy\?project=/);
  await expect(page.getByRole('combobox', { name: 'Project', exact: true })).toContainText('Public source study / commons-dbcp');
  await expect(page.getByRole('cell', { name: /pkg:maven\/commons-logging\/commons-logging@1\.3\.5/ })).toBeVisible();
  await page.request.post('/api/login', { data: { email: 'admin@pilot.example.test', password } });
  await page.goto('/dashboard');
  const adminDrift = page.getByRole('heading', { name: 'Version drift', exact: true }).locator('..');
  await expect(adminDrift.getByText('commons-logging/commons-logging', { exact: true })).toBeVisible();
  await expect(adminDrift.getByRole('link')).toHaveCount(0);
});

test('optional scope remains visible and qualifies real HTTP replacement candidates', async ({ page }) => {
  test.skip(process.env.SOURCE_STUDY_VERIFY_SCOPE !== 'true', 'Run the portfolio with --verify-scope --browser');
  const password = process.env.SOURCE_STUDY_E2E_PASSWORD!;
  await page.request.post('/api/login', { data: { email: 'viewer@pilot.example.test', password } });
  const projects = await (await page.request.get('/api/projects')).json();
  const vfs = projects.find((p: { name: string }) => p.name === 'Public source study / commons-vfs');
  expect(vfs).toBeTruthy();
  await page.goto(`/redundancy?project=${vfs.id}`);
  for (const purl of ['pkg:maven/commons-httpclient/commons-httpclient@3.1', 'pkg:maven/org.apache.httpcomponents/httpclient@4.5.14']) {
    const row = page.getByRole('row').filter({ has: page.getByRole('cell', { name: purl + '?type=jar', exact: false }) });
    await expect(row.getByText('Optional', { exact: true })).toBeVisible();
    await expect(row.getByText('Check use', { exact: true })).toBeVisible();
    await expect(row.getByText('Conditional candidate', { exact: true })).toBeVisible();
    await expect(row.getByText('Check use first', { exact: true })).toBeVisible();
    await expect(row.getByText('Retire?', { exact: true })).toHaveCount(0);
  }
  if (process.env.SOURCE_STUDY_ARTIFACTS) {
    await page.screenshot({ path: `${process.env.SOURCE_STUDY_ARTIFACTS}/optional-scope-report.png`, fullPage: true });
  }
});
