"use client";

import { useEffect, useMemo, useState } from "react";
import { Plus, Trash } from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PagePanel } from "@/components/layout/page-panel";
import { WorkflowDiagram } from "@/components/workflows/workflow-diagram";
import { ASSIGNABLE_ROLES, ROLE_LABELS, type PlatformRole } from "@/lib/roles";
import {
  APPROVAL_TYPE_LABELS,
  CLASSIFICATIONS,
  ON_APPROVED_LABELS,
  approverSummary,
  roleLabel,
} from "@/lib/workflow-labels";
import { conditionText } from "@/lib/workflow-diagram-data";
import { listUsers } from "@/services/admin.service";
import type {
  AdminWorkflowSettings,
  AdminWorkflowStepInput,
  WorkflowFullDefinition,
} from "@/types/workflows";
import type { User } from "@/types/auth";

/* ------------------------------------------------------------------ état du formulaire */

export type FormApprover = {
  kind: "role" | "user";
  role_name: string;
  user_id: string;
};

export type FormStep = {
  name: string;
  description: string;
  step_order: number;
  approval_type: string;
  required_approvals: string;
  sla_hours: string;
  reminder_hours: string;
  escalate_kind: "none" | "role" | "user";
  escalate_role: string;
  escalate_user_id: string;
  condition_classifications: string[];
  condition_departments: string;
  approvers: FormApprover[];
};

export type FormSettings = {
  on_approved: string;
  enforce_separation: boolean;
  auto_classifications: string[];
  auto_priority: string;
};

export function defaultStep(order: number): FormStep {
  return {
    name: `Étape ${order}`,
    description: "",
    step_order: order,
    approval_type: "SIMPLE",
    required_approvals: "",
    sla_hours: "48",
    reminder_hours: "24",
    escalate_kind: "role",
    escalate_role: "admin",
    escalate_user_id: "",
    condition_classifications: [],
    condition_departments: "",
    approvers: [{ kind: "role", role_name: "manager", user_id: "" }],
  };
}

export const DEFAULT_SETTINGS: FormSettings = {
  on_approved: "NONE",
  enforce_separation: true,
  auto_classifications: [],
  auto_priority: "0",
};

const csv = (s?: string) =>
  (s ?? "")
    .split(",")
    .map((x) => x.trim().toUpperCase())
    .filter(Boolean);

export function settingsFromWorkflow(wf: WorkflowFullDefinition): FormSettings {
  return {
    on_approved: wf.on_approved || "NONE",
    enforce_separation: wf.enforce_separation ?? true,
    auto_classifications: csv(wf.auto_classifications),
    auto_priority: String(wf.auto_priority ?? 0),
  };
}

export function stepsFromWorkflow(wf: WorkflowFullDefinition): FormStep[] {
  const steps = wf.steps?.slice().sort((a, b) => a.step_order - b.step_order) ?? [];
  if (!steps.length) return [defaultStep(1)];
  return steps.map((s) => ({
    name: s.name,
    description: s.description ?? "",
    step_order: s.step_order,
    approval_type: s.approval_type || "SIMPLE",
    required_approvals: s.required_approvals ? String(s.required_approvals) : "",
    sla_hours: String(s.sla_hours ?? 0),
    reminder_hours: String(s.reminder_hours ?? 0),
    escalate_kind: s.escalate_user_id ? "user" : s.escalate_role ? "role" : "none",
    escalate_role: s.escalate_role || "admin",
    escalate_user_id: s.escalate_user_id ? String(s.escalate_user_id) : "",
    condition_classifications: csv(s.condition_classifications),
    condition_departments: s.condition_departments ?? "",
    approvers: s.approvers?.length
      ? s.approvers.map((a) =>
          a.user_id
            ? { kind: "user" as const, role_name: a.role_name || "manager", user_id: String(a.user_id) }
            : { kind: "role" as const, role_name: a.role_name || "manager", user_id: "" },
        )
      : [{ kind: "role", role_name: "manager", user_id: "" }],
  }));
}

const toInt = (v: string) => {
  const n = parseInt(v.trim(), 10);
  return Number.isNaN(n) || n < 0 ? 0 : n;
};

export function toStepsPayload(steps: FormStep[]): AdminWorkflowStepInput[] {
  return steps.map((st) => ({
    name: st.name.trim(),
    description: st.description.trim(),
    step_order: st.step_order,
    approval_type: st.approval_type,
    required_approvals: st.approval_type === "PARALLELE" ? toInt(st.required_approvals) : 0,
    sla_hours: toInt(st.sla_hours),
    reminder_hours: toInt(st.reminder_hours),
    escalate_role: st.escalate_kind === "role" ? st.escalate_role : "",
    escalate_user_id: st.escalate_kind === "user" ? toInt(st.escalate_user_id) || null : null,
    condition_classifications: st.condition_classifications.join(","),
    condition_departments: st.condition_departments.trim(),
    approvers: st.approvers.map((a) =>
      a.kind === "user"
        ? { role_name: "", user_id: toInt(a.user_id) || null }
        : { role_name: a.role_name },
    ),
  }));
}

