"use client";

import { useState } from "react";
import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  Copy,
  DotsThreeVertical,
  LinkSimple,
  Plus,
  Trash,
  Tray,
} from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Tabs } from "@/components/ui/tabs";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { PageFrame } from "@/components/layout/page-frame";
import { PageHeader } from "@/components/layout/page-header";
import { PagePanel } from "@/components/layout/page-panel";
import { ListSkeleton } from "@/components/layout/list-skeleton";
import { ErrorBanner } from "@/components/layout/error-banner";
import { EmptyState } from "@/components/layout/empty-state";
import { useConfirm } from "@/components/feedback/confirm-provider";
import { copyLink, FileRequestDialog } from "@/components/links/link-dialogs";
import { getApiErrorMessage } from "@/lib/api-error";
import { formatBytes } from "@/lib/format-bytes";
import {
  closeFileRequest,
  depositLink,
  listFileRequests,
  listFileRequestUploads,
  listShares,
  revokeShare,
  shareLink,
  type FileRequest,
} from "@/services/external-links.service";

const day = (value?: string) =>
  value ? new Date(value).toLocaleDateString("fr-FR") : null;

function LinkRow({
  title,
  details,
  url,
  open,
  removeLabel,
  onRemove,
  badge,
  children,
}: {
  title: React.ReactNode;
  details: string;
  url: () => string;
  open: () => string;
  removeLabel: string;
  onRemove: () => void;
  badge?: React.ReactNode;
  children?: React.ReactNode;
}) {
  return (
    <li className="rounded-2xl border border-border bg-card p-4">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2 text-sm font-medium">
            {title}
            {badge}
          </div>
          <p className="mt-1 text-xs text-muted-foreground">{details}</p>
        </div>
        <Button
          variant="outline"
          size="sm"
          className="gap-1.5"
          onClick={() => void copyLink(url())}
        >
          <Copy className="h-4 w-4" /> Copier
        </Button>
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" aria-label="Actions du lien">
              <DotsThreeVertical className="h-5 w-5" weight="bold" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-52">
            <DropdownMenuItem
              onSelect={() => window.open(open(), "_blank", "noopener")}
            >
              <LinkSimple className="h-4 w-4" /> Ouvrir la page publique
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive onSelect={onRemove}>
              <Trash className="h-4 w-4" /> {removeLabel}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      {children}
    </li>
  );
}

