import api from "@/lib/api";

export type SignatureCheck = {
  id: number;
  document_id: number;
  version_number: number;
  kind: "SIGNATURE" | "SCELLE";
  signer_name: string;
  signer_email: string;
  meaning: string;
  content_sha256: string;
  content_size: number;
  method: string;
  signed_at: string;
  seal: string;
  seal_valid: boolean;
  content_ok: boolean;
  current_file: boolean;
};

export type SignatureReport = {
  document_id: number;
  current_sha256: string;
  checked_at: string;
  signatures: SignatureCheck[];
  all_valid: boolean;
};

export async function getSignatures(docId: number): Promise<SignatureReport> {
  const res = await api.get<{ data: SignatureReport }>(
    `/api/documents/${docId}/signatures`,
  );
  return res.data.data;
}

export async function signDocument(
  docId: number,
  body: { password: string; meaning: string; mfa_code?: string },
): Promise<void> {
  await api.post(`/api/documents/${docId}/signatures`, body);
}
