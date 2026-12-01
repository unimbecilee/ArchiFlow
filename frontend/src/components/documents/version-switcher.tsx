"use client";

import { useEffect, useState } from "react";
import { toast } from "sonner";
import { ArrowSquareOut, ClockClockwise, DownloadSimple } from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import type { DocumentVersion } from "@/types/collaboration";
import {
  restoreVersion,
  versionDownloadUrl,
  versionPreviewUrl,
} from "@/services/collaboration.service";
import api from "@/lib/api";
import { getApiErrorMessage } from "@/lib/api-error";
import { useConfirm } from "@/components/feedback/confirm-provider";
import { DocumentOfficeEditor } from "@/components/documents/document-office-editor";
import type { Document } from "@/types/documents";
import { fetchAuthenticated, readFetchError } from "@/lib/fetch-auth";
import { resolvePreviewKind } from "@/lib/preview-kind";

export type VersionSelection =
  | { kind: "current"; versionNumber: number }
  | { kind: "archive"; version: DocumentVersion };

type VersionSwitcherProps = {
  docId: number;
  currentVersionNumber: number;
  rejectedAtVersion?: number | null;
  versions: DocumentVersion[];
  selection: VersionSelection;
  onSelect: (sel: VersionSelection) => void;
  /** Droit de modifier : active « Modifier cette version ». */
  canEdit?: boolean;
  /** Appelé après la création d'une version par restauration. */
  onRestored?: () => void;
};

export function VersionSwitcher({
  docId,
  currentVersionNumber,
  rejectedAtVersion,
  versions,
  selection,
  onSelect,
  canEdit = false,
  onRestored,
}: VersionSwitcherProps) {
  const confirm = useConfirm();
  // La version courante a déjà sa pastille : on ne la répète pas parmi les archives.
  const sorted = versions
    .filter((v) => v.version_number !== currentVersionNumber)
    .sort((a, b) => b.version_number - a.version_number);
  const isCurrentSelected = selection.kind === "current";

  const handleDownload = async () => {
    let path: string;
    let name: string;
    if (selection.kind === "current") {
      path = `/api/documents/${docId}/download`;
      name = `document-v${currentVersionNumber}`;
    } else {
      path = versionDownloadUrl(docId, selection.version.id);
      name = selection.version.file_name;
    }
    const base = api.defaults.baseURL || "";
    const res = await fetchAuthenticated(`${base}${path}`);
    if (!res.ok) throw new Error(await readFetchError(res));
    const blob = await res.blob();
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = name;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  const handleEditVersion = async () => {
    if (selection.kind !== "archive") return;
    const v = selection.version;
    const ok = await confirm({
      title: `Modifier la version ${v.version_number}`,
      description: `Une nouvelle version (v${currentVersionNumber + 1}) sera créée à partir du contenu de la version ${v.version_number}, puis vous pourrez la modifier. L'historique est conservé.`,
      confirmLabel: "Créer et modifier",
    });
    if (!ok) return;
    try {
      const nv = await restoreVersion(docId, v.id);
      toast.success(`Version v${nv.version_number} créée à partir de v${v.version_number}`, {
        action: {
          label: "Ouvrir l'éditeur",
          onClick: () => window.open(`/documents/${docId}/editer`, "_blank", "noopener"),
        },
        duration: 12000,
      });
      onSelect({ kind: "current", versionNumber: nv.version_number });
      onRestored?.();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Restauration impossible"));
    }
  };

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          onClick={() =>
            onSelect({ kind: "current", versionNumber: currentVersionNumber })
          }
          className={`rounded-full px-3 py-1.5 text-sm font-medium transition-colors ${
            isCurrentSelected
              ? "bg-primary text-white"
              : "bg-muted text-foreground hover:bg-muted"
          }`}
        >
          v{currentVersionNumber} (courante)
          {rejectedAtVersion === currentVersionNumber && (
            <span className="ml-1.5 text-xs opacity-90">rejetee</span>
          )}
        </button>
        {sorted.map((v) => {
          const selected =
            selection.kind === "archive" && selection.version.id === v.id;
          const isRejected = rejectedAtVersion === v.version_number;
          return (
            <button
              key={v.id}
              type="button"
              onClick={() => onSelect({ kind: "archive", version: v })}
              className={`rounded-full px-3 py-1.5 text-sm font-medium transition-colors ${
                selected
                  ? "bg-primary text-white"
                  : "bg-muted text-foreground hover:bg-muted"
              }`}
            >
              v{v.version_number}
              {isRejected && (
                <span
                  className={`ml-1.5 text-xs ${selected ? "opacity-90" : "text-destructive"}`}
                >
                  rejetee
                </span>
              )}
            </button>
          );
        })}
      </div>
      <Button
        variant="outline"
        size="sm"
        className="gap-1.5"
        onClick={handleDownload}
      >
        <DownloadSimple className="h-4 w-4" />
        Telecharger cette version
      </Button>
      {canEdit && selection.kind === "archive" && (
        <Button
          variant="outline"
          size="sm"
          className="ml-2 gap-1.5"
          onClick={() => void handleEditVersion()}
        >
          <ClockClockwise className="h-4 w-4" />
          Modifier cette version
        </Button>
      )}
      {canEdit && selection.kind === "current" && (
        <Button
          variant="outline"
          size="sm"
          className="ml-2 gap-1.5"
          onClick={() => window.open(`/documents/${docId}/editer`, "_blank", "noopener")}
        >
          <ArrowSquareOut className="h-4 w-4" />
          Modifier cette version
        </Button>
      )}
    </div>
  );
}

