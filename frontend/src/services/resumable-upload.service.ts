import api from "@/lib/api";
import { getApiErrorMessage } from "@/lib/api-error";
import {
  MAX_CONTENT_LENGTH,
  MAX_PART_TRANSFERS,
  MAX_RESUMABLE_FILE_BYTES,
  MAX_RESUMABLE_FILE_GB,
  MAX_RESUMABLE_PARALLEL_PARTS,
  RESUMABLE_UPLOAD_THRESHOLD_BYTES,
} from "@/lib/upload-limits";
import {
  clearUploadSession,
  fileFingerprint,
  loadUploadSession,
  saveUploadSession,
} from "@/lib/upload-indexeddb";
import type { Document } from "@/types/documents";

export type ResumableUploadMeta = {
  title?: string;
  description?: string;
  category?: string;
  folder_id?: number | null;
  /** Ajoute une version à ce document au lieu d'en créer un. */
  document_id?: number;
};

export type ResumableProgress = {
  fileName: string;
  bytesUploaded: number;
  bytesTotal: number;
  partsDone: number;
  partsTotal: number;
  speedBps: number;
  etaSeconds: number | null;
};

type InitResponse = {
  session_id: string;
  minio_upload_id: string;
  object_key: string;
  part_size: number;
  total_parts: number;
  expires_at: string;
  resumed: boolean;
  completed_parts?: number[];
};

type PartURLResponse = {
  part_number: number;
  url: string;
  expires_in_seconds: number;
};

type CompleteResponse = {
  document_id: number;
  title: string;
  status: string;
};

async function sha256Hex(file: File): Promise<string> {
  if (file.size > 100 * 1024 * 1024) {
    return "";
  }
  const buf = await file.arrayBuffer();
  const hash = await crypto.subtle.digest("SHA-256", buf);
  return Array.from(new Uint8Array(hash))
    .map((b) => b.toString(16).padStart(2, "0"))
    .join("");
}

function normalizeEtag(raw: string): string {
  return raw.replace(/^"+|"+$/g, "");
}

async function sleep(ms: number) {
  await new Promise((r) => setTimeout(r, ms));
}

function isRetryableApiStatus(status: number | undefined): boolean {
  return status === 429 || (status !== undefined && status >= 500);
}

export async function withApiRetry<T>(
  fn: () => Promise<T>,
  maxAttempts = 6,
): Promise<T> {
  let delay = 1000;
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    try {
      return await fn();
    } catch (err: unknown) {
      const status =
        err && typeof err === "object" && "isAxiosError" in err
          ? (err as { response?: { status?: number } }).response?.status
          : undefined;
      if (!isRetryableApiStatus(status) || attempt === maxAttempts) {
        throw err;
      }
      await sleep(delay);
      delay = Math.min(delay * 2, 30000);
    }
  }
  throw new Error("Requete echouee");
}

/** Sémaphore partagé par tous les fichiers en cours d'envoi. */
let activeTransfers = 0;
const waiting: Array<() => void> = [];

async function withTransferSlot<T>(fn: () => Promise<T>): Promise<T> {
  if (activeTransfers >= MAX_PART_TRANSFERS) {
    await new Promise<void>((resolve) => waiting.push(resolve));
  } else {
    activeTransfers++;
  }
  try {
    return await fn();
  } finally {
    const next = waiting.shift();
    if (next) next();
    else activeTransfers--;
  }
}

