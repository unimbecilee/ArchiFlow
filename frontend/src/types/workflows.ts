export interface WorkflowInstance {
  id: number;
  workflow_id: number;
  workflow_nom?: string;
  document_id: number;
  document_titre?: string;
  initiator_id: number;
  current_step_id?: number | null;
  etape_courante_nom?: string;
  en_attente_label?: string;
  statut: string;
  status?: string;
  commentaire?: string;
  date_debut?: string;
  date_fin?: string | null;
  /** Tour de validation (incrémenté à chaque renvoi pour correction). */
  round?: number;
  /** Échéance de l'étape courante et indicateur de retard. */
  echeance?: string;
  en_retard?: boolean;
  escalated_at?: string | null;
  /** Preuve de consultation tenue par le serveur : « preview », « download » ou vide. */
  consulte?: "preview" | "download" | "";
  par_delegation?: boolean;
  delegant_id?: number;
  returned_at_version?: number | null;
}

export interface WorkflowApprovalRecord {
  id: number;
  decision: string;
  commentaire?: string;
  date: string;
  step_id?: number;
  etape_nom?: string;
  approver_email?: string;
  round?: number;
  attested?: boolean;
  attested_at?: string | null;
  consulted_kind?: string;
  document_version?: number;
  content_sha256?: string;
  on_behalf_of_id?: number | null;
}

export interface WorkflowStepProgress {
  id: number;
  nom: string;
  ordre: number;
  approval_type?: string;
  statut: string;
  decisions?: number;
  date?: string;
  /** Approbations distinctes reçues / requises pour clore l'étape. */
  approbations?: number;
  requis?: number;
  sla_hours?: number;
  /** Condition d'application (ex. « classification CONFIDENTIEL »), vide si l'étape s'applique toujours. */
  condition?: string;
  approbateurs?: { role?: string; user_id?: number; user_email?: string }[];
  escalade_possible?: boolean;
  echeance?: string;
  en_retard?: boolean;
  escalade?: boolean;
}

export interface WorkflowEventRecord {
  id: number;
  type: string;
  round: number;
  detail: string;
  date: string;
  step_id?: number | null;
  actor_email?: string;
}

export interface WorkflowInstanceDetail extends WorkflowInstance {
  approvals?: WorkflowApprovalRecord[];
  initiator_email?: string;
  etapes?: WorkflowStepProgress[];
  evenements?: WorkflowEventRecord[];
  on_approved?: string;
  separation_des_taches?: boolean;
}

export interface WorkflowDefinition {
  id: number;
  name: string;
  description?: string;
  is_active?: boolean;
  steps?: { id: number; name: string; step_order: number }[];
  on_approved?: string;
  auto_classifications?: string;
}

export interface WorkflowApproverRow {
  id: number;
  step_id: number;
  user_id?: number | null;
  role_name?: string;
}

export interface WorkflowStepDetail {
  id: number;
  workflow_id: number;
  name: string;
  description?: string;
  step_order: number;
  approval_type: string;
  required_approvals?: number;
  sla_hours?: number;
  reminder_hours?: number;
  escalate_user_id?: number | null;
  escalate_role?: string;
  condition_classifications?: string;
  condition_departments?: string;
  approvers?: WorkflowApproverRow[];
}

export interface WorkflowFullDefinition {
  id: number;
  name: string;
  description?: string;
  is_active: boolean;
  on_approved?: string;
  enforce_separation?: boolean;
  auto_classifications?: string;
  auto_priority?: number;
  created_at?: string;
  updated_at?: string;
  steps?: WorkflowStepDetail[];
}

export interface AdminWorkflowListRow {
  workflow: WorkflowFullDefinition;
  protected: boolean;
  instance_count: number;
}

export interface AdminWorkflowDetailPayload {
  workflow: WorkflowFullDefinition;
  protected: boolean;
  instance_count: number;
}

export type AdminWorkflowApproverInput = {
  user_id?: number | null;
  role_name: string;
};

export type AdminWorkflowStepInput = {
  name: string;
  description: string;
  step_order: number;
  approval_type: string;
  required_approvals: number;
  sla_hours: number;
  reminder_hours: number;
  escalate_user_id?: number | null;
  escalate_role: string;
  condition_classifications: string;
  condition_departments: string;
  approvers: AdminWorkflowApproverInput[];
};

export type AdminWorkflowSettings = {
  on_approved: string;
  enforce_separation: boolean;
  auto_classifications: string;
  auto_priority: number;
};

export type AdminCreateWorkflowPayload = AdminWorkflowSettings & {
  name: string;
  description: string;
  is_active: boolean;
  steps: AdminWorkflowStepInput[];
};

export type AdminUpdateWorkflowPayload = Partial<AdminWorkflowSettings> & {
  name?: string;
  description?: string;
  is_active?: boolean;
  steps?: AdminWorkflowStepInput[];
};

export interface ValidationContext {
  status: string;
  current_version_number: number;
  rejected_at_version?: number | null;
  can_restart_validation: boolean;
  rejection_comment?: string;
  rejection_date?: string | null;
  rejected_by_email?: string;
  /** Renvoi pour correction en cours. */
  returned_instance_id?: number | null;
  return_comment?: string;
  returned_by_email?: string;
  return_date?: string | null;
  can_resubmit?: boolean;
  /** Circuit ouvert sur le document, le cas échéant. */
  active_instance_id?: number | null;
  active_instance_status?: string;
  active_workflow_name?: string;
  active_instance_initiator_id?: number;
}

export interface WorkflowRoute {
  workflow: WorkflowFullDefinition;
  applicable_step_ids: number[];
}

export interface WorkflowDelegation {
  id: number;
  delegator_id: number;
  delegate_id: number;
  delegator_email?: string;
  delegate_email?: string;
  start_at: string;
  end_at: string;
  reason?: string;
  revoked_at?: string | null;
  active: boolean;
  direction: "donnee" | "recue";
}

export interface DelegateCandidate {
  id: number;
  email: string;
  first_name?: string;
  last_name?: string;
  role: string;
}

/** Codes d'erreur métier renvoyés par les décisions. */
export type WorkflowErrorCode =
  | "ATTESTATION_REQUIRED"
  | "COMMENT_REQUIRED"
  | "CONSULTATION_REQUIRED"
  | "NOT_APPROVER"
  | "SELF_APPROVAL"
  | "SAME_APPROVER_TWICE"
  | "ALREADY_DECIDED"
  | "NOT_IN_PROGRESS"
  | "INVALID_DECISION";
