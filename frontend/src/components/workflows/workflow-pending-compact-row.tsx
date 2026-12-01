"use client";

import { useState } from "react";
import Link from "next/link";
import {
  ArrowSquareOut,
  CaretDown,
  Siren,
  UserSwitch,
} from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { WorkflowApprovalCard } from "@/components/workflows/workflow-approval-card";
import { dueLabel } from "@/lib/workflow-labels";
import { cn } from "@/lib/utils";
import type { WorkflowInstance } from "@/types/workflows";

type Props = {
  item: WorkflowInstance;
  onRefresh: () => void;
};

/**
 * Ligne de la file d'approbation. La décision se prend toujours dans la fiche détaillée : le serveur
 * exige la consultation du document et l'attestation, la ligne compacte ne propose donc pas de
 * boutons de décision directs.
 */
export function WorkflowPendingCompactRow({ item, onRefresh }: Props) {
  const [open, setOpen] = useState(false);

  return (
    <div className="space-y-3">
      <div className="flex flex-col gap-3 rounded-2xl border border-border bg-card p-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="min-w-0 flex-1 space-y-1">
          <p className="truncate font-medium text-foreground">
            {item.document_titre || `Document #${item.document_id}`}
          </p>
          <p className="truncate text-xs text-muted-foreground">
            {item.workflow_nom} · {item.etape_courante_nom || "—"} · #{item.id}
          </p>
          <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
            {item.en_retard && (
              <span className="rounded-full bg-destructive-soft px-2 py-0.5 font-medium text-destructive-soft-foreground">
                En retard
              </span>
            )}
            {item.echeance && !item.en_retard && (
              <span className="rounded-full bg-muted px-2 py-0.5 text-foreground">
                Échéance {dueLabel(item.echeance)}
              </span>
            )}
            {item.escalated_at && (
              <span className="inline-flex items-center gap-1 rounded-full bg-destructive-soft px-2 py-0.5 font-medium text-destructive-soft-foreground">
                <Siren className="h-3 w-3" weight="fill" /> Escaladée
              </span>
            )}
            {item.par_delegation && (
              <span className="inline-flex items-center gap-1 rounded-full bg-info-soft px-2 py-0.5 font-medium text-info-soft-foreground">
                <UserSwitch className="h-3 w-3" /> Par délégation
              </span>
            )}
            {item.round && item.round > 1 && (
              <span className="rounded-full bg-muted px-2 py-0.5 text-foreground">
                Tour {item.round}
              </span>
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" variant="outline" asChild className="gap-1">
            <Link
              href={`/documents/${item.document_id}`}
              target="_blank"
              rel="noopener noreferrer"
            >
              <ArrowSquareOut className="h-4 w-4" />
              Voir
            </Link>
          </Button>
          <Button
            size="sm"
            className="gap-1"
            aria-expanded={open}
            onClick={() => setOpen((v) => !v)}
          >
            Examiner et décider
            <CaretDown className={cn("h-4 w-4 transition-transform", open && "rotate-180")} />
          </Button>
        </div>
      </div>
      {open && <WorkflowApprovalCard item={item} onRefresh={onRefresh} />}
    </div>
  );
}
