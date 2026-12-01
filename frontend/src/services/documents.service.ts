import api from "@/lib/api";
import { apiUrl } from "@/lib/api-base";
import { getApiErrorMessage } from "@/lib/api-error";
import { fetchAuthenticated, readFetchError } from "@/lib/fetch-auth";
import {
  MAX_RESUMABLE_ACTIVE_FILES,
  MAX_RESUMABLE_FILE_BYTES,
  MAX_RESUMABLE_FILE_GB,
} from "@/lib/upload-limits";
import { getDocument } from "@/services/collaboration.service";
import {
  isSftpGoHotPathEnabled,
  putFilesViaSftpGo,
} from "@/services/sftpgo-upload.service";
import {
  isResumableFile,
  putFileResumable,
  withApiRetry,
  type ResumableProgress,
} from "@/services/resumable-upload.service";
import type {
  Document,
  DocumentsResponse,
  Folder,
  FolderBreadcrumbItem,
  FolderFlatOption,
} from "@/types/documents";

/** Classic multipart ceiling (Flask-style MAX_CONTENT_LENGTH). */
const MAX_CONTENT_LENGTH = 20 * 1024 * 1024;

export async function getMyDocuments(
  folderId?: number | null,
  adminMode = false,
  cursor?: { cursor_id: number; cursor_created_at: string } | null,
): Promise<DocumentsResponse> {
  const params: Record<string, string> = {};
  if (folderId != null) params.folder_id = String(folderId);
  if (adminMode) params.admin_mode = "true";
  if (cursor?.cursor_id) {
    params.cursor_id = String(cursor.cursor_id);
    params.cursor_created_at = cursor.cursor_created_at;
  }
  const res = await api.get<DocumentsResponse>("/api/documents/my", { params });
  return res.data;
}

export async function getFolders(
  parentId?: number | null,
  options?: { orgScope?: boolean },
): Promise<Folder[]> {
  const params: Record<string, string> = {};
  if (parentId != null) params.parent_id = String(parentId);
  if (options?.orgScope) params.org_scope = "true";
  const res = await api.get<{ success: boolean; data: Folder[] }>(
    "/api/folders",
    {
      params,
    },
  );
  return res.data.data ?? [];
}

export async function createFolder(data: {
  name: string;
  description?: string;
  parent_id?: number | null;
}): Promise<Folder> {
  const res = await api.post<{ success: boolean; data: Folder }>(
    "/api/folders",
    data,
  );
  return res.data.data;
}

export async function updateFolder(
  id: number,
  data: { name?: string; description?: string },
): Promise<Folder> {
  const res = await api.put<{ success: boolean; data: Folder }>(
    `/api/folders/${id}`,
    data,
  );
  return res.data.data;
}

export async function deleteFolder(
  id: number,
  recursive = false,
): Promise<void> {
  const params = recursive ? { recursive: "true" } : undefined;
  await api.delete(`/api/folders/${id}`, { params });
}

export async function getFolder(id: number): Promise<Folder> {
  const res = await api.get<{ success: boolean; data: Folder }>(
    `/api/folders/${id}`,
  );
  return res.data.data;
}

export async function getFolderBreadcrumb(
  id: number,
): Promise<FolderBreadcrumbItem[]> {
  const res = await api.get<{ success: boolean; data: FolderBreadcrumbItem[] }>(
    `/api/folders/${id}/breadcrumb`,
  );
  return res.data.data ?? [];
}

export async function getFoldersFlat(options?: {
  orgScope?: boolean;
}): Promise<FolderFlatOption[]> {
  const params: Record<string, string> = {};
  if (options?.orgScope) params.org_scope = "true";
  const res = await api.get<{ success: boolean; data: FolderFlatOption[] }>(
    "/api/folders/flat",
    {
      params,
    },
  );
  return res.data.data ?? [];
}

export async function moveDocument(
  id: number,
  folderId: number | null,
): Promise<Document> {
  const res = await api.patch<{ success: boolean; data: Document }>(
    `/api/documents/${id}`,
    {
      folder_id: folderId,
    },
  );
  return res.data.data;
}

/** Renomme un document ou modifie sa description. */
export async function updateDocument(
  id: number,
  data: { titre?: string; description?: string },
): Promise<Document> {
  const res = await api.patch<{ success: boolean; data: Document }>(
    `/api/documents/${id}`,
    data,
  );
  return res.data.data;
}

export async function updateDocumentClassification(
  id: number,
  data: { classification?: string; department?: string },
): Promise<Document> {
  const res = await api.patch<{ success: boolean; data: Document }>(
    `/api/documents/${id}`,
    data,
  );
  return res.data.data;
}

