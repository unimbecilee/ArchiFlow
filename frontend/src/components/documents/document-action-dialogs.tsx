"use client";

import * as React from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FolderPicker } from "@/components/documents/folder-picker";
import { getApiErrorMessage } from "@/lib/api-error";
import {
  shareDocument,
  uploadVersion,
} from "@/services/collaboration.service";
import {
  moveDocument,
  updateDocument,
  updateDocumentClassification,
} from "@/services/documents.service";
import {
  startValidation,
  startWorkflow,
} from "@/services/workflows.service";
import type { Document } from "@/types/documents";

type BaseProps = {
  doc: Document;
  onClose: () => void;
  onDone: () => void;
};

/** Cadre commun : envoi unique, message d'erreur du serveur, fermeture au succès. */
function ActionDialog({
  title,
  description,
  submitLabel,
  canSubmit = true,
  success,
  failure,
  action,
  onClose,
  onDone,
  children,
}: {
  title: string;
  description?: string;
  submitLabel: string;
  canSubmit?: boolean;
  success: string;
  failure: string;
  action: () => Promise<unknown>;
  onClose: () => void;
  onDone: () => void;
  children: React.ReactNode;
}) {
  const [busy, setBusy] = React.useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy || !canSubmit) return;
    setBusy(true);
    try {
      await action();
      toast.success(success);
      onDone();
      onClose();
    } catch (err: unknown) {
      toast.error(getApiErrorMessage(err, failure));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          {description && (
            <DialogDescription>{description}</DialogDescription>
          )}
        </DialogHeader>
        <form onSubmit={submit}>
          <div className="flex flex-col gap-3 px-6 pb-5">{children}</div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={onClose}
              disabled={busy}
            >
              Annuler
            </Button>
            <Button type="submit" disabled={busy || !canSubmit}>
              {busy ? "Envoi…" : submitLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function PropertiesDialog({ doc, onClose, onDone }: BaseProps) {
  const [titre, setTitre] = React.useState(doc.titre);
  const [description, setDescription] = React.useState(doc.description ?? "");
  const [classification, setClassification] = React.useState(
    doc.classification || "INTERNE",
  );
  const [department, setDepartment] = React.useState(doc.department ?? "");

  return (
    <ActionDialog
      title="Renommer et propriétés"
      description={doc.file_name}
      submitLabel="Enregistrer"
      canSubmit={titre.trim().length > 0}
      success="Document mis à jour"
      failure="Modification impossible"
      onClose={onClose}
      onDone={onDone}
      action={async () => {
        if (doc.can_write) {
          await updateDocument(doc.id, {
            titre: titre.trim(),
            description: description.trim(),
          });
        }
        const classChanged =
          classification !== (doc.classification || "INTERNE") ||
          department.trim() !== (doc.department ?? "");
        if (doc.can_classify && classChanged) {
          await updateDocumentClassification(doc.id, {
            classification,
            department: department.trim(),
          });
        }
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="docTitle">Titre</Label>
        <Input
          id="docTitle"
          value={titre}
          maxLength={255}
          disabled={!doc.can_write}
          onChange={(e) => setTitre(e.target.value)}
          autoFocus
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="docDesc">Description</Label>
        <Textarea
          id="docDesc"
          rows={3}
          maxLength={2000}
          value={description}
          disabled={!doc.can_write}
          onChange={(e) => setDescription(e.target.value)}
        />
      </div>
      {doc.can_classify && (
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="docClass">Classification</Label>
            <Select
              id="docClass"
              value={classification}
              onChange={(e) => setClassification(e.target.value)}
            >
              <option value="PUBLIC">PUBLIC</option>
              <option value="INTERNE">INTERNE</option>
              <option value="CONFIDENTIEL">CONFIDENTIEL</option>
            </Select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="docDept">Département</Label>
            <Input
              id="docDept"
              value={department}
              maxLength={128}
              onChange={(e) => setDepartment(e.target.value)}
            />
          </div>
        </div>
      )}
    </ActionDialog>
  );
}

export function MoveDialog({ doc, onClose, onDone }: BaseProps) {
  const current = doc.folder_id ?? doc.dossier_id ?? null;
  const [folderId, setFolderId] = React.useState(
    current == null ? "" : String(current),
  );
  return (
    <ActionDialog
      title="Déplacer le document"
      description={doc.titre}
      submitLabel="Déplacer"
      success="Document déplacé"
      failure="Déplacement impossible"
      onClose={onClose}
      onDone={onDone}
      action={() =>
        moveDocument(doc.id, folderId === "" ? null : Number(folderId))
      }
    >
      <FolderPicker value={folderId} onChange={setFolderId} />
    </ActionDialog>
  );
}

const SHARE_PERMISSIONS = [
  { id: "download", label: "Télécharger" },
  { id: "commentaire", label: "Commenter" },
  { id: "modification", label: "Modifier (nouvelles versions)" },
  { id: "partage", label: "Repartager" },
];

export function ShareDialog({ doc, onClose, onDone }: BaseProps) {
  const [email, setEmail] = React.useState("");
  const [message, setMessage] = React.useState("");
  const [perms, setPerms] = React.useState<Set<string>>(
    () => new Set(["download", "commentaire"]),
  );
  return (
    <ActionDialog
      title="Partager le document"
      description="Le destinataire doit avoir un compte ArchiFlow. Il reçoit une notification et un e-mail."
      submitLabel="Partager"
      canSubmit={email.trim().length > 3}
      success="Document partagé"
      failure="Partage impossible"
      onClose={onClose}
      onDone={onDone}
      action={() =>
        shareDocument(doc.id, {
          email: email.trim(),
          message: message.trim(),
          permissions: ["lecture", ...Array.from(perms)],
        })
      }
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="shareTo">E-mail du destinataire</Label>
        <Input
          id="shareTo"
          type="email"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          autoFocus
        />
      </div>
      <fieldset className="grid gap-1.5 sm:grid-cols-2">
        <legend className="mb-1 text-sm font-medium">Droits accordés</legend>
        <label className="flex items-center gap-2 text-sm text-muted-foreground">
          <input type="checkbox" checked disabled /> Lire
        </label>
        {SHARE_PERMISSIONS.map((p) => (
          <label key={p.id} className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={perms.has(p.id)}
              onChange={() =>
                setPerms((prev) => {
                  const next = new Set(prev);
                  if (next.has(p.id)) next.delete(p.id);
                  else next.add(p.id);
                  return next;
                })
              }
            />
            {p.label}
          </label>
        ))}
      </fieldset>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="shareMsg">Message (facultatif)</Label>
        <Input
          id="shareMsg"
          value={message}
          onChange={(e) => setMessage(e.target.value)}
        />
      </div>
    </ActionDialog>
  );
}

export function VersionDialog({ doc, onClose, onDone }: BaseProps) {
  const [file, setFile] = React.useState<File | null>(null);
  const [comment, setComment] = React.useState("");
  return (
    <ActionDialog
      title="Nouvelle version"
      description={doc.titre}
      submitLabel="Déposer la version"
      canSubmit={file != null}
      success="Nouvelle version enregistrée"
      failure="Envoi de la version impossible"
      onClose={onClose}
      onDone={onDone}
      action={() => uploadVersion(doc.id, file!, comment.trim() || undefined)}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="newVersionFile">Fichier</Label>
        <Input
          id="newVersionFile"
          type="file"
          onChange={(e) => setFile(e.target.files?.[0] ?? null)}
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="newVersionComment">Commentaire (facultatif)</Label>
        <Input
          id="newVersionComment"
          value={comment}
          onChange={(e) => setComment(e.target.value)}
        />
      </div>
    </ActionDialog>
  );
}

/** workflowId absent : le serveur choisit le circuit selon la classification. */
export function StartWorkflowDialog({
  doc,
  workflowId,
  workflowName,
  workflowDescription,
  onClose,
  onDone,
}: BaseProps & {
  workflowId?: number;
  workflowName: string;
  workflowDescription?: string;
}) {
  const [comment, setComment] = React.useState("");
  const queryClient = useQueryClient();
  return (
    <ActionDialog
      title={`Lancer : ${workflowName}`}
      description={workflowDescription || doc.titre}
      submitLabel="Lancer le circuit"
      success="Document soumis au circuit"
      failure="Lancement du circuit impossible"
      onClose={onClose}
      onDone={() => {
        void queryClient.invalidateQueries({ queryKey: ["dashboard-stats"] });
        onDone();
      }}
      action={() => {
        const note = comment.trim() || undefined;
        return workflowId
          ? startWorkflow(workflowId, doc.id, note)
          : startValidation(doc.id, note);
      }}
    >
      <p className="text-sm text-foreground">
        Document : <span className="font-medium">{doc.titre}</span>
      </p>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="wfComment">Message aux approbateurs (facultatif)</Label>
        <Textarea
          id="wfComment"
          rows={3}
          value={comment}
          onChange={(e) => setComment(e.target.value)}
        />
      </div>
    </ActionDialog>
  );
}

export function InviteEditDialog({ doc, onClose, onDone }: BaseProps) {
  const [email, setEmail] = React.useState("");
  const [message, setMessage] = React.useState("");
  return (
    <ActionDialog
      title="Inviter à co-éditer"
      description="La personne reçoit une notification avec un lien direct vers l'éditeur. Elle obtient les droits de lecture, de commentaire et de modification sur ce document."
      submitLabel="Envoyer l'invitation"
      canSubmit={email.trim().length > 3}
      success="Invitation envoyée"
      failure="Invitation impossible"
      onClose={onClose}
      onDone={onDone}
      action={() =>
        shareDocument(doc.id, {
          email: email.trim(),
          message: message.trim(),
          edit_invite: true,
        })
      }
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="inviteTo">E-mail de la personne (compte ArchiFlow)</Label>
        <Input
          id="inviteTo"
          type="email"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          autoFocus
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="inviteMsg">Message (facultatif)</Label>
        <Input
          id="inviteMsg"
          value={message}
          onChange={(e) => setMessage(e.target.value)}
        />
      </div>
    </ActionDialog>
  );
}