/** PUT d'une part ; XMLHttpRequest fournit la progression octet par octet. */
function putPart(
  url: string,
  blob: Blob,
  onBytes: (loaded: number) => void,
  signal: AbortSignal,
): Promise<string> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(new DOMException("Aborted", "AbortError"));
      return;
    }
    const xhr = new XMLHttpRequest();
    const onAbort = () => xhr.abort();
    const done = () => signal.removeEventListener("abort", onAbort);
    xhr.open("PUT", url);
    xhr.upload.onprogress = (e) => onBytes(e.loaded);
    xhr.onload = () => {
      done();
      if (xhr.status < 200 || xhr.status >= 300) {
        reject(new Error(`Echec upload part (${xhr.status})`));
        return;
      }
      const etag = xhr.getResponseHeader("ETag");
      if (!etag) reject(new Error("ETag manquant apres upload part"));
      else resolve(normalizeEtag(etag));
    };
    xhr.onerror = () => {
      done();
      reject(new Error("Connexion au stockage impossible"));
    };
    xhr.onabort = () => {
      done();
      reject(new DOMException("Aborted", "AbortError"));
    };
    signal.addEventListener("abort", onAbort);
    xhr.send(blob);
  });
}

export async function putFileResumable(
  file: File,
  meta: ResumableUploadMeta,
  onProgress?: (p: ResumableProgress) => void,
  signal?: AbortSignal,
): Promise<Document> {
  if (file.size > MAX_RESUMABLE_FILE_BYTES) {
    throw new Error(
      `Fichier trop volumineux (max ${MAX_RESUMABLE_FILE_GB} Go; classic MAX_CONTENT_LENGTH=${MAX_CONTENT_LENGTH})`,
    );
  }
  const fingerprint =
    fileFingerprint(file) + (meta.document_id ? `:v${meta.document_id}` : "");
  const fileSha = await sha256Hex(file);
  let sessionId: string | null = null;

  // Arrête les autres parts dès qu'une part échoue définitivement.
  const transfers = new AbortController();
  const stop = () => transfers.abort();
  signal?.addEventListener("abort", stop);

  try {
    let stored = await loadUploadSession(fingerprint).catch(() => null);
    const initRes = await withApiRetry(() => api.post<{ success: boolean; data: InitResponse }>(
      "/api/upload/sessions",
      {
        resume_session_id: stored?.sessionId,
        file_name: file.name,
        file_size: file.size,
        content_type: file.type || "application/octet-stream",
        file_sha256: fileSha || undefined,
        folder_id: meta.folder_id ?? undefined,
        document_id: meta.document_id,
        title: meta.title,
        description: meta.description,
        category: meta.category,
      },
      {
        maxContentLength: MAX_CONTENT_LENGTH,
        maxBodyLength: MAX_RESUMABLE_FILE_BYTES,
      },
    ));
    const init = initRes.data.data;
    sessionId = init.session_id;
    const partSize = init.part_size;
    const totalParts = init.total_parts;

    if (!stored || stored.sessionId !== sessionId) {
      stored = {
        fingerprint,
        sessionId,
        fileName: file.name,
        fileSize: file.size,
        partSize,
        totalParts,
        parts: {},
        updatedAt: Date.now(),
      };
    }

    // Le stockage fait foi : seules les parts qu'il confirme sont sautées.
    const completed = new Set<number>(init.completed_parts ?? []);
    for (const n of Object.keys(stored.parts).map(Number)) {
      if (!completed.has(n)) delete stored.parts[n];
    }

    const sizeOf = (n: number) =>
      Math.min(n * partSize, file.size) - (n - 1) * partSize;
    let confirmedBytes = 0;
    for (const n of Array.from(completed)) confirmedBytes += sizeOf(n);
    const inFlight = new Map<number, number>();
    let bytesUploaded = confirmedBytes;

    const pending: number[] = [];
    for (let n = 1; n <= totalParts; n++) {
      if (!completed.has(n)) pending.push(n);
    }

    const startTime = Date.now();
    let lastProgressAt = startTime;
    let lastBytes = bytesUploaded;

    const report = () => {
      bytesUploaded = confirmedBytes;
      inFlight.forEach((n) => (bytesUploaded += n));
      const now = Date.now();
      const elapsed = (now - lastProgressAt) / 1000;
      const delta = bytesUploaded - lastBytes;
      const total = (now - startTime) / 1000;
      const speedBps =
        elapsed >= 0.5 ? delta / elapsed : total > 0 ? delta / total : 0;
      if (elapsed >= 0.5) {
        lastProgressAt = now;
        lastBytes = bytesUploaded;
      }
      const remaining = file.size - bytesUploaded;
      const etaSeconds = speedBps > 0 ? remaining / speedBps : null;
      onProgress?.({
        fileName: file.name,
        bytesUploaded,
        bytesTotal: file.size,
        partsDone: completed.size,
        partsTotal: totalParts,
        speedBps,
        etaSeconds,
      });
    };

    report();

    const uploadOne = async (partNumber: number) => {
      const start = (partNumber - 1) * partSize;
      const blob = file.slice(start, start + sizeOf(partNumber));
      const maxAttempts = 6;
      let delay = 1000;
      for (let attempt = 1; ; attempt++) {
        if (transfers.signal.aborted)
          throw new DOMException("Aborted", "AbortError");
        try {
          const etag = await withTransferSlot(async () => {
            // URL signée demandée au dernier moment (et à chaque essai) : elle expire.
            const urlRes = await withApiRetry(() =>
              api.get<{ success: boolean; data: PartURLResponse }>(
                `/api/upload/sessions/${sessionId}/parts/${partNumber}/url`,
              ),
            );
            return putPart(
              urlRes.data.data.url,
              blob,
              (loaded) => {
                inFlight.set(partNumber, loaded);
                report();
              },
              transfers.signal,
            );
          });
          stored!.parts[partNumber] = { etag, size: blob.size };
          completed.add(partNumber);
          inFlight.delete(partNumber);
          confirmedBytes += blob.size;
          await saveUploadSession(stored!).catch(() => {});
          report();
          return;
        } catch (err) {
          inFlight.delete(partNumber);
          if (transfers.signal.aborted || attempt === maxAttempts) throw err;
          await sleep(delay);
          delay = Math.min(delay * 2, 30000);
        }
      }
    };

    // L'entrée est écrite avant le premier octet pour permettre la reprise.
    await saveUploadSession(stored).catch(() => {});

    let cursor = 0;
    const workers = Array.from(
      { length: Math.min(MAX_RESUMABLE_PARALLEL_PARTS, pending.length) },
      async () => {
        while (cursor < pending.length) {
          const partNumber = pending[cursor++];
          try {
            await uploadOne(partNumber);
          } catch (err) {
            transfers.abort();
            throw err;
          }
        }
      },
    );
    await Promise.all(workers);

    const parts = Object.entries(stored.parts)
      .map(([n, p]) => ({ part_number: Number(n), etag: p.etag }))
      .sort((a, b) => a.part_number - b.part_number);

    const completeRes = await withApiRetry(() =>
      api.post<{ success: boolean; data: CompleteResponse }>(
        `/api/upload/sessions/${sessionId}/complete`,
        { parts },
      ),
    );

    await clearUploadSession(fingerprint).catch(() => {});

    const doc: Document = {
      id: completeRes.data.data.document_id,
      titre: completeRes.data.data.title,
      title: completeRes.data.data.title,
      file_name: file.name,
      taille: file.size,
      mime_type: file.type || "application/octet-stream",
      date_creation: new Date().toISOString(),
    };

    return doc;
  } catch (err) {
    // Keep session + IndexedDB parts on transient failures so resume works.
    // Only tear down on explicit user cancel.
    const aborted =
      (err instanceof DOMException && err.name === "AbortError") ||
      (err instanceof Error && err.name === "AbortError") ||
      signal?.aborted;
    if (aborted && sessionId) {
      await abortResumableSession(sessionId).catch(() => {});
      await clearUploadSession(fingerprint).catch(() => {});
    }
    throw err;
  } finally {
    signal?.removeEventListener("abort", stop);
  }
}

export async function abortResumableSession(sessionId: string): Promise<void> {
  await withApiRetry(() => api.delete(`/api/upload/sessions/${sessionId}`));
}

export function isResumableFile(file: File): boolean {
  return file.size > RESUMABLE_UPLOAD_THRESHOLD_BYTES;
}

export function formatUploadError(err: unknown): string {
  return getApiErrorMessage(err);
}
