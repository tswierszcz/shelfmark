export type User = { id: string; email: string; role: "admin" | "architect" | "viewer" };

export async function deleteUser(user: User): Promise<void> {
  const res = await fetch(`/api/users/${encodeURIComponent(user.id)}`, {
    method: "DELETE",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email: user.email }),
  });
  if (!res.ok) throw new Error(await errorMessage(res, "Failed to delete user."));
}

export type AccessRequest = {
  id: string;
  email: string;
  status: "pending" | "approved" | "denied" | "revoked";
  role: User["role"] | "";
  revision: number;
  requested_at: string;
  reviewed_at: string | null;
  reviewed_by: string;
  self_linked?: boolean;
};

export async function listAccessRequests(): Promise<AccessRequest[]> {
  const res = await fetch("/api/access-requests");
  if (!res.ok) throw new Error(await errorMessage(res, "Failed to load access requests"));
  return (await res.json()) ?? [];
}

export async function reviewAccess(request: AccessRequest, action: "approved" | "denied" | "revoked", role: "viewer" | "architect" = "viewer"): Promise<void> {
  const res = await fetch(`/api/access-requests/${request.id}/review`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ action, role, expected_status: request.status, expected_revision: request.revision }),
  });
  if (!res.ok) throw new Error(await errorMessage(res, "Failed to review access request"));
}

async function errorMessage(res: Response, fallback: string): Promise<string> {
  try {
    const body = (await res.json()) as { error?: string };
    return body.error ?? fallback;
  } catch {
    return fallback;
  }
}

export async function listUsers(): Promise<User[]> {
  const res = await fetch("/api/users");

  if (!res.ok) {
    throw new Error(await errorMessage(res, "Failed to list users"));
  }

  return (await res.json()) as User[];
}

export async function createUser(
  email: string,
  password: string,
  role: User["role"],
): Promise<void> {
  const res = await fetch("/api/users", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, password, role }),
  });

  if (!res.ok) {
    throw new Error(await errorMessage(res, "Failed to create user"));
  }
}
