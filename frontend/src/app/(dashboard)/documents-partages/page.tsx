"use client";

import { useCallback, useEffect, useState } from "react";
import {
  ShareNetwork,
  ArrowsClockwise,
  FileText,
} from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { PageFrame } from "@/components/layout/page-frame";
import { PageHeader } from "@/components/layout/page-header";
import { PagePanel } from "@/components/layout/page-panel";
import { ListSkeleton } from "@/components/layout/list-skeleton";
import { ErrorBanner } from "@/components/layout/error-banner";
import { EmptyState } from "@/components/layout/empty-state";
import { CrudDataView } from "@/components/crud";
import { DocumentActionsMenu } from "@/components/documents/document-actions-menu";
import type { SharedDocument } from "@/types/collaboration";
import type { Document } from "@/types/documents";
import { sharedDocumentForPreview } from "@/lib/document-quick-preview";
import { DocumentQuickPreview } from "@/components/documents/document-quick-preview";
import { useNotifications } from "@/context/notification-context";
import { getSharedWithMe } from "@/services/collaboration.service";

export default function DocumentsPartagesPage() {
  const { unreadShares } = useNotifications();
  const [previewDoc, setPreviewDoc] = useState<Document | null>(null);
  const [docs, setDocs] = useState<SharedDocument[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    setError(null);
    try {
      setDocs(await getSharedWithMe());
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Erreur chargement");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  return (
    <PageFrame>
      <PageHeader
        title="Documents partagés"
        description="Fichiers que d’autres personnes ont partagés avec vous."
        icon={<ShareNetwork className="h-5 w-5" weight="duotone" />}
        badge={
          unreadShares > 0 ? (
            <span className="rounded-full bg-info-soft px-2 py-0.5 text-xs font-medium text-info-soft-foreground ring-1 ring-info/20">
              {unreadShares === 1 ? "1 non lu" : `${unreadShares} non lus`}
            </span>
          ) : undefined
        }
        actions={
          <Button
            variant="outline"
            size="sm"
            onClick={load}
            className="gap-1.5"
          >
            <ArrowsClockwise className="h-4 w-4" />
            Actualiser
          </Button>
        }
      />
      {error && <ErrorBanner message={error} />}
      <PagePanel
        title="Reçus"
        subtitle={
          loading
            ? "Chargement…"
            : `${docs.length === 1 ? "1 document" : `${docs.length} documents`} · clic pour l’aperçu`
        }
      >
        {loading ? (
          <ListSkeleton />
        ) : docs.length === 0 ? (
          <EmptyState
            title="Aucun partage pour le moment"
            description="Lorsqu’un collègue partagera un document, il apparaîtra ici."
            icon={<ShareNetwork className="h-6 w-6" weight="duotone" />}
          />
        ) : (
          <CrudDataView
            items={docs}
            getItemId={(d) => d.id}
            storageKey="archiflow-shared-view"
            renderRowActions={(doc) => (
              <DocumentActionsMenu
                doc={sharedDocumentForPreview(doc)}
                sharedPermissions={doc.permissions}
                onChanged={load}
                onPreview={() =>
                  setPreviewDoc(sharedDocumentForPreview(doc))
                }
              />
            )}
            selectable={false}
            onRowClick={(doc) => setPreviewDoc(sharedDocumentForPreview(doc))}
            columns={[
              {
                id: "doc",
                header: "Document",
                cell: (doc) => (
                  <div className="flex min-w-0 items-start gap-3">
                    <span className="icon-well h-9 w-9">
                      <FileText className="h-4 w-4" weight="duotone" />
                    </span>
                    <div className="min-w-0">
                      <p className="truncate font-medium text-foreground">
                        {doc.titre}
                      </p>
                      <p className="text-xs text-muted-foreground">
                        {doc.taille_formatee || doc.taille} ·{" "}
                        {doc.permissions?.join(", ") || "lecture"}
                      </p>
                    </div>
                  </div>
                ),
              },
              {
                id: "date",
                header: "Partage",
                hideOnMobile: true,
                cell: (doc) => (
                  <span className="text-xs text-muted-foreground">
                    {new Date(doc.date_partage).toLocaleDateString("fr-FR")}
                  </span>
                ),
              },
            ]}
            renderGridCard={(doc) => (
              <div className="space-y-2">
                <span className="icon-well">
                  <FileText className="h-5 w-5" weight="duotone" />
                </span>
                <p className="font-medium text-foreground">{doc.titre}</p>
                <p className="text-xs text-muted-foreground">
                  {doc.permissions?.join(", ") || "lecture"}
                </p>
                <p className="text-xs text-muted-foreground">
                  {new Date(doc.date_partage).toLocaleDateString("fr-FR")}
                </p>
              </div>
            )}
          />
        )}
      </PagePanel>
      <DocumentQuickPreview
        doc={previewDoc}
        onClose={() => setPreviewDoc(null)}
      />
    </PageFrame>
  );
}
