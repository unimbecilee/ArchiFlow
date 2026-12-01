"use client";

import {
  ArrowUUpLeft,
  CheckCircle,
  Flag,
  Funnel,
  Lightning,
  Play,
  Prohibit,
  Siren,
  Bell,
  UserSwitch,
  Archive,
  Gavel,
} from "@phosphor-icons/react";
import type { Icon } from "@phosphor-icons/react";
import type { WorkflowEventRecord } from "@/types/workflows";
import { EVENT_LABELS, formatDateTime } from "@/lib/workflow-labels";

const ICONS: Record<string, Icon> = {
  DEMARRE: Play,
  ETAPE_ACTIVEE: Flag,
  ETAPE_IGNOREE: Funnel,
  DECISION: Gavel,
  DECISION_PAR_DELEGUE: UserSwitch,
  RAPPEL: Bell,
  ESCALADE: Siren,
  RENVOYE_POUR_CORRECTION: ArrowUUpLeft,
  REPRIS_APRES_CORRECTION: Play,
  ANNULE: Prohibit,
  TERMINE: CheckCircle,
  ACTION_AUTOMATIQUE: Archive,
};

const AUTOMATIC = new Set(["ETAPE_ACTIVEE", "ETAPE_IGNOREE", "RAPPEL", "ESCALADE", "ACTION_AUTOMATIQUE"]);

/** Chronologie complète d'une instance : décisions, étapes enchaînées ou ignorées, rappels, escalades. */
export function WorkflowEventsTimeline({ events }: { events: WorkflowEventRecord[] }) {
  if (events.length === 0) {
    return <p className="text-sm text-muted-foreground">Aucun événement enregistré.</p>;
  }
  return (
    <ol className="relative space-y-3 border-l border-border pl-5">
      {events.map((e) => {
        const IconCmp = ICONS[e.type] ?? Lightning;
        const auto = AUTOMATIC.has(e.type);
        return (
          <li key={e.id} className="relative">
            <span className="absolute -left-[1.85rem] flex h-6 w-6 items-center justify-center rounded-full bg-card ring-1 ring-border">
              <IconCmp className="h-3.5 w-3.5 text-muted-foreground" weight="duotone" />
            </span>
            <p className="text-sm font-medium text-foreground">
              {EVENT_LABELS[e.type] ?? e.type}
              {auto && (
                <span className="ml-2 rounded-full bg-muted px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
                  automatique
                </span>
              )}
              {e.round > 1 && <span className="ml-2 text-xs font-normal text-muted-foreground">tour {e.round}</span>}
            </p>
            {e.detail && <p className="text-sm text-muted-foreground">{e.detail}</p>}
            <p className="text-xs text-muted-foreground">
              {formatDateTime(e.date)}
              {e.actor_email ? ` · ${e.actor_email}` : ""}
            </p>
          </li>
        );
      })}
    </ol>
  );
}
