"use client";

import * as React from "react";
import Link from "next/link";
import {
  ArrowUUpLeft,
  Archive,
  Bell,
  CaretDown,
  CheckCircle,
  Eye,
  Flag,
  Funnel,
  Gavel,
  Play,
  Prohibit,
  Robot,
  ShieldCheck,
  Siren,
  UserSwitch,
  XCircle,
} from "@phosphor-icons/react";
import type { Icon } from "@phosphor-icons/react";
import { cn } from "@/lib/utils";
import { INSTANCE_STATUS_LABELS, roleLabel } from "@/lib/workflow-labels";
import type { HistoryEntry } from "@/services/workflow-history.service";

type Look = { icon: Icon; ring: string; text: string };

const NEUTRAL: Look = { icon: Gavel, ring: "bg-muted ring-border", text: "text-muted-foreground" };

function lookOf(e: HistoryEntry): Look {
  if (e.category === "decision" && e.decision === "APPROUVE")
    return { icon: CheckCircle, ring: "bg-success-soft ring-success/30", text: "text-success-soft-foreground" };
  if (e.category === "decision" && e.decision === "REJETE")
    return { icon: XCircle, ring: "bg-destructive-soft ring-destructive/30", text: "text-destructive-soft-foreground" };
  if (e.category === "decision" && e.decision === "RENVOYE")
    return { icon: ArrowUUpLeft, ring: "bg-warning-soft ring-warning/40", text: "text-warning-soft-foreground" };
  const map: Record<string, Icon> = {
    DEMARRE: Play,
    REPRIS_APRES_CORRECTION: Play,
    ETAPE_ACTIVEE: Flag,
    ETAPE_IGNOREE: Funnel,
    RAPPEL: Bell,
    ESCALADE: Siren,
    RENVOYE_POUR_CORRECTION: ArrowUUpLeft,
    ANNULE: Prohibit,
    TERMINE: CheckCircle,
    ACTION_AUTOMATIQUE: Archive,
    CONSULTATION: Eye,
    DECISION_PAR_DELEGUE: UserSwitch,
  };
  return { ...NEUTRAL, icon: map[e.type] ?? Gavel };
}

function who(e: HistoryEntry): string {
  return e.actor?.name ?? "Le système";
}

/** Phrase lisible : « Mariam KOFFI a approuvé l'étape « Responsable » ». */
function sentence(e: HistoryEntry): string {
  const step = e.step_name ? ` « ${e.step_name} »` : "";
  if (e.category === "decision" && e.decision) {
    const verb =
      e.decision === "APPROUVE"
        ? "a approuvé"
        : e.decision === "REJETE"
          ? "a rejeté"
          : "a renvoyé pour correction";
    return `${who(e)} ${verb} l'étape${step}`;
  }
  switch (e.type) {
    case "DEMARRE":
      return `${who(e)} a lancé la validation`;
    case "REPRIS_APRES_CORRECTION":
      return `${who(e)} a repris la validation après correction`;
    case "ANNULE":
      return `${who(e)} a annulé la validation`;
    case "CONSULTATION":
      return `${who(e)} ${e.consulted_kind === "download" ? "a téléchargé le" : "a ouvert l'aperçu du"} document`;
    case "ETAPE_ACTIVEE":
      return `Étape${step} activée`;
    case "ETAPE_IGNOREE":
      return `Étape${step} ignorée`;
    case "RAPPEL":
      return `Rappel envoyé${step ? ` pour l'étape${step}` : ""}`;
    case "ESCALADE":
      return `Délai dépassé : escalade${step ? ` de l'étape${step}` : ""}`;
    case "RENVOYE_POUR_CORRECTION":
      return "Document renvoyé pour correction";
    case "TERMINE":
      return "Validation terminée";
    case "ACTION_AUTOMATIQUE":
      return "Action automatique";
    default:
      return e.type;
  }
}

function fmt(iso: string) {
  return new Date(iso).toLocaleString("fr-FR", { dateStyle: "medium", timeStyle: "medium" });
}

