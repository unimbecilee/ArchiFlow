"use client";

import { useRef, useState } from "react";
import { useParams } from "next/navigation";
import { CheckCircle, UploadSimple, WarningCircle } from "@phosphor-icons/react";
import { PublicCard } from "@/components/auth/public-card";
import { LinkPasswordForm } from "@/components/links/link-password-form";
import { usePublicLink } from "@/components/links/use-public-link";
import { formatBytes } from "@/lib/format-bytes";
import {
  depositFile,
  openDeposit,
  publicError,
} from "@/services/public-links.service";

type Item = {
  key: string;
  name: string;
  size: number;
  percent: number;
  error?: string;
};

export default function DepotPublicPage() {
  const { token } = useParams<{ token: string }>();
  const { data, needsPassword, error, busy, load, refresh } = usePublicLink(
    token,
    openDeposit,
  );
  const [items, setItems] = useState<Item[]>([]);
  const [sending, setSending] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  if (needsPassword) {
    return (
      <PublicCard
        title="Dépôt protégé"
        subtitle="Le demandeur vous a communiqué un mot de passe."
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

  const send = async (files: File[]) => {
    if (sending || files.length === 0) return;
    setSending(true);
    for (const [index, file] of Array.from(files.entries())) {
      const key = `${Date.now()}-${index}`;
      const update = (patch: Partial<Item>) =>
        setItems((prev) =>
          prev.map((it) => (it.key === key ? { ...it, ...patch } : it)),
        );
      setItems((prev) => [
        ...prev,
        { key, name: file.name, size: file.size, percent: 0 },
      ]);
      try {
        await depositFile(token, data.ticket, file, (percent) =>
          update({ percent }),
        );
      } catch (err) {
        update({ error: publicError(err, "Envoi impossible") });
      }
    }
    setSending(false);
    await refresh();
  };

  const full = data.remaining === 0;

  return (
    <PublicCard title={data.title} subtitle={data.description}>
      <div className="space-y-4">
        <button
          type="button"
          disabled={full || sending}
          onClick={() => input.current?.click()}
          onDragOver={(e) => e.preventDefault()}
          onDrop={(e) => {
            e.preventDefault();
            if (!full) void send(Array.from(e.dataTransfer.files));
          }}
          className="flex w-full flex-col items-center gap-2 rounded-xl border-2 border-dashed border-primary/35 bg-accent-soft/60 px-4 py-7 text-center hover:border-primary/60 disabled:cursor-not-allowed disabled:opacity-60"
        >
          <UploadSimple className="h-6 w-6 text-primary" />
          <span className="text-sm font-medium text-foreground">
            {full
              ? "Tous les fichiers attendus ont été reçus"
              : sending
                ? "Envoi en cours…"
                : "Déposez vos fichiers ou cliquez pour parcourir"}
          </span>
          <span className="text-xs text-muted-foreground">
            {data.remaining} fichier(s) restant(s) · {data.max_file_size_mb} Mo
            au maximum chacun
          </span>
        </button>
        <input
          ref={input}
          type="file"
          multiple
          className="hidden"
          onChange={(e) => {
            void send(Array.from(e.target.files ?? []));
            e.target.value = "";
          }}
        />
        <ul className="space-y-2">
          {items.map((it) => (
            <li
              key={it.key}
              className="rounded-xl border border-border px-3 py-2"
            >
              <div className="flex items-center justify-between gap-2 text-sm">
                <span className="min-w-0 truncate">{it.name}</span>
                {it.error ? (
                  <WarningCircle className="h-4 w-4 shrink-0 text-destructive" />
                ) : it.percent === 100 ? (
                  <CheckCircle
                    className="h-4 w-4 shrink-0 text-primary"
                    weight="fill"
                  />
                ) : (
                  <span className="shrink-0 text-xs">{it.percent}%</span>
                )}
              </div>
              <p
                className={`text-xs ${it.error ? "text-destructive" : "text-muted-foreground"}`}
              >
                {it.error ??
                  (it.percent === 100
                    ? `Reçu · ${formatBytes(it.size)}`
                    : formatBytes(it.size))}
              </p>
            </li>
          ))}
        </ul>
        {data.expires_at && (
          <p className="text-xs text-muted-foreground">
            Dépôt ouvert jusqu&apos;au{" "}
            {new Date(data.expires_at).toLocaleString("fr-FR")}.
          </p>
        )}
      </div>
    </PublicCard>
  );
}
