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

test("administrator connects Google to the existing account and disconnects active sessions", async ({ browser }) => {
  const local = await browser.newContext();
  const google = await browser.newContext();
  const adminPage = await local.newPage();
  const googlePage = await google.newPage();
  const base = process.env.GOOGLE_APPROVAL_URL!;
  const dashboard = { libraries: { total: 0, by_status: {}, by_ecosystem: [] }, categories: { total: 0, in_use: 0 }, projects: 0, strategic_marks: 0, hotspots: [], unreviewed_hotspots: 0, version_drift: [], version_drift_packages: 0 };
  for (const page of [adminPage, googlePage]) await page.route("**/api/dashboard", route => route.fulfill({ json: dashboard }));
  try {
    await adminPage.goto("/login");
    await adminPage.getByLabel("Email", { exact: true }).fill("admin@example.test");
    await adminPage.getByLabel("Password", { exact: true }).fill(process.env.GOOGLE_APPROVAL_PASSWORD!);
    await adminPage.getByRole("button", { name: "Log in", exact: true }).click();
    await expect(adminPage).toHaveURL(/\/dashboard$/);
    await adminPage.goto("/users");
    await adminPage.getByLabel("Confirm your administrator password").fill(process.env.GOOGLE_APPROVAL_PASSWORD!);
    await adminPage.getByRole("button", { name: "Connect Google", exact: true }).click();
    await expect(adminPage.getByText("Google connected. You can now sign in with Google.")).toBeVisible();
    await expect(adminPage.getByText("Connected Google account: new@example.test")).toBeVisible();
    expect((await (await local.request.get(`${base}/api/users`)).json()).length).toBe(1);

    await googlePage.goto("/login");
    await googlePage.getByRole("link", { name: "Continue with Google" }).click();
    await expect(googlePage).toHaveURL(/\/dashboard$/);
    expect(await (await google.request.get(`${base}/api/me`)).json()).toEqual({ email: "admin@example.test", role: "admin" });
    await googlePage.goto("/users");
    await expect(googlePage.getByText("Sign out and sign in with your administrator password to manage this connection.")).toBeVisible();
    await expect(googlePage.getByRole("button", { name: "Disconnect Google" })).toHaveCount(0);

    await adminPage.getByLabel("Confirm your administrator password").fill(process.env.GOOGLE_APPROVAL_PASSWORD!);
    await adminPage.getByRole("button", { name: "Disconnect Google", exact: true }).click();
    await expect(adminPage.getByText("Google disconnected. Its existing sessions no longer have access.")).toBeVisible();
    await expect(adminPage.getByRole("button", { name: "Connect Google", exact: true })).toBeVisible();
    expect((await google.request.get(`${base}/api/me`)).status()).toBe(401);
    expect((await local.request.get(`${base}/api/me`)).status()).toBe(200);
  } finally { await local.close(); await google.close(); }
});

test("administrator deletes local and Google users after confirmation", async ({ browser }) => {
  const admin = await browser.newContext();
  const guest = await browser.newContext();
  const localUser = await browser.newContext();
  const adminPage = await admin.newPage();
  const guestPage = await guest.newPage();
  const base = process.env.GOOGLE_APPROVAL_URL!;
  const dashboard = { libraries: { total: 0, by_status: {}, by_ecosystem: [] }, categories: { total: 0, in_use: 0 }, projects: 0, strategic_marks: 0, hotspots: [], unreviewed_hotspots: 0, version_drift: [], version_drift_packages: 0 };
  for (const page of [adminPage, guestPage]) await page.route("**/api/dashboard", route => route.fulfill({ json: dashboard }));
  try {
    await guestPage.goto("/login");
    await guestPage.getByRole("link", { name: "Continue with Google" }).click();
    await expect(guestPage.getByRole("heading", { name: "Access requested" })).toBeVisible();
    await adminPage.goto("/login");
    await adminPage.getByLabel("Email", { exact: true }).fill("admin@example.test");
    await adminPage.getByLabel("Password", { exact: true }).fill(process.env.GOOGLE_APPROVAL_PASSWORD!);
    await adminPage.getByRole("button", { name: "Log in", exact: true }).click();
    await expect(adminPage).toHaveURL(/\/dashboard$/);
    await adminPage.goto("/users");
    const table = adminPage.getByRole("table");
    await expect(table.getByText("You", { exact: true })).toBeVisible();
    await expect(adminPage.getByRole("button", { name: "Delete user admin@example.test", exact: true })).toHaveCount(0);
    await adminPage.getByRole("button", { name: "Approve access", exact: true }).click();
    await expect(adminPage.getByRole("button", { name: "Revoke access", exact: true })).toBeVisible();
    await guestPage.goto("/login");
    await guestPage.getByRole("link", { name: "Continue with Google" }).click();
    await expect(guestPage).toHaveURL(/\/dashboard$/);
    await adminPage.getByRole("button", { name: "Delete user new@example.test", exact: true }).click();
    await adminPage.getByRole("button", { name: "Cancel", exact: true }).click();
    expect((await guest.request.get(`${base}/api/me`)).status()).toBe(200);
    await adminPage.getByRole("button", { name: "Delete user new@example.test", exact: true }).click();
    await adminPage.getByRole("button", { name: "Confirm delete new@example.test", exact: true }).click();
    await expect(adminPage.getByRole("button", { name: "Delete user new@example.test", exact: true })).toHaveCount(0);
    await expect(adminPage.getByText("No access requests yet.")).toBeVisible();
    expect((await guest.request.get(`${base}/api/me`)).status()).toBe(401);

    await adminPage.getByLabel("Email", { exact: true }).fill("local@example.test");
    await adminPage.getByLabel("Password", { exact: true }).fill("local-user-test-password");
    await adminPage.getByRole("button", { name: "Add user", exact: true }).click();
    await expect(adminPage.getByRole("button", { name: "Delete user local@example.test", exact: true })).toBeVisible();
    expect((await localUser.request.post(`${base}/api/login`, { data: { email: "local@example.test", password: "local-user-test-password" } })).status()).toBe(200);
    expect((await localUser.request.get(`${base}/api/me`)).status()).toBe(200);
    await adminPage.getByRole("button", { name: "Delete user local@example.test", exact: true }).click();
    await adminPage.getByRole("button", { name: "Confirm delete local@example.test", exact: true }).click();
    await expect(adminPage.getByRole("button", { name: "Delete user local@example.test", exact: true })).toHaveCount(0);
    expect((await localUser.request.get(`${base}/api/me`)).status()).toBe(401);
    await adminPage.reload();
    await expect(table.getByRole("row")).toHaveCount(2);
    expect((await admin.request.get(`${base}/api/me`)).status()).toBe(200);
  } finally { await admin.close(); await guest.close(); await localUser.close(); }
});
