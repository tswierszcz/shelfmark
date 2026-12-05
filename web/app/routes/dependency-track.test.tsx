import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, test } from "vitest";
import { renderRoute } from "../test/render-route";
import DependencyTrack from "./dependency-track";

const UUID = "11111111-1111-4111-8111-111111111111";
const PROJECT = { id: "source-1", project_id: "project-1", uuid: UUID, name: "Service", version: "1.0", enabled: true, last_success_at: "2026-11-29T12:00:00Z", status: "succeeded", error_code: null, imported_count: 3, skipped_count: 1, unknown_count: 2 };
const STATUS = { configured: true, instance_id: "test", projects: [PROJECT] };
const PAGE = { projects: [{ uuid: UUID, name: "Service", version: "1.0" }], total: 1, page: 1, page_size: 25 };

describe("Dependency-Track integration", () => {
  test("shows classification progress independently of successful inventory", async () => {
    renderRoute(DependencyTrack, { path: "/dependency-track", role: "architect", fetch: {
      "GET /api/integrations/dependency-track": { body: { ...STATUS, automatic_classification: true, projects: [{ ...PROJECT, classification: { categorized: 1, pending: 1, processing: 1, needs_manual: 0, failed: 0 } }] } },
      "GET /api/integrations/dependency-track/projects": { body: PAGE },
    } });
    expect(await screen.findByText(/Automatic classification is enabled/)).toBeTruthy();
    expect(screen.getByText(/Classification: 1 classified; 2 pending or processing; 0 need review; 0 failed/)).toBeTruthy();
    expect(screen.getByText(/Inventory: succeeded/)).toBeTruthy();
  });
  test("disabled integration explains the configuration state", async () => {
    renderRoute(DependencyTrack, { path: "/dependency-track", role: "architect", fetch: {
      "GET /api/integrations/dependency-track": { body: { configured: false, projects: [] } },
    } });
    expect(await screen.findByText(/operator has not configured/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Synchronize" })).toBeNull();
  });

  test("admin can check connectivity without architect actions", async () => {
    renderRoute(DependencyTrack, { path: "/dependency-track", role: "admin", fetch: {
      "GET /api/integrations/dependency-track": { body: STATUS },
      "POST /api/integrations/dependency-track/check": { body: { connected: true } },
    } });
    fireEvent.click(await screen.findByRole("button", { name: "Check connection" }));
    expect(await screen.findByText(/Connection and project read access verified/)).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "Available projects" })).toBeNull();
  });

  test("architect sees freshness, partial coverage and failed inventory retained", async () => {
    renderRoute(DependencyTrack, { path: "/dependency-track", role: "architect", fetch: {
      "GET /api/integrations/dependency-track": { body: { ...STATUS, projects: [{ ...PROJECT, status: "failed", error_code: "unauthorized", empty_digest: "empty-hash" }] } },
      "GET /api/integrations/dependency-track/projects": { body: PAGE },
      [`POST /api/integrations/dependency-track/projects/${UUID}/sync`]: { body: { run_id: "run-2" }, status: 202 },
    } });
    expect(await screen.findByText(/last successful inventory is retained/)).toBeTruthy();
    expect(screen.getByText(/2 dependency roles unknown/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Accept empty inventory for Service/ }));
    expect(await screen.findByText(/Confirmed empty inventory queued/)).toBeTruthy();
    const calls = (globalThis.fetch as import("vitest").Mock).mock.calls;
    const confirmation = calls.find(([, init]) => init?.method === "POST");
    expect(JSON.parse(confirmation?.[1].body as string)).toEqual({ accept_empty_digest: "empty-hash" });
  });

  test("architect sees automatic schedule and next deadline", async () => {
    renderRoute(DependencyTrack, { path: "/dependency-track", role: "architect", fetch: {
      "GET /api/integrations/dependency-track": { body: { ...STATUS, sync_interval_seconds: 86400, projects: [{ ...PROJECT, next_sync_at: "2026-12-01T12:00:00Z" }] } },
      "GET /api/integrations/dependency-track/projects": { body: PAGE },
    } });
    expect(await screen.findByText(/Automatic synchronization every 24 hours. Next:/)).toBeTruthy();
  });

  test("active job disables duplicate sync and null lists are safe", async () => {
    renderRoute(DependencyTrack, { path: "/dependency-track", role: "architect", fetch: {
      "GET /api/integrations/dependency-track": { body: { ...STATUS, projects: [{ ...PROJECT, status: "running" }] } },
      "GET /api/integrations/dependency-track/projects": { body: { ...PAGE, projects: null } },
    } });
    const sync = await screen.findByRole("button", { name: "Synchronize" });
    expect((sync as HTMLButtonElement).disabled).toBe(true);
    expect(await screen.findByText("No projects available.")).toBeTruthy();
    const section = screen.getByRole("heading", { name: "Selected projects" }).parentElement!;
    expect(within(section).getByRole("link", { name: "Open report" }).getAttribute("href")).toContain("project=project-1");
  });
});
