import { useEffect, useState, type FormEvent } from "react";

import { createUser, deleteUser, listUsers, type User } from "../lib/users";
import { useAuth } from "../lib/auth";
import { RequireAuth } from "../lib/require-auth";
import { Button } from "../components/button";
import { AppShell } from "../components/app-shell";
import { AccessRequests } from "../components/access-requests";
import { GoogleAccountLink } from "../components/google-account-link";

function UsersContent() {
  const { me } = useAuth();
  const [deleteTarget, setDeleteTarget] = useState<User | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const [requestsRevision, setRequestsRevision] = useState(0);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState<User["role"]>("viewer");
  const [creating, setCreating] = useState(false);
  const [createError, setCreateError] = useState<string | null>(null);

  const [users, setUsers] = useState<User[]>([]);
  const [usersError, setUsersError] = useState<string | null>(null);
  // True from the first render so the empty row never flashes before data.
  const [usersLoading, setUsersLoading] = useState(true);

  async function refreshUsers() {
    setUsersLoading(true);
    try {
      setUsersError(null);
      const result = await listUsers();
      setUsers(result ?? []);
    } catch {
      setUsers([]);
      setUsersError("Failed to load users.");
    } finally {
      setUsersLoading(false);
    }
  }

  useEffect(() => {
    refreshUsers();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function handleCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();

    setCreateError(null);
    setCreating(true);
    try {
      await createUser(email, password, role);
      setEmail("");
      setPassword("");
      setRole("viewer");
      await refreshUsers();
    } catch (err) {
      setCreateError(err instanceof Error ? err.message : "Failed to create user.");
    } finally {
      setCreating(false);
    }
  }

  async function handleDelete() {
    if (!deleteTarget) return;
    setDeleting(true);
    setDeleteError(null);
    try {
      await deleteUser(deleteTarget);
      setDeleteTarget(null);
      setRequestsRevision(value => value + 1);
      await refreshUsers();
    } catch (err) {
      setDeleteError(err instanceof Error ? err.message : "Failed to delete user.");
    } finally { setDeleting(false); }
  }

  return (
    <AppShell>

      <h1 className="font-serif text-xl font-semibold">Users</h1>

      <GoogleAccountLink />

      <AccessRequests key={requestsRevision} onReviewed={refreshUsers} />

      <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
        <h2 className="font-serif text-lg font-medium">Add user</h2>
        <form onSubmit={handleCreate} className="mt-3 flex flex-wrap items-end gap-3">
          <div className="min-w-0 max-w-full space-y-1">
            <label htmlFor="email" className="block text-sm font-medium">
              Email
            </label>
            <input
              id="email"
              type="email"
              required
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              className="rounded border border-rule bg-bg-soft px-3 py-2 text-ink"
            />
          </div>

          <div className="min-w-0 max-w-full space-y-1">
            <label htmlFor="password" className="block text-sm font-medium">
              Password
            </label>
            <input
              id="password"
              type="password"
              required
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              className="rounded border border-rule bg-bg-soft px-3 py-2 text-ink"
            />
          </div>

          <div className="min-w-0 max-w-full space-y-1">
            <label htmlFor="role" className="block text-sm font-medium">
              Role
            </label>
            <select
              id="role"
              value={role}
              onChange={(event) => setRole(event.target.value as User["role"])}
              className="rounded border border-rule bg-bg-soft px-3 py-2 text-ink"
            >
              <option value="admin">admin</option>
              <option value="architect">architect</option>
              <option value="viewer">viewer</option>
            </select>
          </div>

          <Button type="submit" disabled={creating}>
            {creating ? "Adding…" : "Add user"}
          </Button>
        </form>

        {createError && <p className="mt-2 text-sm text-destructive">{createError}</p>}
      </section>

      <section className="mt-6 rounded-lg border border-rule bg-bg-soft p-4">
        <h2 className="font-serif text-lg font-medium">Existing users</h2>

        {usersError && <p className="mt-2 text-sm text-destructive">{usersError}</p>}

        {deleteTarget && <div className="mt-3 rounded border border-rule p-3">
          <p className="text-sm">Delete <strong>{deleteTarget.email}</strong>? This removes their account and Google connection and ends their sessions. Shared projects and libraries stay available.</p>
          <div className="mt-3 flex flex-wrap gap-2">
            <Button variant="destructive" disabled={deleting} onClick={() => void handleDelete()}>{deleting ? "Deleting…" : `Confirm delete ${deleteTarget.email}`}</Button>
            <Button variant="secondary" disabled={deleting} onClick={() => { setDeleteTarget(null); setDeleteError(null); }}>Cancel</Button>
          </div>
          {deleteError && <p role="alert" className="mt-2 text-sm text-destructive">{deleteError}</p>}
        </div>}

        <div className="mt-4 overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead>
              <tr className="border-b border-rule">
                <th className="py-2 pr-4">Email</th>
                <th className="py-2 pr-4">Role</th>
                <th className="py-2 pr-4">Actions</th>
              </tr>
            </thead>
            <tbody>
              {users.map((user) => (
                <tr key={user.email} className="border-b border-rule">
                  <td className="py-2 pr-4">{user.email}</td>
                  <td className="py-2 pr-4">{user.role}</td>
                  <td className="py-2 pr-4">{user.email === me?.email ? <span className="text-ink-faint">You</span> : <Button variant="destructive" disabled={deleting || usersLoading || !user.id} aria-label={`Delete user ${user.email}`} onClick={() => { setDeleteTarget(user); setDeleteError(null); }}>Delete user</Button>}</td>
                </tr>
              ))}
              {usersLoading && users.length === 0 && (
                <tr>
                  <td colSpan={3} className="py-4 text-center text-ink-faint">
                    Loading…
                  </td>
                </tr>
              )}
              {!usersLoading && !usersError && users.length === 0 && (
                <tr>
                  <td colSpan={3} className="py-4 text-center text-ink-faint">
                    No users yet.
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

export default function Users() {
  return (
    <RequireAuth role="admin">
      <UsersContent />
    </RequireAuth>
  );
}
