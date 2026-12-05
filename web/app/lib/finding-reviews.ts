export const REVIEW_LABELS = {
  investigating: "To investigate",
  both_needed: "Both libraries needed",
  migration_candidate: "Migration candidate",
  migration_rejected: "Migration rejected",
} as const;
export type ReviewStatus = keyof typeof REVIEW_LABELS;
export type FindingContext = {
  category_name: string;
  members: { purl: string; package_id: string; is_direct: boolean | null; role_source: string; scope: string; scope_evidence: string; classification_revision: string; classification_origin: string; catalog_release_id: string }[];
  standards: { purl: string; package_id: string; justification: string }[];
};
export type FindingReview = {
  revision: number; fingerprint: string; context: FindingContext;
  status: ReviewStatus; reason: string; actor_id: string; actor_email: string; created_at: string;
};
export type Finding = {
  category_id: string; ecosystem: string; context: FindingContext; kind: string;
  current: boolean; fingerprint: string; needs_review: boolean; history: FindingReview[];
};
async function responseError(response: Response, fallback: string): Promise<never> {
  const body = await response.json().catch(() => ({}));
  throw new Error(body.error ?? fallback);
}
export async function getFindings(projectId: string): Promise<Finding[]> {
  const response = await fetch(`/api/projects/${encodeURIComponent(projectId)}/findings`);
  if (!response.ok) return responseError(response, "Failed to load findings.");
  return (await response.json()) ?? [];
}
export async function reviewFinding(projectId: string, finding: Finding, status: ReviewStatus, reason: string): Promise<void> {
  const response = await fetch(`/api/projects/${encodeURIComponent(projectId)}/finding-reviews`, {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ category_id: finding.category_id, ecosystem: finding.ecosystem, fingerprint: finding.fingerprint,
      expected_revision: finding.history?.[0]?.revision ?? 0, status, reason }),
  });
  if (!response.ok) return responseError(response, "Failed to save review.");
}
