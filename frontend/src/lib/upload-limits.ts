/** Plafond du POST multipart classique, accepté par le backend. */
export const MAX_CONTENT_LENGTH = 20 * 1024 * 1024;

/** Au-delà de ce seuil, envoi multipart direct vers le stockage (plus rapide, reprise possible). */
export const RESUMABLE_UPLOAD_THRESHOLD_BYTES = 8 * 1024 * 1024;

/** Plafond par fichier : 5 To, maximum d'un objet S3 (aligné backend). */
export const MAX_RESUMABLE_FILE_GB = 5120;
export const MAX_RESUMABLE_FILE_BYTES =
  MAX_RESUMABLE_FILE_GB * 1024 * 1024 * 1024;

export const MAX_RESUMABLE_PARALLEL_PARTS = 4;
export const MAX_RESUMABLE_ACTIVE_FILES = 3;
/** Transferts de parts simultanés, tous fichiers confondus (limite navigateur par hôte). */
export const MAX_PART_TRANSFERS = 6;
