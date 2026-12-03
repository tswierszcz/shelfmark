import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { stubFetch } from "../test/fetch-stub";
import { AccessRequests } from "./access-requests";

const request = { id: "11111111-1111-1111-1111-111111111111", email: "new@example.test", status: "pending", role: "", revision: 3 };
describe("access request review", () => {
  test("self-linked admin identity is managed by its owner", async () => {
    stubFetch({ "/api/access-requests": { body: [{ ...request, status: "approved", role: "admin", self_linked: true }] } });
    render(<AccessRequests />);
    expect(await screen.findByText("Managed by the account owner under Your Google login.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Revoke access" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Approve access" })).toBeNull();
  });
  test("empty/null lists render safely", async () => {
    stubFetch({ "/api/access-requests": { body: null } });
    render(<AccessRequests />);
    expect(await screen.findByText("No access requests yet.")).toBeTruthy();
  });
  test("approves default viewer with the observed revision", async () => {
    stubFetch({ "/api/access-requests": { body: [request] }, [`POST /api/access-requests/${request.id}/review`]: { status: 204 } });
    render(<AccessRequests />);
    fireEvent.click(await screen.findByRole("button", { name: "Approve access" }));
    await waitFor(() => expect(vi.mocked(fetch).mock.calls.some(([url, init]) => url.toString().endsWith("/review") && JSON.parse(init?.body as string).role === "viewer")).toBe(true));
    const call = vi.mocked(fetch).mock.calls.find(([url]) => url.toString().endsWith("/review"));
    expect(JSON.parse(call?.[1]?.body as string)).toEqual({ action: "approved", role: "viewer", expected_status: "pending", expected_revision: 3 });
  });
  test("stale review shows server error and requires refresh", async () => {
    stubFetch({ "/api/access-requests": { body: [request] }, [`POST /api/access-requests/${request.id}/review`]: { status: 409, body: { error: "Access request changed. Refresh and review again." } } });
    render(<AccessRequests />);
    fireEvent.click(await screen.findByRole("button", { name: "Approve access" }));
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "Access request changed. Refresh and review again.");
  });
  test("approved account offers revocation", async () => {
    stubFetch({ "/api/access-requests": { body: [{ ...request, status: "approved", role: "viewer" }] } });
    render(<AccessRequests />);
    expect(await screen.findByRole("button", { name: "Revoke access" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve access" })).toBeNull();
  });
});
