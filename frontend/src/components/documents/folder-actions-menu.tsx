"use client";

import * as React from "react";
import { toast } from "sonner";
import {
  DotsThreeVertical,
  FolderOpen,
  PencilSimple,
  Trash,
  Tray,
  UploadSimple,
} from "@phosphor-icons/react";
import { useRouter } from "next/navigation";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useConfirm } from "@/components/feedback/confirm-provider";
import {
  FolderEditDialog,
  mapFolderError,
} from "@/components/documents/folder-edit-dialog";
import { FileRequestDialog } from "@/components/links/link-dialogs";
import { getApiErrorMessage } from "@/lib/api-error";
import { deleteFolder, updateFolder } from "@/services/documents.service";
import type { Folder } from "@/types/documents";

export function FolderActionsMenu({
  folder,
  onOpen,
  onChanged,
}: {
  folder: Folder;
  onOpen: () => void;
  onChanged: () => void;
}) {
  const router = useRouter();
  const confirm = useConfirm();
  const [editing, setEditing] = React.useState(false);
  const [requesting, setRequesting] = React.useState(false);
  const [name, setName] = React.useState(folder.name);
  const [description, setDescription] = React.useState(
    folder.description ?? "",
  );
  const [saving, setSaving] = React.useState(false);

  const save = async () => {
    setSaving(true);
    try {
      await updateFolder(folder.id, { name: name.trim(), description });
      toast.success("Dossier modifié");
      setEditing(false);
      onChanged();
    } catch (e: unknown) {
      toast.error(
        mapFolderError(getApiErrorMessage(e, "Modification impossible")),
      );
    } finally {
      setSaving(false);
    }
  };

  const remove = async () => {
    // La suppression d'un dossier emporte son contenu : toujours demander.
    const ok = await confirm({
      title: "Supprimer le dossier",
      description: `Supprimer « ${folder.name} » ?\nSes fichiers iront dans la corbeille et ses sous-dossiers seront supprimés.`,
      confirmLabel: "Supprimer",
      destructive: true,
    });
    if (!ok) return;
    try {
      await deleteFolder(folder.id, true);
      toast.success("Dossier supprimé");
      onChanged();
    } catch (e: unknown) {
      toast.error(
        mapFolderError(getApiErrorMessage(e, "Suppression impossible")),
      );
    }
  };

  return (
    <div
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-8 w-8 shrink-0 text-muted-foreground hover:text-foreground"
            aria-label={`Actions pour ${folder.name}`}
          >
            <DotsThreeVertical className="h-5 w-5" weight="bold" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-52">
          <DropdownMenuItem onSelect={onOpen}>
            <FolderOpen className="h-4 w-4" /> Ouvrir
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => router.push(`/importer?folder=${folder.id}`)}
          >
            <UploadSimple className="h-4 w-4" /> Importer ici
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => {
              setName(folder.name);
              setDescription(folder.description ?? "");
              setEditing(true);
            }}
          >
            <PencilSimple className="h-4 w-4" /> Renommer
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => setRequesting(true)}>
            <Tray className="h-4 w-4" /> Demander des fichiers
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem destructive onSelect={() => void remove()}>
            <Trash className="h-4 w-4" /> Supprimer
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {requesting && (
        <FileRequestDialog
          initialFolderId={folder.id}
          initialTitle={folder.name}
          onClose={() => setRequesting(false)}
        />
      )}
      <FolderEditDialog
        open={editing}
        title="Renommer le dossier"
        name={name}
        description={description}
        saving={saving}
        onNameChange={setName}
        onDescriptionChange={setDescription}
        onClose={() => setEditing(false)}
        onSave={() => void save()}
      />
    </div>
  );
}
