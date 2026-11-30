import { useEffect, useState } from "react";
import { Nav } from "../components/nav";
import { Button } from "../components/button";
import { useAuth } from "../lib/auth";
import { RequireAuth } from "../lib/require-auth";
import { activateCatalog, catalogError, fetchCatalog, getCatalogStatus, previewCatalog, type CatalogPreview, type CatalogStatus } from "../lib/public-catalog";

function Content() {
  const { me } = useAuth();
  const admin = me?.role === "admin";
  const canPreview = admin || me?.role === "architect";
  const [status, setStatus] = useState<CatalogStatus | null>(null);
  const [preview, setPreview] = useState<CatalogPreview | null>(null);
  const [reason, setReason] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  async function refresh() { const result = await getCatalogStatus(); setStatus({ ...result, releases: result.releases ?? [] }); }
  useEffect(() => { let cancelled = false; getCatalogStatus().then((s) => { if (!cancelled) setStatus({ ...s, releases: s.releases ?? [] }); }).catch(() => { if (!cancelled) setError("Failed to load public catalog status."); }); return () => { cancelled = true; }; }, []);
  async function download() { setPending(true); setError(null); setNotice(null); setPreview(null); try { await fetchCatalog(); await refresh(); setNotice("Verified snapshot retained for preview. Reports have not been changed."); } catch (e) { setError(e instanceof Error ? e.message : "Download failed."); await refresh().catch(() => {}); } finally { setPending(false); } }
  async function inspect(id: string) { setPending(true); setError(null); setNotice(null); setPreview(null); setReason(""); try { const p = await previewCatalog(id); setPreview({ ...p, changes: p.changes ?? [] }); } catch (e) { setError(e instanceof Error ? e.message : "Preview failed."); } finally { setPending(false); } }
  async function activate() { if (!preview || !reason.trim()) return; setPending(true); setError(null); setNotice(null); try { await activateCatalog(preview, reason); await refresh(); setPreview(null); setReason(""); setNotice("Catalog activated. Local overrides are retained; suspended standards require architect review."); } catch (e) { setError(e instanceof Error ? e.message : "Activation failed."); setPreview(null); } finally { setPending(false); } }
  return <main className="mx-auto max-w-5xl p-6">
    <Nav /><h1 className="font-serif text-xl font-semibold">Public knowledge catalog</h1>
    <p className="mt-2 text-sm text-ink-faint">Verified public knowledge is separate from project inventories. Downloads wait for administrator activation; local corrections take precedence.</p>
    {error && <p role="alert" className="mt-4 text-destructive">{error}</p>}
    {notice && <p role="status" className="mt-4 text-accent">{notice}</p>}
    {!status ? <p className="mt-4">Loading catalog status…</p> : <>
      <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
        <h2 className="font-serif text-lg">Active knowledge</h2>
        <p className="mt-2">Active release: <span className="font-mono">{status.active_release_id ?? "None"}</span></p>
        <p className="mt-2 text-sm text-ink-faint">Last check: {status.last_checked_at ? new Date(status.last_checked_at).toLocaleString() : "Never"}. Retained knowledge remains available when the catalog service is offline.</p>
        {!status.configured && <p className="mt-2">The operator has not configured public catalog synchronization. Retained active knowledge remains in use.</p>}
        {status.last_error && <p className="mt-2 text-destructive">{catalogError(status.last_error)}</p>}
        {admin && status.configured && <Button className="mt-3" disabled={pending} onClick={download}>{pending ? "Working…" : "Download latest for preview"}</Button>}
      </section>
      <section className="mt-6 rounded-lg border border-rule p-4">
        <h2 className="font-serif text-lg">Retained releases</h2>
        {status.releases.length === 0 && <p className="mt-2">No releases downloaded.</p>}
        <ul className="mt-3 space-y-3">{status.releases.map((r) => <li key={r.id} className="flex flex-wrap items-center justify-between gap-3 border-b border-rule pb-3"><span><span className="font-mono">{r.id}</span> · sequence {r.seq}{status.active_release_id === r.id ? " · Active" : ""}</span>{canPreview && status.configured && <Button variant="secondary" disabled={pending} onClick={() => inspect(r.id)}>Preview {r.id}</Button>}</li>)}</ul>
      </section>
      {preview && <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
        <h2 className="font-serif text-lg">{preview.rollback ? "Rollback preview" : "Activation preview"}: {preview.release_id}</h2>
        <p className="mt-2">{preview.public_packages} public package records; {preview.changed_libraries} library category sets change; {preview.local_preserved} local decisions retained; {preview.standards_to_review} standards require review.</p>
        <p className="mt-2 text-sm text-ink-faint">Changes below show up to 100 libraries. Activation checks this preview again. A later local correction requires a fresh preview.</p>
        <ul className="mt-3 space-y-2 text-sm">{preview.changes.map((c) => <li key={c.library_id}><span className="font-mono">{c.purl}</span>: {c.before.join(", ") || "Unclassified"} → {c.after.join(", ") || "Unclassified"}</li>)}</ul>
        {preview.rollback && <p className="mt-3 text-destructive">This explicitly restores an older retained release. Previously suspended standards remain suspended until an architect confirms them.</p>}
        {admin && <div className="mt-4 space-y-2"><label htmlFor="catalog-reason" className="block text-sm font-medium">Activation reason</label><textarea id="catalog-reason" className="w-full rounded border border-rule bg-bg p-2 text-ink" value={reason} onChange={(e) => setReason(e.target.value)} maxLength={2000} /><Button disabled={pending || !reason.trim()} onClick={activate}>{preview.rollback ? "Confirm rollback" : "Activate release"}</Button></div>}
      </section>}
    </>}
  </main>;
}
export default function PublicCatalog() { return <RequireAuth role={["admin", "architect", "viewer"]}><Content /></RequireAuth>; }
