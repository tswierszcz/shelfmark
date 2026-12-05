import { test, expect } from "@playwright/test";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

test("architect reviews public application findings; context changes and viewer access", async ({ page }) => {
  test.skip(!process.env.FINDING_REVIEW_URL, "Run the Go fixture harness with FINDING_REVIEW_BROWSER=1");
  const login = async (email: string) => {
    const response = await page.request.post("/api/login", { data: { email, password: process.env.FINDING_REVIEW_PASSWORD } });
    expect(response.status()).toBe(200);
  };
  await login("architect@example.test");
  await page.goto("/redundancy");
  const picker = page.getByRole("combobox", { name: "Project", exact: true });
  await expect(picker.locator("option")).toHaveCount(4);
  await picker.selectOption({ label: "petclinic" });
  const reviews = page.getByRole("region", { name: "Finding reviews" });
  const jdbc = reviews.getByRole("article", { name: "Applications / JDBC database driver · maven" });
  await expect(jdbc.getByText("Not reviewed", { exact: true })).toBeVisible();
  await jdbc.getByLabel("Decision", { exact: true }).selectOption("both_needed");
  await jdbc.getByLabel("Reason", { exact: true }).fill("Public source review: alternative supported database profiles; retaining all drivers is justified.");
  await jdbc.getByRole("button", { name: "Save review", exact: true }).click();
  await expect(jdbc.getByText("Reviewed", { exact: true })).toBeVisible();
  await page.reload();
  await picker.selectOption({ label: "petclinic" });
  await expect(jdbc.getByText("Reviewed", { exact: true })).toBeVisible();
  await jdbc.getByText("Review history (1)", { exact: true }).click();
  await expect(jdbc.getByText("Revision 1 · Both libraries needed")).toBeVisible();
  const original = JSON.parse(readFileSync(join(process.cwd(), "../tools/application-portfolio/boms/petclinic.json"), "utf8"));
  const changed = structuredClone(original);
  const h2 = changed.components.find((component: { purl: string }) => component.purl.startsWith("pkg:maven/com.h2database/h2@"));
  h2.scope = "optional";
  const upload = async (bom: unknown) => {
    const response = await page.request.post("/api/projects/upload", { multipart: { project_name: "petclinic", file: { name: "changed-scope.cdx.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(bom)) } } });
    expect(response.status()).toBe(200);
  };
  await upload(changed);
  await reviews.getByRole("button", { name: "Refresh findings" }).click();
  await expect(jdbc.getByText("Needs review again", { exact: true })).toBeVisible();
  await jdbc.getByLabel("Decision", { exact: true }).selectOption("migration_rejected");
  await jdbc.getByLabel("Reason", { exact: true }).fill("The changed scope does not remove the need to support alternative database profiles.");
  await jdbc.getByRole("button", { name: "Save new review" }).click();
  await expect(jdbc.getByText("Reviewed", { exact: true })).toBeVisible();
  await jdbc.getByText("Review history (2)", { exact: true }).click();
  await expect(jdbc.getByText("Revision 1 · Both libraries needed")).toBeVisible();
  await reviews.screenshot({ path: join(process.env.FINDING_REVIEW_ARTIFACTS!, "architect-reviews.png") });
  // Retain original inventory rows, but remove root evidence for H2/MySQL direct roles.
  const noOverlap = structuredClone(changed);
  const refs = new Set(noOverlap.components.filter((c: { purl: string }) => c.purl.startsWith("pkg:maven/com.h2database/h2@") || c.purl.startsWith("pkg:maven/com.mysql/mysql-connector-j@")).map((c: { "bom-ref": string }) => c["bom-ref"]));
  const root = noOverlap.dependencies.find((d: { ref: string }) => d.ref === noOverlap.metadata.component["bom-ref"]);
  root.dependsOn = root.dependsOn.filter((ref: string) => !refs.has(ref));
  await upload(noOverlap);
  await reviews.getByRole("button", { name: "Refresh findings" }).click();
  await expect(jdbc.getByText("No longer detected", { exact: true })).toBeVisible();
  await expect(jdbc.getByLabel("Decision", { exact: true })).toHaveCount(0);
  await picker.selectOption({ label: "jhipster" });
  await expect(reviews.getByText("No current functional overlap findings.")).toBeVisible();
  await expect(reviews.getByText("Review history (2)")).toHaveCount(0);
  await login("viewer@example.test");
  await page.reload();
  await picker.selectOption({ label: "petclinic" });
  await expect(jdbc.getByText("No longer detected", { exact: true })).toBeVisible();
  await expect(reviews.getByLabel("Decision", { exact: true })).toHaveCount(0);
  const projectId = await picker.inputValue();
  const denied = await page.request.post(`/api/projects/${projectId}/finding-reviews`, { data: {} });
  expect(denied.status()).toBe(403);
  await reviews.screenshot({ path: join(process.env.FINDING_REVIEW_ARTIFACTS!, "viewer-reviews.png") });
});


for (const account of [
  { role: "architect", email: "architect@example.test", pages: ["dashboard", "public-catalog", "dependency-track", "organization", "redundancy"] },
  { role: "viewer", email: "viewer@example.test", pages: ["dashboard", "public-catalog", "organization", "redundancy"] },
  { role: "admin", email: "administrator.with.a.long.name@example.test", pages: ["dashboard", "catalog", "public-catalog", "dependency-track", "users"] },
]) {
  test(`${account.role} navigation aligns across pages and viewport sizes`, async ({ page }) => {
    test.skip(!process.env.FINDING_REVIEW_URL, "Run the Go fixture harness");
    const baseline = process.env.NAV_LAYOUT_BASELINE === "1";
    const login = await page.request.post("/api/login", { data: { email: account.email, password: process.env.FINDING_REVIEW_PASSWORD } });
    expect(login.status()).toBe(200);
    const observations: unknown[] = [];
    for (const width of [320, 375, 768, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      let first: { x: number; y: number; width: number; height: number; links: { x: number; y: number; width: number; height: number }[] } | undefined;
      for (const path of account.pages) {
        await page.goto(`/${path}`);
        const nav = page.getByRole("navigation");
        await expect(nav.getByRole("button", { name: "Log out" })).toBeVisible();
        await page.waitForLoadState("networkidle");
        await page.evaluate(() => document.fonts.ready);
        await expect(nav.locator('[aria-current="page"]')).toHaveCount(1);
        const bounds = await nav.evaluate((element) => {
          const box = (node: Element) => { const r = node.getBoundingClientRect(); return { x: r.x, y: r.y, width: r.width, height: r.height }; };
          return { ...box(element), links: [...element.querySelectorAll("a")].map(box), overflow: element.scrollWidth > element.clientWidth, pageOverflow: document.documentElement.scrollWidth > window.innerWidth };
        });
        observations.push({ role: account.role, viewport_width: width, path, ...bounds });
        await nav.screenshot({ path: join(process.env.FINDING_REVIEW_ARTIFACTS!, `nav-${baseline ? "before" : "after"}-${account.role}-${width}-${path}.png`) });
        if (!baseline) {
          expect(bounds.overflow, `${path} navigation overflow at ${width}`).toBe(false);
          if (bounds.pageOverflow) {
            console.log("Overflow elements", await page.locator("main").evaluate((root) => [...root.querySelectorAll("input,select,form,section,div")].filter((node) => node.getBoundingClientRect().right > window.innerWidth).slice(0, 12).map((node) => ({ tag: node.tagName, id: node.id, class: node.className, width: node.getBoundingClientRect().width }))));
          }
          expect(bounds.pageOverflow, `${path} page overflow at ${width}`).toBe(false);
          if (first) {
            for (const key of ["x", "y", "width", "height"] as const) expect(Math.abs(bounds[key] - first[key]), `${path} nav ${key} at ${width}`).toBeLessThan(1);
            expect(bounds.links.length).toBe(first.links.length);
            bounds.links.forEach((link, index) => {
              for (const key of ["x", "y", "width", "height"] as const) expect(Math.abs(link[key] - first!.links[index][key]), `${path} link ${index} ${key} at ${width}`).toBeLessThan(1);
            });
          }
        }
        first ??= bounds;
      }
    }
    writeFileSync(join(process.env.FINDING_REVIEW_ARTIFACTS!, `navigation-${baseline ? "before" : "after"}-${account.role}.json`), JSON.stringify(observations, null, 2));
  });
}
