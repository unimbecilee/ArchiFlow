"use client";

import * as React from "react";
import { useRouter } from "next/navigation";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  ArrowSquareOut,
  CaretLeft,
  ChatCircle,
  CheckCircle,
  ClockCounterClockwise,
  DotsThreeVertical,
  DownloadSimple,
  Eye,
  FolderSimple,
  GitBranch,
  LinkSimple,
  Lock,
  LockOpen,
  PencilSimple,
  ShareNetwork,
  Star,
  Trash,
  UploadSimple,
  XCircle,
} from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuPortal,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useConfirm } from "@/components/feedback/confirm-provider";
import {
  MoveDialog,
  PropertiesDialog,
  ShareDialog,
  StartWorkflowDialog,
  VersionDialog,
} from "@/components/documents/document-action-dialogs";
import { ExternalShareDialog } from "@/components/links/link-dialogs";
import { getApiErrorMessage } from "@/lib/api-error";
import { getDocument } from "@/services/collaboration.service";
import {
  deleteDocument,
  downloadDocumentFile,
  lockDocument,
  restoreDocument,
  unlockDocument,
} from "@/services/documents.service";
import {
  addFavorite,
  getFavoriteStatus,
  removeFavorite,
} from "@/services/favorites.service";
import {
  cancelInstance,
  getPendingApprovals,
  getValidationContext,
  listWorkflows,
  resubmitInstance,
} from "@/services/workflows.service";
import { useAuthStore } from "@/store/auth-store";
import type { Document } from "@/types/documents";
import type { ValidationContext } from "@/types/workflows";

type DialogState =
  | { kind: "properties" | "move" | "share" | "version" | "external" }
  | { kind: "workflow"; id?: number; name: string; description?: string }
  | null;

type DocumentActionsMenuProps = {
  doc: Document;
  /** Droits reçus en partage (liste « Partagés avec moi »). */
  sharedPermissions?: string[];
  onChanged?: () => void;
  onDeleted?: () => void;
  onPreview?: () => void;
  /** Masque « Ouvrir » sur la fiche du document. */
  hideOpen?: boolean;
  className?: string;
};

