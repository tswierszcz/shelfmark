import { useSearchParams } from "react-router";
import { useEffect, useRef, useState, type FormEvent } from "react";

import type { BatchProgress } from "../lib/catalog";
import {
  describeBatch,
  isBatchSettled,
  POLL_INTERVAL_MS,
  POLL_MAX_DURATION_MS,
  type PollOutcome,
} from "../lib/batch";
import {
  getBatchProgress,
  getProjectReport,
  deleteProject,
  listProjects,
  uploadProjectSbom,
  type Project,
  type ProjectReportLibrary,
} from "../lib/projects";
import { useAuth } from "../lib/auth";
import { RequireAuth } from "../lib/require-auth";
import { AppShell } from "../components/app-shell";
import { Button } from "../components/button";
import { Badge } from "../components/badge";
import { LibraryStatusBadge } from "../components/library-status-badge";

import { FindingReviews } from "../components/finding-reviews";

function RedundancyContent() {
  const [searchParams] = useSearchParams();
  const { me } = useAuth();
  const isArchitect = me?.role === "architect";

  const [projectName, setProjectName] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [uploading, setUploading] = useState(false);
  const [uploadError, setUploadError] = useState<string | null>(null);

  const [batchId, setBatchId] = useState<string | null>(null);
  const [batchProgress, setBatchProgress] = useState<BatchProgress | null>(null);
  const [polling, setPolling] = useState(false);
  const [pollOutcome, setPollOutcome] = useState<PollOutcome | null>(null);

  const [projects, setProjects] = useState<Project[]>([]);
  const [projectsError, setProjectsError] = useState<string | null>(null);

  const [selectedProjectId, setSelectedProjectId] = useState(searchParams.get("project") ?? "");
  const [report, setReport] = useState<ProjectReportLibrary[]>([]);
  const [reportError, setReportError] = useState<string | null>(null);
  const [reportLoading, setReportLoading] = useState(false);
  const [reportRevision, setReportRevision] = useState(0);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);

  const pollTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const pollToken = useRef(0);
  const reportToken = useRef(0);
  const classificationPending = report.some((library) => ["pending", "processing"].includes(library.status));

  useEffect(() => {
    if (!selectedProjectId || !classificationPending) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    const token = reportToken.current;
    async function pollClassification() {
      try {
        const result = await getProjectReport(selectedProjectId);
        if (cancelled || token !== reportToken.current) return;
        setReport(result ?? []);
        setReportRevision((revision) => revision + 1);
      } catch {
        // Keep the last successful report and retry while work is pending.
      }
      if (!cancelled) timer = setTimeout(pollClassification, POLL_INTERVAL_MS);
    }
    timer = setTimeout(pollClassification, POLL_INTERVAL_MS);
    return () => { cancelled = true; clearTimeout(timer); };
  }, [selectedProjectId, classificationPending]);

  async function refreshProjects() {
    try {
      setProjectsError(null);
      const result = await listProjects();
      setProjects(result ?? []);
      return result ?? [];
    } catch {
      setProjectsError("Failed to load projects.");
      return [];
    }
  }

  async function refreshReport(projectId: string) {
    // Only the latest request may touch the table: a slower answer for a
    // project picked earlier must not land under the one picked now.
    const token = ++reportToken.current;
    if (!projectId) {
      setReport([]);
      setReportLoading(false);
      return;
    }
    // Clear the previous project's rows so they never sit next to a new
    // project's loading state or error.
    setReport([]);
    setReportLoading(true);
    try {
      setReportError(null);
      const result = await getProjectReport(projectId);
      if (reportToken.current !== token) return;
      setReport(result ?? []);
      setReportRevision((revision) => revision + 1);
    } catch (err) {
      if (reportToken.current !== token) return;
      setReport([]);
      setReportError(err instanceof Error ? err.message : "Failed to load report.");
    } finally {
      if (reportToken.current === token) setReportLoading(false);
    }
  }

  useEffect(() => {
    refreshProjects();
    const requested = searchParams.get("project");
    if (requested) refreshReport(requested);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    return () => {
      if (pollTimer.current) {
        clearTimeout(pollTimer.current);
      }
    };
  }, []);

  function startPolling(id: string, onSettled: () => void) {
    if (pollTimer.current) {
      clearTimeout(pollTimer.current);
      pollTimer.current = null;
    }

    const token = ++pollToken.current;
    const startedAt = Date.now();
    setPolling(true);
    setPollOutcome(null);

    async function poll() {
      try {
        const progress = await getBatchProgress(id);
        if (pollToken.current !== token) {
          return;
        }
        setBatchProgress(progress);

        const settled = isBatchSettled(progress);
        const timedOut = Date.now() - startedAt > POLL_MAX_DURATION_MS;

        if (settled || timedOut) {
          setPolling(false);
          setPollOutcome(settled ? "settled" : "timeout");
          onSettled();
          return;
        }

        pollTimer.current = setTimeout(poll, POLL_INTERVAL_MS);
      } catch {
        if (pollToken.current !== token) {
          return;
        }
        setPolling(false);
        setPollOutcome("error");
        onSettled();
      }
    }

    poll();
  }

  async function handleUpload(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!file || !projectName.trim()) {
      return;
    }

    setUploadError(null);
    setUploading(true);
    try {
      const result = await uploadProjectSbom(projectName.trim(), file);
      setBatchId(result.batch_id);
      setBatchProgress(null);
      startPolling(result.batch_id, async () => {
        await refreshProjects();
        setSelectedProjectId(result.project_id);
        await refreshReport(result.project_id);
      });
    } catch (err) {
      setUploadError(err instanceof Error ? err.message : "Upload failed.");
    } finally {
      setUploading(false);
    }
  }

  function handleSelectProject(projectId: string) {
    setSelectedProjectId(projectId);
    setConfirmDelete(false);
    setDeleteError(null);
    refreshReport(projectId);
  }

  async function handleDeleteProject() {
    if (!selectedProjectId) return;
    if (!confirmDelete) {
      setConfirmDelete(true);
      setDeleteError(null);
      return;
    }
    setDeleting(true);
    setDeleteError(null);
    try {
      await deleteProject(selectedProjectId);
      setProjects((current) => current.filter((project) => project.id !== selectedProjectId));
      setSelectedProjectId("");
      setReport([]);
      setReportError(null);
      setConfirmDelete(false);
    } catch (err) {
      setDeleteError(err instanceof Error ? err.message : "Failed to delete project.");
    } finally {
      setDeleting(false);
    }
  }

  return (
    <AppShell>

      <h1 className="text-xl font-semibold font-serif">Redundancy report</h1>

      {isArchitect && (
        <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
          <h2 className="text-lg font-semibold font-serif">Upload project SBOM</h2>
          <form onSubmit={handleUpload} className="mt-3 flex flex-wrap items-end gap-3">
            <div className="min-w-0 max-w-full space-y-1">
              <label htmlFor="project-name" className="block text-sm font-medium">
                Project name
              </label>
              <input
                id="project-name"
                type="text"
                required
                value={projectName}
                onChange={(event) => setProjectName(event.target.value)}
                placeholder="my-service"
                className="border border-rule bg-bg-soft text-ink text-sm rounded px-3 py-2"
              />
            </div>

            <div className="min-w-0 max-w-full space-y-1">
              <label htmlFor="file" className="block text-sm font-medium">
                File
              </label>
              <input
                id="file"
                type="file"
                required
                onChange={(event) => setFile(event.target.files?.[0] ?? null)}
                className="block text-sm"
              />
            </div>

            <Button type="submit" disabled={uploading || !file || !projectName.trim()}>
              {uploading ? "Uploading…" : "Upload"}
            </Button>
          </form>

          {uploadError && <p className="mt-2 text-destructive text-sm">{uploadError}</p>}

          {batchId && (
            <div className="mt-4 text-sm">
              {(() => {
                const batch = describeBatch(polling, pollOutcome, batchProgress);
                return (
                  <p className={batch.problem ? "text-destructive" : undefined}>
                    Batch <span className="font-mono">{batchId}</span>
                    {batch.text}
                  </p>
                );
              })()}
              {batchProgress && (
                <ul className="mt-1 flex flex-wrap gap-3">
                  {Object.entries(batchProgress).map(([status, count]) => (
                    <li key={status} className="rounded border border-rule px-2 py-1">
                      {status}: {count}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </section>
      )}

      <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
        <h2 className="text-lg font-semibold font-serif">Report</h2>
        <p className="mt-1 text-sm text-ink-faint">
          Different versions of a strategic package are tracked as version drift, without a retirement flag for that difference alone.
        </p>
        <p className="mt-1 text-sm text-ink-faint">
          Scope is reported by the inventory and does not prove deployment usage. Check use before replacing optional or excluded dependencies.
        </p>

        <div className="mt-3 space-y-1">
          <label htmlFor="project-picker" className="block text-sm font-medium">
            Project
          </label>
          <select
            id="project-picker"
            value={selectedProjectId}
            disabled={deleting}
            onChange={(event) => handleSelectProject(event.target.value)}
            className="border border-rule bg-bg-soft text-ink text-sm rounded px-3 py-2"
          >
            <option value="">Select a project…</option>
            {projects.map((project) => (
              <option key={project.id} value={project.id}>
                {project.name}{project.source ? ` · ${project.source.version || "No version"} (DT)` : ""}
              </option>
            ))}
          </select>
        </div>

        {projectsError && <p className="mt-2 text-destructive text-sm">{projectsError}</p>}
        {reportError && <p className="mt-2 text-destructive text-sm">{reportError}</p>}
        {isArchitect && selectedProjectId && projects.find((p) => p.id === selectedProjectId)?.origin !== "dependency_track" && (
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant={confirmDelete ? "destructive" : "secondary"}
              disabled={deleting}
              onClick={handleDeleteProject}
            >
              {deleting
                ? "Deleting…"
                : confirmDelete
                  ? `Confirm delete ${projects.find((project) => project.id === selectedProjectId)?.name ?? "project"}`
                  : "Delete project"}
            </Button>
            {confirmDelete && (
              <Button
                type="button"
                variant="secondary"
                disabled={deleting}
                onClick={() => {
                  setConfirmDelete(false);
                  setDeleteError(null);
                }}
              >
                Cancel
              </Button>
            )}
          </div>
        )}
        {(() => {
          const source = projects.find((p) => p.id === selectedProjectId)?.source;
          return source ? <div className="mt-3 space-y-1 text-sm">
            <p>Source: Dependency-Track · {source.version || "No version"} · {source.status} · {source.enabled ? "Synchronization enabled" : "Synchronization stopped"}</p>
            <p>Last successful import: {source.last_success_at ? new Date(source.last_success_at).toLocaleString() : "Never"}. {source.skipped_count} components skipped; {source.unknown_count} dependency roles unknown.</p>
            {["failed", "interrupted"].includes(source.status) && <p className="text-destructive">The latest synchronization failed or stopped. This report shows the last successful inventory.</p>}
            {source.url && <a className="text-accent underline" href={source.url} target="_blank" rel="noreferrer">Open source project</a>}
          </div> : null;
        })()}
        {classificationPending && <p role="status" className="mt-3 text-sm">Classification in progress. This report updates automatically.</p>}
        {report.some((library) => library.role_source === "legacy") && <p className="mt-3 text-sm text-ink-faint">Dependency roles in this report come from a legacy import and may have been assumed. Import the SBOM again to verify the graph.</p>}
        {deleteError && <p className="mt-2 text-destructive text-sm">{deleteError}</p>}
        {selectedProjectId && <FindingReviews key={selectedProjectId} projectId={selectedProjectId} canReview={isArchitect} refreshVersion={reportRevision} />}

        {selectedProjectId && (
          <div className="mt-4 overflow-x-auto">
            <table className="w-full min-w-[48rem] table-fixed text-left text-sm">
              <thead>
                <tr className="border-b border-rule">
                  <th className="w-[36%] py-2 pr-4">Purl</th>
                  <th className="w-[8%] py-2 pr-4">Direct</th>
                  <th className="w-[16%] py-2 pr-4">Scope (reported)</th>
                  <th className="w-[10%] py-2 pr-4">GitHub repo</th>
                  <th className="w-[20%] py-2 pr-4">Categories</th>
                  <th className="w-[10%] py-2 pr-4">Retire?</th>
                </tr>
              </thead>
              <tbody>
                {report.map((library) => {
                  const categories = library.categories ?? [];
                  const retireCandidate = categories.some(
                    (category) => category.retire_candidate,
                  );
                  const scope = library.dependency_scope ?? "unknown";
                  const conditional = scope === "optional" || scope === "excluded";
                  const scopeNote = library.scope_evidence === "ambiguous" ? "Component entries disagree or omit scope."
                    : library.scope_evidence === "unrecognized" ? "Unrecognized scope value."
                    : library.scope_evidence === "missing" ? "Scope not reported."
                    : "Scope not recorded.";

                  return (
                    <tr key={library.id} className="border-b border-rule/50">
                      <td className="break-all py-2 pr-4 font-mono">{library.purl}{library.catalog_release_id && <span className="mt-1 block text-xs text-ink-faint">Public catalog: {library.catalog_release_id}</span>}{library.classification_origin === "local" && <span className="mt-1 block text-xs text-ink-faint">Local classification</span>}</td>
                      <td className="py-2 pr-4">{library.is_direct == null ? "Unknown" : library.is_direct ? "Yes" : "No"}</td>
                      <td className="py-2 pr-4">
                        <Badge tone="neutral">{scope === "optional" ? "Optional" : scope === "excluded" ? "Excluded" : scope === "required" ? "Required" : "Scope unknown"}</Badge>
                        {conditional && <span className="mt-1 block text-xs text-ink-dim">Check use</span>}
                        {scope === "unknown" && <span className="mt-1 block text-xs text-ink-faint">{scopeNote}</span>}
                      </td>
                      <td className="break-all py-2 pr-4">{library.github_repo ?? "—"}</td>
                      <td className="py-2 pr-4">
                        {categories.length === 0 ? (
                          <LibraryStatusBadge status={library.status} />
                        ) : (
                          <ul className="min-w-0 max-w-full space-y-1">
                            {categories.map((category) => (
                              <li
                                key={category.category_id}
                                className="flex flex-wrap items-center gap-2"
                              >
                                <span>{category.category_name}</span>
                                {category.strategic && <Badge tone="accent">Strategic</Badge>}
                                {category.retire_candidate && (
                                  <Badge tone={conditional ? "neutral" : "destructive"}>{conditional ? "Conditional candidate" : "Retire candidate"}</Badge>
                                )}
                              </li>
                            ))}
                          </ul>
                        )}
                      </td>
                      <td className="py-2 pr-4">
                        {retireCandidate && conditional ? (
                          <span className="text-ink-dim">Check use first</span>
                        ) : retireCandidate ? (
                          <span className="text-destructive">Retire?</span>
                        ) : (
                          "—"
                        )}
                      </td>
                    </tr>
                  );
                })}
                {reportLoading && report.length === 0 && (
                  <tr>
                    <td colSpan={6} className="py-4 text-center text-ink-faint">
                      Loading…
                    </td>
                  </tr>
                )}
                {!reportLoading && !reportError && report.length === 0 && (
                  <tr>
                    <td colSpan={6} className="py-4 text-center text-ink-faint">
                      No libraries recorded for this project.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </AppShell>
  );
}

export default function Redundancy() {
  return (
    <RequireAuth role={["architect", "viewer"]}>
      <RedundancyContent />
    </RequireAuth>
  );
}
