"use client";

import { useMemo, useState } from "react";
import {
  ArrowBendUpLeft,
  Lock,
  PaperPlaneTilt,
  ShareNetwork,
  Trash,
  X,
} from "@phosphor-icons/react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { PagePanel } from "@/components/layout/page-panel";
import { formatRelativeFr } from "@/lib/format-bytes";
import { getApiErrorMessage } from "@/lib/api-error";
import { useAuthStore } from "@/store/auth-store";
import {
  addComment,
  deleteComment,
} from "@/services/collaboration.service";
import type { DocumentComment } from "@/types/collaboration";
import { toast } from "sonner";

const MAX_COMMENT_CHARS = 4000;

function authorLabel(c: DocumentComment): string {
  const a = c.author;
  if (!a) return `#${c.author_id}`;
  const name = [a.first_name, a.last_name].filter(Boolean).join(" ").trim();
  return name || a.email || `#${c.author_id}`;
}

function authorInitials(c: DocumentComment): string {
  const a = c.author;
  if (a?.first_name || a?.last_name) {
    const initials = `${(a.first_name?.[0] ?? "").toUpperCase()}${(a.last_name?.[0] ?? "").toUpperCase()}`;
    return initials || "?";
  }
  if (a?.email) return a.email.slice(0, 2).toUpperCase();
  return "?";
}

type Thread = {
  root: DocumentComment;
  replies: DocumentComment[];
};

function buildThreads(comments: DocumentComment[]): Thread[] {
  const roots = comments.filter((c) => !c.parent_id);
  const byParent = new Map<number, DocumentComment[]>();
  for (const c of comments) {
    if (!c.parent_id) continue;
    const list = byParent.get(c.parent_id) ?? [];
    list.push(c);
    byParent.set(c.parent_id, list);
  }
  return roots.map((root) => ({
    root,
    replies: byParent.get(root.id) ?? [],
  }));
}

type DocumentCommentsPanelProps = {
  docId: number;
  comments: DocumentComment[];
  onChanged: () => Promise<void> | void;
  /** L'utilisateur a le droit d'écrire (partage « Commenter », approbateur, propriétaire…). */
  canComment?: boolean;
  /** Nombre d'autres personnes avec qui le document est partagé. */
  sharedWith?: number;
  /** Ouvre le panneau de partage. */
  onShare?: () => void;
};

const DECISION_BADGE: Record<
  string,
  { label: string; tone: "success" | "danger" | "warning"; bar: string }
> = {
  approve: { label: "Approbation", tone: "success", bar: "border-l-success" },
  reject: { label: "Rejet", tone: "danger", bar: "border-l-destructive" },
  return: { label: "Renvoi pour correction", tone: "warning", bar: "border-l-warning" },
};

