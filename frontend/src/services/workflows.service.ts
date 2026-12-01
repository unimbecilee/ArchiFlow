import api from "@/lib/api";
import type {
  DelegateCandidate,
  ValidationContext,
  WorkflowDefinition,
  WorkflowDelegation,
  WorkflowInstance,
  WorkflowInstanceDetail,
  WorkflowRoute,
} from "@/types/workflows";

export async function listWorkflows(): Promise<WorkflowDefinition[]> {
  const res = await api.get<{ success: boolean; data: WorkflowDefinition[] }>(
    "/api/workflows",
  );
  return res.data.data ?? [];
}

export async function startValidation(
  documentId: number,
  commentaire?: string,
): Promise<WorkflowInstance> {
  const res = await api.post<{ success: boolean; data: WorkflowInstance }>(
    "/api/workflows/validation/start",
    { document_id: documentId, commentaire },
  );
  return res.data.data;
}

/** Lance un circuit précis sur un document. */
export async function startWorkflow(
  workflowId: number,
  documentId: number,
  commentaire?: string,
): Promise<WorkflowInstance> {
  const res = await api.post<{ success: boolean; data: WorkflowInstance }>(
    `/api/workflows/${workflowId}/start`,
    { document_id: documentId, commentaire },
  );
  return res.data.data;
}

export async function restartValidation(
  documentId: number,
  commentaire?: string,
): Promise<WorkflowInstance> {
  const res = await api.post<{ success: boolean; data: WorkflowInstance }>(
    "/api/workflows/validation/restart",
    { document_id: documentId, commentaire },
  );
  return res.data.data;
}

export async function getValidationContext(
  documentId: number,
): Promise<ValidationContext> {
  const res = await api.get<{ success: boolean; data: ValidationContext }>(
    `/api/documents/${documentId}/validation-context`,
  );
  return res.data.data;
}

export async function getPendingApprovals(): Promise<WorkflowInstance[]> {
  const res = await api.get<{ success: boolean; data: WorkflowInstance[] }>(
    "/api/workflows/instances/pending",
  );
  return res.data.data ?? [];
}

export async function getInProgress(): Promise<WorkflowInstance[]> {
  const res = await api.get<{ success: boolean; data: WorkflowInstance[] }>(
    "/api/workflows/instances/in-progress",
  );
  return res.data.data ?? [];
}

export async function getCompleted(options?: {
  status?: string;
  all?: boolean;
}): Promise<WorkflowInstance[]> {
  const params = new URLSearchParams();
  if (options?.status) params.set("status", options.status);
  if (options?.all) params.set("all", "true");
  const qs = params.toString();
  const res = await api.get<{ success: boolean; data: WorkflowInstance[] }>(
    `/api/workflows/instances/completed${qs ? `?${qs}` : ""}`,
  );
  return res.data.data ?? [];
}

export async function getMyDecisions(): Promise<WorkflowInstance[]> {
  const res = await api.get<{ success: boolean; data: WorkflowInstance[] }>(
    "/api/workflows/instances/my-decisions",
  );
  return res.data.data ?? [];
}

export async function getWorkflowInstance(
  id: number,
): Promise<WorkflowInstanceDetail> {
  const res = await api.get<{ success: boolean; data: WorkflowInstanceDetail }>(
    `/api/workflows/instances/${id}`,
  );
  return res.data.data;
}

export type DecisionPayload = {
  commentaire?: string;
  /** Attestation de lecture : obligatoire, contrôlée par le serveur. */
  attestation: boolean;
};

async function decide(
  id: number,
  action: "approve" | "reject" | "return",
  payload: DecisionPayload,
): Promise<void> {
  await api.post(`/api/workflows/instances/${id}/${action}`, payload);
}

export const approveInstance = (id: number, p: DecisionPayload) =>
  decide(id, "approve", p);
export const rejectInstance = (id: number, p: DecisionPayload) =>
  decide(id, "reject", p);
export const returnInstance = (id: number, p: DecisionPayload) =>
  decide(id, "return", p);

export async function resubmitInstance(
  id: number,
  commentaire?: string,
): Promise<void> {
  await api.post(`/api/workflows/instances/${id}/resubmit`, { commentaire });
}

export async function getWorkflowRoute(
  documentId: number,
): Promise<WorkflowRoute> {
  const res = await api.get<{ success: boolean; data: WorkflowRoute }>(
    `/api/workflows/route?document_id=${documentId}`,
  );
  return res.data.data;
}

export async function listDelegations(): Promise<WorkflowDelegation[]> {
  const res = await api.get<{ success: boolean; data: WorkflowDelegation[] }>(
    "/api/workflows/delegations",
  );
  return res.data.data ?? [];
}

export async function listDelegateCandidates(): Promise<DelegateCandidate[]> {
  const res = await api.get<{ success: boolean; data: DelegateCandidate[] }>(
    "/api/workflows/delegates",
  );
  return res.data.data ?? [];
}

export async function createDelegation(payload: {
  delegate_id: number;
  start_at?: string;
  end_at: string;
  reason?: string;
}): Promise<WorkflowDelegation> {
  const res = await api.post<{ success: boolean; data: WorkflowDelegation }>(
    "/api/workflows/delegations",
    payload,
  );
  return res.data.data;
}

export async function revokeDelegation(id: number): Promise<void> {
  await api.delete(`/api/workflows/delegations/${id}`);
}

export async function cancelInstance(id: number): Promise<void> {
  await api.post(`/api/workflows/instances/${id}/cancel`);
}
