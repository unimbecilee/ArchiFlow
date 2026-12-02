"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useParams, useRouter, useSearchParams } from "next/navigation";
import {
  ArrowLeft,
  DownloadSimple,
  ShareNetwork,
  PaperPlaneTilt,
  Star,
  Lock,
  LockOpen,
  FileArchive,
} from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { IconTooltipButton } from "@/components/ui/icon-tooltip-button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Tabs } from "@/components/ui/tabs";
import { Badge } from "@/components/ui/badge";
import { Select } from "@/components/ui/select";
import { IntegrityHash } from "@/components/documents/integrity-hash";
import { PageFrame } from "@/components/layout/page-frame";
import { PageHeader } from "@/components/layout/page-header";
import { PagePanel } from "@/components/layout/page-panel";
import { DocumentSignaturesPanel } from "@/components/documents/document-signatures-panel";
import { ErrorBanner } from "@/components/layout/error-banner";
import { ListSkeleton } from "@/components/layout/list-skeleton";
import type { Document } from "@/types/documents";
import type {
  DocumentComment,
  DocumentVersion,
  Tag as DocTag,
} from "@/types/collaboration";
import type { ValidationContext } from "@/types/workflows";
import { getApiErrorMessage } from "@/lib/api-error";
import { WorkflowStatusBanner } from "@/components/workflows/workflow-status-banner";
import { DocumentPreviewPane } from "@/components/documents/document-preview-pane";
import { DocumentCommentsPanel } from "@/components/documents/document-comments-panel";
import {
  VersionPreviewPane,
  VersionSwitcher,
  type VersionSelection,
} from "@/components/documents/version-switcher";
import { DocumentTextEditor } from "@/components/documents/document-text-editor";
import { DocumentOfficeEditor } from "@/components/documents/document-office-editor";
import { EditLockBanner } from "@/components/documents/edit-lock-banner";
import { DocumentWorkflowHistory } from "@/components/workflows/document-workflow-history";
import { OfficeEditLauncher } from "@/components/documents/office-edit-launcher";
import { isOfficeDocument } from "@/lib/office-document";
import { isPlainTextPreferable } from "@/lib/preview-kind";
import { toast } from "sonner";
import {
  addDocumentTag,
  getDocument,
  getDocumentTags,
  getDiscussion,
  type Discussion,
  listVersions,
  removeDocumentTag,
  shareDocument,
  uploadVersion,
} from "@/services/collaboration.service";
import {
  downloadDocumentFile,
  getDocumentHold,
  lockDocument,
  placeDocumentHold,
  releaseDocumentHold,
  unlockDocument,
  updateDocumentClassification,
} from "@/services/documents.service";
import { DocumentActionsMenu } from "@/components/documents/document-actions-menu";
import {
  addFavorite,
  getFavoriteStatus,
  removeFavorite,
} from "@/services/favorites.service";
import {
  getValidationContext,
  getWorkflowRoute,
  restartValidation,
  resubmitInstance,
  startValidation,
} from "@/services/workflows.service";
import { WorkflowRouteSimple } from "@/components/workflows/workflow-route-simple";
import { stepsFromDefinition } from "@/lib/workflow-diagram-data";
import type { WorkflowRoute } from "@/types/workflows";
import { useAuthStore } from "@/store/auth-store";

const DOC_TABS = new Set([
  "apercu",
  "versions",
  "workflow",
  "partage",
  "activite",
]);

