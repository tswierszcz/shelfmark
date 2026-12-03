import { useEffect, useState, type FormEvent } from "react";
import { useSearchParams } from "react-router";
import { useGoogleLoginEnabled } from "../lib/auth";
import { Button } from "./button";

type Connection = { enabled: boolean; email: string; can_manage: boolean };

export function GoogleAccountLink() {
  const enabled = useGoogleLoginEnabled();
  const [params, setParams] = useSearchParams();
  const [connection, setConnection] = useState<Connection | null>(null);
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [detached, setDetached] = useState(false);

  async function refresh() {
    const res = await fetch("/api/auth/google/link");
    if (!res.ok) throw new Error("Could not load Google connection. Refresh the page to try again.");
    setConnection(await res.json());
  }

  useEffect(() => {
    if (enabled) void refresh().catch(e => setError(e.message));
  }, [enabled]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true); setError(null); setDetached(false);
    const action = connection?.email ? "unlink" : "link";
    try {
      const res = await fetch(`/api/auth/google/${action}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ password }),
      });
      setPassword("");
      if (!res.ok) {
        const body = await res.json();
        throw new Error(body.error ?? "Could not change Google connection.");
      }
      if (action === "link") {
        const body = await res.json();
        window.location.assign(body.url);
      } else {
        const next = new URLSearchParams(params);
        next.delete("google_link");
        setParams(next, { replace: true });
        setDetached(true);
        await refresh();
      }
    } catch (e) {
      setPassword("");
      setError(e instanceof Error ? e.message : "Could not change Google connection.");
    } finally { setBusy(false); }
  }

  if (!enabled) return null;
  return <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
    <h2 className="font-serif text-lg font-medium">Your Google login</h2>
    <p className="mt-2 text-sm text-ink-dim">Connect Google to this administrator account. Your current email, role and password login stay available.</p>
    {params.get("google_link") === "linked" && <p role="status" className="mt-2 text-sm">Google connected. You can now sign in with Google.</p>}
    {params.get("google_link") === "error" && <p role="alert" className="mt-2 text-sm text-destructive">Google could not be connected. Keep this administrator session open, check that the Google account is not assigned to another user, and try again.</p>}
    {detached && <p role="status" className="mt-2 text-sm">Google disconnected. Its existing sessions no longer have access.</p>}
    {error && <p role="alert" className="mt-2 text-sm text-destructive">{error}</p>}
    {!connection && !error && <p className="mt-2 text-sm text-ink-faint">Loading Google connection…</p>}
    {connection && <>
      <p className="mt-3 text-sm">{connection.email ? `Connected Google account: ${connection.email}` : "No Google account connected."}</p>
      {connection.can_manage ? <form onSubmit={submit} className="mt-3 flex flex-wrap items-end gap-3">
        <div className="space-y-1">
          <label htmlFor="google-link-password" className="block text-sm font-medium">Confirm your administrator password</label>
          <input id="google-link-password" type="password" autoComplete="current-password" required value={password} onChange={event => setPassword(event.target.value)} disabled={busy} className="rounded border border-rule bg-bg-soft px-3 py-2 text-ink" />
        </div>
        <Button type="submit" variant={connection.email ? "destructive" : "primary"} disabled={busy}>{busy ? "Please wait…" : connection.email ? "Disconnect Google" : "Connect Google"}</Button>
      </form> : <p className="mt-3 text-sm text-ink-faint">Sign out and sign in with your administrator password to manage this connection.</p>}
    </>}
  </section>;
}
