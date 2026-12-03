// Risk: a list route lies about its state (test-plan #5). /users must show
// "Loading…" while the request is in flight, "No users yet." only once it
// has loaded empty (including a Go nil slice sent as `null`), and the error
// message, not the empty row, when the request fails.
import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { stubFetch } from "../test/fetch-stub";

import { renderRoute } from "../test/render-route";
import Users from "./users";

const EMPTY_ROW = "No users yet.";

function renderUsers(response: Parameters<typeof renderRoute>[1]["fetch"]) {
  renderRoute(Users, { path: "/users", role: "admin", fetch: { "GET /api/access-requests": { body: [] }, ...response } });
}

describe("/users list states", () => {
  test("pending shows Loading… and no empty row", async () => {
    renderUsers({ "GET /api/users": "pending" });

    await screen.findByRole("heading", { name: "Existing users" });
    expect(screen.getByText("Loading…")).toBeTruthy();
    expect(screen.queryByText(EMPTY_ROW)).toBeNull();
  });

  test("[] shows the empty row", async () => {
    renderUsers({ "GET /api/users": { body: [] } });

    expect(await screen.findByText(EMPTY_ROW)).toBeTruthy();
    expect(screen.queryByText("Loading…")).toBeNull();
  });

  test("a top-level null body reads as empty, no crash", async () => {
    renderUsers({ "GET /api/users": { body: null } });

    expect(await screen.findByText(EMPTY_ROW)).toBeTruthy();
  });

  test("500 shows the error and no empty row", async () => {
    renderUsers({ "GET /api/users": { status: 500, body: { error: "boom" } } });

    expect(await screen.findByText("Failed to load users.")).toBeTruthy();
    expect(screen.queryByText(EMPTY_ROW)).toBeNull();
    expect(screen.queryByText("Loading…")).toBeNull();
  });

  test("data renders rows", async () => {
    renderUsers({
      "GET /api/users": {
        body: [
          { email: "a@example.test", role: "admin" },
          { email: "v@example.test", role: "viewer" },
        ],
      },
    });

    expect(await screen.findByText("a@example.test")).toBeTruthy();
    expect(screen.getByText("v@example.test")).toBeTruthy();
    expect(screen.queryByText(EMPTY_ROW)).toBeNull();
  });
});

const target = { id: "11111111-1111-1111-1111-111111111111", email: "victim@example.test", role: "viewer" };

describe("/users deletion", () => {
  test("requires explicit confirmation and allows cancellation", async () => {
    renderUsers({ "GET /api/users": { body: [target] } });
    fireEvent.click(await screen.findByRole("button", { name: `Delete user ${target.email}` }));
    expect(screen.getByRole("button", { name: `Confirm delete ${target.email}` })).toBeTruthy();
    expect(screen.getByText(/Shared projects and libraries stay available/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("button", { name: `Confirm delete ${target.email}` })).toBeNull();
    expect(vi.mocked(fetch).mock.calls.some(([, init]) => init?.method === "DELETE")).toBe(false);
  });

  test("deletes the confirmed UUID and refreshes users and Google requests", async () => {
    renderUsers({ "GET /api/users": { body: [target] } });
    fireEvent.click(await screen.findByRole("button", { name: `Delete user ${target.email}` }));
    stubFetch({
      [`DELETE /api/users/${target.id}`]: { status: 204 },
      "GET /api/users": { body: [] },
      "GET /api/access-requests": { body: [] },
    });
    fireEvent.click(screen.getByRole("button", { name: `Confirm delete ${target.email}` }));
    expect(await screen.findByText(EMPTY_ROW)).toBeTruthy();
    expect(screen.queryByRole("button", { name: `Delete user ${target.email}` })).toBeNull();
    const call = vi.mocked(fetch).mock.calls.find(([, init]) => init?.method === "DELETE");
    expect(JSON.parse(call?.[1]?.body as string)).toEqual({ email: target.email });
    expect(vi.mocked(fetch).mock.calls.some(([url]) => url === "/api/access-requests")).toBe(true);
  });

  test("own account has no delete action", async () => {
    renderUsers({ "GET /api/users": { body: [{ ...target, email: "admin@example.test", role: "admin" }] } });
    const table = await screen.findByRole("table");
    expect(await within(table).findByText("You")).toBeTruthy();
    expect(within(table).queryByRole("button")).toBeNull();
  });

  test("a server rejection preserves the account and shows the error", async () => {
    renderUsers({
      "GET /api/users": { body: [target] },
      [`DELETE /api/users/${target.id}`]: { status: 409, body: { error: "The account changed. Refresh the list and try again." } },
    });
    fireEvent.click(await screen.findByRole("button", { name: `Delete user ${target.email}` }));
    fireEvent.click(screen.getByRole("button", { name: `Confirm delete ${target.email}` }));
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "The account changed. Refresh the list and try again.");
    expect(screen.getByRole("button", { name: `Delete user ${target.email}` })).toBeTruthy();
  });
});
