import type { Icon } from "@phosphor-icons/react";
import {
  Bell,
  ChatCircle,
  CheckCircle,
  Clock,
  ShareNetwork,
  XCircle,
  Prohibit,
  GitBranch,
  ArrowUUpLeft,
  Siren,
  UserSwitch,
} from "@phosphor-icons/react";
import type { Notification } from "@/types/collaboration";

export type NotificationMeta = {
  label: string;
  Icon: Icon;
  accent: string;
  iconBg: string;
};

export function getNotificationMeta(type: string): NotificationMeta {
  switch (type) {
    case "WORKFLOW_PENDING":
      return {
        label: "Approbation",
        Icon: Clock,
        accent: "text-accent-soft-foreground",
        iconBg: "bg-accent-soft text-accent-soft-foreground",
      };
    case "WORKFLOW_APPROVED":
      return {
        label: "Approuve",
        Icon: CheckCircle,
        accent: "text-accent-soft-foreground",
        iconBg: "bg-accent-soft text-accent-soft-foreground",
      };
    case "WORKFLOW_REJECTED":
      return {
        label: "Rejete",
        Icon: XCircle,
        accent: "text-warning-soft-foreground",
        iconBg: "bg-warning-soft text-warning-soft-foreground",
      };
    case "WORKFLOW_CANCELLED":
      return {
        label: "Annule",
        Icon: Prohibit,
        accent: "text-muted-foreground",
        iconBg: "bg-muted text-foreground",
      };
    case "WORKFLOW_STEP":
      return {
        label: "Etape",
        Icon: GitBranch,
        accent: "text-accent-soft-foreground",
        iconBg: "bg-accent-soft text-accent-soft-foreground",
      };
    case "WORKFLOW_RETURNED":
      return {
        label: "Correction",
        Icon: ArrowUUpLeft,
        accent: "text-warning-soft-foreground",
        iconBg: "bg-warning-soft text-warning-soft-foreground",
      };
    case "WORKFLOW_ESCALATED":
      return {
        label: "Retard",
        Icon: Siren,
        accent: "text-destructive-soft-foreground",
        iconBg: "bg-destructive-soft text-destructive-soft-foreground",
      };
    case "WORKFLOW_DELEGATED":
      return {
        label: "Délégation",
        Icon: UserSwitch,
        accent: "text-info-soft-foreground",
        iconBg: "bg-info-soft text-info-soft-foreground",
      };
    case "SHARE":
      return {
        label: "Partage",
        Icon: ShareNetwork,
        accent: "text-info-soft-foreground",
        iconBg: "bg-info-soft text-info-soft-foreground",
      };
    case "COMMENT":
      return {
        label: "Commentaire",
        Icon: ChatCircle,
        accent: "text-foreground",
        iconBg: "bg-muted text-foreground",
      };
    default:
      return {
        label: type,
        Icon: Bell,
        accent: "text-foreground",
        iconBg: "bg-muted text-foreground",
      };
  }
}

/** Liens in-app uniquement : chemin relatif absolu, sans schéma ni //host. */
export function normalizeNotificationLink(link?: string): string | null {
  if (!link) return null;
  const raw = link.trim();
  if (!raw) return null;
  const path = raw.startsWith("/") ? raw : `/${raw}`;
  if (!path.startsWith("/") || path.startsWith("//")) return null;
  if (/^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(path)) return null;
  if (path.includes("\\") || path.includes("@")) return null;
  // Allowlist des préfixes métier connus.
  const allowed =
    /^\/(documents|workflows|notifications|parametres|admin|favoris|recherche|corbeille|ged|mes-documents|documents-partages|documents-recents)(\/|\?|$)/.test(
      path,
    );
  return allowed ? path : null;
}

export type NotificationGroup = {
  key: "today" | "week" | "older";
  title: string;
  items: Notification[];
};

export function groupNotifications(items: Notification[]): NotificationGroup[] {
  const now = new Date();
  const startOfToday = new Date(
    now.getFullYear(),
    now.getMonth(),
    now.getDate(),
  );
  const startOfWeek = new Date(startOfToday);
  startOfWeek.setDate(startOfWeek.getDate() - 7);

  const today: Notification[] = [];
  const week: Notification[] = [];
  const older: Notification[] = [];

  for (const n of items) {
    const d = new Date(n.created_at);
    if (d >= startOfToday) today.push(n);
    else if (d >= startOfWeek) week.push(n);
    else older.push(n);
  }

  const groups: NotificationGroup[] = [];
  if (today.length)
    groups.push({ key: "today", title: "Aujourd'hui", items: today });
  if (week.length)
    groups.push({ key: "week", title: "Cette semaine", items: week });
  if (older.length)
    groups.push({ key: "older", title: "Plus ancien", items: older });
  return groups;
}
