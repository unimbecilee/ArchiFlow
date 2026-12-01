import api from "@/lib/api";
import { getApiBaseUrl } from "@/lib/api-base";
import { getAccessToken } from "@/lib/session-tokens";

export type EditSessionStatus = {
  active: boolean;
  me_editing: boolean;
  editors: { user_id: number; name: string; since: string }[];
};

export async function getEditSession(docId: number): Promise<EditSessionStatus> {
  const res = await api.get<{ data: EditSessionStatus }>(
    `/api/documents/${docId}/edit-session`,
  );
  return res.data.data;
}

export async function editHeartbeat(docId: number): Promise<void> {
  await api.post(`/api/documents/${docId}/edit-session/heartbeat`);
}

export async function leaveEditSession(docId: number): Promise<void> {
  await api.post(`/api/documents/${docId}/edit-session/leave`);
}

/** Sortie à la fermeture de l'onglet : fetch keepalive survit au déchargement de la page. */
export function leaveEditSessionOnUnload(docId: number): void {
  try {
    const token = getAccessToken();
    void fetch(`${getApiBaseUrl()}/api/documents/${docId}/edit-session/leave`, {
      method: "POST",
      keepalive: true,
      credentials: "include",
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
  } catch {
    /* la présence expirera d'elle-même après 90 s */
  }
}
