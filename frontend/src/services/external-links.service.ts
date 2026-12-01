import api from "@/lib/api";

export type ExternalShare = {
  id: number;
  token: string;
  document_id: number;
  document_title: string;
  file_name: string;
  permissions: string;
  max_downloads: number;
  download_count: number;
  expires_at?: string;
  has_password: boolean;
  available: boolean;
  created_at: string;
};

export type FileRequest = {
  id: number;
  token: string;
  title: string;
  description?: string;
  folder_id?: number | null;
  max_files: number;
  max_file_size_mb: number;
  uploads: number;
  expires_at?: string;
  has_password: boolean;
  notify_on_upload: boolean;
  created_at: string;
};

export type FileRequestUpload = {
  id: number;
  document_id?: number | null;
  file_name: string;
  size: number;
  uploaded_at: string;
};

/** Adresse à transmettre : celle sous laquelle l'application est ouverte. */
export const shareLink = (token: string) =>
  `${window.location.origin}/partage/${token}`;
export const depositLink = (token: string) =>
  `${window.location.origin}/depot/${token}`;

export async function listShares(): Promise<ExternalShare[]> {
  const res = await api.get("/api/shares");
  return res.data.data ?? [];
}

export async function createExternalShare(payload: {
  document_id: number;
  permissions: string[];
  password?: string;
  expires_at?: string;
  max_downloads?: number;
}): Promise<ExternalShare> {
  const res = await api.post("/api/shares", payload);
  return res.data.data;
}

export async function revokeShare(id: number): Promise<void> {
  await api.delete(`/api/shares/${id}`);
}

export async function listFileRequests(): Promise<FileRequest[]> {
  const res = await api.get("/api/file-requests");
  return res.data.data ?? [];
}

export async function createFileRequest(payload: {
  title: string;
  description?: string;
  folder_id?: number;
  max_files: number;
  max_file_size_mb: number;
  password?: string;
  expires_at?: string;
  notify_on_upload: boolean;
}): Promise<FileRequest> {
  const res = await api.post("/api/file-requests", payload);
  return res.data.data;
}

export async function closeFileRequest(id: number): Promise<void> {
  await api.delete(`/api/file-requests/${id}`);
}

export async function listFileRequestUploads(
  id: number,
): Promise<FileRequestUpload[]> {
  const res = await api.get(`/api/file-requests/${id}/uploads`);
  return res.data.data ?? [];
}
