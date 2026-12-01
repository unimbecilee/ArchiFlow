"use client";

import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { motion } from "framer-motion";
import {
  ArrowsOut,
  ArrowSquareOut,
  ArrowUUpLeft,
  CheckCircle,
  DownloadSimple,
  Eye,
  ShieldCheck,
  Siren,
  UserSwitch,
  XCircle,
} from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { DocumentPreviewModal } from "@/components/documents/document-preview-modal";
import {
  DocumentPreviewPane,
  isInlinePreviewable,
} from "@/components/documents/document-preview-pane";
import { ErrorBanner } from "@/components/layout/error-banner";
import { getDocument } from "@/services/collaboration.service";
import { downloadDocumentFile } from "@/services/documents.service";
import {
  approveInstance,
  getWorkflowInstance,
  rejectInstance,
  returnInstance,
  type DecisionPayload,
} from "@/services/workflows.service";
import { consultationLabel, dueLabel } from "@/lib/workflow-labels";
import { getApiErrorMessage } from "@/lib/api-error";
import type { Document } from "@/types/documents";
import type { WorkflowInstance } from "@/types/workflows";

type Props = {
  item: WorkflowInstance;
  onRefresh: () => void;
};

function statusBadge(item: WorkflowInstance) {
  return (
    <div className="flex flex-col items-end gap-1">
      <span
        className={
          item.en_retard
            ? "rounded-full bg-destructive-soft px-2.5 py-0.5 text-[11px] font-medium text-destructive-soft-foreground"
            : "rounded-full bg-warning-soft px-2.5 py-0.5 text-[11px] font-medium text-warning-soft-foreground"
        }
      >
        {item.en_retard ? "En retard" : "En cours"}
      </span>
      {item.echeance && (
        <span className="text-[10px] text-muted-foreground">
          Échéance {dueLabel(item.echeance)}
        </span>
      )}
    </div>
  );
}

