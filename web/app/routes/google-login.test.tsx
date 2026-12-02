import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { describe, expect, test, vi } from "vitest";
import { renderRoute } from "../test/render-route";
import { stubFetch } from "../test/fetch-stub";
import Login from "./login";
import AccessRequest from "./access-request";

describe("Google login", () => {
  test("offers Google and explains manual approval when configured", async () => {
    renderRoute(Login, { path: "/sign-in", role: null, fetch: { "/api/auth/providers": { body: { google_enabled: true } } } });
    const link = await screen.findByRole("link", { name: "Continue with Google" });
    expect(link.getAttribute("href")).toBe("/api/auth/google");
    expect(screen.getByText(/administrator reviews every request/)).toBeTruthy();
  });
  test("keeps password login when Google is disabled", async () => {
    renderRoute(Login, { path: "/sign-in", role: null, fetch: {
      "/api/auth/providers": { body: { google_enabled: false } },
      "POST /api/login": { body: { email: "admin@example.test", role: "admin" } },
    } });
    fireEvent.change(screen.getByLabelText("Email"), { target: { value: "admin@example.test" } });
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "test-only-password" } });
    fireEvent.click(screen.getByRole("button", { name: "Log in" }));
    expect(await screen.findByRole("heading", { name: "Dashboard page" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "Continue with Google" })).toBeNull();
  });
  test("pending page requests a fresh sign in after approval", () => {
    stubFetch({});
    render(<MemoryRouter initialEntries={["/access-request?status=pending"]}><AccessRequest /></MemoryRouter>);
    expect(screen.getByRole("heading", { name: "Access requested" })).toBeTruthy();
    expect(screen.getByText(/sign in with Google again/)).toBeTruthy();
    expect(vi.mocked(fetch).mock.calls).toHaveLength(0);
  });
  test("denied page does not claim approval", () => {
    render(<MemoryRouter initialEntries={["/access-request?status=denied"]}><AccessRequest /></MemoryRouter>);
    expect(screen.getByRole("heading", { name: "Access is not approved" })).toBeTruthy();
  });
});
