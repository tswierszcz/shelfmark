import { test, expect } from "@playwright/test";

test.skip(!process.env.GOOGLE_APPROVAL_URL, "Provisioned by TestGoogleBrowser with local OIDC and Postgres");

test("Google request, admin approval, viewer access and revocation", async ({ browser }) => {
  const guest = await browser.newContext();
  const admin = await browser.newContext();
  const userPage = await guest.newPage();
  const adminPage = await admin.newPage();
  const dashboard = { libraries: { total: 0, by_status: {}, by_ecosystem: [] }, categories: { total: 0, in_use: 0 }, projects: 0, strategic_marks: 0, hotspots: [], unreviewed_hotspots: 0, version_drift: [], version_drift_packages: 0 };
  for (const page of [userPage, adminPage]) await page.route("**/api/dashboard", route => route.fulfill({ json: dashboard }));
  try {
    await userPage.goto("/login");
    await userPage.getByRole("link", { name: "Continue with Google" }).click();
    await expect(userPage.getByRole("heading", { name: "Access requested" })).toBeVisible();
    expect((await guest.request.get(`${process.env.GOOGLE_APPROVAL_URL}/api/me`)).status()).toBe(401);

    await adminPage.goto("/login");
    await adminPage.getByLabel("Email", { exact: true }).fill("admin@example.test");
    await adminPage.getByLabel("Password", { exact: true }).fill(process.env.GOOGLE_APPROVAL_PASSWORD!);
    await adminPage.getByRole("button", { name: "Log in", exact: true }).click();
    await expect(adminPage).toHaveURL(/\/dashboard$/);
    await adminPage.goto("/users");
    const requests = adminPage.locator("section").filter({ has: adminPage.getByRole("heading", { name: "Google access requests" }) });
    await expect(requests.getByText("new@example.test", { exact: true })).toBeVisible();
    await expect(requests.getByRole("combobox")).toHaveValue("viewer");
    await requests.getByRole("button", { name: "Approve access" }).click();
    await expect(requests.getByRole("button", { name: "Revoke access" })).toBeVisible();

    await userPage.goto("/login");
    await userPage.getByRole("link", { name: "Continue with Google" }).click();
    await expect(userPage).toHaveURL(/\/dashboard$/);
    const me = await guest.request.get(`${process.env.GOOGLE_APPROVAL_URL}/api/me`);
    expect((await me.json()).role).toBe("viewer");
    expect((await guest.request.post(`${process.env.GOOGLE_APPROVAL_URL}/write`)).status()).toBe(403);
    expect((await guest.request.get(`${process.env.GOOGLE_APPROVAL_URL}/api/access-requests`)).status()).toBe(403);

    await requests.getByRole("button", { name: "Revoke access" }).click();
    await expect(requests.getByText("revoked · viewer", { exact: true })).toBeVisible();
    expect((await guest.request.get(`${process.env.GOOGLE_APPROVAL_URL}/api/me`)).status()).toBe(401);
    await userPage.goto("/login");
    await userPage.getByRole("link", { name: "Continue with Google" }).click();
    await expect(userPage.getByRole("heading", { name: "Access is not approved" })).toBeVisible();
  } finally { await guest.close(); await admin.close(); }
});
