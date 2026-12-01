import api from "@/lib/api";

export type AutomationRule = {
  id: number;
  name: string;
  enabled: boolean;
  priority: number;
  folder_id?: number | null;
  include_subfolders: boolean;
  classification?: string;
  file_extensions?: string;
  name_contains?: string;
  mime_prefix?: string;
  set_classification?: string;
  add_tags?: string;
  start_workflow_id?: number | null;
  workflow_comment?: string;
};

export type AutomationRun = {
  id: number;
  document_id: number;
  status: "ok" | "error" | "skipped" | "pending";
  detail: string;
  created_at: string;
};

export type AutomationRuleInput = Omit<AutomationRule, "id">;

const base = "/api/admin/automation-rules";

export async function listAutomationRules(): Promise<AutomationRule[]> {
  const res = await api.get<{ data: AutomationRule[] }>(base);
  return res.data.data ?? [];
}

export async function saveAutomationRule(
  id: number | null,
  body: AutomationRuleInput,
): Promise<void> {
  if (id == null) await api.post(base, body);
  else await api.put(`${base}/${id}`, body);
}

export async function deleteAutomationRule(id: number): Promise<void> {
  await api.delete(`${base}/${id}`);
}

export async function listAutomationRuns(id: number): Promise<AutomationRun[]> {
  const res = await api.get<{ data: AutomationRun[] }>(`${base}/${id}/runs`);
  return res.data.data ?? [];
}
