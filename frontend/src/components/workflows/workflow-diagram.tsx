"use client";

import {
  ArrowRight,
  Archive,
  CheckCircle,
  Clock,
  FlagCheckered,
  FlagPennant,
  Funnel,
  Lightning,
  Prohibit,
  Siren,
  UsersThree,
  XCircle,
  ArrowUUpLeft,
} from "@phosphor-icons/react";
import { cn } from "@/lib/utils";
import {
  APPROVAL_TYPE_SHORT,
  INSTANCE_STATUS_LABELS,
  dueLabel,
  slaLabel,
} from "@/lib/workflow-labels";

export type DiagramStep = {
  id: number | string;
  ordre: number;
  nom: string;
  type: string;
  /** Nombre d'approbations requises (quorum / unanimité). */
  requis?: number;
  approbateurs: string;
  slaHours?: number;
  /** Condition d'application, ex. « classification CONFIDENTIEL ». */
  condition?: string;
  /** Statut d'exécution (absent dans l'éditeur : simple aperçu du circuit). */
  statut?: string;
  approbations?: number;
  echeance?: string;
  enRetard?: boolean;
  escalade?: boolean;
  /** Une escalade est configurée pour cette étape. */
  escaladePossible?: boolean;
  /** Étape qui ne s'appliquera pas à ce document (routage). */
  ignoree?: boolean;
};

type Props = {
  steps: DiagramStep[];
  /** Action exécutée automatiquement après l'approbation complète (ex. « ARCHIVE »). */
  onApproved?: string;
  /** Statut de l'instance, pour colorer le nœud d'arrivée. */
  instanceStatus?: string;
  className?: string;
};

function tone(statut?: string, ignoree?: boolean) {
  if (ignoree || statut === "IGNOREE")
    return {
      box: "border-dashed border-border bg-muted/30 opacity-70",
      icon: <Funnel className="h-4 w-4 text-muted-foreground" weight="duotone" />,
    };
  switch (statut) {
    case "APPROUVE":
      return {
        box: "border-primary/40 bg-accent-soft/60",
        icon: <CheckCircle className="h-4 w-4 text-primary" weight="fill" />,
      };
    case "REJETE":
      return {
        box: "border-destructive/40 bg-destructive-soft/50",
        icon: <XCircle className="h-4 w-4 text-destructive" weight="fill" />,
      };
    case "RENVOYE":
      return {
        box: "border-warning/50 bg-warning-soft/60",
        icon: (
          <ArrowUUpLeft
            className="h-4 w-4 text-warning-soft-foreground"
            weight="bold"
          />
        ),
      };
    case "EN_COURS":
      return {
        box: "border-warning/60 bg-warning-soft/50 ring-2 ring-warning/30",
        icon: (
          <Clock
            className="h-4 w-4 text-warning-soft-foreground"
            weight="duotone"
          />
        ),
      };
    case "ANNULE":
      return {
        box: "border-border bg-muted/40",
        icon: <Prohibit className="h-4 w-4 text-muted-foreground" />,
      };
    default:
      return {
        box: "border-border bg-card",
        icon: <Clock className="h-4 w-4 text-muted-foreground" />,
      };
  }
}

function Connector({ label }: { label?: string }) {
  return (
    <li
      aria-hidden
      className="flex shrink-0 items-center justify-center text-muted-foreground md:flex-col"
    >
      <ArrowRight className="hidden h-5 w-5 md:block" />
      <ArrowRight className="h-5 w-5 rotate-90 md:hidden" />
      {label && (
        <span className="ml-1 text-[10px] md:ml-0 md:mt-0.5">{label}</span>
      )}
    </li>
  );
}

/**
 * Vue graphique d'un circuit de validation : demande → étapes (type, approbateurs, délai,
 * condition) → arrivée. Sert à l'édition, au choix du circuit et au suivi d'une instance.
 */
