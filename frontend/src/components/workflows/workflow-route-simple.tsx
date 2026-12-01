"use client";

import { Archive, Check, Clock } from "@phosphor-icons/react";
import type { DiagramStep } from "@/components/workflows/workflow-diagram";

function delay(hours?: number): string | null {
  if (!hours) return null;
  if (hours % 24 === 0) {
    const d = hours / 24;
    return `sous ${d} jour${d > 1 ? "s" : ""}`;
  }
  return `sous ${hours} h`;
}

/** « Manager, Validateur, Administrateur » → « Manager, Validateur ou Administrateur ». */
function orList(s: string): string {
  const parts = s.split(",").map((p) => p.trim()).filter(Boolean);
  if (parts.length < 2) return s;
  return `${parts.slice(0, -1).join(", ")} ou ${parts[parts.length - 1]}`;
}

/**
 * Parcours d'un document en validation, version simple pour les utilisateurs :
 * une liste verticale des étapes qui le concernent, sans jargon ni pastilles techniques.
 */
export function WorkflowRouteSimple({
  steps,
  onApproved,
  description,
}: {
  steps: DiagramStep[];
  onApproved?: string;
  description?: string;
}) {
  const ordered = steps.slice().sort((a, b) => a.ordre - b.ordre);
  const applicable = ordered.filter((s) => !s.ignoree);
  const skipped = ordered.length - applicable.length;

  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">
        {applicable.length <= 1
          ? "Une personne validera votre document :"
          : `Votre document sera validé en ${applicable.length} étapes :`}
      </p>

      <ol className="space-y-0">
        {applicable.map((s, i) => {
          const d = delay(s.slaHours);
          const group = s.requis && s.requis > 1;
          return (
            <li key={s.id} className="relative flex gap-3 pb-4">
              {/* trait vertical vers l'étape suivante */}
              <span
                aria-hidden
                className="absolute bottom-0 left-[13px] top-7 w-px bg-border"
              />
              <span className="z-10 flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-primary/10 text-xs font-semibold text-primary ring-1 ring-primary/30">
                {i + 1}
              </span>
              <div className="min-w-0 flex-1 pt-0.5">
                <p className="text-sm font-medium leading-snug text-foreground">{s.nom}</p>
                <p className="text-xs text-muted-foreground">
                  {group ? `${s.requis} personnes parmi : ` : "Par : "}
                  {orList(s.approbateurs)}
                </p>
                {d && (
                  <p className="mt-0.5 inline-flex items-center gap-1 text-xs text-muted-foreground">
                    <Clock className="h-3 w-3" /> Réponse attendue {d}
                  </p>
                )}
              </div>
            </li>
          );
        })}
        <li className="flex gap-3">
          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-success-soft text-success-soft-foreground ring-1 ring-success/30">
            <Check className="h-4 w-4" weight="bold" />
          </span>
          <div className="pt-0.5">
            <p className="text-sm font-medium text-foreground">Document approuvé</p>
            {onApproved === "ARCHIVE" && (
              <p className="inline-flex items-center gap-1 text-xs text-muted-foreground">
                <Archive className="h-3 w-3" /> puis archivé automatiquement
              </p>
            )}
          </div>
        </li>
      </ol>

      {skipped > 0 && (
        <p className="text-xs text-muted-foreground">
          {skipped === 1
            ? "Une étape du circuit ne concerne pas ce document."
            : `${skipped} étapes du circuit ne concernent pas ce document.`}
        </p>
      )}

      <details className="group text-xs text-muted-foreground">
        <summary className="cursor-pointer select-none font-medium text-foreground/80 hover:text-foreground">
          Comment ça se passe ?
        </summary>
        <ul className="mt-2 list-disc space-y-1 pl-4">
          {description && <li>{description}</li>}
          <li>Les personnes concernées sont prévenues et relancées si elles tardent.</li>
          <li>Si le document est rejeté, la validation s&apos;arrête.</li>
          <li>
            Si on vous le renvoie pour correction, importez une nouvelle version puis reprenez
            la validation.
          </li>
        </ul>
      </details>
    </div>
  );
}
