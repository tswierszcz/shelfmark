export type PublicRelease = { id: string; seq: number; staged_at: string };
export type CatalogStatus = { configured: boolean; active_release_id?: string | null; highest_seen_seq?: number; last_checked_at?: string | null; last_error?: string | null; releases: PublicRelease[] };
export type CatalogPreview = { release_id: string; active_release_id: string | null; rollback: boolean; digest: string; public_packages: number; changed_libraries: number; local_preserved: number; standards_to_review: number; changes: { library_id: string; purl: string; before: string[]; after: string[] }[] };
export function catalogError(code?: string): string {
  const messages: Record<string, string> = {
    catalog_unavailable: "The public catalog is unavailable. Local reports remain available.",
    catalog_access_denied: "The public catalog rejected the installation credential.",
    catalog_invalid_snapshot: "The snapshot failed signature, schema or integrity verification.",
    catalog_preview_changed: "Local decisions or the active release changed. Preview again before activating.",
    catalog_rollback_refused: "A backward release requires an explicit rollback; a backward latest pointer is refused.",
    catalog_source_conflict: "The configured catalog source or release identity conflicts with the retained cache.",
    catalog_not_configured: "The operator has not configured public catalog synchronization.",
    catalog_release_not_found: "The retained release could not be found.",
    catalog_reason_required: "Enter a reason for this activation.",
    catalog_taxonomy_conflict: "A public category label conflicts with an existing local category. The active release is unchanged.",
    catalog_busy: "A catalog download is already running. Refresh shortly.",
  };
  return code && messages[code] ? messages[code] : "The catalog operation could not be completed.";
}
async function request<T>(path: string, method = "GET", body?: unknown): Promise<T> {
  const response = await fetch(`/api/public-catalog${path}`, { method, ...(body === undefined ? {} : { headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }) });
  if (!response.ok) { const result = await response.json().catch(() => ({})) as { error?: string }; throw new Error(catalogError(result.error)); }
  return response.status === 204 ? undefined as T : await response.json() as T;
}
export const getCatalogStatus = () => request<CatalogStatus>("");
export const fetchCatalog = () => request<void>("/fetch", "POST", {});
export const previewCatalog = (id: string) => request<CatalogPreview>(`/releases/${encodeURIComponent(id)}/preview`);
export const activateCatalog = (preview: CatalogPreview, reason: string) => request<void>("/activate", "POST", { release_id: preview.release_id, expected_active_release_id: preview.active_release_id ?? "", preview_digest: preview.digest, rollback: preview.rollback, reason });
