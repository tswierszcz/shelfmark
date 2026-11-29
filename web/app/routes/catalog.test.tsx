// Risk: /catalog misreports a batch or swallows a failed action (test-plan
// #5). An upload whose purls are all known must settle at once with the
// "no new libraries" wording, a failed status poll must not read as "done",
// and a failed "Add category" must tell the admin.
import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, test } from "vitest";

import { stubFetch, type StubResponse } from "../test/fetch-stub";
import { renderRoute } from "../test/render-route";
import Catalog from "./catalog";

const LIBRARY = {
  id: "lib-1",
  purl: "pkg:npm/left-pad@1.3.0",
  name: "left-pad",
  ecosystem: "npm",
  github_repo: null,
  status: "categorized",
  upload_batch_id: "batch-0",
  categories: [],
};

const BASE_FETCH = {
  "GET /api/catalog/categories": { body: [{ id: "cat-1", name: "String utils" }] },
  "GET /api/catalog/libraries": { body: [LIBRARY] },
  "POST /api/catalog/upload": { body: { batch_id: "batch-1", created: 0, skipped: [] } },
};

async function uploadFile() {
  const input = screen.getByLabelText("File");
  fireEvent.change(input, {
    target: { files: [new File(["{}"], "sbom.json", { type: "application/json" })] },
  });
  fireEvent.submit(input.closest("form")!);
}

describe("/catalog batch line", () => {
  test("an empty batch settles on the first poll as 'no new libraries'", async () => {
    renderRoute(Catalog, {
      path: "/catalog",
      role: "admin",
      fetch: { ...BASE_FETCH, "GET /api/catalog/batches/batch-1": { body: {} } },
    });
    await screen.findByText(LIBRARY.purl);

    await uploadFile();

    const line = await screen.findByText(/— done: no new libraries to categorize/);
    expect(line.className).not.toContain("text-destructive");
  });

  test("a failed status poll reads as unavailable, not done", async () => {
    renderRoute(Catalog, {
      path: "/catalog",
      role: "admin",
      fetch: { ...BASE_FETCH, "GET /api/catalog/batches/batch-1": { status: 500 } },
    });
    await screen.findByText(LIBRARY.purl);

    await uploadFile();

    const line = await screen.findByText(/— status unavailable/);
    expect(line.className).toContain("text-destructive");
    expect(screen.queryByText(/— done/)).toBeNull();
  });
});

describe("/catalog overlapping uploads", () => {
  test("a late answer for an earlier batch does not overwrite the current one", async () => {
    let releaseFirst!: () => void;
    const firstPoll = new Promise<void>((resolve) => {
      releaseFirst = resolve;
    });
    renderRoute(Catalog, {
      path: "/catalog",
      role: "admin",
      fetch: {
        ...BASE_FETCH,
        "GET /api/catalog/batches/batch-1": { body: { pending: 1 }, after: firstPoll },
      },
    });
    await screen.findByText(LIBRARY.purl);
    await uploadFile();
    await screen.findByText(/batch-1/);

    // The second upload gets its own batch, which settles at once.
    stubFetch({
      ...BASE_FETCH,
      "POST /api/catalog/upload": { body: { batch_id: "batch-2", created: 0, skipped: [] } },
      "GET /api/catalog/batches/batch-2": { body: {} },
    });
    await uploadFile();
    await screen.findByText(/— done: no new libraries to categorize/);

    releaseFirst();
    await new Promise((resolve) => setTimeout(resolve, 50));

    expect(screen.getByText(/— done: no new libraries to categorize/)).toBeTruthy();
    expect(screen.queryByText("pending: 1")).toBeNull();
  });
});

describe("/catalog add category", () => {
  test("a failed attach shows an error", async () => {
    renderRoute(Catalog, {
      path: "/catalog",
      role: "admin",
      fetch: {
        ...BASE_FETCH,
        "POST /api/catalog/libraries/lib-1/categories": {
          status: 500,
          body: { error: "boom" },
        },
      },
    });
    const row = (await screen.findByText(LIBRARY.purl)).closest("tr")!;

    // Wait for the taxonomy so the row's picker has the option.
    await within(row).findByRole("option", { name: "String utils" });
    fireEvent.change(within(row).getByRole("combobox"), { target: { value: "cat-1" } });
    fireEvent.click(within(row).getByRole("button", { name: "Add" }));

    expect(await screen.findByText("Failed to attach category")).toBeTruthy();
    expect(within(row).getByRole("button", { name: "Add" })).toBeTruthy();
  });
});

// Risk: /catalog lies about its list state or crashes on a nil slice
// (test-plan #5).
const EMPTY_ROW = "No libraries match these filters.";

function renderCatalogList(libraries: StubResponse, extra: Record<string, StubResponse> = {}) {
  renderRoute(Catalog, {
    path: "/catalog",
    role: "admin",
    fetch: {
      "GET /api/catalog/categories": { body: [{ id: "cat-1", name: "String utils" }] },
      "GET /api/catalog/libraries": libraries,
      ...extra,
    },
  });
}