export async function uploadDocument(
  file: File,
  meta: {
    titre?: string;
    description?: string;
    type_document?: string;
    folder_id?: number | null;
  },
): Promise<Document> {
  if (file.size > MAX_CONTENT_LENGTH) {
    throw new Error(
      `Fichier trop volumineux (MAX_CONTENT_LENGTH=${MAX_CONTENT_LENGTH})`,
    );
  }
  const form = new FormData();
  form.append("file", file);
  if (meta.titre) form.append("titre", meta.titre);
  if (meta.description) form.append("description", meta.description);
  if (meta.type_document) form.append("type_document", meta.type_document);
  if (meta.folder_id != null) form.append("folder_id", String(meta.folder_id));

  const res = await api.post<{ success: boolean; data: Document }>(
    "/api/documents/upload",
    form,
    { maxContentLength: MAX_CONTENT_LENGTH, maxBodyLength: MAX_CONTENT_LENGTH },
  );
  return res.data.data;
}

export type UploadBatchResult = {
  file: File;
  document?: Document;
  error?: string;
};

type UploadItem = {
  file: File;
  titre?: string;
  folder_id?: number | null;
  relative_path?: string;
};

const SFTPGO_FALLBACK =
  /SFTPGo upload hot path disabled|SFTPGo integration disabled|trop gros|MPU|mode.?s3/i;

export type UploadBatchMeta = {
  description?: string;
  type_document?: string;
  folder_id?: number | null;
};

export type UploadBatchProgress = {
  done: number;
  total: number;
  currentName: string;
  bytesUploaded?: number;
  bytesTotal?: number;
  resumable?: ResumableProgress;
};

/** Import : SFTPGo si activé, sinon HTTP classique (petits fichiers) ou multipart direct. */
export async function uploadDocuments(
  items: UploadItem[],
  meta: UploadBatchMeta,
  onProgress?: (p: UploadBatchProgress) => void,
  signal?: AbortSignal,
): Promise<UploadBatchResult[]> {
  if (items.length === 0) return [];
  if (!isSftpGoHotPathEnabled()) {
    return uploadDirect(items, meta, onProgress, signal);
  }

  const byFolder = new Map<number | null, UploadItem[]>();
  for (const it of items) {
    const fid = (it.folder_id !== undefined ? it.folder_id : meta.folder_id) ?? null;
    byFolder.set(fid, [...(byFolder.get(fid) ?? []), it]);
  }
  const results: UploadBatchResult[] = [];
  const fallback: UploadItem[] = [];
  for (const [folder_id, group] of Array.from(byFolder.entries())) {
    try {
      const batch = await putFilesViaSftpGo(
        group.map((it) => ({
          file: it.file,
          titre: it.titre,
          relative_path: it.relative_path,
        })),
        { folder_id, description: meta.description, category: meta.type_document },
        (p) =>
          onProgress?.({
            done: results.length + p.filesDone,
            total: items.length,
            currentName: p.fileName,
            bytesUploaded: p.bytesUploaded,
            bytesTotal: p.bytesTotal,
          }),
        signal,
      );
      for (const row of batch) {
        const item = group.find((it) => it.file === row.file);
        if (row.error && item && SFTPGO_FALLBACK.test(row.error)) fallback.push(item);
        else results.push(row);
      }
    } catch (err) {
      if (signal?.aborted) throw err;
      fallback.push(...group);
    }
  }
  if (fallback.length === 0) return results;
  return [
    ...results,
    ...(await uploadDirect(fallback, meta, onProgress, signal)),
  ];
}

/** Envoi parallèle : plusieurs fichiers à la fois, les plus gros découpés en parts. */
async function uploadDirect(
  items: UploadItem[],
  meta: UploadBatchMeta,
  onProgress?: (p: UploadBatchProgress) => void,
  signal?: AbortSignal,
): Promise<UploadBatchResult[]> {
  const results = new Array<UploadBatchResult>(items.length);
  const sent = new Array<number>(items.length).fill(0);
  const bytesTotal = items.reduce((sum, it) => sum + it.file.size, 0);
  let done = 0;

  const report = (index: number, resumable?: ResumableProgress) =>
    onProgress?.({
      done,
      total: items.length,
      currentName: items[index].file.name,
      bytesUploaded: sent.reduce((sum, n) => sum + n, 0),
      bytesTotal,
      resumable,
    });

  const uploadOne = async (index: number) => {
    const { file, titre, folder_id } = items[index];
    const targetFolder = folder_id !== undefined ? folder_id : meta.folder_id;
    const title = Array.from(
      titre?.trim() || file.name.replace(/\.[^.]+$/, "") || file.name,
    )
      .slice(0, 255)
      .join("");
    report(index);
    try {
      if (file.size > MAX_RESUMABLE_FILE_BYTES) {
        throw new Error(
          `Fichier trop volumineux (max ${MAX_RESUMABLE_FILE_GB / 1024} To)`,
        );
      }
      const document = isResumableFile(file)
        ? await putFileResumable(
            file,
            {
              title,
              description: meta.description,
              category: meta.type_document,
              folder_id: targetFolder,
            },
            (resumable) => {
              sent[index] = resumable.bytesUploaded;
              report(index, resumable);
            },
            signal,
          )
        : await withApiRetry(() =>
            uploadDocument(file, {
              titre: title,
              description: meta.description,
              type_document: meta.type_document,
              folder_id: targetFolder,
            }),
          );
      results[index] = { file, document };
    } catch (err) {
      if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
      results[index] = { file, error: getApiErrorMessage(err, "Echec upload") };
    }
    sent[index] = file.size;
    done++;
    report(index);
  };

  let cursor = 0;
  await Promise.all(
    Array.from(
      { length: Math.min(MAX_RESUMABLE_ACTIVE_FILES, items.length) },
      async () => {
        while (cursor < items.length) {
          if (signal?.aborted) throw new DOMException("Aborted", "AbortError");
          await uploadOne(cursor++);
        }
      },
    ),
  );
  return results;
}

