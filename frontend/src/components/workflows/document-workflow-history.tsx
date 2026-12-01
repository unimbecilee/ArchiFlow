"use client";

import * as React from "react";
import Link from "next/link";
import { PagePanel } from "@/components/layout/page-panel";
import { ListSkeleton } from "@/components/layout/list-skeleton";
import { WorkflowHistoryList } from "@/components/workflows/workflow-history-list";
import {
  getDocumentWorkflowHistory,
  type HistoryEntry,
} from "@/services/workflow-history.service";

/** Historique des validations d'un document, sur sa fiche. `refreshKey` force le rechargement. */
export function DocumentWorkflowHistory({
  docId,
  refreshKey,
}: {
  docId: number;
  refreshKey?: string | number;
}) {
  const [rows, setRows] = React.useState<HistoryEntry[] | null>(null);
  const [failed, setFailed] = React.useState(false);

  React.useEffect(() => {
    let alive = true;
    setFailed(false);
    getDocumentWorkflowHistory(docId)
      .then((r) => alive && setRows(r))
      .catch(() => alive && setFailed(true));
    return () => {
      alive = false;
    };
  }, [docId, refreshKey]);

  return (
    <PagePanel
      title="Historique des validations"
      subtitle={
        rows
          ? rows.length === 0
            ? "Aucune validation pour ce document"
            : `${rows.length} événement${rows.length > 1 ? "s" : ""}, du plus récent au plus ancien`
          : "Chargement…"
      }
    >
      {failed ? (
        <p className="text-sm text-destructive">Historique indisponible pour le moment.</p>
      ) : !rows ? (
        <ListSkeleton rows={3} />
      ) : (
        <div className="space-y-3">
          <WorkflowHistoryList
            entries={rows}
            showDocument={false}
            empty="Ce document n'a pas encore été soumis à validation."
          />
          {rows.length > 0 && (
            <Link
              href="/workflows/historique"
              className="inline-block text-xs font-medium text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
            >
              Voir l&apos;historique de tous les circuits
            </Link>
          )}
        </div>
      )}
    </PagePanel>
  );
}