export function VersionPreviewPane({
  docId,
  doc,
  docMime,
  selection,
}: {
  docId: number;
  doc?: Document;
  docMime?: string;
  selection: VersionSelection;
}) {
  if (selection.kind === "current") {
    return null;
  }
  const v = selection.version;
  // Word / Excel / PowerPoint : aperçu fidèle dans Collabora (lecture seule), jamais un téléchargement.
  if (doc && resolvePreviewKind(v.mime_type || docMime || "", v.file_name) === "office") {
    return (
      <div className="h-[min(72dvh,720px)]">
        <DocumentOfficeEditor doc={doc} fill previewOnly versionId={v.id} />
      </div>
    );
  }
  return (
    <ArchivedVersionPreview
      docId={docId}
      versionId={selection.version.id}
      mime={selection.version.mime_type || docMime}
      title={selection.version.file_name}
    />
  );
}

function ArchivedVersionPreview({
  docId,
  versionId,
  mime,
  title,
}: {
  docId: number;
  versionId: number;
  mime?: string;
  title: string;
}) {
  const [src, setSrc] = useState<string | null>(null);
  const [text, setText] = useState<string | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const ac = new AbortController();
    let objectUrl: string | null = null;
    setSrc(null);
    setText(null);
    setFailed(false);

    const base = api.defaults.baseURL || "";
    void fetchAuthenticated(`${base}${versionPreviewUrl(docId, versionId)}`, {
      signal: ac.signal,
    })
      .then(async (r) => {
        if (!r.ok) throw new Error(await readFetchError(r));
        const blob = await r.blob();
        const type = blob.type || mime || "";
        const kind = resolvePreviewKind(type, title);
        if (
          kind === "text" ||
          type.startsWith("text/") ||
          type === "application/json"
        ) {
          const t = await blob.text();
          if (!ac.signal.aborted) setText(t);
          return;
        }
        objectUrl = URL.createObjectURL(blob);
        if (ac.signal.aborted) {
          URL.revokeObjectURL(objectUrl);
          return;
        }
        setSrc(objectUrl);
      })
      .catch(() => {
        if (!ac.signal.aborted) setFailed(true);
      });

    return () => {
      ac.abort();
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [docId, versionId, mime, title]);

  if (failed) {
    return (
      <p className="text-sm text-muted-foreground">
        Apercu indisponible pour ce type. Utilisez telecharger.
      </p>
    );
  }
  if (text != null) {
    return (
      <pre className="max-h-[40vh] overflow-auto rounded-lg border border-border bg-card p-3 text-xs text-foreground">
        {text}
      </pre>
    );
  }
  if (!src) {
    return (
      <p className="text-sm text-muted-foreground">
        Chargement apercu version...
      </p>
    );
  }
  if (
    mime?.startsWith("image/") ||
    /\.(png|jpe?g|gif|webp|bmp|svg)$/i.test(title)
  ) {
    return (
      // eslint-disable-next-line @next/next/no-img-element
      <img
        src={src}
        alt={title}
        className="mx-auto max-h-[40vh] max-w-full rounded-lg"
      />
    );
  }
  if (mime === "application/pdf" || title.toLowerCase().endsWith(".pdf")) {
    return (
      <iframe
        src={src}
        title={title}
        className="h-[40vh] w-full rounded-lg border-0"
      />
    );
  }
  if (mime?.startsWith("audio/")) {
    return <audio controls src={src} className="w-full" />;
  }
  if (mime?.startsWith("video/")) {
    return (
      <video
        controls
        src={src}
        className="mx-auto max-h-[40vh] max-w-full rounded-lg"
      />
    );
  }
  return (
    <p className="text-sm text-muted-foreground">
      Aperçu indisponible pour ce format. Utilisez « Télécharger cette version ».
    </p>
  );
}
