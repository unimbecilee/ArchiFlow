/** Tous les types de fichiers sont acceptés. */
import { RESUMABLE_UPLOAD_THRESHOLD_BYTES } from "@/lib/upload-limits";

export const IMPORT_ACCEPT = "*/*";

export const MAX_IMPORT_FILES = 500;
/** Seuil en dessous duquel un fichier part en HTTP classique (FormData). */
export const MAX_IMPORT_FILE_BYTES = RESUMABLE_UPLOAD_THRESHOLD_BYTES;
export const MAX_IMPORT_FILE_MB = MAX_IMPORT_FILE_BYTES / (1024 * 1024);

/** Extension File avec chemin relatif (import dossier). */
export type FileWithPath = File & { webkitRelativePath?: string };

export function fileRelativePath(file: File): string | null {
  const f = file as FileWithPath;
  const p = f.webkitRelativePath?.trim();
  return p || null;
}

export function fileParentDir(relativePath: string): string {
  const norm = relativePath.replace(/\\/g, "/");
  const idx = norm.lastIndexOf("/");
  if (idx <= 0) return "";
  return norm.slice(0, idx);
}

export function displayPath(file: File): string {
  return fileRelativePath(file) ?? file.name;
}
