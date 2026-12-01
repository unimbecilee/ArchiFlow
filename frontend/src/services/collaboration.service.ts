import api from "@/lib/api";
import type {
  DocumentComment,
  DocumentVersion,
  Notification,
  SharedDocument,
  Tag,
} from "@/types/collaboration";
import type { Document } from "@/types/documents";
import { RESUMABLE_UPLOAD_THRESHOLD_BYTES } from "@/lib/upload-limits";
import { putFileResumable } from "@/services/resumable-upload.service";

export async function getSharedWithMe(): Promise<SharedDocument[]> {
  const res = await api.get<{ success: boolean; documents: SharedDocument[] }>(
    "/api/documents/shared-with-me",
  );
  return res.data.documents ?? [];
}

export async function shareDocument(
  docId: number,
  payload: {
    email: string;
    message?: string;
    permissions?: string[];
    edit_invite?: boolean;
  },
): Promise<void> {
  await api.post(`/api/documents/${docId}/share`, payload);
}

export async function getDocument(id: number): Promise<Document> {
  const res = await api.get<{ success: boolean; data: Document }>(
    `/api/documents/${id}`,
  );
  return res.data.data;
}

export type Discussion = {
  comments: DocumentComment[];
  /** L'utilisateur peut écrire dans la discussion. */
  canComment: boolean;
  /** Nombre d'autres personnes avec qui le document est partagé. */
  sharedWith: number;
};

export async function getDiscussion(docId: number): Promise<Discussion> {
  const res = await api.get<{
    success: boolean;
    comments: DocumentComment[];
    can_comment?: boolean;
    shared_with?: number;
  }>(`/api/documents/${docId}/comments`);
  return {
    comments: res.data.comments ?? [],
    canComment: res.data.can_comment !== false,
    sharedWith: res.data.shared_with ?? 0,
  };
}

export async function listComments(docId: number): Promise<DocumentComment[]> {
  return (await getDiscussion(docId)).comments;
}

export async function addComment(
  docId: number,
  content: string,
  parentId?: number,
): Promise<DocumentComment> {
  const res = await api.post<{ success: boolean; comment: DocumentComment }>(
    `/api/documents/${docId}/comments`,
    { content, parent_id: parentId },
  );
  return res.data.comment;
}

export async function deleteComment(
  docId: number,
  commentId: number,
): Promise<void> {
  await api.delete(`/api/documents/${docId}/comments/${commentId}`);
}

export async function listVersions(docId: number): Promise<DocumentVersion[]> {
  const res = await api.get<{ success: boolean; versions: DocumentVersion[] }>(
    `/api/documents/${docId}/versions`,
  );
  return res.data.versions ?? [];
}

export function versionDownloadUrl(docId: number, versionId: number): string {
  return `/api/documents/${docId}/versions/${versionId}/download`;
}

export function versionPreviewUrl(docId: number, versionId: number): string {
  return `/api/documents/${docId}/versions/${versionId}/preview`;
}

export type DocumentEditableContent = {
  editable: boolean;
  content?: string;
  mime_type?: string;
  file_name?: string;
  reason?: string;
};

export async function getDocumentEditableContent(
  docId: number,
): Promise<DocumentEditableContent> {
  const res = await api.get<{
    success: boolean;
    data: DocumentEditableContent;
  }>(`/api/documents/${docId}/content`);
  return res.data.data;
}

export async function saveDocumentEdit(
  docId: number,
  content: string,
  commentaire?: string,
): Promise<DocumentVersion> {
  const res = await api.post<{ success: boolean; version: DocumentVersion }>(
    `/api/documents/${docId}/versions/edit`,
    { content, commentaire },
  );
  return res.data.version;
}

export async function uploadVersion(
  docId: number,
  file: File,
  comment?: string,
): Promise<void> {
  if (file.size > RESUMABLE_UPLOAD_THRESHOLD_BYTES) {
    // Envoi direct au stockage : aucune limite de taille liée au proxy.
    await putFileResumable(file, { document_id: docId, description: comment });
    return;
  }
  const form = new FormData();
  form.append("file", file);
  if (comment) form.append("comment", comment);
  await api.post(`/api/documents/${docId}/versions`, form);
}

export async function getDocumentTags(docId: number): Promise<Tag[]> {
  const res = await api.get<{ success: boolean; data: Tag[] }>(
    `/api/documents/${docId}/tags`,
  );
  return res.data.data ?? [];
}

export async function addDocumentTag(
  docId: number,
  name: string,
  color?: string,
): Promise<Tag[]> {
  const res = await api.post<{ success: boolean; data: Tag[] }>(
    `/api/documents/${docId}/tags`,
    { name, color: color || "#3b82f6" },
  );
  return res.data.data ?? [];
}

export async function removeDocumentTag(
  docId: number,
  tagId: number,
): Promise<void> {
  await api.delete(`/api/documents/${docId}/tags/${tagId}`);
}

export async function listNotifications(): Promise<{
  data: Notification[];
  unread: number;
  unread_shares: number;
}> {
  const res = await api.get<{
    success: boolean;
    data: Notification[];
    unread: number;
    unread_shares?: number;
  }>("/api/notifications");
  return {
    data: res.data.data ?? [],
    unread: res.data.unread ?? 0,
    unread_shares: res.data.unread_shares ?? 0,
  };
}

export async function markNotificationRead(id: number): Promise<void> {
  await api.put(`/api/notifications/${id}/read`);
}

export async function markAllNotificationsRead(): Promise<void> {
  await api.put("/api/notifications/read-all");
}

/** Crée une nouvelle version courante à partir d'une ancienne (l'historique reste intact). */
export async function restoreVersion(
  docId: number,
  versionId: number,
): Promise<{ version_number: number }> {
  const res = await api.post<{ data: { version_number: number } }>(
    `/api/documents/${docId}/versions/${versionId}/restore`,
  );
  return res.data.data;
}
