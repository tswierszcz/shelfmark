import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { FindingReviews } from "./finding-reviews";
import { stubFetch, type StubResponse } from "../test/fetch-stub";
import type { Finding, FindingReview } from "../lib/finding-reviews";

const finding: Finding = {
  category_id: "cat-1", ecosystem: "maven", current: true, fingerprint: "fingerprint-1", needs_review: false,
  kind: "overlapping_packages", history: [], context: { category_name: "Caching", standards: [], members: [
    { purl: "pkg:maven/example/caffeine@1", package_id: "pkg-1", is_direct: true, role_source: "graph", scope: "optional", scope_evidence: "explicit", classification_origin: "local", classification_revision: "rev-1", catalog_release_id: "" },
    { purl: "pkg:maven/example/ehcache@1", package_id: "pkg-2", is_direct: true, role_source: "graph", scope: "required", scope_evidence: "explicit", classification_origin: "public", classification_revision: "rev-2", catalog_release_id: "release-1" },
  ] },
};
const review: FindingReview = { revision: 1, fingerprint: finding.fingerprint, context: finding.context,
  status: "both_needed", reason: "Separate runtime contracts.", actor_id: "architect-1", actor_email: "architect@example.test", created_at: "2026-12-05T10:00:00Z" };
const url = "/api/projects/p-1/findings";

describe("finding review workflow", () => {
  test("saves the observed context and shows the persisted decision/history", async () => {
    const routes: Record<string, StubResponse> = { [url]: { body: [finding] }, "POST /api/projects/p-1/finding-reviews": { status: 204 } };
    stubFetch(routes); render(<FindingReviews projectId="p-1" canReview />);
    await screen.findByText("Not reviewed");
    expect(screen.getByText(/Check deployment usage/)).toBeTruthy();
    expect((screen.getByRole("button", { name: "Save review" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Decision"), { target: { value: "both_needed" } });
    fireEvent.change(screen.getByLabelText("Reason"), { target: { value: review.reason } });
    routes[url] = { body: [{ ...finding, history: [review] }] };
    fireEvent.click(screen.getByRole("button", { name: "Save review" }));
    await screen.findByText("Reviewed");
    expect(screen.getAllByText(review.reason).length).toBeGreaterThan(0);
    const call = vi.mocked(fetch).mock.calls.find(([, init]) => init?.method === "POST");
    expect(JSON.parse(call![1]!.body as string)).toEqual({ category_id: "cat-1", ecosystem: "maven", fingerprint: "fingerprint-1", expected_revision: 0, status: "both_needed", reason: review.reason });
    expect(screen.getByText("Review history (1)")).toBeTruthy();
  });

  test("viewer reads decision and historical context without a write form", async () => {
    stubFetch({ [url]: { body: [{ ...finding, history: [review] }] } });
    render(<FindingReviews projectId="p-1" canReview={false} />);
    await screen.findAllByText(review.reason);
    expect(screen.queryByLabelText("Decision")).toBeNull();
    expect(screen.queryByRole("button", { name: "Save review" })).toBeNull();
    fireEvent.click(screen.getByText("Review history (1)"));
    expect(screen.getByText("Context at review")).toBeTruthy();
  });

  test("changed context requires review and archived decisions stay readable", async () => {
    stubFetch({ [url]: { body: [
      { ...finding, fingerprint: "new-context", needs_review: true, history: [review] },
      { ...finding, category_id: "cat-2", context: { ...finding.context, category_name: "HTTP" }, current: false, fingerprint: "", history: [review] },
    ] } });
    render(<FindingReviews projectId="p-1" canReview />);
    await screen.findByText("Needs review again");
    expect(screen.getByText("1 current findings · 0 reviewed · 1 need review again")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Save new review" })).toBeTruthy();
    const archived = screen.getByRole("article", { name: "HTTP · maven" });
    expect(within(archived).getByText("No longer detected")).toBeTruthy();
    expect(within(archived).queryByLabelText("Decision")).toBeNull();
  });

  test("conflict preserves the draft and refresh loads the newer review", async () => {
    const routes: Record<string, StubResponse> = { [url]: { body: [finding] }, "POST /api/projects/p-1/finding-reviews": { status: 409, body: { error: "Finding changed. Refresh first." } } };
    stubFetch(routes); render(<FindingReviews projectId="p-1" canReview />);
    await screen.findByText("Not reviewed");
    fireEvent.change(screen.getByLabelText("Reason"), { target: { value: "My draft" } });
    fireEvent.click(screen.getByRole("button", { name: "Save review" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Finding changed. Refresh first.");
    expect((screen.getByLabelText("Reason") as HTMLTextAreaElement).value).toBe("My draft");
    expect(screen.queryByText("Reviewed", { exact: true })).toBeNull();
    routes[url] = { body: [{ ...finding, history: [review] }] };
    fireEvent.click(screen.getByRole("button", { name: "Refresh findings" }));
    await screen.findAllByText(review.reason);
    expect((screen.getByLabelText("Reason") as HTMLTextAreaElement).value).toBe("");
  });

  test("null list is empty; a failed refresh is an error", async () => {
    const routes: Record<string, StubResponse> = { [url]: { body: null } };
    stubFetch(routes); render(<FindingReviews projectId="p-1" canReview />);
    await screen.findByText("No current functional overlap findings.");
    routes[url] = { status: 500, body: { error: "Read failed" } };
    fireEvent.click(screen.getByRole("button", { name: "Refresh findings" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Read failed");
    expect(screen.queryByText("No current functional overlap findings.")).toBeNull();
  });

  test("a refreshed inventory for the same project reloads decision applicability", async () => {
    const routes: Record<string, StubResponse> = { [url]: { body: [{ ...finding, history: [review] }] } };
    stubFetch(routes);
    const view = render(<FindingReviews projectId="p-1" canReview refreshVersion={0} />);
    await screen.findByText("Reviewed");
    routes[url] = { body: [{ ...finding, fingerprint: "new-inventory", needs_review: true, history: [review] }] };
    view.rerender(<FindingReviews projectId="p-1" canReview refreshVersion={1} />);
    await screen.findByText("Needs review again");
  });

  test("late responses cannot display a previous project's decisions", async () => {
    let release!: () => void;
    const pending = new Promise<void>((resolve) => { release = resolve; });
    stubFetch({ [url]: { body: [finding], after: pending }, "/api/projects/p-2/findings": { body: [] } });
    const view = render(<FindingReviews key="p-1" projectId="p-1" canReview />);
    view.rerender(<FindingReviews key="p-2" projectId="p-2" canReview />);
    await screen.findByText("No current functional overlap findings.");
    release();
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(screen.queryByText("Caching · maven")).toBeNull();
  });
});