/** Menu « trois points » d'un document : gestion, partage et circuits de validation. */
export function DocumentActionsMenu({
  doc: initial,
  sharedPermissions,
  onChanged,
  onDeleted,
  onPreview,
  hideOpen,
  className,
}: DocumentActionsMenuProps) {
  const router = useRouter();
  const confirm = useConfirm();
  const queryClient = useQueryClient();
  const user = useAuthStore((s) => s.user);
  const [open, setOpen] = React.useState(false);
  const [dialog, setDialog] = React.useState<DialogState>(null);
  // Écran étroit : un sous-menu latéral sortirait de l'écran.
  const [compact, setCompact] = React.useState(false);
  const [showWorkflow, setShowWorkflow] = React.useState(false);
  const id = initial.id;

  // Les listes ne portent pas tous les champs : l'état réel est lu à l'ouverture.
  const fresh = { staleTime: 0, gcTime: 60_000 };
  const detail = useQuery({
    queryKey: ["document-actions", id],
    queryFn: () => getDocument(id),
    enabled: open,
    ...fresh,
  });
  const favorite = useQuery({
    queryKey: ["document-favorite", id],
    queryFn: () => getFavoriteStatus(id),
    enabled: open,
    ...fresh,
  });
  const doc: Document = { ...initial, ...detail.data };

  const isAdmin = user?.role === "admin";
  const isOwner = user != null && doc.owner_id === user.id;
  const manages = isOwner || isAdmin;
  const canWrite = manages || Boolean(doc.can_write);
  const canShare = manages || Boolean(sharedPermissions?.includes("partage"));
  const inValidation = doc.status === "EN_VALIDATION";
  const ready = detail.data != null;

  const changed = () => {
    void queryClient.invalidateQueries({ queryKey: ["document-actions", id] });
    void queryClient.invalidateQueries({
      queryKey: ["validation-context", id],
    });
    onChanged?.();
  };

  const run = async (
    action: () => Promise<unknown>,
    success: string | null,
    failure: string,
  ) => {
    try {
      await action();
      if (success) toast.success(success);
      changed();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, failure));
    }
  };

  const remove = async () => {
    const ok = await confirm({
      title: "Supprimer le document",
      description: `« ${doc.titre} » sera déplacé dans la corbeille.`,
      confirmLabel: "Supprimer",
      destructive: true,
    });
    if (!ok) return;
    try {
      await deleteDocument(id);
      toast.success("Document déplacé vers la corbeille", {
        action: {
          label: "Annuler",
          onClick: () =>
            void run(
              () => restoreDocument(id),
              "Document restauré",
              "Restauration impossible",
            ),
        },
      });
      (onDeleted ?? onChanged)?.();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Suppression impossible"));
    }
  };

  const workflowItems = open ? (
    <WorkflowItems
      doc={doc}
      ready={ready}
      isOwner={isOwner}
      isAdmin={isAdmin}
      onStart={(w) => setDialog({ kind: "workflow", ...w })}
      onNewVersion={() => setDialog({ kind: "version" })}
      run={run}
    />
  ) : null;

  return (
    // Les événements des portails remontent dans l'arbre React : on les retient ici
    // pour ne pas déclencher le clic de la ligne.
    <div
      className={className}
      onClick={(e) => e.stopPropagation()}
      onKeyDown={(e) => e.stopPropagation()}
    >
      <DropdownMenu
        modal={false}
        open={open}
        onOpenChange={(next) => {
          if (next) {
            setCompact(window.matchMedia("(max-width: 639px)").matches);
            setShowWorkflow(false);
          }
          setOpen(next);
        }}
      >
        <DropdownMenuTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-8 w-8 shrink-0 text-muted-foreground hover:text-foreground"
            aria-label={`Actions pour ${initial.titre}`}
          >
            <DotsThreeVertical className="h-5 w-5" weight="bold" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          collisionPadding={8}
          className="max-h-[var(--radix-dropdown-menu-content-available-height)] w-60 overflow-y-auto"
        >
          {compact && showWorkflow ? (
            <>
              <DropdownMenuItem
                onSelect={(e) => {
                  e.preventDefault();
                  setShowWorkflow(false);
                }}
              >
                <CaretLeft className="h-4 w-4" /> Toutes les actions
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              {workflowItems}
            </>
          ) : (
            <>
              {!hideOpen && (
                <DropdownMenuItem
                  onSelect={() => router.push(`/documents/${id}`)}
                >
                  <ArrowSquareOut className="h-4 w-4" /> Ouvrir
                </DropdownMenuItem>
              )}
              {onPreview && (
                <DropdownMenuItem onSelect={onPreview}>
                  <Eye className="h-4 w-4" /> Aperçu rapide
                </DropdownMenuItem>
              )}
              <DropdownMenuItem
                onSelect={() =>
                  void downloadDocumentFile(
                    id,
                    doc.file_name || doc.titre,
                  ).catch((e: unknown) =>
                    toast.error(
                      getApiErrorMessage(e, "Téléchargement impossible"),
                    ),
                  )
                }
              >
                <DownloadSimple className="h-4 w-4" /> Télécharger
              </DropdownMenuItem>
              <DropdownMenuItem
                disabled={favorite.data === undefined}
                onSelect={() =>
                  void run(
                    async () => {
                      if (favorite.data) await removeFavorite(id);
                      else await addFavorite(id);
                      await queryClient.invalidateQueries({
                        queryKey: ["document-favorite", id],
                      });
                    },
                    favorite.data ? "Retiré des favoris" : "Ajouté aux favoris",
                    "Impossible de mettre à jour le favori",
                  )
                }
              >
                <Star
                  className="h-4 w-4"
                  weight={favorite.data ? "fill" : "regular"}
                />
                {favorite.data ? "Retirer des favoris" : "Ajouter aux favoris"}
              </DropdownMenuItem>

              <DropdownMenuSeparator />
              {!ready && (
                <DropdownMenuItem disabled>
                  {detail.isError ? "Actions indisponibles" : "Chargement…"}
                </DropdownMenuItem>
              )}
              {ready && (doc.can_write || doc.can_classify) && (
                <DropdownMenuItem
                  onSelect={() => setDialog({ kind: "properties" })}
                >
                  <PencilSimple className="h-4 w-4" /> Renommer / propriétés
                </DropdownMenuItem>
              )}
              {ready && canWrite && (
                <DropdownMenuItem
                  disabled={inValidation}
                  onSelect={() => setDialog({ kind: "version" })}
                >
                  <UploadSimple className="h-4 w-4" /> Nouvelle version
                </DropdownMenuItem>
              )}
              {ready && manages && (
                <DropdownMenuItem onSelect={() => setDialog({ kind: "move" })}>
                  <FolderSimple className="h-4 w-4" /> Déplacer
                </DropdownMenuItem>
              )}
              {ready && canShare && (
                <DropdownMenuItem onSelect={() => setDialog({ kind: "share" })}>
                  <ShareNetwork className="h-4 w-4" /> Partager
                </DropdownMenuItem>
              )}
              {ready && isOwner && (
                <DropdownMenuItem
                  disabled={doc.classification === "CONFIDENTIEL"}
                  onSelect={() => setDialog({ kind: "external" })}
                >
                  <LinkSimple className="h-4 w-4" />
                  {doc.classification === "CONFIDENTIEL"
                    ? "Lien externe (confidentiel)"
                    : "Lien externe"}
                </DropdownMenuItem>
              )}
              {ready && manages && (
                <DropdownMenuItem
                  onSelect={() =>
                    void run(
                      () =>
                        doc.is_locked ? unlockDocument(id) : lockDocument(id),
                      doc.is_locked
                        ? "Document déverrouillé"
                        : "Document verrouillé",
                      "Verrouillage impossible",
                    )
                  }
                >
                  {doc.is_locked ? (
                    <LockOpen className="h-4 w-4" />
                  ) : (
                    <Lock className="h-4 w-4" />
                  )}
                  {doc.is_locked ? "Déverrouiller" : "Verrouiller"}
                </DropdownMenuItem>
              )}

              {compact ? (
                <DropdownMenuItem
                  onSelect={(e) => {
                    e.preventDefault();
                    setShowWorkflow(true);
                  }}
                >
                  <GitBranch className="h-4 w-4" />
                  <span className="flex-1">Workflow</span>
                  <span aria-hidden>›</span>
                </DropdownMenuItem>
              ) : (
                <DropdownMenuSub>
                  <DropdownMenuSubTrigger>
                    <GitBranch className="h-4 w-4" />
                    <span className="flex-1">Workflow</span>
                    <span aria-hidden>›</span>
                  </DropdownMenuSubTrigger>
                  <DropdownMenuPortal>
                    <DropdownMenuSubContent
                      collisionPadding={8}
                      className="max-h-[70vh] w-72 overflow-y-auto"
                    >
                      {workflowItems}
                    </DropdownMenuSubContent>
                  </DropdownMenuPortal>
                </DropdownMenuSub>
              )}

              <DropdownMenuItem
                onSelect={() => router.push(`/documents/${id}?tab=versions`)}
              >
                <ClockCounterClockwise className="h-4 w-4" /> Versions
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => router.push(`/documents/${id}?tab=activite`)}
              >
                <ChatCircle className="h-4 w-4" /> Discussion et étiquettes
              </DropdownMenuItem>

              {ready && manages && (
                <>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    destructive
                    disabled={inValidation}
                    onSelect={() => void remove()}
                  >
                    <Trash className="h-4 w-4" />
                    {inValidation
                      ? "Supprimer (circuit en cours)"
                      : "Supprimer"}
                  </DropdownMenuItem>
                </>
              )}
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>

      {dialog?.kind === "properties" && (
        <PropertiesDialog
          doc={doc}
          onClose={() => setDialog(null)}
          onDone={changed}
        />
      )}
      {dialog?.kind === "move" && (
        <MoveDialog
          doc={doc}
          onClose={() => setDialog(null)}
          onDone={changed}
        />
      )}
      {dialog?.kind === "share" && (
        <ShareDialog
          doc={doc}
          onClose={() => setDialog(null)}
          onDone={changed}
        />
      )}
      {dialog?.kind === "external" && (
        <ExternalShareDialog
          documentId={id}
          documentTitle={doc.titre}
          onClose={() => setDialog(null)}
        />
      )}
      {dialog?.kind === "version" && (
        <VersionDialog
          doc={doc}
          onClose={() => setDialog(null)}
          onDone={changed}
        />
      )}
      {dialog?.kind === "workflow" && (
        <StartWorkflowDialog
          doc={doc}
          workflowId={dialog.id}
          workflowName={dialog.name}
          workflowDescription={dialog.description}
          onClose={() => setDialog(null)}
          onDone={changed}
        />
      )}
    </div>
  );
}

