"use client";

import { useState } from "react";
import { toast } from "sonner";
import { Copy } from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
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
  createExternalShare,
  createFileRequest,
  depositLink,
  shareLink,
} from "@/services/external-links.service";

export async function copyLink(url: string) {
  try {
    await navigator.clipboard.writeText(url);
    toast.success("Lien copié");
  } catch {
    // Presse-papiers indisponible (HTTP hors localhost) : copie manuelle.
    toast.message("Copiez le lien", { description: url, duration: 15000 });
  }
}

/** Date saisie → fin de journée locale. */
const endOfDay = (date: string) =>
  date ? new Date(`${date}T23:59:59`).toISOString() : undefined;
const today = () => new Date().toLocaleDateString("en-CA");

function LinkDialog({
  title,
  description,
  canSubmit,
  create,
  onClose,
  onCreated,
  children,
}: {
  title: string;
  description: string;
  canSubmit: boolean;
  create: () => Promise<string>;
  onClose: () => void;
  onCreated?: () => void;
  children: React.ReactNode;
}) {
  const [busy, setBusy] = useState(false);
  const [url, setUrl] = useState<string | null>(null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canSubmit || busy) return;
    setBusy(true);
    try {
      setUrl(await create());
      onCreated?.();
    } catch (err) {
      toast.error(getApiErrorMessage(err, "Création du lien impossible"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        {url ? (
          <>
            <div className="flex gap-2 px-6 pb-5">
              <Input
                readOnly
                value={url}
                aria-label="Lien créé"
                onFocus={(e) => e.target.select()}
              />
              <Button
                type="button"
                className="gap-1.5"
                onClick={() => void copyLink(url)}
              >
                <Copy className="h-4 w-4" /> Copier
              </Button>
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                Fermer
              </Button>
            </DialogFooter>
          </>
        ) : (
          <form onSubmit={submit}>
            <div className="flex max-h-[55vh] flex-col gap-3 overflow-y-auto px-6 pb-5">
              {children}
            </div>
            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                onClick={onClose}
                disabled={busy}
              >
                Annuler
              </Button>
              <Button type="submit" disabled={!canSubmit || busy}>
                {busy ? "Création…" : "Créer le lien"}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

function PasswordAndExpiry({
  password,
  setPassword,
  expires,
  setExpires,
}: {
  password: string;
  setPassword: (v: string) => void;
  expires: string;
  setExpires: (v: string) => void;
}) {
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="newLinkPassword">Mot de passe (facultatif)</Label>
        <Input
          id="newLinkPassword"
          type="password"
          autoComplete="new-password"
          value={password}
          maxLength={72}
          onChange={(e) => setPassword(e.target.value)}
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="newLinkExpiry">Expire le (facultatif)</Label>
        <Input
          id="newLinkExpiry"
          type="date"
          min={today()}
          value={expires}
          onChange={(e) => setExpires(e.target.value)}
        />
      </div>
    </div>
  );
}

export function ExternalShareDialog({
  documentId,
  documentTitle,
  onClose,
  onCreated,
}: {
  documentId: number;
  documentTitle: string;
  onClose: () => void;
  onCreated?: () => void;
}) {
  const [allowDownload, setAllowDownload] = useState(true);
  const [password, setPassword] = useState("");
  const [expires, setExpires] = useState("");
  const [max, setMax] = useState("");
  return (
    <LinkDialog
      title="Lien de partage externe"
      description={`Toute personne disposant du lien pourra consulter « ${documentTitle} », sans compte.`}
      canSubmit
      onClose={onClose}
      onCreated={onCreated}
      create={async () => {
        const share = await createExternalShare({
          document_id: documentId,
          permissions: allowDownload ? ["preview", "download"] : ["preview"],
          password: password || undefined,
          expires_at: endOfDay(expires),
          max_downloads: allowDownload && max ? Number(max) : undefined,
        });
        return shareLink(share.token);
      }}
    >
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={allowDownload}
          onChange={(e) => setAllowDownload(e.target.checked)}
        />
        Autoriser le téléchargement
      </label>
      <PasswordAndExpiry {...{ password, setPassword, expires, setExpires }} />
      {allowDownload && (
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="maxDownloads">
            Nombre maximal de téléchargements (facultatif)
          </Label>
          <Input
            id="maxDownloads"
            type="number"
            min={1}
            value={max}
            onChange={(e) => setMax(e.target.value)}
          />
        </div>
      )}
    </LinkDialog>
  );
}

export function FileRequestDialog({
  initialFolderId,
  initialTitle = "",
  onClose,
  onCreated,
}: {
  initialFolderId?: number;
  initialTitle?: string;
  onClose: () => void;
  onCreated?: () => void;
}) {
  const [title, setTitle] = useState(initialTitle);
  const [description, setDescription] = useState("");
  const [folder, setFolder] = useState(
    initialFolderId ? String(initialFolderId) : "",
  );
  const [maxFiles, setMaxFiles] = useState("10");
  const [maxSize, setMaxSize] = useState("100");
  const [password, setPassword] = useState("");
  const [expires, setExpires] = useState("");
  const [notify, setNotify] = useState(true);
  return (
    <LinkDialog
      title="Demander des fichiers"
      description="Une personne sans compte pourra déposer des fichiers dans votre espace. Les exécutables et les pages web sont refusés."
      canSubmit={
        title.trim().length > 0 && Number(maxFiles) >= 1 && Number(maxSize) >= 1
      }
      onClose={onClose}
      onCreated={onCreated}
      create={async () => {
        const request = await createFileRequest({
          title: title.trim(),
          description: description.trim() || undefined,
          folder_id: folder ? Number(folder) : undefined,
          max_files: Number(maxFiles),
          max_file_size_mb: Number(maxSize),
          password: password || undefined,
          expires_at: endOfDay(expires),
          notify_on_upload: notify,
        });
        return depositLink(request.token);
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="requestTitle">Titre</Label>
        <Input
          id="requestTitle"
          value={title}
          maxLength={255}
          onChange={(e) => setTitle(e.target.value)}
          placeholder="Ex. Pièces du dossier fournisseur"
          autoFocus
        />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="requestDesc">Consignes (facultatif)</Label>
        <Input
          id="requestDesc"
          value={description}
          onChange={(e) => setDescription(e.target.value)}
        />
      </div>
      <FolderPicker value={folder} onChange={setFolder} />
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="maxFiles">Nombre de fichiers</Label>
          <Input
            id="maxFiles"
            type="number"
            min={1}
            value={maxFiles}
            onChange={(e) => setMaxFiles(e.target.value)}
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="maxSize">Taille par fichier (Mo)</Label>
          <Input
            id="maxSize"
            type="number"
            min={1}
            max={5120}
            value={maxSize}
            onChange={(e) => setMaxSize(e.target.value)}
          />
        </div>
      </div>
      <PasswordAndExpiry {...{ password, setPassword, expires, setExpires }} />
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={notify}
          onChange={(e) => setNotify(e.target.checked)}
        />
        Me prévenir à chaque dépôt
      </label>
    </LinkDialog>
  );
}