function Deposits({ request }: { request: FileRequest }) {
  const [open, setOpen] = useState(false);
  const uploads = useQuery({
    queryKey: ["file-request-uploads", request.id],
    queryFn: () => listFileRequestUploads(request.id),
    enabled: open,
  });
  if (request.uploads === 0) return null;
  return (
    <div className="mt-3 border-t border-border pt-2">
      <button
        type="button"
        className="text-xs font-medium text-primary hover:underline"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        {open ? "Masquer" : "Voir"} les fichiers reçus ({request.uploads})
      </button>
      {open && (
        <ul className="mt-2 space-y-1 text-sm">
          {uploads.isPending && (
            <li className="text-muted-foreground">Chargement…</li>
          )}
          {uploads.data?.map((u) => (
            <li key={u.id} className="flex justify-between gap-3">
              {u.document_id ? (
                <Link
                  href={`/documents/${u.document_id}`}
                  className="min-w-0 truncate hover:text-primary"
                >
                  {u.file_name}
                </Link>
              ) : (
                <span className="min-w-0 truncate">{u.file_name}</span>
              )}
              <span className="shrink-0 text-xs text-muted-foreground">
                {formatBytes(u.size)} ·{" "}
                {new Date(u.uploaded_at).toLocaleString("fr-FR")}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export default function LiensExternesPage() {
  const confirm = useConfirm();
  const [tab, setTab] = useState("partages");
  const [creating, setCreating] = useState(false);
  const shares = useQuery({
    queryKey: ["external-shares"],
    queryFn: listShares,
    staleTime: 0,
  });
  const requests = useQuery({
    queryKey: ["file-requests"],
    queryFn: listFileRequests,
    staleTime: 0,
  });

  const remove = async (
    title: string,
    description: string,
    action: () => Promise<void>,
    reload: () => unknown,
  ) => {
    const ok = await confirm({
      title,
      description,
      confirmLabel: title,
      destructive: true,
    });
    if (!ok) return;
    try {
      await action();
      toast.success("Lien désactivé");
      reload();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Désactivation impossible"));
    }
  };

  const active = tab === "partages" ? shares : requests;

  return (
    <PageFrame>
      <PageHeader
        title="Liens externes"
        description="Partagez un document ou recevez des fichiers avec des personnes sans compte."
        icon={<LinkSimple className="h-5 w-5" weight="regular" />}
        actions={
          <Button
            size="sm"
            className="gap-1.5"
            onClick={() => setCreating(true)}
          >
            <Plus className="h-4 w-4" weight="bold" /> Demander des fichiers
          </Button>
        }
      />
      <Tabs
        value={tab}
        onValueChange={setTab}
        tabs={[
          {
            id: "partages",
            label: `Liens de partage (${shares.data?.length ?? 0})`,
          },
          {
            id: "depots",
            label: `Demandes de dépôt (${requests.data?.length ?? 0})`,
          },
        ]}
      />
      {active.isError && <ErrorBanner message="Chargement impossible" />}
      <PagePanel
        title={tab === "partages" ? "Documents partagés" : "Dépôts ouverts"}
        subtitle={
          tab === "partages"
            ? "Créez un lien depuis le menu d'un document : « Lien externe »."
            : "Les fichiers reçus sont ajoutés à vos documents."
        }
      >
        {active.isPending ? (
          <ListSkeleton />
        ) : tab === "partages" ? (
          shares.data?.length ? (
            <ul className="space-y-3">
              {shares.data.map((s) => (
                <LinkRow
                  key={s.id}
                  title={
                    <Link
                      href={`/documents/${s.document_id}`}
                      className="hover:text-primary"
                    >
                      {s.document_title || s.file_name || "Document supprimé"}
                    </Link>
                  }
                  badge={
                    !s.available && <Badge tone="warning">Indisponible</Badge>
                  }
                  details={[
                    s.permissions.includes("download")
                      ? `${s.download_count}${s.max_downloads ? ` / ${s.max_downloads}` : ""} téléchargement(s)`
                      : "Aperçu seul",
                    s.has_password ? "mot de passe" : "sans mot de passe",
                    s.expires_at
                      ? `expire le ${day(s.expires_at)}`
                      : "sans expiration",
                  ].join(" · ")}
                  url={() => shareLink(s.token)}
                  open={() => shareLink(s.token)}
                  removeLabel="Révoquer"
                  onRemove={() =>
                    void remove(
                      "Révoquer",
                      "Le lien cessera immédiatement de fonctionner.",
                      () => revokeShare(s.id),
                      shares.refetch,
                    )
                  }
                />
              ))}
            </ul>
          ) : (
            <EmptyState
              title="Aucun lien de partage"
              description="Ouvrez le menu d'un document puis « Lien externe »."
              icon={<LinkSimple className="h-6 w-6" weight="regular" />}
            />
          )
        ) : requests.data?.length ? (
          <ul className="space-y-3">
            {requests.data.map((r) => (
              <LinkRow
                key={r.id}
                title={<span>{r.title}</span>}
                badge={
                  r.expires_at && new Date(r.expires_at) < new Date() ? (
                    <Badge tone="warning">Expirée</Badge>
                  ) : r.uploads >= r.max_files ? (
                    <Badge>Complète</Badge>
                  ) : null
                }
                details={[
                  `${r.uploads} / ${r.max_files} fichier(s)`,
                  `${r.max_file_size_mb} Mo max`,
                  r.has_password ? "mot de passe" : "sans mot de passe",
                  r.expires_at
                    ? `expire le ${day(r.expires_at)}`
                    : "sans expiration",
                ].join(" · ")}
                url={() => depositLink(r.token)}
                open={() => depositLink(r.token)}
                removeLabel="Fermer le dépôt"
                onRemove={() =>
                  void remove(
                    "Fermer le dépôt",
                    "Plus aucun fichier ne pourra être déposé. Les fichiers reçus sont conservés.",
                    () => closeFileRequest(r.id),
                    requests.refetch,
                  )
                }
              >
                <Deposits request={r} />
              </LinkRow>
            ))}
          </ul>
        ) : (
          <EmptyState
            title="Aucune demande de dépôt"
            description="Demandez des fichiers à un partenaire sans lui créer de compte."
            icon={<Tray className="h-6 w-6" weight="regular" />}
          />
        )}
      </PagePanel>
      {creating && (
        <FileRequestDialog
          onClose={() => setCreating(false)}
          onCreated={() => {
            setTab("depots");
            void requests.refetch();
          }}
        />
      )}
    </PageFrame>
  );
}