describe("/catalog list states", () => {
  test("pending shows Loading… and no empty row", async () => {
    renderCatalogList("pending");

    await screen.findByRole("heading", { name: "Libraries" });
    expect(screen.getByText("Loading…")).toBeTruthy();
    expect(screen.queryByText(EMPTY_ROW)).toBeNull();
  });

  test("[] shows the empty row", async () => {
    renderCatalogList({ body: [] });

    expect(await screen.findByText(EMPTY_ROW)).toBeTruthy();
    expect(screen.queryByText("Loading…")).toBeNull();
  });

  test("a top-level null body reads as empty, no crash", async () => {
    renderCatalogList({ body: null });

    expect(await screen.findByText(EMPTY_ROW)).toBeTruthy();
  });

  test("500 shows the error and no empty row", async () => {
    renderCatalogList({ status: 500, body: { error: "boom" } });

    expect(await screen.findByText("Failed to load libraries.")).toBeTruthy();
    expect(screen.queryByText(EMPTY_ROW)).toBeNull();
    expect(screen.queryByText("Loading…")).toBeNull();
  });

  test("a library with null categories still renders", async () => {
    renderCatalogList({ body: [{ ...LIBRARY, categories: null }] });

    const row = (await screen.findByText(LIBRARY.purl)).closest("tr")!;
    expect(within(row).getByRole("button", { name: "Add" })).toBeTruthy();
  });

  test("data renders rows", async () => {
    renderCatalogList({
      body: [LIBRARY, { ...LIBRARY, id: "lib-2", purl: "pkg:npm/is-odd@3.0.1" }],
    });

    expect(await screen.findByText(LIBRARY.purl)).toBeTruthy();
    expect(screen.getByText("pkg:npm/is-odd@3.0.1")).toBeTruthy();
    expect(screen.queryByText(EMPTY_ROW)).toBeNull();
  });

  test("a filter refetch keeps rows visible with no Loading… row", async () => {
    renderCatalogList(
      { body: [LIBRARY] },
      { "GET /api/catalog/libraries?status=failed": "pending" },
    );
    await screen.findByText(LIBRARY.purl);

    fireEvent.change(screen.getByLabelText("Status"), { target: { value: "failed" } });

    expect(screen.getByText(LIBRARY.purl)).toBeTruthy();
    expect(screen.queryByText("Loading…")).toBeNull();
  });

  test("a failed filter refetch clears the old rows", async () => {
    renderCatalogList(
      { body: [LIBRARY] },
      { "GET /api/catalog/libraries?status=failed": { status: 500 } },
    );
    await screen.findByText(LIBRARY.purl);

    fireEvent.change(screen.getByLabelText("Status"), { target: { value: "failed" } });

    expect(await screen.findByText("Failed to load libraries.")).toBeTruthy();
    expect(screen.queryByText(LIBRARY.purl)).toBeNull();
    expect(screen.queryByText(EMPTY_ROW)).toBeNull();
  });
});

describe("/catalog classification overrides", () => {
  const CLASSIFICATION = {
    package_key: "maven:example:lib", revision_id: "revision-1", origin: "public",
    state: "reviewed", scope: "package", author: "catalog", reason: "Reviewed public classification",
    release_id: "release-1", category_ids: ["cat-1"],
  };

  test("saves an explicit empty package override with an attributed reason", async () => {
    renderRoute(Catalog, { path: "/catalog", role: "admin", fetch: {
      ...BASE_FETCH,
      "GET /api/catalog/libraries/lib-1/classification": { body: CLASSIFICATION },
      "PUT /api/catalog/libraries/lib-1/classification": { status: 204 },
    } });
    fireEvent.click(await screen.findByRole("button", { name: "Edit classification" }));
    expect(await screen.findByText(/Current: public/)).toBeTruthy();
    const save = screen.getByRole("button", { name: "Save override" });
    expect((save as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Classification scope"), { target: { value: "package" } });
    fireEvent.click(screen.getByRole("checkbox", { name: "String utils" }));
    fireEvent.change(screen.getByLabelText("Classification reason"), { target: { value: "Not used for this capability" } });
    fireEvent.click(save);
    await screen.findByRole("button", { name: "Edit classification" });
    const calls = (globalThis.fetch as import("vitest").Mock).mock.calls;
    const saved = calls.find(([, init]) => init?.method === "PUT");
    expect(JSON.parse(saved?.[1].body as string)).toEqual({ scope: "package", reason: "Not used for this capability", category_ids: [] });
  });

  test("restoring inheritance uses a distinct operation and preserves errors", async () => {
    renderRoute(Catalog, { path: "/catalog", role: "admin", fetch: {
      ...BASE_FETCH,
      "GET /api/catalog/libraries/lib-1/classification": { body: { ...CLASSIFICATION, origin: "legacy", scope: "library" } },
      "DELETE /api/catalog/libraries/lib-1/classification": { status: 500, body: { error: "Try again later" } },
    } });
    fireEvent.click(await screen.findByRole("button", { name: "Edit classification" }));
    await screen.findByText(/Current: legacy/);
    fireEvent.change(screen.getByLabelText("Classification reason"), { target: { value: "Use the catalog" } });
    fireEvent.click(screen.getByRole("button", { name: "Restore inheritance" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Try again later");
    const calls = (globalThis.fetch as import("vitest").Mock).mock.calls;
    const restored = calls.find(([, init]) => init?.method === "DELETE");
    expect(JSON.parse(restored?.[1].body as string)).toEqual({ scope: "library", reason: "Use the catalog" });
    expect(screen.getByRole("region", { name: "Edit classification" })).toBeTruthy();
  });
});
