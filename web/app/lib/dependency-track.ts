export type ManagedProject = {
  classification?: { pending: number; processing: number; categorized: number; needs_manual: number; failed: number };
  id: string;
  project_id: string;
  uuid: string;
  name: string;
  version: string;
  enabled: boolean;
  next_sync_at?: string | null;
  last_success_at: string | null;
  status: string;
  error_code: string | null;
  imported_count: number;
  skipped_count: number;
  unknown_count: number;
  empty_digest?: string;
  url?: string;
};
export type DTStatus = { configured: boolean; automatic_classification?: boolean; sync_interval_seconds?: number; instance_id?: string; last_error?: string | null; projects: ManagedProject[] };
export type DTProject = { uuid: string; name: string; version: string };
export type DTPage = { projects: DTProject[]; total: number; page: number; page_size: number };

async function request<T>(path: string, method = "GET", body?: unknown): Promise<T> {
  const response = await fetch(`/api/integrations/dependency-track${path}`, {
    method,
    ...(body === undefined ? {} : { headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }),
  });
  if (!response.ok) {
    const result = await response.json().catch(() => ({})) as { error?: string };
    throw new Error(dtErrorMessage(result.error));
  }
  return response.status === 204 ? undefined as T : await response.json() as T;
}
export const getDTStatus = () => request<DTStatus>("");
export const checkDT = () => request<{ connected: boolean }>("/check", "POST", {});
export const listDTProjects = (page: number) => request<DTPage>(`/projects?page=${page}`);
export const selectDTProject = (uuid: string) => request<{ project_id: string }>("/projects", "POST", { uuid });
export const syncDTProject = (uuid: string, digest?: string) => request<{ run_id: string }>(`/projects/${encodeURIComponent(uuid)}/sync`, "POST", digest ? { accept_empty_digest: digest } : {});
export const enableDTProject = (uuid: string, enabled: boolean) => request<void>(`/projects/${encodeURIComponent(uuid)}`, "PATCH", { enabled });


export function dtErrorMessage(code?: string | null): string {
  const messages: Record<string, string> = {
    unauthorized: "Dependency-Track rejected the integration key",
    forbidden: "The integration key does not permit this project to be read",
    not_found: "The source project could not be found",
    rate_limited: "Dependency-Track is limiting requests; try again later",
    unavailable: "Dependency-Track is unavailable; try again later",
    upstream_error: "Dependency-Track could not return a valid response",
    invalid_response: "Dependency-Track returned an incomplete or invalid response",
    response_too_large: "The response exceeds the configured import size limit",
    invalid_inventory: "The export is not a supported CycloneDX inventory",
    no_supported_components: "The export contains no supported Maven libraries",
    empty_confirmation_required: "The source inventory is empty and needs your confirmation",
    empty_confirmation_changed: "The empty inventory confirmation is no longer current; synchronize again",
    import_failed: "The inventory could not be saved; try again",
    disabled: "Synchronization was stopped",
    recovery_exhausted: "Automatic recovery stopped after three interrupted attempts; synchronize manually to retry",
    lease_expired: "The previous attempt was interrupted and has been queued again",
    sync_disabled: "Enable synchronization before starting this project",
    project_not_selected: "Select this project before synchronizing it",
    integration_not_configured: "The operator has not configured Dependency-Track",
  };
  return code && messages[code] ? messages[code] : "The integration operation could not be completed";
}
