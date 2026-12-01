import type {
  WorkflowFullDefinition,
  WorkflowStepProgress,
} from "@/types/workflows";
import type { DiagramStep } from "@/components/workflows/workflow-diagram";
import { approverSummary, roleLabel } from "@/lib/workflow-labels";

/** Étapes d'un circuit (définition) → nœuds du diagramme. `applicable` désigne les étapes retenues pour un document. */
export function stepsFromDefinition(
  wf: WorkflowFullDefinition,
  applicable?: number[],
): DiagramStep[] {
  return (wf.steps ?? [])
    .slice()
    .sort((a, b) => a.step_order - b.step_order)
    .map((s) => {
      const designated = s.approvers?.length ?? 1;
      const requis =
        s.approval_type === "MULTIPLE"
          ? designated
          : s.approval_type === "PARALLELE"
            ? s.required_approvals || designated
            : 1;
      return {
        id: s.id,
        ordre: s.step_order,
        nom: s.name,
        type: s.approval_type,
        requis,
        approbateurs: approverSummary(
          s.approvers?.map((a) => ({
            role: a.role_name || undefined,
            user_id: a.user_id ?? undefined,
          })),
        ),
        slaHours: s.sla_hours,
        condition: conditionText(s.condition_classifications, s.condition_departments),
        escaladePossible: !!(s.escalate_role || s.escalate_user_id),
        ignoree: applicable ? !applicable.includes(s.id) : false,
      };
    });
}

/** Étapes d'une instance (progression calculée par le serveur) → nœuds du diagramme. */
export function stepsFromProgress(steps: WorkflowStepProgress[]): DiagramStep[] {
  return steps.map((s) => ({
    id: s.id,
    ordre: s.ordre,
    nom: s.nom,
    type: s.approval_type ?? "SIMPLE",
    requis: s.requis,
    approbateurs: approverSummary(s.approbateurs),
    slaHours: s.sla_hours,
    condition: s.condition ? shortCondition(s.condition) : undefined,
    statut: s.statut,
    approbations: s.approbations,
    echeance: s.echeance,
    enRetard: s.en_retard,
    escalade: s.escalade,
    escaladePossible: s.escalade_possible,
  }));
}

export function conditionText(classes?: string, depts?: string): string | undefined {
  const parts: string[] = [];
  if (classes?.trim()) parts.push(classes.split(",").map((c) => c.trim()).join(" / "));
  if (depts?.trim()) parts.push(`dép. ${depts.trim()}`);
  return parts.length ? parts.join(" · ") : undefined;
}

function shortCondition(label: string): string {
  return label.replace("classification ", "").replace("département ", "dép. ");
}

export { roleLabel };
