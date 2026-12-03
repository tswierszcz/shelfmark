import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { renderRoute } from "../test/render-route";
import { GoogleAccountLink } from "./google-account-link";

function renderConnection(email = "", canManage = true, responses = {}) {
  return renderRoute(GoogleAccountLink, { path: "/users", role: "admin", fetch: {
    "GET /api/auth/providers": { body: { google_enabled: true } },
    "GET /api/auth/google/link": { body: { enabled: true, email, can_manage: canManage } },
    ...responses,
  } });
}

describe("Google administrator connection", () => {
  test("requires password confirmation and explains preserved login", async () => {
    renderConnection();
    expect(await screen.findByRole("button", { name: "Connect Google" })).toBeTruthy();
    const password = screen.getByLabelText("Confirm your administrator password") as HTMLInputElement;
    expect(password.required).toBe(true);
    expect(password.type).toBe("password");
    expect(screen.getByText(/current email, role and password login stay available/)).toBeTruthy();
  });

  test("shows password rejection and clears the password", async () => {
    renderConnection("", true, { "POST /api/auth/google/link": { status: 403, body: { error: "Administrator password could not be verified." } } });
    const input = await screen.findByLabelText("Confirm your administrator password");
    fireEvent.change(input, { target: { value: "wrong-password" } });
    fireEvent.click(screen.getByRole("button", { name: "Connect Google" }));
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "Administrator password could not be verified.");
    expect((input as HTMLInputElement).value).toBe("");
    const call = vi.mocked(fetch).mock.calls.find(([path, init]) => path === "/api/auth/google/link" && init?.method === "POST");
    expect(JSON.parse(call?.[1]?.body as string)).toEqual({ password: "wrong-password" });
  });

  test("disconnects and refreshes the connection", async () => {
    renderConnection("owner@gmail.test", true, { "POST /api/auth/google/unlink": { status: 204 } });
    const input = await screen.findByLabelText("Confirm your administrator password");
    fireEvent.change(input, { target: { value: "local-password" } });
    fireEvent.click(screen.getByRole("button", { name: "Disconnect Google" }));
    expect(await screen.findByRole("status")).toHaveProperty("textContent", "Google disconnected. Its existing sessions no longer have access.");
    await waitFor(() => expect((input as HTMLInputElement).value).toBe(""));
  });

  test("Google session sees connection but must sign in locally to change it", async () => {
    renderConnection("owner@gmail.test", false);
    expect(await screen.findByText("Connected Google account: owner@gmail.test")).toBeTruthy();
    expect(screen.getByText(/Sign out and sign in with your administrator password/)).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
  });

  test("connection errors do not look like a disconnected account", async () => {
    renderConnection("", true, { "GET /api/auth/google/link": { status: 500 } });
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(screen.queryByText("No Google account connected.")).toBeNull();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
