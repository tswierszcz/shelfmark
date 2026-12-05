import { useEffect, useRef, useState, type FormEvent } from "react";
import { getFindings, reviewFinding, REVIEW_LABELS, type Finding, type FindingContext, type ReviewStatus } from "../lib/finding-reviews";
import { Button } from "./button";
import { Badge } from "./badge";

function ContextEvidence({ context }: { context: FindingContext }) {
  return <div className="space-y-2 text-sm">
    <ul className="space-y-1">{(context.members ?? []).map((member) => <li key={member.purl}>
      <span className="break-all font-mono">{member.purl}</span>
      <span className="block text-xs text-ink-faint">
        {member.is_direct === null ? "Role unknown" : member.is_direct ? "Direct" : "Transitive"} · {member.role_source} · Scope: {member.scope}
        {(member.scope === "optional" || member.scope === "excluded" || member.scope === "unknown") && " · Check deployment usage"}
        {member.classification_origin && ` · ${member.classification_origin} classification`}
        {member.catalog_release_id && ` · Catalog ${member.catalog_release_id}`}
      </span>
    </li>)}</ul>
    {(context.standards ?? []).length > 0 && <div><p className="font-medium">Strategic packages</p>
      <ul>{context.standards.map((standard) => <li key={standard.purl}><span className="break-all font-mono">{standard.purl}</span> — {standard.justification}</li>)}</ul>
    </div>}
  </div>;
}

function FindingCard({ projectId, finding, canReview, refresh }: { projectId: string; finding: Finding; canReview: boolean; refresh: () => void }) {
  const latest = finding.history?.[0];
  const [status, setStatus] = useState<ReviewStatus>(latest?.status ?? "investigating");
  const [reason, setReason] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
  async function save(event: FormEvent) {
    event.preventDefault(); setSaving(true); setError(null);
    try {
      await reviewFinding(projectId, finding, status, reason.trim());
      if (mounted.current) refresh();
    } catch (err) {
      if (mounted.current) setError(err instanceof Error ? err.message : "Failed to save review.");
    } finally { if (mounted.current) setSaving(false); }
  }
  const labelId = `finding-${finding.category_id}-${finding.ecosystem}`;
  return <article aria-labelledby={labelId} className="rounded-lg border border-rule p-4">
    <div className="flex flex-wrap items-center gap-2">
      <h3 id={labelId} className="font-semibold">{finding.context.category_name} · {finding.ecosystem}</h3>
      {!finding.current ? <Badge tone="neutral">No longer detected</Badge> : finding.needs_review ? <Badge tone="destructive">Needs review again</Badge> : <Badge tone="neutral">{latest ? "Reviewed" : "Not reviewed"}</Badge>}
    </div>
    {finding.current && <p className="my-2 text-sm text-ink-dim">{finding.kind === "strategic_alternative" ? "A direct package differs from the strategic package for this capability." : "Different direct packages share this capability."} Check their actual responsibilities and deployment usage.</p>}
    {finding.needs_review && <p className="my-2 text-sm text-destructive">The inventory, classification or standard changed. The previous decision needs a new review.</p>}
    <ContextEvidence context={finding.context} />
    {latest && <div className="mt-3 text-sm">
      <p className="font-medium">{REVIEW_LABELS[latest.status]}</p>
      <p className="whitespace-pre-wrap break-words">{latest.reason}</p>
      <p className="text-xs text-ink-faint">{latest.actor_email} · {new Date(latest.created_at).toLocaleString()} · Revision {latest.revision}</p>
    </div>}
    {canReview && finding.current && <form onSubmit={save} className="mt-4 space-y-3">
      <div className="text-sm"><label htmlFor={`${labelId}-decision`} className="block">Decision</label>
        <select id={`${labelId}-decision`} value={status} onChange={(event) => setStatus(event.target.value as ReviewStatus)} disabled={saving} className="mt-1 block rounded border border-rule bg-bg-soft p-2 text-ink">
          {Object.entries(REVIEW_LABELS).map(([value, text]) => <option key={value} value={value}>{text}</option>)}
        </select>
      </div>
      <div className="text-sm"><label htmlFor={`${labelId}-reason`} className="block">Reason</label>
        <textarea id={`${labelId}-reason`} value={reason} onChange={(event) => setReason(event.target.value)} required maxLength={4000} disabled={saving} rows={3}
          className="mt-1 block w-full rounded border border-rule bg-bg-soft p-2 text-ink" placeholder="Explain the usage, tradeoff and evidence behind this decision." />
      </div>
      <Button type="submit" disabled={saving || !reason.trim()}>{saving ? "Saving…" : finding.needs_review ? "Save new review" : "Save review"}</Button>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </form>}
    {(finding.history ?? []).length > 0 && <details className="mt-3 text-sm">
      <summary className="cursor-pointer text-accent">Review history ({finding.history.length})</summary>
      <ol className="mt-2 space-y-3">{finding.history.map((review) => <li key={review.revision} className="border-t border-rule pt-2">
        <p className="font-medium">Revision {review.revision} · {REVIEW_LABELS[review.status]}</p>
        <p className="whitespace-pre-wrap break-words">{review.reason}</p>
        <p className="text-xs text-ink-faint">{review.actor_email} · {new Date(review.created_at).toLocaleString()}</p>
        <details className="mt-1"><summary className="cursor-pointer">Context at review</summary><ContextEvidence context={review.context} /></details>
      </li>)}</ol>
    </details>}
  </article>;
}

