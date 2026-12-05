import { useEffect, useState } from "react";

import { listTaxonomy, type Category } from "../lib/catalog";
import { useAuth } from "../lib/auth";
import {
  listOrganizationLibraries,
  markStrategic,
  unmarkStrategic,
  type OrganizationLibrary,
} from "../lib/organization";
import { RequireAuth } from "../lib/require-auth";
import { Badge } from "../components/badge";
import { Button } from "../components/button";
import { AppShell } from "../components/app-shell";

function OrganizationContent() {
  const { me } = useAuth();
  const isArchitect = me?.role === "architect";

  const [statusFilter, setStatusFilter] = useState("");
  const [categoryFilter, setCategoryFilter] = useState("");
  const [ecosystemFilter, setEcosystemFilter] = useState("");
  const [strategicFilter, setStrategicFilter] = useState("");

  const [libraries, setLibraries] = useState<OrganizationLibrary[]>([]);
  const [librariesError, setLibrariesError] = useState<string | null>(null);
  // True from the first render so the empty row never flashes before data.
  const [librariesLoading, setLibrariesLoading] = useState(true);
  const [categories, setCategories] = useState<Category[]>([]);

  const [pendingKey, setPendingKey] = useState<string | null>(null);
  const [justifications, setJustifications] = useState<Record<string, string>>({});
  const [openForm, setOpenForm] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);

  async function refreshLibraries() {
    setLibrariesLoading(true);
    try {
      setLibrariesError(null);
      const filter = {
        status: statusFilter || undefined,
        category: categoryFilter || undefined,
        ecosystem: ecosystemFilter || undefined,
        strategic:
          strategicFilter === "" ? undefined : strategicFilter === "true",
      };
      const result = await listOrganizationLibraries(filter);
      setLibraries(result ?? []);
    } catch {
      setLibraries([]);
      setLibrariesError("Failed to load libraries.");
    } finally {
      setLibrariesLoading(false);
    }
  }

  useEffect(() => {
    refreshLibraries();
    listTaxonomy()
      .then((result) => setCategories(result ?? []))
      .catch(() => setCategories([]));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    refreshLibraries();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [statusFilter, categoryFilter, ecosystemFilter, strategicFilter]);

  function categoryIdForName(name: string): string | undefined {
    return categories.find((category) => category.name === name)?.id;
  }

  function formKey(libraryId: string, categoryId: string): string {
    return `${libraryId}:${categoryId}`;
  }

  async function handleMark(libraryId: string, categoryId: string) {
    const key = formKey(libraryId, categoryId);
    const justification = (justifications[key] ?? "").trim();
    if (!justification) {
      setFormError("Justification is required.");
      return;
    }

    setFormError(null);
    setPendingKey(key);
    try {
      await markStrategic(libraryId, categoryId, justification);
      setJustifications((prev) => ({ ...prev, [key]: "" }));
      setOpenForm(null);
      await refreshLibraries();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Failed to mark strategic.");
    } finally {
      setPendingKey(null);
    }
  }

  async function handleUnmark(libraryId: string, categoryId: string) {
    const key = formKey(libraryId, categoryId);
    const justification = (justifications[key] ?? "").trim();
    if (!justification) {
      setFormError("Justification is required.");
      return;
    }

    setFormError(null);
    setPendingKey(key);
    try {
      await unmarkStrategic(libraryId, categoryId, justification);
      setJustifications((prev) => ({ ...prev, [key]: "" }));
      setOpenForm(null);
      await refreshLibraries();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Failed to unmark strategic.");
    } finally {
      setPendingKey(null);
    }
  }

  return (
    <AppShell>

      <h1 className="font-serif text-xl font-semibold">Organization</h1>

      <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
        <h2 className="font-serif text-lg font-medium">Libraries</h2>

        <div className="mt-3 flex flex-wrap gap-3">
          <div className="min-w-0 max-w-full space-y-1">
            <label htmlFor="status-filter" className="block text-sm font-medium">
              Status
            </label>
            <select
              id="status-filter"
              value={statusFilter}
              onChange={(event) => setStatusFilter(event.target.value)}
              className="rounded border border-rule bg-bg-soft px-3 py-2 text-ink"
            >
              <option value="">All</option>
              <option value="pending">pending</option>
              <option value="processing">processing</option>
              <option value="categorized">categorized</option>
              <option value="needs_manual">needs_manual</option>
              <option value="failed">failed</option>
            </select>
          </div>

          <div className="min-w-0 max-w-full space-y-1">
            <label htmlFor="category-filter" className="block text-sm font-medium">
              Category
            </label>
            <select
              id="category-filter"
              value={categoryFilter}
              onChange={(event) => setCategoryFilter(event.target.value)}
              className="rounded border border-rule bg-bg-soft px-3 py-2 text-ink"
            >
              <option value="">All</option>
              {categories.map((category) => (
                <option key={category.id} value={category.name}>
                  {category.name}
                </option>
              ))}
            </select>
          </div>

          <div className="min-w-0 max-w-full space-y-1">
            <label htmlFor="ecosystem-filter" className="block text-sm font-medium">
              Ecosystem
            </label>
            <input
              id="ecosystem-filter"
              type="text"
              value={ecosystemFilter}
              onChange={(event) => setEcosystemFilter(event.target.value)}
              placeholder="maven, npm…"
              className="rounded border border-rule bg-bg-soft px-3 py-2 text-ink"
            />
          </div>

          <div className="min-w-0 max-w-full space-y-1">
            <label htmlFor="strategic-filter" className="block text-sm font-medium">
              Strategic
            </label>
            <select
              id="strategic-filter"
              value={strategicFilter}
              onChange={(event) => setStrategicFilter(event.target.value)}
              className="rounded border border-rule bg-bg-soft px-3 py-2 text-ink"
            >
              <option value="">All</option>
              <option value="true">Strategic only</option>
              <option value="false">Non-strategic only</option>
            </select>
          </div>
        </div>

        {librariesError && (
          <p className="mt-2 text-sm text-destructive">{librariesError}</p>
        )}
        {formError && (
          <p className="mt-2 text-sm text-destructive">{formError}</p>
        )}

        <div className="mt-4 overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead>
              <tr className="border-b border-rule">
                <th className="py-2 pr-4">Purl</th>
                <th className="py-2 pr-4">Status</th>
                <th className="py-2 pr-4">Direct</th>
                <th className="py-2 pr-4">GitHub repo</th>
                <th className="py-2 pr-4">Categories</th>
              </tr>
            </thead>
            <tbody>
              {libraries.map((library) => {
                const libraryCategories = library.categories ?? [];
                const strategicMarks = library.strategic ?? [];
                return (
                  <tr key={library.id} className="border-b border-rule">
                    <td className="py-2 pr-4 font-mono">{library.purl}</td>
                    <td className="py-2 pr-4">{library.status}</td>
                    <td className="py-2 pr-4">{library.is_direct ? "Yes" : "No"}</td>
                    <td className="py-2 pr-4">{library.github_repo ?? "—"}</td>
                    <td className="py-2 pr-4">
                      {strategicMarks.filter((entry) => entry.requires_review).map((entry) => (
                        <p key={entry.category_id} className="mb-2 text-sm text-ink-faint">
                          Strategic choice requires review: {entry.category_name}.
                          Confirm the choice again after verifying its classification.
                        </p>
                      ))}
                      {libraryCategories.length === 0 ? (
                        "—"
                      ) : (
                        <ul className="space-y-2">
                          {libraryCategories.map((categoryName) => {
                            const categoryId = categoryIdForName(categoryName);
                            const mark = strategicMarks.find(
                              (entry) => entry.category_name === categoryName && !entry.requires_review,
                            );
                            const key = categoryId
                              ? formKey(library.id, categoryId)
                              : undefined;

                            return (
                              <li key={categoryName}>
                                <div className="flex flex-wrap items-center gap-2">
                                  <span>{categoryName}</span>
                                  {mark ? (
                                    <span title={`${mark.justification} (by ${mark.marked_by})`}>
                                      <Badge tone="accent">Strategic</Badge>
                                    </span>
                                  ) : null}

                                  {isArchitect && categoryId && key ? (
                                    <Button
                                      type="button"
                                      variant="secondary"
                                      onClick={() =>
                                        setOpenForm((prev) => (prev === key ? null : key))
                                      }
                                      className="px-2 py-0.5 text-xs"
                                    >
                                      {mark ? "Unmark" : "Mark strategic"}
                                    </Button>
                                  ) : null}
                                </div>

                                {isArchitect && categoryId && key && openForm === key ? (
                                  <div className="mt-1 flex flex-wrap items-start gap-2">
                                    <textarea
                                      value={justifications[key] ?? ""}
                                      onChange={(event) =>
                                        setJustifications((prev) => ({
                                          ...prev,
                                          [key]: event.target.value,
                                        }))
                                      }
                                      placeholder="Justification"
                                      rows={2}
                                      className="w-64 rounded border border-rule bg-bg-soft px-2 py-1 text-xs text-ink"
                                    />
                                    <Button
                                      type="button"
                                      disabled={pendingKey === key}
                                      onClick={() =>
                                        mark
                                          ? handleUnmark(library.id, categoryId)
                                          : handleMark(library.id, categoryId)
                                      }
                                      className="px-2 py-1 text-xs"
                                    >
                                      {pendingKey === key
                                        ? "Submitting…"
                                        : mark
                                          ? "Confirm unmark"
                                          : "Confirm mark"}
                                    </Button>
                                  </div>
                                ) : null}
                              </li>
                            );
                          })}
                        </ul>
                      )}
                    </td>
                  </tr>
                );
              })}
              {librariesLoading && libraries.length === 0 && (
                <tr>
                  <td colSpan={5} className="py-4 text-center text-ink-faint">
                    Loading…
                  </td>
                </tr>
              )}
              {!librariesLoading && !librariesError && libraries.length === 0 && (
                <tr>
                  <td colSpan={5} className="py-4 text-center text-ink-faint">
                    No libraries match these filters.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </section>
    </AppShell>
  );
}

export default function Organization() {
  return (
    <RequireAuth role={["architect", "viewer"]}>
      <OrganizationContent />
    </RequireAuth>
  );
}
