import { useEffect, useState } from "react";
import { listAccessRequests, reviewAccess, type AccessRequest } from "../lib/users";
import { Button } from "./button";

export function AccessRequests({ onReviewed }: { onReviewed?: () => Promise<void> }) {
  const [requests, setRequests] = useState<AccessRequest[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [roles, setRoles] = useState<Record<string, "viewer" | "architect">>({});

  async function refresh() {
    setLoading(true);
    try { setRequests((await listAccessRequests()) ?? []); setError(null); }
    catch (e) { setError(e instanceof Error ? e.message : "Failed to load access requests."); }
    finally { setLoading(false); }
  }
  useEffect(() => { void refresh(); }, []);

  async function review(request: AccessRequest, action: "approved" | "denied" | "revoked") {
    setBusy(request.id); setError(null);
    try { await reviewAccess(request, action, roles[request.id] ?? "viewer"); await refresh(); await onReviewed?.(); }
    catch (e) { setError(e instanceof Error ? e.message : "Failed to review access request."); }
    finally { setBusy(null); }
  }

  return <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h2 className="font-serif text-lg font-medium">Google access requests</h2>
      <Button variant="secondary" disabled={loading || busy !== null} onClick={() => void refresh()}>Refresh requests</Button>
    </div>
    <p className="mt-2 text-sm text-ink-dim">Approve each account and choose its role. Viewers can read the shared portfolio; architects can change it. Revoking access ends existing Google sessions.</p>
    {error && <p role="alert" className="mt-3 text-sm text-destructive">{error}</p>}
    {loading && <p className="mt-3 text-sm text-ink-faint">Loading access requests…</p>}
    {!loading && !error && requests.length === 0 && <p className="mt-3 text-sm text-ink-faint">No access requests yet.</p>}
    <div className="mt-3 space-y-3">
      {requests.map(request => <div key={request.id} className="flex flex-wrap items-center justify-between gap-3 border-t border-rule py-3">
        <div><p className="text-sm font-medium">{request.email}</p><p className="text-sm text-ink-faint">{request.status}{request.role ? ` · ${request.role}` : ""}</p></div>
        <div className="flex flex-wrap items-center gap-2">
          {request.self_linked ? <p className="text-sm text-ink-faint">Managed by the account owner under Your Google login.</p> : request.status === "approved" ? <Button variant="destructive" disabled={busy !== null || loading} onClick={() => void review(request, "revoked")}>Revoke access</Button> : <>
            <label className="sr-only" htmlFor={`role-${request.id}`}>Role for {request.email}</label>
            <select id={`role-${request.id}`} value={roles[request.id] ?? "viewer"} disabled={busy !== null || loading} onChange={event => setRoles({ ...roles, [request.id]: event.target.value as "viewer" | "architect" })} className="rounded border border-rule bg-bg-soft px-3 py-2 text-sm text-ink">
              <option value="viewer">viewer — read only</option><option value="architect">architect — can make changes</option>
            </select>
            <Button disabled={busy !== null || loading} onClick={() => void review(request, "approved")}>Approve access</Button>
            {request.status === "pending" && <Button variant="secondary" disabled={busy !== null || loading} onClick={() => void review(request, "denied")}>Deny access</Button>}
          </>}
        </div>
      </div>)}
    </div>
  </section>;
}