/** Actions de circuit selon l'état du document ; la liste suit les circuits actifs. */
function WorkflowItems({
  doc,
  ready,
  isOwner,
  isAdmin,
  onStart,
  onNewVersion,
  run,
}: {
  doc: Document;
  ready: boolean;
  isOwner: boolean;
  isAdmin: boolean;
  onStart: (w: { id?: number; name: string; description?: string }) => void;
  onNewVersion: () => void;
  run: (
    action: () => Promise<unknown>,
    success: string | null,
    failure: string,
  ) => Promise<void>;
}) {
  const router = useRouter();
  const confirm = useConfirm();
  const user = useAuthStore((s) => s.user);
  const context = useQuery<ValidationContext>({
    queryKey: ["validation-context", doc.id],
    queryFn: () => getValidationContext(doc.id),
    staleTime: 0,
  });
  const workflows = useQuery({
    queryKey: ["workflow-definitions"],
    queryFn: listWorkflows,
    staleTime: 15_000,
  });
  const pending = useQuery({
    queryKey: ["workflow-pending"],
    queryFn: getPendingApprovals,
    staleTime: 0,
  });

  if (!ready || context.isPending) {
    return <DropdownMenuItem disabled>Chargement…</DropdownMenuItem>;
  }
  const ctx = context.data;
  if (!ctx) {
    return <DropdownMenuItem disabled>Circuits indisponibles</DropdownMenuItem>;
  }

  const instanceId = ctx.active_instance_id ?? null;
  const returned = ctx.returned_instance_id ?? null;
  const awaitingMe = pending.data?.find((i) => i.document_id === doc.id);
  const rejected = doc.status === "REJETE";
  const startable =
    isOwner &&
    instanceId == null &&
    (!doc.status ||
      doc.status === "BROUILLON" ||
      (rejected && ctx.can_restart_validation));
  const canCancel =
    instanceId != null &&
    (isAdmin || ctx.active_instance_initiator_id === user?.id);
  const active = (workflows.data ?? []).filter((w) => w.is_active !== false);

  return (
    <>
      {instanceId != null && (
        <DropdownMenuItem disabled>
          {ctx.active_workflow_name || "Circuit"} —{" "}
          {returned != null ? "à corriger" : "en cours"}
        </DropdownMenuItem>
      )}
      {awaitingMe && (
        <DropdownMenuItem
          onSelect={() => router.push("/workflows/approbations")}
        >
          <CheckCircle className="h-4 w-4" /> Donner ma décision
        </DropdownMenuItem>
      )}
      {returned != null && isOwner && (
        <>
          {!ctx.can_resubmit && (
            <DropdownMenuItem onSelect={onNewVersion}>
              <UploadSimple className="h-4 w-4" /> Déposer la version corrigée
            </DropdownMenuItem>
          )}
          <DropdownMenuItem
            disabled={!ctx.can_resubmit}
            onSelect={() =>
              void run(
                () => resubmitInstance(returned),
                "Validation reprise",
                "Impossible de reprendre la validation",
              )
            }
          >
            <CheckCircle className="h-4 w-4" /> Reprendre la validation
          </DropdownMenuItem>
        </>
      )}
      {instanceId != null && (
        <DropdownMenuItem
          onSelect={() => router.push(`/workflows/instances/${instanceId}`)}
        >
          <Eye className="h-4 w-4" /> Suivre le circuit
        </DropdownMenuItem>
      )}
      {canCancel && (
        <DropdownMenuItem
          destructive
          onSelect={() =>
            void (async () => {
              const ok = await confirm({
                title: "Annuler le circuit",
                description: `La validation de « ${doc.titre} » sera interrompue et le document repassera en brouillon.`,
                confirmLabel: "Annuler le circuit",
                cancelLabel: "Retour",
                destructive: true,
              });
              if (ok) {
                await run(
                  () => cancelInstance(instanceId!),
                  "Circuit annulé",
                  "Annulation impossible",
                );
              }
            })()
          }
        >
          <XCircle className="h-4 w-4" /> Annuler le circuit
        </DropdownMenuItem>
      )}

      {rejected && isOwner && !ctx.can_restart_validation && (
        <>
          <DropdownMenuItem disabled>
            Rejeté : une nouvelle version est requise
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={onNewVersion}>
            <UploadSimple className="h-4 w-4" /> Déposer la version corrigée
          </DropdownMenuItem>
        </>
      )}

      {startable && (
        <>
          <DropdownMenuItem
            onSelect={() =>
              onStart({ name: "Validation (circuit recommandé)" })
            }
          >
            <CheckCircle className="h-4 w-4" /> Soumettre (circuit recommandé)
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          {workflows.isPending && (
            <DropdownMenuItem disabled>Chargement…</DropdownMenuItem>
          )}
          {active.map((w) => (
            <DropdownMenuItem
              key={w.id}
              onSelect={() =>
                onStart({
                  id: w.id,
                  name: w.name,
                  description: w.description,
                })
              }
            >
              <GitBranch className="h-4 w-4 shrink-0" />
              <span className="truncate">{w.name}</span>
            </DropdownMenuItem>
          ))}
          <DropdownMenuSeparator />
        </>
      )}

      {!startable && instanceId == null && !rejected && (
        <DropdownMenuItem disabled>
          {doc.status === "APPROUVE"
            ? "Document approuvé"
            : isOwner
              ? "Aucune action de circuit"
              : "Seul le propriétaire lance un circuit"}
        </DropdownMenuItem>
      )}
      <DropdownMenuItem
        onSelect={() => router.push(`/documents/${doc.id}?tab=workflow`)}
      >
        <ClockCounterClockwise className="h-4 w-4" /> Détail sur la fiche
      </DropdownMenuItem>
    </>
  );
}
