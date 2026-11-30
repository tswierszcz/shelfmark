import { fireEvent, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { renderRoute } from "../test/render-route";
import PublicCatalog from "./public-catalog";

const status = { configured: true, active_release_id: "r1", highest_seen_seq: 2, releases: [{ id: "r2", seq: 2, staged_at: "2026-11-30T12:00:00Z" }, { id: "r1", seq: 1, staged_at: "2026-11-29T12:00:00Z" }] };
const preview = { release_id: "r2", active_release_id: "r1", rollback: false, digest: "digest", public_packages: 20, changed_libraries: 2, local_preserved: 1, standards_to_review: 1, changes: [] };

test("admin downloads for preview without activating", async () => {
  renderRoute(PublicCatalog, { role: "admin", fetch: {
    "GET /api/public-catalog": { body: status },
    "POST /api/public-catalog/fetch": { status: 204 },
  } });
  fireEvent.click(await screen.findByRole("button", { name: "Download latest for preview" }));
  expect(await screen.findByText(/Verified snapshot retained for preview/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Activate release" })).toBeNull();
});
test("admin must inspect impact and supply a reason before activation", async () => {
  renderRoute(PublicCatalog, { role: "admin", fetch: {
    "GET /api/public-catalog": { body: status },
    "GET /api/public-catalog/releases/r2/preview": { body: preview },
    "POST /api/public-catalog/activate": { status: 204 },
  } });
  fireEvent.click(await screen.findByRole("button", { name: "Preview r2" }));
  expect(await screen.findByText(/2 library category sets change; 1 local decisions retained; 1 standards require review/)).toBeTruthy();
  const activate = screen.getByRole("button", { name: "Activate release" }) as HTMLButtonElement;
  expect(activate.disabled).toBe(true);
  fireEvent.change(screen.getByLabelText("Activation reason"), { target: { value: "Reviewed impact" } });
  fireEvent.click(activate);
  expect(await screen.findByText(/Catalog activated/)).toBeTruthy();
});
test("stale preview is discarded on conflict", async () => {
  renderRoute(PublicCatalog, { role: "admin", fetch: {
    "GET /api/public-catalog": { body: status },
    "GET /api/public-catalog/releases/r2/preview": { body: preview },
    "POST /api/public-catalog/activate": { status: 409, body: { error: "catalog_preview_changed" } },
  } });
  fireEvent.click(await screen.findByRole("button", { name: "Preview r2" }));
  fireEvent.change(await screen.findByLabelText("Activation reason"), { target: { value: "Reviewed" } });
  fireEvent.click(screen.getByRole("button", { name: "Activate release" }));
  expect(await screen.findByText(/Preview again before activating/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Activate release" })).toBeNull();
});
test("architect can inspect rollback but cannot activate or fetch", async () => {
  renderRoute(PublicCatalog, { role: "architect", fetch: {
    "GET /api/public-catalog": { body: status },
    "GET /api/public-catalog/releases/r1/preview": { body: { ...preview, release_id: "r1", active_release_id: "r2", rollback: true } },
  } });
  fireEvent.click(await screen.findByRole("button", { name: "Preview r1" }));
  expect(await screen.findByText(/Rollback preview: r1/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Confirm rollback" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Download latest for preview" })).toBeNull();
});
test("viewer sees retained release during outage and null list is safe", async () => {
  renderRoute(PublicCatalog, { role: "viewer", fetch: {
    "GET /api/public-catalog": { body: { ...status, last_error: "catalog_unavailable", releases: null } },
  } });
  expect(await screen.findByText(/The public catalog is unavailable/)).toBeTruthy();
  expect(screen.getByText("r1")).toBeTruthy();
  expect(screen.getByText("No releases downloaded.")).toBeTruthy();
  expect(screen.queryByRole("button", { name: /Preview/ })).toBeNull();
});
