"use client";

import { motion } from "framer-motion";
import { Warning, UploadSimple, ArrowsClockwise } from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import type { ValidationContext } from "@/types/workflows";

type WorkflowStatusBannerProps = {
  context: ValidationContext;
  onScrollToVersions?: () => void;
  onRestart?: () => void;
  restarting?: boolean;
  /** Reprise d'un circuit renvoyé pour correction. */
  onResubmit?: () => void;
};

export function WorkflowStatusBanner({
  context,
  onScrollToVersions,
  onRestart,
  restarting,
  onResubmit,
}: WorkflowStatusBannerProps) {
  if (context.returned_instance_id) {
    return (
      <motion.div
        className="rounded-2xl border border-warning/30 bg-warning-soft/90 p-4"
        initial={{ opacity: 0, y: -6 }}
        animate={{ opacity: 1, y: 0 }}
      >
        <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div className="flex gap-3">
            <span className="rounded-xl bg-warning-soft p-2 text-warning-soft-foreground">
              <Warning className="h-5 w-5" weight="regular" />
            </span>
            <div>
              <p className="font-semibold text-warning-soft-foreground">
                {context.can_resubmit
                  ? "Correction prête : reprenez la validation"
                  : "Correction demandée"}
              </p>
              {context.return_comment && (
                <p className="mt-1 text-sm text-warning-soft-foreground/90">
                  Motif : {context.return_comment}
                </p>
              )}
              {context.returned_by_email && (
                <p className="mt-1 text-xs text-warning-soft-foreground/70">
                  Par {context.returned_by_email}
                  {context.return_date &&
                    ` · ${new Date(context.return_date).toLocaleString("fr-FR")}`}
                </p>
              )}
              <p className="mt-2 text-xs font-medium text-warning-soft-foreground">
                Version courante : v{context.current_version_number}. Les approbations déjà données portaient sur
                l&apos;ancienne version : un nouveau tour de validation repart de la première étape.
              </p>
            </div>
          </div>
          <div className="flex shrink-0 flex-wrap gap-2">
            {context.can_resubmit ? (
              <Button size="sm" className="gap-1.5" onClick={onResubmit} disabled={restarting}>
                <ArrowsClockwise className="h-4 w-4" />
                {restarting ? "Envoi..." : "Reprendre la validation"}
              </Button>
            ) : (
              <Button
                size="sm"
                variant="outline"
                className="gap-1.5 border-warning/40 bg-card"
                onClick={onScrollToVersions}
              >
                <UploadSimple className="h-4 w-4" />
                Importer la correction
              </Button>
            )}
          </div>
        </div>
      </motion.div>
    );
  }
  const showBanner =
    context.status === "REJETE" ||
    (context.rejected_at_version != null && context.can_restart_validation);
  if (!showBanner) {
    return null;
  }

  const needsNewVersion = !context.can_restart_validation;

  return (
    <motion.div
      className="rounded-2xl border border-warning/30 bg-warning-soft/90 p-4"
      initial={{ opacity: 0, y: -6 }}
      animate={{ opacity: 1, y: 0 }}
    >
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex gap-3">
          <span className="rounded-xl bg-warning-soft p-2 text-warning-soft-foreground">
            <Warning className="h-5 w-5" weight="regular" />
          </span>
          <div>
            <p className="font-semibold text-warning-soft-foreground">
              {needsNewVersion
                ? "Validation rejetee"
                : "Correction prete a renvoyer"}
            </p>
            {context.rejection_comment ? (
              <p className="mt-1 text-sm text-warning-soft-foreground/90">
                Motif : {context.rejection_comment}
              </p>
            ) : (
              <p className="mt-1 text-sm text-warning-soft-foreground/80">
                Le validateur a refuse cette version du document.
              </p>
            )}
            {context.rejected_by_email && (
              <p className="mt-1 text-xs text-warning-soft-foreground/70">
                Par {context.rejected_by_email}
                {context.rejection_date &&
                  ` · ${new Date(context.rejection_date).toLocaleString("fr-FR")}`}
              </p>
            )}
            {context.rejected_at_version != null && (
              <p className="mt-2 text-xs font-medium text-warning-soft-foreground">
                Version refusee : v{context.rejected_at_version}
                {context.current_version_number > 0 &&
                  ` · Version courante : v${context.current_version_number}`}
              </p>
            )}
          </div>
        </div>
        <div className="flex shrink-0 flex-wrap gap-2">
          {needsNewVersion ? (
            <Button
              size="sm"
              variant="outline"
              className="gap-1.5 border-warning/40 bg-card"
              onClick={onScrollToVersions}
            >
              <UploadSimple className="h-4 w-4" />
              Importer correction
            </Button>
          ) : (
            <Button
              size="sm"
              className="gap-1.5"
              onClick={onRestart}
              disabled={restarting}
            >
              <ArrowsClockwise className="h-4 w-4" />
              {restarting ? "Envoi..." : "Relancer validation"}
            </Button>
          )}
        </div>
      </div>
    </motion.div>
  );
}