export async function deleteDocument(id: number): Promise<void> {
  await api.delete(`/api/documents/${id}`);
}

export type SearchFacets = {
  classification?: Record<string, number>;
  category?: Record<string, number>;
};

export type SearchResult = {
  documents: Document[];
  total: number;
  facets?: SearchFacets;
};

export async function searchDocuments(
  q: string,
  options?:
    | boolean
    | { fullText?: boolean; classification?: string; category?: string },
): Promise<Document[]> {
  const opts = typeof options === "boolean" ? { fullText: options } : options;
  const result = await searchDocumentsDetailed(q, opts);
  return result.documents;
}

export async function searchDocumentsDetailed(
  q: string,
  options?: { fullText?: boolean; classification?: string; category?: string },
): Promise<SearchResult> {
  const fullText = options?.fullText !== false;
  const res = await api.get<{
    success: boolean;
    documents: Document[];
    total?: number;
    facets?: SearchFacets;
  }>("/api/documents/search", {
    params: {
      q,
      ...(fullText ? { mode: "fts" } : {}),
      ...(options?.classification
        ? { classification: options.classification }
        : {}),
      ...(options?.category ? { category: options.category } : {}),
    },
  });
  return {
    documents: res.data.documents ?? [],
    total: res.data.total ?? res.data.documents?.length ?? 0,
    facets: res.data.facets,
  };
}

export async function purgeDocument(id: number): Promise<void> {
  await api.delete(`/api/documents/${id}/purge`);
}

export async function getDocumentHold(id: number): Promise<{
  on_hold: boolean;
  hold?: { id: number; reason?: string };
}> {
  const res = await api.get<{
    success: boolean;
    on_hold: boolean;
    hold?: { id: number; reason?: string };
  }>(`/api/documents/${id}/hold`);
  return { on_hold: res.data.on_hold, hold: res.data.hold };
}

export async function placeDocumentHold(
  id: number,
  reason: string,
): Promise<void> {
  await api.post(`/api/documents/${id}/hold`, { reason });
}

export async function releaseDocumentHold(
  id: number,
  holdId: number,
): Promise<void> {
  await api.post(`/api/documents/${id}/hold/${holdId}/release`);
}

export async function getRecentDocuments(): Promise<Document[]> {
  const res = await api.get<{ success: boolean; documents: Document[] }>(
    "/api/documents/recent",
  );
  return res.data.documents ?? [];
}

export async function getTrashDocuments(): Promise<Document[]> {
  const res = await api.get<{ success: boolean; documents: Document[] }>(
    "/api/documents/trash",
  );
  return res.data.documents ?? [];
}

export async function restoreDocument(id: number): Promise<void> {
  await api.post(`/api/documents/${id}/restore`);
}

export async function lockDocument(id: number): Promise<void> {
  await api.post(`/api/documents/${id}/lock`);
}

export async function unlockDocument(id: number): Promise<void> {
  await api.delete(`/api/documents/${id}/lock`);
}

export function previewUrl(id: number): string {
  return apiUrl(`/api/documents/${id}/preview`);
}

export function downloadUrl(id: number): string {
  return apiUrl(`/api/documents/${id}/download`);
}

/** Au-delà, le fichier n'est plus chargé en mémoire : le navigateur le télécharge en direct. */
const DIRECT_DOWNLOAD_BYTES = 100 * 1024 * 1024;

export async function downloadDocumentFile(
  id: number,
  fileName: string,
): Promise<void> {
  const doc = await getDocument(id).catch(() => null);
  const a = document.createElement("a");
  a.download = fileName;
  if (doc && (doc.taille ?? 0) > DIRECT_DOWNLOAD_BYTES) {
    const res = await api.get<{ success: boolean; url: string }>(
      `/api/documents/${id}/download-url`,
    );
    a.href = res.data.url;
    a.click();
    return;
  }
  const res = await fetchAuthenticated(downloadUrl(id));
  if (!res.ok) {
    throw new Error(await readFetchError(res));
  }
  const blob = await res.blob();
  a.href = URL.createObjectURL(blob);
  a.click();
  URL.revokeObjectURL(a.href);
}
