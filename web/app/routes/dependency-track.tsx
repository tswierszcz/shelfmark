import { useEffect, useState } from "react";
import { Link } from "react-router";

import { AppShell } from "../components/app-shell";
import { Button } from "../components/button";
import { useAuth } from "../lib/auth";
import { RequireAuth } from "../lib/require-auth";
import {
  dtErrorMessage, getDTStatus, checkDT, listDTProjects, selectDTProject, syncDTProject, enableDTProject,
  type DTStatus, type DTPage,
} from "../lib/dependency-track";

function Content() {
  const { me } = useAuth();
  const isArchitect = me?.role === "architect";
  const [status, setStatus] = useState<DTStatus | null>(null);
  const [page, setPage] = useState(1);
  const [available, setAvailable] = useState<DTPage | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  async function refresh() {
    const result = await getDTStatus();
    setStatus({ ...result, projects: result.projects ?? [] });
  }

  useEffect(() => {
    let cancelled = false;
    async function poll() {
      try {
        const result = await getDTStatus();
        if (!cancelled) setStatus({ ...result, projects: result.projects ?? [] });
      } catch { if (!cancelled) setError("Failed to load integration status."); }
    }
    poll();
    const timer = setInterval(poll, 3000);
    return () => { cancelled = true; clearInterval(timer); };
  }, []);

  useEffect(() => {
    if (!isArchitect || !status?.configured) return;
    let cancelled = false;
    setAvailable(null);
    listDTProjects(page).then((result) => {
      if (!cancelled) setAvailable({ ...result, projects: result.projects ?? [] });
    }).catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : "Project listing failed."); });
    return () => { cancelled = true; };
  }, [isArchitect, status?.configured, page]);

  async function act(operation: () => Promise<unknown>, message: string) {
    setPending(true); setError(null); setNotice(null);
    try { await operation(); await refresh(); setNotice(message); }
    catch (err) { setError(err instanceof Error ? err.message : "Request failed."); }
    finally { setPending(false); }
  }

  return (
    <AppShell>

      <h1 className="font-serif text-xl font-semibold">Dependency-Track</h1>
      <p className="mt-2 text-sm text-ink-faint">Import inventories from selected projects. Library classifications and architectural choices stay in Shelfmark.</p>
      {error && <p role="alert" className="mt-3 text-destructive">{error}</p>}
      {notice && <p role="status" className="mt-3">{notice}</p>}
      {!status && !error && <p className="mt-4">Loading integration…</p>}
      {status && !status.configured && <p className="mt-4">The operator has not configured Dependency-Track.</p>}
      {status?.configured && (
        <>
          <p className="mt-4 text-sm">Instance: {status.instance_id}.</p>
          <p className="mt-2 text-sm">{status.automatic_classification ? "Automatic classification is enabled. Unknown libraries are classified after import; existing classifications are preserved." : "Local classification only. Libraries missing from local knowledge need review; automatic classification is not enabled."}</p>
          {me?.role === "admin" && status.last_error && <p className="mt-2 text-sm text-destructive">{dtErrorMessage(status.last_error)}.</p>}
          {me?.role === "admin" && <Button className="mt-3" disabled={pending} onClick={() => act(checkDT, "Connection and project read access verified.")}>Check connection</Button>}
          {isArchitect && (
            <>
              <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
                <h2 className="font-serif text-lg">Available projects</h2>
                <p className="mt-1 text-sm text-ink-faint">Each project UUID is imported separately, including different versions with the same name.</p>
                {!available ? <p className="mt-3">Loading projects…</p> : (
                  <ul className="mt-3 space-y-3">
                    {available.projects.map((project) => {
                      const selected = status.projects.some((p) => p.uuid === project.uuid);
                      return <li key={project.uuid} className="flex flex-wrap items-center justify-between gap-2 border-b border-rule pb-2">
                        <span>{project.name} · {project.version || "No version"}<span className="block font-mono text-xs text-ink-faint">{project.uuid}</span></span>
                        <Button disabled={pending || selected} onClick={() => act(() => selectDTProject(project.uuid), "Project selected. Start synchronization when ready.")}>{selected ? "Selected" : "Select project"}</Button>
                      </li>;
                    })}
                    {available.projects.length === 0 && <li>No projects available.</li>}
                  </ul>
                )}
                <div className="mt-3 flex items-center gap-3">
                  <Button variant="secondary" disabled={pending || page === 1} onClick={() => setPage(page - 1)}>Previous</Button>
                  <span>Page {page}</span>
                  <Button variant="secondary" disabled={pending || !available || page * available.page_size >= available.total} onClick={() => setPage(page + 1)}>Next</Button>
                </div>
              </section>
              <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
                <h2 className="font-serif text-lg">Selected projects</h2>
                {status.projects.length === 0 && <p className="mt-3">No projects selected.</p>}
                <ul className="mt-3 space-y-5">
                  {status.projects.map((project) => (
                    <li key={project.uuid} className="space-y-2 border-b border-rule pb-4">
                      <h3 className="font-medium">{project.name} · {project.version || "No version"}</h3>
                      <p className="text-sm">Inventory: {project.status}. Last success: {project.last_success_at ? new Date(project.last_success_at).toLocaleString() : "Never"}.</p>
                      <p className="text-sm text-ink-faint">{!project.enabled ? "Synchronization stopped." : status.sync_interval_seconds ? `Automatic synchronization every ${status.sync_interval_seconds / 3600} hours. Next: ${project.next_sync_at ? new Date(project.next_sync_at).toLocaleString() : "Waiting for schedule"}.` : "Automatic synchronization is disabled."}</p>
                      <p className="text-sm text-ink-faint">{project.imported_count} libraries imported; {project.skipped_count} components skipped (only Maven is supported); {project.unknown_count} dependency roles unknown.</p>
                      {project.classification && <p className="text-sm" aria-live="polite">Classification: {project.classification.categorized} classified; {project.classification.pending + project.classification.processing} pending or processing; {project.classification.needs_manual} need review; {project.classification.failed} failed.</p>}
                      {project.error_code && <p className="text-sm text-destructive">{dtErrorMessage(project.error_code)}. The last successful inventory is retained.</p>}
                      <div className="flex flex-wrap items-center gap-2">
                        <Button disabled={pending || !project.enabled || ["queued", "running"].includes(project.status)} onClick={() => act(() => syncDTProject(project.uuid), "Inventory synchronization queued.")}>Synchronize</Button>
                        <Button variant="secondary" disabled={pending} onClick={() => act(() => enableDTProject(project.uuid, !project.enabled), project.enabled ? "Synchronization stopped; the report is retained." : "Synchronization enabled.")}>{project.enabled ? "Stop synchronization" : "Enable synchronization"}</Button>
                        <Link className="text-accent underline" to={`/redundancy?project=${encodeURIComponent(project.project_id)}`}>Open report</Link>
                        {project.url && <a className="text-accent underline" href={project.url} target="_blank" rel="noreferrer">Open in Dependency-Track</a>}
                      </div>
                      {project.empty_digest && project.enabled && (
                        <div className="rounded border border-rule p-3 text-sm">
                          <p>Dependency-Track returned an empty inventory. Confirming will remove this project’s current library membership. The empty inventory will be fetched again and must still match.</p>
                          <Button className="mt-2" disabled={pending} onClick={() => act(() => syncDTProject(project.uuid, project.empty_digest), "Confirmed empty inventory queued for verification.")}>Accept empty inventory for {project.name} · {project.version || project.uuid}</Button>
                        </div>
                      )}
                    </li>
                  ))}
                </ul>
              </section>
            </>
          )}
        </>
      )}
    </AppShell>
  );
}
export default function DependencyTrack() {
  return <RequireAuth role={["admin", "architect"]}><Content /></RequireAuth>;
}
