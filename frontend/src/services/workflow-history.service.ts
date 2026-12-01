import api from "@/lib/api";
import { getApiBaseUrl } from "@/lib/api-base";
import { fetchAuthenticated, readFetchError } from "@/lib/fetch-auth";

export type HistoryPerson = {
  id: number;
  name: string;
  email: string;
  role?: string;
};

export type HistoryEntry = {
  key: string;
  at: string;
  type: string;
  category: "decision" | "flow" | "automatic" | "consultation";
  automatic: boolean;
  actor?: HistoryPerson;
  on_behalf_of?: HistoryPerson;
  instance_id: number;
  instance_status: string;
  workflow_id: number;
  workflow_name: string;
  document_id: number;
  document_title: string;
  round: number;
  step_name?: string;
  detail?: string;
  decision?: "APPROUVE" | "REJETE" | "RENVOYE" | string;
  comment?: string;
  document_version?: number;
  content_sha256?: string;
  attested?: boolean;
  consulted_kind?: string;
};

export type HistoryFilters = {
  document_id?: number;
  instance_id?: number;
  workflow_id?: number;
  status?: string;
  category?: string;
  decision?: string;
  q?: string;
  from?: string;
  to?: string;
};

function clean(f: HistoryFilters): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(f)) {
    if (v !== undefined && v !== "" && v !== 0) out[k] = String(v);
  }
  return out;
}

export async function getWorkflowHistory(
  filters: HistoryFilters,
  limit = 50,
  offset = 0,
): Promise<{ rows: HistoryEntry[]; total: number }> {
  const res = await api.get<{ data: HistoryEntry[]; total: number }>(
    "/api/workflows/history",
    { params: { ...clean(filters), limit, offset } },
  );
  return { rows: res.data.data ?? [], total: res.data.total ?? 0 };
}

export async function getDocumentWorkflowHistory(
  docId: number,
): Promise<HistoryEntry[]> {
  const res = await api.get<{ data: HistoryEntry[] }>(
    `/api/documents/${docId}/workflow-history`,
  );
  return res.data.data ?? [];
}

/** Télécharge l'historique filtré au format CSV (ouvrable dans Excel). */
export async function exportWorkflowHistory(filters: HistoryFilters): Promise<void> {
  const qs = new URLSearchParams(clean(filters)).toString();
  const base = api.defaults.baseURL || getApiBaseUrl();
  const res = await fetchAuthenticated(
    `${base}/api/workflows/history/export${qs ? `?${qs}` : ""}`,
  );
  if (!res.ok) throw new Error(await readFetchError(res));
  const blob = await res.blob();
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = "historique-workflows.csv";
  a.click();
  URL.revokeObjectURL(a.href);
}