export function toSettingsPayload(s: FormSettings): AdminWorkflowSettings {
  return {
    on_approved: s.on_approved,
    enforce_separation: s.enforce_separation,
    auto_classifications: s.auto_classifications.join(","),
    auto_priority: toInt(s.auto_priority),
  };
}

/* ------------------------------------------------------------------ composants */

const selectCls =
  "h-10 rounded-xl border border-border bg-card px-3 text-sm disabled:opacity-70";

function ClassificationPicker({
  value,
  onChange,
  disabled,
}: {
  value: string[];
  onChange: (v: string[]) => void;
  disabled?: boolean;
}) {
  return (
    <div className="flex flex-wrap gap-2">
      {CLASSIFICATIONS.map((c) => {
        const on = value.includes(c);
        return (
          <label
            key={c}
            className={`flex cursor-pointer items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium ${
              on ? "border-primary/50 bg-accent-soft text-accent-soft-foreground" : "border-border bg-card text-muted-foreground"
            } ${disabled ? "opacity-70" : ""}`}
          >
            <input
              type="checkbox"
              className="sr-only"
              disabled={disabled}
              checked={on}
              onChange={() => onChange(on ? value.filter((x) => x !== c) : [...value, c])}
            />
            {c}
          </label>
        );
      })}
    </div>
  );
}

function userLabel(u: User) {
  const name = [u.first_name, u.last_name].filter(Boolean).join(" ");
  return name ? `${name} (${u.email})` : u.email;
}

type Props = {
  steps: FormStep[];
  setSteps: (s: FormStep[]) => void;
  settings: FormSettings;
  setSettings: (s: FormSettings) => void;
  stepsLocked?: boolean;
  settingsLocked?: boolean;
};

