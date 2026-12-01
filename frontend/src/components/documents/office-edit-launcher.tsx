"use client";

import * as React from "react";
import { ArrowSquareOut, CornersOut, PencilLine, UserPlus } from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { DocumentOfficeEditor } from "@/components/documents/document-office-editor";
import { InviteEditDialog } from "@/components/documents/document-action-dialogs";
import { canEditOfficeDocument } from "@/lib/office-document";
import { useAuthStore } from "@/store/auth-store";
import type { Document } from "@/types/documents";

/** Ouvre l'éditeur en grand : nouvel onglet, grande fenêtre, ou invitation de co-éditeurs. */
export function OfficeEditLauncher({
  doc,
  onChanged,
}: {
  doc: Document;
  onChanged: () => void;
}) {
  const { user } = useAuthStore();
  const [modal, setModal] = React.useState(false);
  const [inviting, setInviting] = React.useState(false);
  const gate = canEditOfficeDocument({ ...doc, capabilities: user?.capabilities });
  const url = `/documents/${doc.id}/editer`;

  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">
        {gate.ok
          ? "Modifiez le document à plusieurs, en direct. L'édition s'ouvre en grand pour travailler confortablement."
          : `${gate.reason ?? ""} Vous pouvez l'ouvrir en lecture seule.`}
      </p>
      <div className="flex flex-wrap gap-2">
        <Button
          className="gap-1.5"
          onClick={() => window.open(url, "_blank", "noopener")}
        >
          <ArrowSquareOut className="h-4 w-4" />
          {gate.ok ? "Éditer dans un nouvel onglet" : "Ouvrir dans un nouvel onglet"}
        </Button>
        <Button variant="outline" className="gap-1.5" onClick={() => setModal(true)}>
          <CornersOut className="h-4 w-4" /> Éditer en grand ici
        </Button>
        {gate.ok && (
          <Button variant="outline" className="gap-1.5" onClick={() => setInviting(true)}>
            <UserPlus className="h-4 w-4" /> Inviter à collaborer
          </Button>
        )}
      </div>
      {modal && (
        <Dialog open onOpenChange={(o) => !o && setModal(false)}>
          <DialogContent className="flex h-[94dvh] w-[min(98vw,96rem)] max-w-none flex-col">
            <div className="flex items-center gap-2 border-b border-border px-4 py-2 pr-12">
              <PencilLine className="h-4 w-4" />
              <DialogTitle className="truncate text-sm">{doc.titre}</DialogTitle>
              <DialogDescription className="sr-only">
                Éditeur de document en plein écran
              </DialogDescription>
              {gate.ok && (
                <Button size="sm" variant="outline" className="ml-auto gap-1.5" onClick={() => setInviting(true)}>
                  <UserPlus className="h-4 w-4" /> Inviter
                </Button>
              )}
            </div>
            <div className="min-h-0 flex-1 p-3">
              <DocumentOfficeEditor doc={doc} fill onSaved={onChanged} />
            </div>
          </DialogContent>
        </Dialog>
      )}
      {inviting && (
        <InviteEditDialog doc={doc} onClose={() => setInviting(false)} onDone={onChanged} />
      )}
    </div>
  );
}