export function DocumentCommentsPanel({
  docId,
  comments,
  onChanged,
  canComment = true,
  sharedWith = 0,
  onShare,
}: DocumentCommentsPanelProps) {
  const user = useAuthStore((s) => s.user);
  const [text, setText] = useState("");
  const [replyTo, setReplyTo] = useState<DocumentComment | null>(null);
  const [sending, setSending] = useState(false);
  const [deletingId, setDeletingId] = useState<number | null>(null);
  const [noteMode, setNoteMode] = useState(false);
  // Seul(e) avec ce document : la discussion n'a pas encore de raison d'être.
  const alone = sharedWith === 0 && comments.length === 0;
  const showComposer = canComment && (!alone || noteMode);

  const threads = useMemo(() => buildThreads(comments), [comments]);
  const canSubmit = text.trim().length > 0 && !sending;

  const submit = async () => {
    const content = text.trim();
    if (!content || sending) return;
    if (content.length > MAX_COMMENT_CHARS) {
      toast.error(`Commentaire trop long (max ${MAX_COMMENT_CHARS} caractères)`);
      return;
    }
    setSending(true);
    try {
      await addComment(docId, content, replyTo?.id);
      setText("");
      setReplyTo(null);
      toast.success(replyTo ? "Réponse publiée" : "Commentaire publié");
      await onChanged();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Publication impossible"));
    } finally {
      setSending(false);
    }
  };

  const handleDelete = async (c: DocumentComment) => {
    if (deletingId) return;
    setDeletingId(c.id);
    try {
      await deleteComment(docId, c.id);
      if (replyTo?.id === c.id) setReplyTo(null);
      toast.success("Commentaire supprimé");
      await onChanged();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Suppression impossible"));
    } finally {
      setDeletingId(null);
    }
  };

  const canDelete = (c: DocumentComment) =>
    !c.kind && !!user && (user.id === c.author_id || user.role === "admin");

  return (
    <PagePanel
      compact
      title="Discussion"
      subtitle={
        comments.length === 0
          ? "Échanges liés à ce document"
          : `${comments.length} message${comments.length > 1 ? "s" : ""}`
      }
    >
      <div className="space-y-4">
        {alone && canComment && !noteMode && (
          <div className="rounded-lg border border-dashed border-border/70 bg-muted/30 px-4 py-5 text-center">
            <p className="text-sm font-medium text-foreground">
              Vous êtes seul(e) à voir ce document
            </p>
            <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
              La discussion sert à échanger avec d&apos;autres personnes : partagez le
              document avec un collègue (droit « Commenter ») ou invitez-le à
              co-éditer.
            </p>
            <div className="mt-3 flex flex-wrap justify-center gap-2">
              {onShare && (
                <Button size="sm" className="gap-1.5" onClick={onShare}>
                  <ShareNetwork className="h-4 w-4" /> Partager pour discuter
                </Button>
              )}
              <Button size="sm" variant="ghost" onClick={() => setNoteMode(true)}>
                Écrire une note pour moi
              </Button>
            </div>
          </div>
        )}
        {!canComment && (
          <p className="flex items-start gap-2 rounded-lg border border-border/60 bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
            <Lock className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            Vous pouvez lire la discussion mais pas y écrire : le droit « Commenter »
            ne vous a pas été accordé.
          </p>
        )}
        {showComposer && (
        <div className="space-y-2">
          {replyTo && (
            <div className="flex items-start justify-between gap-2 rounded-lg border border-border/60 bg-muted/50 px-2.5 py-2 text-xs">
              <div className="min-w-0">
                <p className="font-medium text-foreground">
                  Réponse à {authorLabel(replyTo)}
                </p>
                <p className="mt-0.5 line-clamp-2 text-muted-foreground">
                  {replyTo.content}
                </p>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 w-7 shrink-0 p-0"
                aria-label="Annuler la réponse"
                onClick={() => setReplyTo(null)}
              >
                <X className="h-3.5 w-3.5" />
              </Button>
            </div>
          )}
          <Textarea
            rows={3}
            maxLength={MAX_COMMENT_CHARS}
            placeholder={
              replyTo
                ? "Écrire une réponse…"
                : "Commenter ce document (questions, décisions, contexte)…"
            }
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                e.preventDefault();
                void submit();
              }
            }}
            disabled={sending}
            className="min-h-[72px] resize-y"
          />
          <div className="flex items-center justify-between gap-2">
            <p className="text-[11px] text-muted-foreground">
              Ctrl/⌘ + Entrée pour envoyer
            </p>
            <Button
              size="sm"
              disabled={!canSubmit}
              onClick={() => void submit()}
              aria-label="Envoyer"
            >
              <PaperPlaneTilt className="mr-1.5 h-4 w-4" weight="bold" />
              {sending ? "Envoi…" : replyTo ? "Répondre" : "Publier"}
            </Button>
          </div>
        </div>
        )}

        <ul className="max-h-[min(28rem,50vh)] space-y-3 overflow-y-auto overscroll-contain pr-0.5">
          {threads.length === 0 ? (
            alone && !noteMode ? null : (
              <li className="rounded-lg border border-dashed border-border/70 px-3 py-6 text-center text-sm text-muted-foreground">
                Aucun commentaire. Posez une question ou notez une décision liée
                à ce document.
              </li>
            )
          ) : (
            threads.map(({ root, replies }) => (
              <li key={root.id} className="space-y-2">
                <CommentItem
                  comment={root}
                  canDelete={canDelete(root)}
                  deleting={deletingId === root.id}
                  canReply={canComment}
                  onReply={() => setReplyTo(root)}
                  onDelete={() => void handleDelete(root)}
                />
                {replies.length > 0 && (
                  <ul className="ml-3 space-y-2 border-l border-border/60 pl-3">
                    {replies.map((r) => (
                      <li key={r.id}>
                        <CommentItem
                          comment={r}
                          nested
                          canDelete={canDelete(r)}
                          deleting={deletingId === r.id}
                          canReply={canComment}
                          onReply={() => setReplyTo(root)}
                          onDelete={() => void handleDelete(r)}
                        />
                      </li>
                    ))}
                  </ul>
                )}
              </li>
            ))
          )}
        </ul>
      </div>
    </PagePanel>
  );
}

function CommentItem({
  comment,
  nested = false,
  canDelete,
  deleting,
  canReply = true,
  onReply,
  onDelete,
}: {
  comment: DocumentComment;
  nested?: boolean;
  canDelete: boolean;
  deleting: boolean;
  canReply?: boolean;
  onReply: () => void;
  onDelete: () => void;
}) {
  const decision = comment.kind ? DECISION_BADGE[comment.kind] : undefined;
  return (
    <article
      className={
        (nested
          ? "rounded-md bg-muted/30 px-2.5 py-2"
          : "rounded-lg border border-border/50 bg-muted/40 px-3 py-2.5") +
        (decision ? ` border-l-4 ${decision.bar}` : "")
      }
    >
      <div className="flex gap-2.5">
        <div
          className="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-primary/15 text-[10px] font-semibold text-primary"
          aria-hidden
        >
          {authorInitials(comment)}
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
            <span className="truncate text-sm font-medium text-foreground">
              {authorLabel(comment)}
            </span>
            {decision && <Badge tone={decision.tone}>{decision.label}</Badge>}
            <time
              className="text-[11px] text-muted-foreground"
              dateTime={comment.created_at}
              title={new Date(comment.created_at).toLocaleString("fr-FR")}
            >
              {formatRelativeFr(comment.created_at)}
            </time>
          </div>
          <p className="mt-1 whitespace-pre-wrap break-words text-sm leading-relaxed text-foreground">
            {comment.content}
          </p>
          <div className="mt-1.5 flex items-center gap-1">
            {canReply && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 gap-1 px-2 text-xs text-muted-foreground"
                onClick={onReply}
              >
                <ArrowBendUpLeft className="h-3.5 w-3.5" />
                Répondre
              </Button>
            )}
            {canDelete && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 w-7 p-0 text-muted-foreground hover:text-destructive"
                aria-label="Supprimer"
                disabled={deleting}
                onClick={onDelete}
              >
                <Trash className="h-3.5 w-3.5" />
              </Button>
            )}
          </div>
        </div>
      </div>
    </article>
  );
}
