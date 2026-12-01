"use client";

import * as React from "react";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeft, UserPlus, UsersThree } from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { ErrorBanner } from "@/components/layout/error-banner";
import { DocumentOfficeEditor } from "@/components/documents/document-office-editor";
import { InviteEditDialog } from "@/components/documents/document-action-dialogs";
import { getApiErrorMessage } from "@/lib/api-error";
import { getDocument } from "@/services/collaboration.service";
import { getEditSession } from "@/services/edit-session.service";

/** Éditeur plein écran (onglet dédié) avec la liste des co-éditeurs et l'invitation. */
export default function EditerDocumentPage() {
  const router = useRouter();
  const params = useParams<{ id: string }>();
  const docId = Number(params.id);
  const [inviting, setInviting] = React.useState(false);

  const doc = useQuery({
    queryKey: ["document", docId],
    queryFn: () => getDocument(docId),
    enabled: Number.isFinite(docId),
  });
  const session = useQuery({
    queryKey: ["edit-session", docId],
    queryFn: () => getEditSession(docId),
    refetchInterval: 10_000,
  });

  const close = () => {
    // Un onglet ouvert depuis la fiche se referme ; sinon on revient à la fiche.
    window.close();
    window.setTimeout(() => router.push(`/documents/${docId}`), 150);
  };

  const editors = session.data?.editors ?? [];
  const d = doc.data;

  return (
    <>
      <header className="flex flex-wrap items-center gap-3 border-b border-border bg-card px-4 py-2">
        <Button variant="ghost" size="sm" onClick={close} className="gap-1.5">
          <ArrowLeft className="h-4 w-4" /> Fermer l&apos;édition
        </Button>
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm font-semibold">{d?.titre ?? "Document"}</p>
          <p className="truncate text-xs text-muted-foreground">
            Chaque session d&apos;édition produit une seule version
            {" · "}
            <Link className="underline-offset-2 hover:underline" href={`/documents/${docId}`} target="_blank">
              Fiche du document
            </Link>
          </p>
        </div>
        <div
          className="flex items-center gap-1.5 text-sm text-muted-foreground"
          aria-live="polite"
          title={editors.map((e) => e.name).join(", ")}
        >
          <UsersThree className="h-4 w-4" />
          {editors.length === 0
            ? "Personne d'autre"
            : editors.length === 1
              ? editors[0].name
              : `${editors.length} personnes : ${editors.map((e) => e.name).join(", ")}`}
        </div>
        {d?.can_write !== false && (
          <Button size="sm" className="gap-1.5" onClick={() => setInviting(true)}>
            <UserPlus className="h-4 w-4" /> Inviter
          </Button>
        )}
      </header>
      <main className="min-h-0 flex-1 p-3">
        {doc.isLoading ? (
          <Skeleton className="h-full w-full" />
        ) : doc.isError || !d ? (
          <ErrorBanner message={getApiErrorMessage(doc.error, "Document introuvable")} />
        ) : (
          <DocumentOfficeEditor doc={d} fill />
        )}
      </main>
      {inviting && d && (
        <InviteEditDialog doc={d} onClose={() => setInviting(false)} onDone={() => void session.refetch()} />
      )}
    </>
  );
}