/** Réglages d'automatisation + éditeur d'étapes + aperçu graphique du circuit. */
export function WorkflowEditor({
  steps,
  setSteps,
  settings,
  setSettings,
  stepsLocked = false,
  settingsLocked = false,
}: Props) {
  const [users, setUsers] = useState<User[]>([]);
  useEffect(() => {
    listUsers().then(setUsers).catch(() => setUsers([]));
  }, []);

  const updateStep = (idx: number, patch: Partial<FormStep>) => {
    if (stepsLocked) return;
    setSteps(steps.map((s, i) => (i === idx ? { ...s, ...patch } : s)));
  };
  const addStep = () => {
    const next = Math.max(0, ...steps.map((s) => s.step_order)) + 1;
    setSteps([...steps, defaultStep(next)]);
  };
  const removeStep = (idx: number) => {
    if (stepsLocked || steps.length <= 1) return;
    setSteps(steps.filter((_, i) => i !== idx));
  };
  const setApprover = (si: number, aj: number, patch: Partial<FormApprover>) => {
    const copy = steps[si].approvers.map((a, j) => (j === aj ? { ...a, ...patch } : a));
    updateStep(si, { approvers: copy });
  };

  const preview = useMemo(
    () =>
      steps
        .slice()
        .sort((a, b) => a.step_order - b.step_order)
        .map((s) => {
          const designated = s.approvers.length || 1;
          return {
            id: `${s.step_order}-${s.name}`,
            ordre: s.step_order,
            nom: s.name || "Sans nom",
            type: s.approval_type,
            requis:
              s.approval_type === "MULTIPLE"
                ? designated
                : s.approval_type === "PARALLELE"
                  ? toInt(s.required_approvals) || designated
                  : 1,
            approbateurs: approverSummary(
              s.approvers.map((a) =>
                a.kind === "user"
                  ? {
                      user_id: toInt(a.user_id),
                      user_email: users.find((u) => u.id === toInt(a.user_id))?.email,
                    }
                  : { role: a.role_name },
              ),
            ),
            slaHours: toInt(s.sla_hours),
            condition: conditionText(s.condition_classifications.join(","), s.condition_departments),
            escaladePossible: s.escalate_kind !== "none",
          };
        }),
    [steps, users],
  );

  return (
    <div className="space-y-8">
      <PagePanel compact title="Aperçu du circuit" subtitle="Mis à jour en direct">
        <WorkflowDiagram steps={preview} onApproved={settings.on_approved} />
      </PagePanel>

      <div className="space-y-4 rounded-xl border border-border p-4">
        <p className="text-sm font-medium text-foreground">Automatisation du circuit</p>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-1.5">
            <Label>Après approbation complète</Label>
            <select
              className={selectCls}
              disabled={settingsLocked}
              value={settings.on_approved}
              onChange={(e) => setSettings({ ...settings, on_approved: e.target.value })}
            >
              {Object.entries(ON_APPROVED_LABELS).map(([v, l]) => (
                <option key={v} value={v}>
                  {l}
                </option>
              ))}
            </select>
          </div>
          <label className="flex items-start gap-2 text-sm text-foreground sm:pt-6">
            <input
              type="checkbox"
              className="mt-0.5 h-4 w-4 rounded border-border text-primary"
              disabled={settingsLocked}
              checked={settings.enforce_separation}
              onChange={(e) => setSettings({ ...settings, enforce_separation: e.target.checked })}
            />
            <span>
              Séparation des tâches : le demandeur ne valide pas sa propre demande et une même
              personne ne décide pas deux étapes
            </span>
          </label>
          <div className="flex flex-col gap-1.5 sm:col-span-2">
            <Label>Choix automatique de ce circuit pour les documents</Label>
            <ClassificationPicker
              value={settings.auto_classifications}
              disabled={settingsLocked}
              onChange={(v) => setSettings({ ...settings, auto_classifications: v })}
            />
            <p className="text-xs text-muted-foreground">
              Si une classification est cochée, ce circuit est choisi d&apos;office à la soumission
              d&apos;un document de cette classification (la priorité départage plusieurs circuits).
              Sans case cochée, le circuit n&apos;est choisi que manuellement.
            </p>
          </div>
          {settings.auto_classifications.length > 0 && (
            <div className="flex flex-col gap-1.5">
              <Label>Priorité</Label>
              <Input
                type="number"
                min={0}
                disabled={settingsLocked}
                value={settings.auto_priority}
                onChange={(e) => setSettings({ ...settings, auto_priority: e.target.value })}
              />
            </div>
          )}
        </div>
      </div>

      <div className="space-y-4">
        <div className="flex items-center justify-between">
          <p className="text-sm font-medium text-foreground">
            Étapes{" "}
            {stepsLocked && <span className="font-normal text-muted-foreground">(lecture seule)</span>}
          </p>
          {!stepsLocked && (
            <Button type="button" variant="outline" size="sm" className="gap-1" onClick={addStep}>
              <Plus className="h-4 w-4" /> Étape
            </Button>
          )}
        </div>

        {steps.map((st, si) => (
          <div key={`${st.step_order}-${si}`} className="space-y-3 rounded-xl border border-border bg-muted p-4">
            <div className="flex items-start justify-between gap-2">
              <p className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                Étape ordre {st.step_order}
              </p>
              {!stepsLocked && (
                <Button type="button" variant="ghost" size="sm" onClick={() => removeStep(si)}>
                  <Trash className="h-4 w-4 text-destructive" />
                </Button>
              )}
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label>Nom de l&apos;étape</Label>
                <Input value={st.name} disabled={stepsLocked} required onChange={(e) => updateStep(si, { name: e.target.value })} />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label>Type d&apos;approbation</Label>
                <select
                  className={selectCls}
                  disabled={stepsLocked}
                  value={st.approval_type}
                  onChange={(e) => updateStep(si, { approval_type: e.target.value })}
                >
                  {Object.entries(APPROVAL_TYPE_LABELS).map(([v, l]) => (
                    <option key={v} value={v}>
                      {l}
                    </option>
                  ))}
                </select>
              </div>
              {st.approval_type === "PARALLELE" && (
                <div className="flex flex-col gap-1.5">
                  <Label>Quorum (approbations requises)</Label>
                  <Input
                    type="number"
                    min={1}
                    disabled={stepsLocked}
                    placeholder="Tous si vide"
                    value={st.required_approvals}
                    onChange={(e) => updateStep(si, { required_approvals: e.target.value })}
                  />
                </div>
              )}
              <div className="flex flex-col gap-1.5 sm:col-span-2">
                <Label>Description</Label>
                <Input value={st.description} disabled={stepsLocked} onChange={(e) => updateStep(si, { description: e.target.value })} />
              </div>
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <Label>Approbateurs</Label>
                {!stepsLocked && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => updateStep(si, { approvers: [...st.approvers, { kind: "role", role_name: "manager", user_id: "" }] })}
                  >
                    + ligne
                  </Button>
                )}
              </div>
              {st.approvers.map((ap, aj) => (
                <div key={aj} className="flex flex-wrap items-center gap-2">
                  <select
                    className={`${selectCls} w-32`}
                    disabled={stepsLocked}
                    value={ap.kind}
                    onChange={(e) => setApprover(si, aj, { kind: e.target.value as "role" | "user" })}
                  >
                    <option value="role">Rôle</option>
                    <option value="user">Personne</option>
                  </select>
                  {ap.kind === "role" ? (
                    <select
                      className={`${selectCls} min-w-[10rem] flex-1`}
                      disabled={stepsLocked}
                      value={ap.role_name}
                      onChange={(e) => setApprover(si, aj, { role_name: e.target.value })}
                    >
                      {ASSIGNABLE_ROLES.map((r: PlatformRole) => (
                        <option key={r} value={r}>
                          {ROLE_LABELS[r]}
                        </option>
                      ))}
                    </select>
                  ) : users.length > 0 ? (
                    <select
                      className={`${selectCls} min-w-[10rem] flex-1`}
                      disabled={stepsLocked}
                      value={ap.user_id}
                      onChange={(e) => setApprover(si, aj, { user_id: e.target.value })}
                    >
                      <option value="">Choisir…</option>
                      {users.map((u) => (
                        <option key={u.id} value={u.id}>
                          {userLabel(u)}
                        </option>
                      ))}
                    </select>
                  ) : (
                    <Input
                      className="w-32"
                      placeholder="ID utilisateur"
                      disabled={stepsLocked}
                      value={ap.user_id}
                      onChange={(e) => setApprover(si, aj, { user_id: e.target.value })}
                    />
                  )}
                  {!stepsLocked && st.approvers.length > 1 && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => updateStep(si, { approvers: st.approvers.filter((_, j) => j !== aj) })}
                    >
                      ×
                    </Button>
                  )}
                </div>
              ))}
            </div>

            <div className="grid gap-3 rounded-lg border border-border/70 bg-card p-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label>Délai avant escalade (heures, 0 = aucun)</Label>
                <Input type="number" min={0} disabled={stepsLocked} value={st.sla_hours} onChange={(e) => updateStep(si, { sla_hours: e.target.value })} />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label>Rappel toutes les (heures, 0 = 24 h)</Label>
                <Input type="number" min={0} disabled={stepsLocked} value={st.reminder_hours} onChange={(e) => updateStep(si, { reminder_hours: e.target.value })} />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label>Escalade vers</Label>
                <select
                  className={selectCls}
                  disabled={stepsLocked}
                  value={st.escalate_kind}
                  onChange={(e) => updateStep(si, { escalate_kind: e.target.value as FormStep["escalate_kind"] })}
                >
                  <option value="none">Personne (rappel seulement)</option>
                  <option value="role">Un rôle</option>
                  <option value="user">Une personne</option>
                </select>
              </div>
              {st.escalate_kind === "role" && (
                <div className="flex flex-col gap-1.5">
                  <Label>Rôle d&apos;escalade</Label>
                  <select className={selectCls} disabled={stepsLocked} value={st.escalate_role} onChange={(e) => updateStep(si, { escalate_role: e.target.value })}>
                    {ASSIGNABLE_ROLES.map((r) => (
                      <option key={r} value={r}>
                        {roleLabel(r)}
                      </option>
                    ))}
                  </select>
                </div>
              )}
              {st.escalate_kind === "user" && (
                <div className="flex flex-col gap-1.5">
                  <Label>Personne d&apos;escalade</Label>
                  <select className={selectCls} disabled={stepsLocked} value={st.escalate_user_id} onChange={(e) => updateStep(si, { escalate_user_id: e.target.value })}>
                    <option value="">Choisir…</option>
                    {users.map((u) => (
                      <option key={u.id} value={u.id}>
                        {userLabel(u)}
                      </option>
                    ))}
                  </select>
                </div>
              )}
            </div>

            <div className="space-y-2 rounded-lg border border-border/70 bg-card p-3">
              <Label>Condition d&apos;application (routage)</Label>
              <p className="text-xs text-muted-foreground">
                L&apos;étape n&apos;est exécutée que si le document correspond ; sinon elle est ignorée et tracée.
                Aucune case cochée : l&apos;étape s&apos;applique toujours.
              </p>
              <ClassificationPicker
                value={st.condition_classifications}
                disabled={stepsLocked}
                onChange={(v) => updateStep(si, { condition_classifications: v })}
              />
              <Input
                placeholder="Départements concernés (séparés par des virgules), vide = tous"
                disabled={stepsLocked}
                value={st.condition_departments}
                onChange={(e) => updateStep(si, { condition_departments: e.target.value })}
              />
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