export default function DocumentDetailPage() {
  const params = useParams();
  const router = useRouter();
  const searchParams = useSearchParams();
  const { user } = useAuthStore();
  const docId = Number(params.id);
  const versionsRef = useRef<HTMLDivElement>(null);
  const loadedId = useRef<number | null>(null);
  const [busy, setBusy] = useState(false);

  const [doc, setDoc] = useState<Document | null>(null);
  const [comments, setComments] = useState<DocumentComment[]>([]);
  const [discussion, setDiscussion] = useState<Discussion | null>(null);
  const [versions, setVersions] = useState<DocumentVersion[]>([]);
  const [tags, setTags] = useState<DocTag[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [tagName, setTagName] = useState("");
  const [shareEmail, setShareEmail] = useState("");
  const [shareMessage, setShareMessage] = useState("");
  const [shareError, setShareError] = useState<string | null>(null);
  const [showShare, setShowShare] = useState(false);
  const [versionFile, setVersionFile] = useState<File | null>(null);
  const [versionComment, setVersionComment] = useState("");
  const [favorited, setFavorited] = useState(false);
  const [validationCtx, setValidationCtx] = useState<ValidationContext | null>(
    null,
  );
  const [restarting, setRestarting] = useState(false);
  const [startingValidation, setStartingValidation] = useState(false);
  const [route, setRoute] = useState<WorkflowRoute | null>(null);
  const [versionSelection, setVersionSelection] = useState<VersionSelection>({
    kind: "current",
    versionNumber: 1,
  });
  const [classification, setClassification] = useState("INTERNE");
  const [department, setDepartment] = useState("");
  const [savingMeta, setSavingMeta] = useState(false);
  const initialTab = searchParams.get("tab") || "";
  const [tab, setTab] = useState(
    DOC_TABS.has(initialTab) ? initialTab : "apercu",
  );
  const [onHold, setOnHold] = useState(false);
  const [holdId, setHoldId] = useState<number | null>(null);
  const [holdReason, setHoldReason] = useState("");

  const load = useCallback(async () => {
    if (!docId || Number.isNaN(docId)) return;
    // Après une action, recharger sans remplacer la page par un squelette.
    if (loadedId.current !== docId) setLoading(true);
    setError(null);
    try {
      const [d, c, v, t, vctx] = await Promise.all([
        getDocument(docId),
        getDiscussion(docId),
        listVersions(docId),
        getDocumentTags(docId),
        getValidationContext(docId).catch(() => null),
      ]);
      loadedId.current = docId;
      setDoc(d);
      setComments(c.comments);
      setDiscussion(c);
      setVersions(v);
      setTags(t);
      setValidationCtx(vctx);
      setClassification(d.classification || "INTERNE");
      setDepartment(d.department || "");
      const curVer =
        d.current_version_number ?? vctx?.current_version_number ?? 1;
      setVersionSelection({ kind: "current", versionNumber: curVer });
      setFavorited(await getFavoriteStatus(docId));
      const hold = await getDocumentHold(docId).catch(() => ({
        on_hold: false,
        hold: undefined as { id: number; reason?: string } | undefined,
      }));
      setOnHold(hold.on_hold);
      setHoldId(hold.hold?.id ?? null);
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : "Document inaccessible");
    } finally {
      setLoading(false);
    }
  }, [docId]);

  useEffect(() => {
    load();
  }, [load]);

  const refreshComments = useCallback(async () => {
    if (!docId || Number.isNaN(docId)) return;
    try {
      const d = await getDiscussion(docId);
      setComments(d.comments);
      setDiscussion(d);
    } catch {
      /* keep existing list on transient failure */
    }
  }, [docId]);

  useEffect(() => {
    const t = searchParams.get("tab") || "";
    if (DOC_TABS.has(t)) {
      setTab(t);
      if (t === "partage") setShowShare(true);
    }
  }, [searchParams]);

  const handleDownload = async () => {
    if (!doc) return;
    try {
      await downloadDocumentFile(doc.id, doc.file_name || doc.titre);
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : "Téléchargement impossible",
      );
    }
  };

  const handleSaveClassification = async () => {
    setSavingMeta(true);
    try {
      const updated = await updateDocumentClassification(docId, {
        classification,
        department: department.trim(),
      });
      setDoc(updated);
      toast.success("Classement enregistré");
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : "Enregistrement impossible");
    } finally {
      setSavingMeta(false);
    }
  };

  /** Exécute une action de bouton : un échec est toujours signalé à l'écran. */
  const runAction = async (
    action: () => Promise<unknown>,
    success: string,
    failure: string,
  ) => {
    setBusy(true);
    try {
      await action();
      toast.success(success);
      await load();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, failure));
    } finally {
      setBusy(false);
    }
  };

  const handleShare = async () => {
    if (!shareEmail.trim()) return;
    setShareError(null);
    try {
      await shareDocument(docId, {
        email: shareEmail.trim(),
        message: shareMessage,
        permissions: ["lecture", "download", "commentaire"],
      });
      setShareEmail("");
      setShareMessage("");
      setShowShare(false);
      toast.success("Document partagé");
    } catch (e: unknown) {
      const err = e as { response?: { data?: { error?: string } } };
      setShareError(
        err.response?.data?.error ??
          "Partage impossible. Vérifiez que le destinataire a un compte ArchiFlow.",
      );
    }
  };

  const handleAddTag = async () => {
    const name = tagName.trim();
    if (!name) return;
    await runAction(
      async () => {
        await addDocumentTag(docId, name);
        setTagName("");
      },
      "Étiquette ajoutée",
      "Ajout de l'étiquette impossible",
    );
  };

  const handleUploadVersion = async () => {
    if (!versionFile) return;
    await runAction(
      async () => {
        await uploadVersion(docId, versionFile, versionComment);
        setVersionFile(null);
        setVersionComment("");
      },
      "Nouvelle version enregistrée",
      "Envoi de la version impossible",
    );
  };

  const handleRestartValidation = async () => {
    setRestarting(true);
    try {
      await restartValidation(docId, "Relance après correction");
      router.push("/workflows/en-cours");
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Impossible de relancer"));
    } finally {
      setRestarting(false);
    }
  };

  useEffect(() => {
    if (tab !== "workflow" || !doc || (doc.status && doc.status !== "BROUILLON")) {
      return;
    }
    getWorkflowRoute(docId)
      .then(setRoute)
      .catch(() => setRoute(null));
  }, [tab, doc, docId]);

  const handleResubmit = async () => {
    if (!validationCtx?.returned_instance_id) return;
    setRestarting(true);
    try {
      await resubmitInstance(
        validationCtx.returned_instance_id,
        "Reprise après correction",
      );
      toast.success("Validation reprise");
      await load();
      router.push("/workflows/en-cours");
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Impossible de reprendre la validation"));
    } finally {
      setRestarting(false);
    }
  };

  const handleStartValidation = async () => {
    setStartingValidation(true);
    try {
      await startValidation(docId);
      toast.success("Document soumis à validation");
      setTab("workflow");
      await load();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Soumission à validation impossible"));
    } finally {
      setStartingValidation(false);
    }
  };

  const scrollToVersions = () => {
    versionsRef.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  const currentVersionNumber =
    doc?.current_version_number ?? validationCtx?.current_version_number ?? 1;
  const rejectedAtVersion =
    doc?.rejected_at_version ?? validationCtx?.rejected_at_version ?? null;
  const showCurrentPreview = versionSelection.kind === "current";
  const preferPlainText =
    !!doc && isPlainTextPreferable(doc.mime_type, doc.file_name);
  const showOfficeEditor =
    !!doc?.office_editable &&
    isOfficeDocument(doc.mime_type, doc.file_name) &&
    !preferPlainText &&
    versionSelection.kind === "current";
  const showTextEditor =
    !!doc?.editable &&
    versionSelection.kind === "current" &&
    (preferPlainText || !isOfficeDocument(doc.mime_type, doc.file_name));
  const showArchivePreview = versionSelection.kind === "archive";
  // Aperçu toujours présent : pour un document bureautique il s'affiche en lecture seule (Collabora),
  // distinct de l'édition qui s'ouvre en grand.
  const showPreviewPanel =
    (showCurrentPreview && !showTextEditor) || showArchivePreview;
  const hasMainWorkspace =
    showOfficeEditor || showTextEditor || showPreviewPanel;

  if (loading) {
    return (
      <PageFrame>
        <ListSkeleton rows={4} />
      </PageFrame>
    );
  }

  if (error || !doc) {
    return (
      <PageFrame>
        <Link
          href="/mes-documents"
          className="mb-4 inline-flex items-center gap-1 text-sm font-medium text-primary"
        >
          <ArrowLeft className="h-4 w-4" />
          Mes documents
        </Link>
        <ErrorBanner message={error || "Document introuvable"} />
      </PageFrame>
    );
  }

  return (
    <PageFrame className="max-w-[min(1680px,100%)]">
      <Link
        href="/mes-documents"
        className="mb-4 inline-flex items-center gap-1 text-sm font-medium text-muted-foreground hover:text-foreground"
      >
        <ArrowLeft className="h-4 w-4" />
        Mes documents
      </Link>

      <div className="overflow-hidden rounded-lg border border-border bg-card p-5 shadow-e1 sm:p-6">
        <div className="flex flex-col gap-4 lg:flex-row lg:items-start lg:justify-between">
          <div className="min-w-0 flex-1">
            <p className="text-[11px] font-semibold uppercase tracking-[0.14em] text-muted-foreground">
              Fiche document
            </p>
            <div className="mt-1.5 flex flex-wrap items-start gap-3">
              <span className="hidden h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-accent-soft text-accent-soft-foreground ring-1 ring-primary/30 sm:flex">
                <FileArchive className="h-5 w-5" weight="regular" />
              </span>
              <h1 className="min-w-0 flex-1 break-words text-[20px] font-semibold leading-tight tracking-tight text-foreground sm:text-[22px]">
                {doc.titre}
              </h1>
            </div>
            <p className="mt-2 flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
              <span className="inline-flex items-center gap-1.5">
                <span className="h-1.5 w-1.5 rounded-full bg-primary" />
                {doc.taille_formatee || doc.taille} · {doc.mime_type}
                {doc.status ? ` · ${doc.status}` : " · BROUILLON"}
              </span>
              {onHold && <Badge tone="warning">Conservation</Badge>}
            </p>
            <div className="mt-2">
              <IntegrityHash hash={doc.content_sha256} />
            </div>
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-1.5 lg:justify-end">
            <IconTooltipButton
              label="Télécharger"
              onClick={handleDownload}
              className="h-9 w-9 rounded-lg"
            >
              <DownloadSimple className="h-4 w-4" />
            </IconTooltipButton>
            <IconTooltipButton
              label={favorited ? "Retirer favori" : "Ajouter aux favoris"}
              onClick={() =>
                void runAction(
                  async () => {
                    if (favorited) await removeFavorite(docId);
                    else await addFavorite(docId);
                  },
                  favorited ? "Retiré des favoris" : "Ajouté aux favoris",
                  "Impossible de mettre à jour le favori",
                )
              }
              className="h-9 w-9 rounded-lg"
            >
              <Star
                className={`h-4 w-4 ${favorited ? "text-warning" : ""}`}
                weight={favorited ? "fill" : "regular"}
              />
            </IconTooltipButton>
            <IconTooltipButton
              label={doc.is_locked ? "Déverrouiller" : "Verrouiller"}
              onClick={() =>
                void runAction(
                  () =>
                    doc.is_locked
                      ? unlockDocument(docId)
                      : lockDocument(docId),
                  doc.is_locked
                    ? "Document déverrouillé"
                    : "Document verrouillé",
                  "Verrouillage impossible",
                )
              }
              className="h-9 w-9 rounded-lg"
            >
              {doc.is_locked ? (
                <LockOpen className="h-4 w-4" />
              ) : (
                <Lock className="h-4 w-4" />
              )}
            </IconTooltipButton>
            <IconTooltipButton
              label="Partager"
              onClick={() => setShowShare(!showShare)}
              className={`h-9 w-9 rounded-lg ${showShare ? "border-primary/30 bg-accent-soft text-accent-soft-foreground" : ""}`}
            >
              <ShareNetwork className="h-4 w-4" />
            </IconTooltipButton>
            <DocumentActionsMenu
              doc={doc}
              hideOpen
              onChanged={() => void load()}
              onDeleted={() => router.push("/mes-documents")}
            />
          </div>
        </div>
      </div>

      {validationCtx && tab === "workflow" && (
        <WorkflowStatusBanner
          context={validationCtx}
          onScrollToVersions={scrollToVersions}
          onRestart={handleRestartValidation}
          onResubmit={handleResubmit}
          restarting={restarting}
        />
      )}

      <Tabs
        value={tab}
        onValueChange={setTab}
        className="bg-card border border-border shadow-e1"
        tabs={[
          { id: "apercu", label: "Aperçu" },
          { id: "versions", label: "Versions" },
          { id: "workflow", label: "Workflow" },
          { id: "partage", label: "Partage" },
          {
            id: "activite",
            label:
              comments.length > 0
                ? `Discussion (${comments.length})`
                : "Discussion",
          },
        ]}
      />

      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_min(100%,320px)] xl:grid-cols-[minmax(0,1fr)_360px]">
        <div className="flex min-w-0 flex-col gap-6">
          <EditLockBanner docId={docId} />
          {tab === "workflow" && (
            <DocumentWorkflowHistory
              docId={docId}
              refreshKey={`${doc.status}-${currentVersionNumber}-${validationCtx?.active_instance_status ?? ""}`}
            />
          )}
          {showOfficeEditor && (
            <PagePanel
              title="Édition bureautique"
              subtitle="Une session d'édition = une seule version"
              delay={0.08}
            >
              <OfficeEditLauncher
                doc={doc}
                onChanged={load}
              />
            </PagePanel>
          )}

          {showTextEditor && (
            <PagePanel
              title="Édition"
              subtitle="Texte, markdown, JSON — sauvegarde = nouvelle version"
              delay={0.08}
            >
              <DocumentTextEditor
                doc={doc}
                validationCtx={validationCtx}
                onSaved={load}
              />
            </PagePanel>
          )}

          {showPreviewPanel && (
            <div className="overflow-hidden rounded-lg border border-border bg-card shadow-e1">
              <div className="flex items-center justify-between border-b border-border bg-muted/40 px-4 py-3 sm:px-5">
                <div>
                  <p className="text-[13px] font-semibold tracking-tight text-foreground">
                    Aperçu
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {versionSelection.kind === "current"
                      ? `Version courante · v${currentVersionNumber}`
                      : `Version archivée · v${versionSelection.version.version_number}`}
                  </p>
                </div>
                <span className="hidden rounded-full bg-card px-2.5 py-1 text-xs font-medium text-muted-foreground ring-1 ring-border sm:inline-flex">
                  {doc.mime_type}
                </span>
              </div>
              <div className="p-2 sm:p-3">
                {versionSelection.kind === "current" ? (
                  showOfficeEditor ? (
                    <div className="h-[min(72dvh,720px)]">
                      <DocumentOfficeEditor doc={doc} fill previewOnly />
                    </div>
                  ) : (
                    <DocumentPreviewPane
                      doc={doc}
                      expanded
                      maxHeightClass="min-h-[min(72dvh,720px)] max-h-[min(78dvh,780px)]"
                    />
                  )
                ) : (
                  <VersionPreviewPane
                    docId={docId}
                    doc={doc}
                    docMime={doc.mime_type}
                    selection={versionSelection}
                  />
                )}
              </div>
            </div>
          )}

          {!hasMainWorkspace && (
            <PagePanel
              title="Fichier"
              subtitle={`${doc.file_name || doc.titre} — pas d'aperçu inline pour ce format`}
              delay={0.08}
            >
              <div className="flex min-h-[min(52dvh,520px)] flex-col items-center justify-center gap-4 rounded-lg border border-dashed border-border/50 bg-muted/40 px-6 py-12 text-center">
                <span className="rounded-2xl bg-primary/10 p-4 text-primary">
                  <FileArchive className="h-10 w-10" weight="regular" />
                </span>
                <div className="max-w-md space-y-1">
                  <p className="text-sm font-medium text-foreground">
                    {doc.mime_type || "Type inconnu"}
                  </p>
                  <p className="text-sm leading-relaxed text-muted-foreground">
                    Utilisez le panneau de droite pour commenter, étiqueter et
                    gérer les versions. Téléchargez le fichier pour l'ouvrir
                    localement.
                  </p>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={handleDownload}
                  className="gap-1.5"
                >
                  <DownloadSimple className="h-4 w-4" />
                  Télécharger
                </Button>
              </div>
            </PagePanel>
          )}
        </div>

        <aside className="flex min-w-0 flex-col gap-5 lg:sticky lg:top-[68px] lg:max-h-[calc(100dvh-4.5rem)] lg:overflow-y-auto lg:overscroll-contain lg:pr-1">
          {(tab === "partage" || showShare) && (
            <PagePanel
              compact
              title="Partage"
              subtitle="Compte ArchiFlow requis"
            >
              <div className="space-y-3">
                {shareError && <ErrorBanner message={shareError} />}
                <div className="flex flex-col gap-2">
                  <Label htmlFor="shareEmail">E-mail du destinataire</Label>
                  <Input
                    id="shareEmail"
                    placeholder="manager@archiflow.local"
                    value={shareEmail}
                    onChange={(e) => setShareEmail(e.target.value)}
                  />
                </div>
                <div className="flex flex-col gap-2">
                  <Label htmlFor="shareMessage">Message</Label>
                  <Input
                    id="shareMessage"
                    placeholder="Message optionnel"
                    value={shareMessage}
                    onChange={(e) => setShareMessage(e.target.value)}
                  />
                </div>
                <Button size="sm" className="w-full" onClick={handleShare}>
                  Envoyer le partage
                </Button>
              </div>
            </PagePanel>
          )}

          {tab === "activite" && (
            <>
              <DocumentCommentsPanel
                docId={docId}
                comments={comments}
                onChanged={refreshComments}
                canComment={discussion?.canComment ?? true}
                sharedWith={discussion?.sharedWith ?? 0}
                onShare={() => {
                  setShowShare(true);
                  setTab("partage");
                }}
              />

              <PagePanel
                compact
                title="Étiquettes"
                subtitle="Classification libre"
                delay={0.14}
              >
                <div className="space-y-3">
                  <div className="flex flex-wrap gap-1.5">
                    {tags.length === 0 ? (
                      <p className="text-sm text-muted-foreground">
                        Aucune étiquette.
                      </p>
                    ) : (
                      tags.map((t) => (
                        <span
                          key={t.id}
                          className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium text-primary-foreground"
                          style={{
                            backgroundColor: t.color || "var(--primary)",
                          }}
                        >
                          {t.name}
                          <button
                            type="button"
                            className="opacity-80 hover:opacity-100"
                            onClick={() =>
                              void runAction(
                                () => removeDocumentTag(docId, t.id),
                                "Étiquette retirée",
                                "Retrait impossible",
                              )
                            }
                            aria-label={`Retirer ${t.name}`}
                          >
                            x
                          </button>
                        </span>
                      ))
                    )}
                  </div>
                  <div className="flex gap-2">
                    <Input
                      placeholder="Nouvelle étiquette"
                      value={tagName}
                      onChange={(e) => setTagName(e.target.value)}
                      onKeyDown={(e) => e.key === "Enter" && handleAddTag()}
                    />
                    <Button size="sm" onClick={handleAddTag}>
                      Ajouter
                    </Button>
                  </div>
                </div>
              </PagePanel>
            </>
          )}

          {tab === "apercu" && (
            <>
              {doc.can_classify && (
                <PagePanel
                  compact
                  title="Classement MAC"
                  subtitle="Classification et département"
                  delay={0.15}
                >
                  <div className="space-y-3">
                    <div className="flex flex-col gap-2">
                      <Label htmlFor="docClassification">Classification</Label>
                      <Select
                        id="docClassification"
                        value={classification}
                        onChange={(e) => setClassification(e.target.value)}
                      >
                        <option value="PUBLIC">PUBLIC</option>
                        <option value="INTERNE">INTERNE</option>
                        <option value="CONFIDENTIEL">CONFIDENTIEL</option>
                      </Select>
                    </div>
                    <div className="flex flex-col gap-2">
                      <Label htmlFor="docDepartment">Département</Label>
                      <Input
                        id="docDepartment"
                        value={department}
                        onChange={(e) => setDepartment(e.target.value)}
                        placeholder="Ex: Juridique"
                      />
                    </div>
                    <Button
                      size="sm"
                      disabled={savingMeta}
                      onClick={() => void handleSaveClassification()}
                    >
                      Enregistrer le classement
                    </Button>
                  </div>
                </PagePanel>
              )}

              {(user?.role === "admin" ||
                user?.role === "archivist" ||
                user?.id === doc.owner_id) && (
                <PagePanel
                  compact
                  title="Conservation"
                  subtitle="Legal hold — bloque suppression et purge"
                >
                  {onHold ? (
                    <div className="space-y-2">
                      <Badge tone="warning">En conservation</Badge>
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={!holdId}
                        onClick={async () => {
                          if (!holdId) return;
                          try {
                            await releaseDocumentHold(docId, holdId);
                            setOnHold(false);
                            setHoldId(null);
                            toast.success("Conservation levée");
                          } catch (e: unknown) {
                            toast.error(
                              e instanceof Error
                                ? e.message
                                : "Impossible de lever la conservation",
                            );
                          }
                        }}
                      >
                        Lever le hold
                      </Button>
                    </div>
                  ) : (
                    <div className="space-y-2">
                      <Label htmlFor="holdReason">Motif</Label>
                      <Input
                        id="holdReason"
                        value={holdReason}
                        onChange={(e) => setHoldReason(e.target.value)}
                        placeholder="Litige, contrôle, enquête…"
                      />
                      <Button
                        size="sm"
                        disabled={holdReason.trim().length < 3}
                        onClick={async () => {
                          try {
                            await placeDocumentHold(docId, holdReason.trim());
                            const hold = await getDocumentHold(docId);
                            setOnHold(hold.on_hold);
                            setHoldId(hold.hold?.id ?? null);
                            setHoldReason("");
                            toast.success("Document placé en conservation");
                          } catch (e: unknown) {
                            toast.error(
                              e instanceof Error
                                ? e.message
                                : "Impossible de placer la conservation",
                            );
                          }
                        }}
                      >
                        Placer un hold
                      </Button>
                    </div>
                  )}
                </PagePanel>
              )}
              <DocumentSignaturesPanel
                docId={docId}
                canSign={doc.status !== "ARCHIVE"}
              />
            </>
          )}

          {tab === "versions" && (
            <PagePanel
              compact
              title="Versions"
              subtitle={`${versions.length} révision(s)`}
              delay={0.16}
            >
              <div ref={versionsRef} className="space-y-3">
                <VersionSwitcher
                  docId={docId}
                  currentVersionNumber={currentVersionNumber}
                  rejectedAtVersion={rejectedAtVersion}
                  versions={versions}
                  selection={versionSelection}
                  onSelect={setVersionSelection}
                  canEdit={!!doc.can_write && doc.status !== "EN_VALIDATION"}
                  onRestored={load}
                />
                <div className="space-y-2 border-t border-border pt-3">
                  <div className="flex flex-col gap-2">
                    <Label htmlFor="versionFile">Nouvelle version</Label>
                    <Input
                      id="versionFile"
                      type="file"
                      className="text-xs"
                      onChange={(e) =>
                        setVersionFile(e.target.files?.[0] ?? null)
                      }
                    />
                  </div>
                  <div className="flex flex-col gap-2">
                    <Label htmlFor="versionComment">Commentaire</Label>
                    <Input
                      id="versionComment"
                      placeholder="Optionnel"
                      value={versionComment}
                      onChange={(e) => setVersionComment(e.target.value)}
                    />
                  </div>
                  <Button
                    size="sm"
                    className="w-full"
                    onClick={handleUploadVersion}
                    disabled={!versionFile || busy}
                  >
                    {busy ? "Envoi…" : "Déposer la version"}
                  </Button>
                  {versions.length === 0 ? (
                    <p className="text-sm text-muted-foreground">
                      Pas encore d'historique.
                    </p>
                  ) : (
                    <ul className="max-h-40 divide-y divide-border overflow-y-auto text-xs">
                      {versions.map((v) => (
                        <li key={v.id} className="flex flex-col gap-0.5 py-2">
                          <span className="font-medium text-foreground">
                            v{v.version_number} — {v.file_name}
                          </span>
                          {v.comment && (
                            <span className="text-muted-foreground">
                              {v.comment}
                            </span>
                          )}
                          <span className="font-mono text-muted-foreground">
                            {new Date(v.created_at).toLocaleDateString("fr-FR")}
                          </span>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              </div>
            </PagePanel>
          )}

          {tab === "workflow" &&
            (doc.status === "BROUILLON" || !doc.status) &&
            !validationCtx?.returned_instance_id && (
              <PagePanel
                compact
                title="Workflow"
                subtitle="Soumettre ce document au circuit de validation"
              >
                <div className="space-y-3">
                  {route ? (
                    <div className="space-y-3">
                      <p className="text-sm text-foreground">
                        Circuit :{" "}
                        <span className="font-semibold">{route.workflow.name}</span>
                      </p>
                      <WorkflowRouteSimple
                        steps={stepsFromDefinition(route.workflow, route.applicable_step_ids)}
                        onApproved={route.workflow.on_approved}
                        description={route.workflow.description}
                      />
                    </div>
                  ) : (
                    <p className="text-sm text-muted-foreground">
                      Le document passera en validation et les approbateurs
                      seront notifiés.
                    </p>
                  )}
                  <Button
                    size="sm"
                    className="w-full gap-1.5"
                    onClick={() => void handleStartValidation()}
                    disabled={startingValidation}
                  >
                    <PaperPlaneTilt className="h-4 w-4" />
                    {startingValidation
                      ? "Envoi…"
                      : "Soumettre à validation"}
                  </Button>
                </div>
              </PagePanel>
            )}
          {tab === "workflow" && validationCtx?.returned_instance_id && (
            <PagePanel
              compact
              title="Workflow"
              subtitle="Correction demandée par un approbateur"
            >
              <div className="space-y-3">
                <p className="text-sm text-muted-foreground">
                  {validationCtx.can_resubmit
                    ? "Une nouvelle version a été importée : vous pouvez reprendre la validation."
                    : "Importez une nouvelle version du document, puis reprenez la validation."}
                </p>
                <Button
                  size="sm"
                  className="w-full gap-1.5"
                  onClick={() => void handleResubmit()}
                  disabled={restarting || !validationCtx.can_resubmit}
                >
                  <PaperPlaneTilt className="h-4 w-4" />
                  {restarting ? "Envoi…" : "Reprendre la validation"}
                </Button>
              </div>
            </PagePanel>
          )}
          {tab === "workflow" &&
            !validationCtx &&
            doc.status &&
            doc.status !== "BROUILLON" &&
            doc.status !== "REJETE" && (
              <PagePanel compact title="Workflow" subtitle="Aucun circuit actif">
                <p className="text-sm text-muted-foreground">
                  Ce document n&apos;est pas dans un workflow d&apos;approbation.
                </p>
              </PagePanel>
            )}
        </aside>
      </div>
    </PageFrame>
  );
}