export function FindingReviews({ projectId, canReview, refreshVersion = 0 }: { projectId: string; canReview: boolean; refreshVersion?: number }) {
  const [findings, setFindings] = useState<Finding[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const request = useRef(0);
  const mounted = useRef(true);
  async function refresh() {
    const token = ++request.current;
    setLoading(true); setError(null);
    try {
      const result = await getFindings(projectId);
      if (mounted.current && token === request.current) setFindings(result ?? []);
    } catch (err) {
      if (mounted.current && token === request.current) { setFindings([]); setError(err instanceof Error ? err.message : "Failed to load findings."); }
    } finally { if (mounted.current && token === request.current) setLoading(false); }
  }
  useEffect(() => {
    mounted.current = true; refresh();
    return () => { mounted.current = false; request.current++; };
    // The parent keys this component by project, discarding drafts and in-flight requests.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId, refreshVersion]);
  const current = findings.filter((finding) => finding.current);
  const archived = findings.filter((finding) => !finding.current);
  const reviewed = current.filter((finding) => !finding.needs_review && (finding.history ?? []).length > 0).length;
  function cards(rows: Finding[]) { return rows.map((finding) => <FindingCard key={`${finding.category_id}:${finding.ecosystem}:${finding.fingerprint}:${finding.history?.[0]?.revision ?? 0}`} projectId={projectId} finding={finding} canReview={canReview && !loading} refresh={refresh} />); }
  return <section className="mt-6 space-y-3 rounded-lg border border-rule bg-bg-soft p-4" aria-label="Finding reviews">
    <div className="flex flex-wrap items-center justify-between gap-2"><h2 className="font-serif text-lg font-semibold">Finding reviews</h2><Button type="button" variant="secondary" onClick={refresh} disabled={loading}>Refresh findings</Button></div>
    <p className="text-sm text-ink-faint">Review functional overlap before deciding to migrate. A migration candidate is a proposal for investigation; saving a decision does not change library classifications or standards.</p>
    {loading && <p className="text-sm text-ink-faint" role="status">Loading findings…</p>}
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {!loading && !error && <>
      <p className="text-sm">{current.length} current findings · {reviewed} reviewed · {current.filter((finding) => finding.needs_review).length} need review again</p>
      {current.length === 0 && <p className="text-sm text-ink-faint">No current functional overlap findings.</p>}
      {cards(current)}
      {archived.length > 0 && <div className="space-y-3"><h3 className="font-semibold">Previous findings</h3><p className="text-sm text-ink-faint">These findings are no longer detected. Their history does not prove a migration was completed.</p>{cards(archived)}</div>}
    </>}
  </section>;
}
