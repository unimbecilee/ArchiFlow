/**
 * Liens publics (partage et dépôt) et mot de passe oublié. Appels sans compte :
 * on n'utilise pas le client authentifié, qui renverrait vers la connexion.
 */
import axios from "axios";
import { apiUrl } from "@/lib/api-base";

export type PublicShare = {
  title: string;
  file_name: string;
  mime_type: string;
  size: number;
  can_preview: boolean;
  can_download: boolean;
  expires_at?: string;
  downloads_left?: number;
  ticket: string;
};

export type PublicDeposit = {
  title: string;
  description?: string;
  max_file_size_mb: number;
  remaining: number;
  expires_at?: string;
  ticket: string;
};

export function publicError(err: unknown, fallback: string): string {
  if (axios.isAxiosError(err)) {
    if (err.response?.status === 429) {
      return "Trop de tentatives : patientez une minute.";
    }
    const data = err.response?.data as { error?: string; message?: string };
    return data?.error || data?.message || fallback;
  }
  return err instanceof Error ? err.message : fallback;
}

export function passwordRequired(err: unknown): boolean {
  return axios.isAxiosError(err) && err.response?.status === 401;
}

export async function requestPasswordReset(email: string): Promise<string> {
  const res = await axios.post(apiUrl("/api/auth/forgot-password"), { email });
  return res.data.message as string;
}

export async function resetPassword(
  token: string,
  newPassword: string,
): Promise<void> {
  await axios.post(apiUrl("/api/auth/reset-password"), {
    token,
    new_password: newPassword,
  });
}

const share = (token: string, suffix: string) =>
  apiUrl(`/api/public/shares/${encodeURIComponent(token)}/${suffix}`);

export async function openShare(
  token: string,
  password: string,
): Promise<PublicShare> {
  const res = await axios.post(share(token, "open"), { password });
  return res.data.data as PublicShare;
}

export const shareContentUrl = (
  token: string,
  kind: "preview" | "download",
  ticket: string,
) => `${share(token, kind)}?ticket=${encodeURIComponent(ticket)}`;

const deposit = (token: string, suffix: string) =>
  apiUrl(`/api/public/file-requests/${encodeURIComponent(token)}/${suffix}`);

export async function openDeposit(
  token: string,
  password: string,
): Promise<PublicDeposit> {
  const res = await axios.post(deposit(token, "open"), { password });
  return res.data.data as PublicDeposit;
}

/** Envoi direct au stockage, puis enregistrement auprès d'ArchiFlow. */
export async function depositFile(
  token: string,
  ticket: string,
  file: File,
  onProgress: (percent: number) => void,
): Promise<void> {
  const prepared = await axios.post(deposit(token, "uploads"), {
    ticket,
    file_name: file.name,
    size: file.size,
    content_type: file.type || "application/octet-stream",
  });
  const { url, fields, upload_ticket } = prepared.data.data as {
    url: string;
    fields: Record<string, string>;
    upload_ticket: string;
  };
  const form = new FormData();
  Object.entries(fields).forEach(([k, v]) => form.append(k, v));
  form.append("file", file); // le fichier doit être le dernier champ
  await axios.post(url, form, {
    onUploadProgress: (e) =>
      onProgress(Math.min(99, Math.round((e.loaded / (e.total || 1)) * 100))),
  });
  await axios.post(deposit(token, "uploads/complete"), { upload_ticket });
  onProgress(100);
}