function Entry({ e, showDocument }: { e: HistoryEntry; showDocument: boolean }) {
  const look = lookOf(e);
  const Ico = look.icon;
  const [open, setOpen] = React.useState(false);
  const hasProof = !!(e.document_version || e.content_sha256 || e.attested || e.consulted_kind);
  const text = sentence(e);
  const norm = (s: string) => s.toLowerCase().replace(/\s+/g, " ").trim();
  // Le détail n'est montré que s'il apporte quelque chose de plus que la phrase.
  const moreText =
    e.detail && e.category !== "decision" && norm(e.detail) !== norm(text) ? e.detail : "";

  return (
    <li className="relative flex gap-3">
      <span
        className={cn(
          "z-10 mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full ring-1",
          look.ring,
        )}
        aria-hidden
      >
        <Ico className={cn("h-4 w-4", look.text)} weight="fill" />
      </span>
      <div className="min-w-0 flex-1 rounded-lg border border-border/60 bg-card px-3 py-2.5">
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <p className="text-sm font-medium text-foreground">{text}</p>
          {e.automatic && (
            <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-[10px] font-medium text-muted-foreground">
              <Robot className="h-3 w-3" /> automatique
            </span>
          )}
          {e.on_behalf_of && (
            <span className="inline-flex items-center gap-1 rounded-full bg-info-soft px-2 py-0.5 text-[10px] font-medium text-info-soft-foreground">
              <UserSwitch className="h-3 w-3" /> par délégation de {e.on_behalf_of.name}
            </span>
          )}
        </div>

        <p className="mt-0.5 flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
          <time dateTime={e.at}>{fmt(e.at)}</time>
          {e.round > 1 && <span>· tour {e.round}</span>}
          {e.actor && (
            <span title={e.actor.email}>
              · {e.actor.email}
              {e.actor.role ? ` (${roleLabel(e.actor.role)})` : ""}
            </span>
          )}
        </p>

        {showDocument && (
          <p className="mt-1 text-xs text-muted-foreground">
            Document :{" "}
            <Link
              href={`/documents/${e.document_id}`}
              className="font-medium text-foreground underline-offset-2 hover:underline"
            >
              {e.document_title || `#${e.document_id}`}
            </Link>
            {" · "}
            <Link
              href={`/workflows/instances/${e.instance_id}`}
              className="underline-offset-2 hover:underline"
            >
              {e.workflow_name || "Circuit"} · {INSTANCE_STATUS_LABELS[e.instance_status] ?? e.instance_status}
            </Link>
          </p>
        )}

        {e.comment && (
          <blockquote className="mt-2 border-l-2 border-border pl-3 text-sm text-foreground/90">
            {e.comment}
          </blockquote>
        )}
        {moreText && <p className="mt-1 text-sm text-muted-foreground">{moreText}</p>}

        {hasProof && (
          <div className="mt-1.5">
            <button
              type="button"
              onClick={() => setOpen((v) => !v)}
              aria-expanded={open}
              className="inline-flex items-center gap-1 text-xs font-medium text-muted-foreground hover:text-foreground"
            >
              <CaretDown className={cn("h-3 w-3 transition-transform", open && "rotate-180")} />
              {open ? "Masquer les détails" : "Détails et preuves"}
            </button>
            {open && (
              <dl className="mt-2 grid gap-x-4 gap-y-1 text-xs sm:grid-cols-2">
                {e.round > 0 && <Row k="Tour de validation" v={String(e.round)} />}
                {e.step_name && <Row k="Étape" v={e.step_name} />}
                {e.document_version ? <Row k="Version du document validée" v={`v${e.document_version}`} /> : null}
                {e.consulted_kind && (
                  <Row k="Preuve de lecture" v={e.consulted_kind === "download" ? "document téléchargé" : "aperçu consulté"} />
                )}
                {e.category === "decision" && (
                  <Row k="Attestation de lecture" v={e.attested ? "cochée" : "non cochée"} icon={<ShieldCheck className="h-3 w-3" />} />
                )}
                {e.content_sha256 && (
                  <div className="sm:col-span-2">
                    <dt className="text-muted-foreground">Empreinte SHA-256 du fichier validé</dt>
                    <dd className="break-all font-mono text-[11px] text-foreground">{e.content_sha256}</dd>
                  </div>
                )}
              </dl>
            )}
          </div>
        )}
      </div>
    </li>
  );
}

function Row({ k, v, icon }: { k: string; v: string; icon?: React.ReactNode }) {
  return (
    <div>
      <dt className="text-muted-foreground">{k}</dt>
      <dd className="flex items-center gap-1 text-foreground">
        {icon}
        {v}
      </dd>
    </div>
  );
}

/** Historique unifié d'un circuit : qui a fait quoi, quand, avec commentaires et preuves. */
export function WorkflowHistoryList({
  entries,
  showDocument = true,
  empty = "Aucun événement pour ces critères.",
}: {
  entries: HistoryEntry[];
  showDocument?: boolean;
  empty?: string;
}) {
  if (entries.length === 0) {
    return <p className="text-sm text-muted-foreground">{empty}</p>;
  }
  return (
    <ol className="relative space-y-3">
      <span aria-hidden className="absolute bottom-2 left-4 top-2 w-px bg-border" />
      {entries.map((e) => (
        <Entry key={e.key} e={e} showDocument={showDocument} />
      ))}
    </ol>
  );
}