export function WorkflowApprovalCard({ item, onRefresh }: Props) {
  const [doc, setDoc] = useState<Document | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [loadingDoc, setLoadingDoc] = useState(true);
  const [attested, setAttested] = useState(false);
  // Preuve de consultation tenue par le serveur (aperçu ou téléchargement du document).
  const [consulted, setConsulted] = useState<string>(item.consulte ?? "");
  const [comment, setComment] = useState("");
  const [acting, setActing] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);

  useEffect(() => {
    setLoadingDoc(true);
    setLoadError(null);
    setAttested(false);
    getDocument(item.document_id)
      .then(setDoc)
      .catch(() =>
        setLoadError("Impossible de charger le document pour vérification."),
      )
      .finally(() => setLoadingDoc(false));
  }, [item.document_id, item.id]);

  // Interroge le serveur : l'ouverture de l'aperçu ou le téléchargement y est enregistré.
  const refreshConsultation = useCallback(async () => {
    try {
      const detail = await getWorkflowInstance(item.id);
      setConsulted(detail.consulte ?? "");
      return detail.consulte ?? "";
    } catch {
      return "";
    }
  }, [item.id]);

  useEffect(() => {
    if (consulted) return;
    let tries = 0;
    const timer = window.setInterval(async () => {
      tries += 1;
      const k = await refreshConsultation();
      if (k || tries >= 12) window.clearInterval(timer);
    }, 2500);
    return () => window.clearInterval(timer);
  }, [consulted, refreshConsultation, doc]);

  const needsComment = comment.trim().length === 0;
  const baseReady = attested && !!consulted && !acting && !loadingDoc && doc != null;

  const act = async (fn: (id: number, p: DecisionPayload) => Promise<void>) => {
    setActing(true);
    setActionError(null);
    try {
      await fn(item.id, {
        commentaire: comment.trim() || undefined,
        attestation: attested,
      });
      onRefresh();
    } catch (e) {
      const msg = getApiErrorMessage(e, "Action impossible");
      setActionError(msg);
      void refreshConsultation();
    } finally {
      setActing(false);
    }
  };

  return (
    <motion.article
      layout
      className="overflow-hidden rounded-[1.75rem] border border-border bg-card shadow-[0_12px_32px_-20px_rgba(15,23,42,0.12)]"
      initial={{ opacity: 0, y: 12 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ type: "spring", stiffness: 100, damping: 20 }}
    >
      <div className="grid gap-0 lg:grid-cols-2 lg:divide-x lg:divide-slate-200/70">
        <div className="flex flex-col gap-4 p-5 md:p-6">
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0 space-y-1">
              <h3 className="truncate text-lg font-semibold tracking-tight text-foreground">
                {item.document_titre || `Document #${item.document_id}`}
              </h3>
              <p className="text-sm text-muted-foreground">
                {item.workflow_nom} · {item.etape_courante_nom || "—"}
              </p>
              <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                {item.par_delegation && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-info-soft px-2 py-0.5 font-medium text-info-soft-foreground">
                    <UserSwitch className="h-3 w-3" /> Par délégation
                  </span>
                )}
                {item.escalated_at && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-destructive-soft px-2 py-0.5 font-medium text-destructive-soft-foreground">
                    <Siren className="h-3 w-3" weight="fill" /> Escaladée
                  </span>
                )}
                {item.round && item.round > 1 && (
                  <span className="rounded-full bg-muted px-2 py-0.5 font-medium text-foreground">
                    Tour {item.round}
                  </span>
                )}
                <span>
                Instance #{item.id}
                {item.date_debut &&
                  ` · Demande du ${new Date(item.date_debut).toLocaleString("fr-FR")}`}
                </span>
              </p>
            </div>
            {statusBadge(item)}
          </div>

          {item.commentaire?.trim() && (
            <div className="rounded-2xl border border-border/60 bg-muted/90 px-4 py-3">
              <p className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground">
                Commentaire du demandeur
              </p>
              <p className="mt-1 text-sm leading-relaxed text-foreground">
                {item.commentaire}
              </p>
            </div>
          )}

          {doc && !loadingDoc && (
            <dl className="grid grid-cols-2 gap-x-4 gap-y-2 text-sm">
              <div>
                <dt className="text-xs text-muted-foreground">Format</dt>
                <dd className="font-medium text-foreground">
                  {doc.mime_type || "—"}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">Taille</dt>
                <dd className="font-medium text-foreground">
                  {doc.taille_formatee || `${doc.taille} o`}
                </dd>
              </div>
              {doc.current_version_number != null && (
                <div>
                  <dt className="text-xs text-muted-foreground">Version</dt>
                  <dd className="font-mono text-sm font-medium text-foreground">
                    v{doc.current_version_number}
                  </dd>
                </div>
              )}
              {doc.status && (
                <div>
                  <dt className="text-xs text-muted-foreground">
                    Statut document
                  </dt>
                  <dd className="font-medium text-foreground">{doc.status}</dd>
                </div>
              )}
            </dl>
          )}

          <div className="mt-auto space-y-4 border-t border-border/60 pt-4">
            <div className="flex items-center gap-2 text-sm font-medium text-foreground">
              <Eye
                className="h-4 w-4 text-accent-soft-foreground"
                weight="duotone"
              />
              Vérification avant décision
            </div>

            {consulted ? (
              <p className="flex items-center gap-2 rounded-xl bg-accent-soft px-3 py-2 text-xs font-medium text-accent-soft-foreground">
                <ShieldCheck className="h-4 w-4" weight="fill" />
                Consultation enregistrée par le serveur ({consultationLabel(consulted)}).
              </p>
            ) : (
              <p className="rounded-xl border border-warning/30 bg-warning-soft/60 px-3 py-2 text-xs text-warning-soft-foreground">
                Ouvrez l&apos;aperçu ou téléchargez le fichier : le serveur
                enregistre votre consultation, indispensable pour décider.
              </p>
            )}

            <label className="flex cursor-pointer items-start gap-3 rounded-2xl border border-border bg-muted/40 px-4 py-3 transition-colors hover:bg-muted">
              <Checkbox
                checked={attested}
                onCheckedChange={(v) => setAttested(!!v)}
                className="mt-0.5"
                aria-describedby={`verify-hint-${item.id}`}
              />
              <span className="text-sm leading-snug text-foreground">
                J&apos;atteste avoir pris connaissance de ce document (version{" "}
                {doc?.current_version_number ?? "courante"}) et décider en
                connaissance de cause.
              </span>
            </label>
            <p
              id={`verify-hint-${item.id}`}
              className="text-xs text-muted-foreground"
            >
              L&apos;attestation, la version et l&apos;empreinte du document sont
              conservées avec votre décision.
            </p>

            <div className="space-y-2">
              <Label htmlFor={`comment-${item.id}`} className="text-foreground">
                Commentaire{" "}
                <span className="font-normal text-muted-foreground">
                  (obligatoire pour rejeter ou renvoyer)
                </span>
              </Label>
              <Input
                id={`comment-${item.id}`}
                placeholder="Motif ou remarque pour l'historique..."
                value={comment}
                onChange={(e) => setComment(e.target.value)}
              />
            </div>

            {loadError && <ErrorBanner message={loadError} />}
            {actionError && <ErrorBanner message={actionError} />}

            <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap">
              <Button
                size="sm"
                disabled={!baseReady}
                onClick={() => act(approveInstance)}
                className="gap-1.5 active:scale-[0.98]"
              >
                <CheckCircle className="h-4 w-4" weight="bold" />
                Approuver
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={!baseReady || needsComment}
                title={needsComment ? "Saisissez un commentaire" : undefined}
                onClick={() => act(returnInstance)}
                className="gap-1.5 active:scale-[0.98]"
              >
                <ArrowUUpLeft className="h-4 w-4" weight="bold" />
                Renvoyer pour correction
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={!baseReady || needsComment}
                title={needsComment ? "Saisissez un commentaire" : undefined}
                onClick={() => act(rejectInstance)}
                className="gap-1.5 border-destructive/30 text-destructive-soft-foreground hover:bg-destructive-soft active:scale-[0.98]"
              >
                <XCircle className="h-4 w-4" weight="bold" />
                Rejeter
              </Button>
              <Button variant="ghost" size="sm" asChild className="gap-1.5">
                <Link
                  href={`/workflows/instances/${item.id}`}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <ArrowSquareOut className="h-4 w-4" />
                  Circuit et historique
                </Link>
              </Button>
            </div>
          </div>
        </div>

        <div className="flex flex-col bg-muted/40 p-5 md:p-6 lg:min-h-[420px]">
          <div className="mb-3 flex items-center justify-between gap-2">
            <p className="text-sm font-medium text-foreground">
              Apercu du fichier
            </p>
            {doc && (
              <div className="flex items-center gap-1.5">
                <Button
                  variant="outline"
                  size="sm"
                  className="gap-1.5"
                  type="button"
                  onClick={() => {
                    setPreviewOpen(true);
                    window.setTimeout(() => void refreshConsultation(), 1500);
                  }}
                >
                  <ArrowsOut className="h-4 w-4" />
                  Agrandir
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  className="gap-1.5"
                  type="button"
                  onClick={() => {
                    void downloadDocumentFile(
                      doc.id,
                      doc.file_name || doc.titre,
                    ).finally(() => void refreshConsultation());
                  }}
                >
                  <DownloadSimple className="h-4 w-4" />
                  Telecharger
                </Button>
              </div>
            )}
          </div>
          {loadingDoc && (
            <div className="min-h-[280px] flex-1 animate-pulse rounded-2xl bg-muted/40" />
          )}
          {!loadingDoc && doc && (
            <>
              <button
                type="button"
                onClick={() => setPreviewOpen(true)}
                className="group relative flex-1 overflow-hidden rounded-2xl text-left ring-offset-2 transition-shadow hover:ring-2 hover:ring-primary/30 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary"
                aria-label="Ouvrir l'apercu en plein ecran"
              >
                <DocumentPreviewPane
                  doc={doc}
                  className="pointer-events-none w-full"
                />
                <span className="absolute inset-x-0 bottom-0 flex justify-center bg-gradient-to-t from-zinc-950/50 to-transparent px-4 py-3 opacity-0 transition-opacity group-hover:opacity-100">
                  <span className="inline-flex items-center gap-1.5 rounded-full bg-card/95 px-3 py-1.5 text-xs font-medium text-foreground shadow-sm">
                    <ArrowsOut className="h-3.5 w-3.5" />
                    Ouvrir en grand
                  </span>
                </span>
              </button>
              <DocumentPreviewModal
                open={previewOpen}
                onClose={() => setPreviewOpen(false)}
                doc={doc}
              />
            </>
          )}
        </div>
      </div>
    </motion.article>
  );
}
