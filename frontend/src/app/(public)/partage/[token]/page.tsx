"use client";

import { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import { DownloadSimple, Eye } from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { PublicCard } from "@/components/auth/public-card";
import { LinkPasswordForm } from "@/components/links/link-password-form";
import { usePublicLink } from "@/components/links/use-public-link";
import { formatBytes } from "@/lib/format-bytes";
import { resolvePreviewKind } from "@/lib/preview-kind";
import {
  openShare,
  shareContentUrl,
  type PublicShare,
} from "@/services/public-links.service";

const MAX_PREVIEW_BYTES = 50 * 1024 * 1024;

export default function PartagePublicPage() {
  const { token } = useParams<{ token: string }>();
  const { data, needsPassword, error, busy, load, refresh } = usePublicLink(
    token,
    openShare,
  );

  if (needsPassword) {
    return (
      <PublicCard
        title="Document protégé"
        subtitle="L'expéditeur vous a communiqué un mot de passe."
      >
        <LinkPasswordForm
          error={error}
          busy={busy}
          onSubmit={(p) => void load(p)}
        />
      </PublicCard>
    );
  }
  if (!data) {
    return (
      <PublicCard title={busy ? "Chargement…" : "Lien indisponible"}>
        <p className="text-sm text-muted-foreground">{error}</p>
      </PublicCard>
    );
  }
  return <SharedFile token={token} share={data} onRefresh={refresh} />;
}

function SharedFile({
  token,
  share,
  onRefresh,
}: {
  token: string;
  share: PublicShare;
  onRefresh: () => Promise<void>;
}) {
  const kind = resolvePreviewKind(share.mime_type, share.file_name);
  const previewable =
    share.can_preview &&
    share.size <= MAX_PREVIEW_BYTES &&
    kind !== "unknown" &&
    kind !== "office";
  const [preview, setPreview] = useState<{ url: string; text?: string } | null>(
    null,
  );
  const [message, setMessage] = useState<string | null>(null);

  useEffect(
    () => () => {
      if (preview?.url) URL.revokeObjectURL(preview.url);
    },
    [preview],
  );

  const showPreview = async () => {
    setMessage(null);
    const res = await fetch(shareContentUrl(token, "preview", share.ticket));
    if (!res.ok) {
      setMessage("Aperçu indisponible : rechargez la page.");
      return;
    }
    const blob = await res.blob();
    if (kind === "text") {
      setPreview({ url: "", text: (await blob.text()).slice(0, 200_000) });
    } else {
      setPreview({ url: URL.createObjectURL(blob) });
    }
  };

  const download = () => {
    const a = document.createElement("a");
    a.href = shareContentUrl(token, "download", share.ticket);
    a.download = share.file_name;
    a.click();
    // Met à jour le nombre de téléchargements restants.
    window.setTimeout(() => void onRefresh(), 2500);
  };

  return (
    <PublicCard
      title={share.title}
      subtitle={`${share.file_name} · ${formatBytes(share.size)}`}
      wide={preview != null}
    >
      <div className="space-y-4">
        <div className="flex flex-wrap gap-2">
          {share.can_download && (
            <Button onClick={download} className="gap-1.5">
              <DownloadSimple className="h-4 w-4" /> Télécharger
            </Button>
          )}
          {previewable && !preview && (
            <Button
              variant="outline"
              onClick={() => void showPreview()}
              className="gap-1.5"
            >
              <Eye className="h-4 w-4" /> Aperçu
            </Button>
          )}
        </div>
        {!previewable && !share.can_download && (
          <p className="text-sm text-muted-foreground">
            Ce format ne peut pas être affiché dans le navigateur.
          </p>
        )}
        {message && <p className="text-sm text-destructive">{message}</p>}
        {preview &&
          (kind === "text" ? (
            <pre className="max-h-[60vh] overflow-auto rounded-xl border border-border p-3 text-xs">
              {preview.text}
            </pre>
          ) : kind === "image" ? (
            // eslint-disable-next-line @next/next/no-img-element
            <img
              src={preview.url}
              alt={share.title}
              className="mx-auto max-h-[60vh] max-w-full rounded-xl"
            />
          ) : kind === "audio" ? (
            <audio controls src={preview.url} className="w-full" />
          ) : kind === "video" ? (
            <video controls src={preview.url} className="max-h-[60vh] w-full" />
          ) : (
            <iframe
              src={preview.url}
              title={share.title}
              className="h-[60vh] w-full rounded-xl border border-border"
            />
          ))}
        <p className="text-xs text-muted-foreground">
          {share.expires_at &&
            `Lien valable jusqu'au ${new Date(share.expires_at).toLocaleString("fr-FR")}. `}
          {share.downloads_left != null &&
            `${share.downloads_left} téléchargement(s) restant(s).`}
        </p>
      </div>
    </PublicCard>
  );
}