export function WorkflowDiagram({
  steps,
  onApproved,
  instanceStatus,
  className,
}: Props) {
  const ordered = steps.slice().sort((a, b) => a.ordre - b.ordre);
  const endTone =
    instanceStatus === "APPROUVE"
      ? "border-primary/40 bg-accent-soft/60"
      : instanceStatus === "REJETE"
        ? "border-destructive/40 bg-destructive-soft/50"
        : "border-border bg-card";

  return (
    <div className={cn("space-y-3", className)}>
      <ol className="flex flex-col items-stretch gap-1 md:flex-row md:flex-wrap md:items-center">
        <li className="flex items-center gap-2 rounded-2xl border border-border bg-muted/40 px-3 py-2 text-sm font-medium text-foreground">
          <FlagPennant className="h-4 w-4 text-muted-foreground" weight="duotone" />
          Demande
        </li>

        {ordered.map((s) => {
          const t = tone(s.statut, s.ignoree);
          return (
            <FragmentStep key={s.id}>
              <Connector label={s.condition ? "si" : undefined} />
              <li
                className={cn(
                  "min-w-[11rem] max-w-[16rem] flex-1 space-y-1.5 rounded-2xl border px-3 py-2.5 text-sm",
                  t.box,
                )}
              >
                <div className="flex items-start justify-between gap-2">
                  <p className="font-semibold leading-snug text-foreground">
                    {s.ordre}. {s.nom}
                  </p>
                  <span className="mt-0.5 shrink-0">{t.icon}</span>
                </div>
                <p className="flex items-start gap-1.5 text-xs text-muted-foreground">
                  <UsersThree className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                  <span>{s.approbateurs}</span>
                </p>
                <div className="flex flex-wrap gap-1">
                  <Badge>
                    {APPROVAL_TYPE_SHORT[s.type] ?? s.type}
                    {s.type !== "SIMPLE" && s.requis ? ` (${s.requis})` : ""}
                  </Badge>
                  {s.slaHours ? (
                    <Badge title="Délai avant escalade">
                      <Clock className="h-3 w-3" /> {slaLabel(s.slaHours)}
                    </Badge>
                  ) : null}
                  {s.condition ? (
                    <Badge tone="info" title="Condition d'application">
                      <Funnel className="h-3 w-3" /> {s.condition}
                    </Badge>
                  ) : null}
                  {s.escaladePossible && !s.escalade ? (
                    <Badge title="Escalade automatique si le délai est dépassé">
                      <Siren className="h-3 w-3" /> escalade
                    </Badge>
                  ) : null}
                </div>
                {s.statut === "EN_COURS" && (
                  <p
                    className={cn(
                      "text-xs font-medium",
                      s.enRetard
                        ? "text-destructive-soft-foreground"
                        : "text-warning-soft-foreground",
                    )}
                  >
                    {s.escalade && (
                      <span className="mr-1 inline-flex items-center gap-1">
                        <Siren className="h-3 w-3" weight="fill" /> Escaladé ·
                      </span>
                    )}
                    {s.echeance
                      ? `Échéance ${dueLabel(s.echeance)}`
                      : "En attente de décision"}
                    {s.requis && s.requis > 1
                      ? ` · ${s.approbations ?? 0}/${s.requis}`
                      : ""}
                  </p>
                )}
                {s.statut && s.statut !== "EN_COURS" && (
                  <p className="text-[11px] text-muted-foreground">
                    {INSTANCE_STATUS_LABELS[s.statut] ?? s.statut}
                  </p>
                )}
              </li>
            </FragmentStep>
          );
        })}

        <Connector />
        <li
          className={cn(
            "flex items-center gap-2 rounded-2xl border px-3 py-2 text-sm font-medium text-foreground",
            endTone,
          )}
        >
          <FlagCheckered className="h-4 w-4 text-muted-foreground" weight="duotone" />
          <span>
            Approuvé
            {onApproved === "ARCHIVE" && (
              <span className="mt-0.5 flex items-center gap-1 text-xs font-normal text-muted-foreground">
                <Archive className="h-3 w-3" /> puis archivage automatique
              </span>
            )}
          </span>
        </li>
      </ol>
      <p className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-muted-foreground">
        <span className="inline-flex items-center gap-1">
          <XCircle className="h-3 w-3" /> un rejet clôt le circuit
        </span>
        <span className="inline-flex items-center gap-1">
          <ArrowUUpLeft className="h-3 w-3" /> un renvoi pour correction suspend le circuit
          jusqu&apos;à une nouvelle version
        </span>
        <span className="inline-flex items-center gap-1">
          <Lightning className="h-3 w-3" /> étapes enchaînées, rappels et escalades automatiques
        </span>
      </p>
    </div>
  );
}

function FragmentStep({ children }: { children: React.ReactNode }) {
  return <>{children}</>;
}

function Badge({
  children,
  tone,
  title,
}: {
  children: React.ReactNode;
  tone?: "info";
  title?: string;
}) {
  return (
    <span
      title={title}
      className={cn(
        "inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-medium",
        tone === "info"
          ? "bg-info-soft text-info-soft-foreground"
          : "bg-muted text-foreground",
      )}
    >
      {children}
    </span>
  );
}
