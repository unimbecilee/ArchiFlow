import { ROLE_LABELS, type PlatformRole } from "@/lib/roles";

export const CLASSIFICATIONS = ["PUBLIC", "INTERNE", "CONFIDENTIEL"] as const;

export const APPROVAL_TYPE_LABELS: Record<string, string> = {
  SIMPLE: "Un seul approbateur",
  MULTIPLE: "Tous les approbateurs (unanimité)",
  PARALLELE: "Quorum (N approbateurs sur M)",
};

export const APPROVAL_TYPE_SHORT: Record<string, string> = {
  SIMPLE: "1 approbation",
  MULTIPLE: "Unanimité",
  PARALLELE: "Quorum",
};

export const ON_APPROVED_LABELS: Record<string, string> = {
  NONE: "Aucune action",
  ARCHIVE: "Archiver automatiquement le document",
};

export const INSTANCE_STATUS_LABELS: Record<string, string> = {
  EN_COURS: "En cours",
  A_CORRIGER: "À corriger",
  APPROUVE: "Approuvé",
  REJETE: "Rejeté",
  ANNULE: "Annulé",
  RENVOYE: "Renvoyé pour correction",
  EN_ATTENTE: "En attente",
  NON_PARCOURUE: "Non parcourue",
  IGNOREE: "Ignorée (condition)",
};

export const DECISION_LABELS: Record<string, string> = {
  APPROUVE: "Approuvé",
  REJETE: "Rejeté",
  RENVOYE: "Renvoyé pour correction",
  ANNULE: "Annulé",
};

export const EVENT_LABELS: Record<string, string> = {
  DEMARRE: "Circuit lancé",
  ETAPE_ACTIVEE: "Étape activée",
  ETAPE_IGNOREE: "Étape ignorée",
  DECISION: "Décision",
  DECISION_PAR_DELEGUE: "Décision par délégation",
  RAPPEL: "Rappel automatique",
  ESCALADE: "Escalade automatique",
  RENVOYE_POUR_CORRECTION: "Renvoyé pour correction",
  REPRIS_APRES_CORRECTION: "Repris après correction",
  ANNULE: "Annulé",
  TERMINE: "Terminé",
  ACTION_AUTOMATIQUE: "Action automatique",
};

export function roleLabel(role?: string): string {
  if (!role) return "";
  return ROLE_LABELS[role as PlatformRole] ?? role;
}

/** Libellé court des approbateurs d'une étape (« Responsable, Validateur »). */
export function approverSummary(
  approvers?: { role?: string; user_email?: string; user_id?: number }[],
): string {
  if (!approvers?.length) return "—";
  return approvers
    .map((a) => (a.role ? roleLabel(a.role) : (a.user_email ?? `#${a.user_id}`)))
    .join(", ");
}

export function slaLabel(hours?: number): string {
  if (!hours) return "";
  if (hours % 24 === 0) return `${hours / 24} j`;
  return `${hours} h`;
}

export function consultationLabel(kind?: string): string {
  if (kind === "preview") return "aperçu consulté";
  if (kind === "download") return "document téléchargé";
  return "";
}

export function formatDateTime(value?: string | null): string {
  return value ? new Date(value).toLocaleString("fr-FR") : "";
}

/** Texte lisible de l'échéance (« dans 5 h », « en retard de 2 j »). */
export function dueLabel(echeance?: string, now = Date.now()): string {
  if (!echeance) return "";
  const diffMs = new Date(echeance).getTime() - now;
  const abs = Math.abs(diffMs);
  const hours = Math.round(abs / 3_600_000);
  const text = hours >= 48 ? `${Math.round(hours / 24)} j` : `${Math.max(hours, 1)} h`;
  return diffMs >= 0 ? `dans ${text}` : `en retard de ${text}`;
}
