"use client";

import * as React from "react";
import Link from "next/link";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Lightning, PencilSimple, Trash, ClockCounterClockwise } from "@phosphor-icons/react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { PageFrame } from "@/components/layout/page-frame";
import { PageHeader } from "@/components/layout/page-header";
import { PagePanel } from "@/components/layout/page-panel";
import { ListSkeleton } from "@/components/layout/list-skeleton";
import { ErrorBanner } from "@/components/layout/error-banner";
import { useConfirm } from "@/components/feedback/confirm-provider";
import { getApiErrorMessage } from "@/lib/api-error";
import { getFoldersFlat } from "@/services/documents.service";
import { listWorkflows } from "@/services/workflows.service";
import {
  deleteAutomationRule,
  listAutomationRules,
  listAutomationRuns,
  saveAutomationRule,
  type AutomationRule,
  type AutomationRuleInput,
} from "@/services/automation.service";

const EMPTY: AutomationRuleInput = {
  name: "",
  enabled: true,
  priority: 100,
  folder_id: null,
  include_subfolders: true,
  classification: "",
  file_extensions: "",
  name_contains: "",
  mime_prefix: "",
  set_classification: "",
  add_tags: "",
  start_workflow_id: null,
  workflow_comment: "",
};

function summary(r: AutomationRule, folders: Map<number, string>, wf: Map<number, string>) {
  const when: string[] = [];
  if (r.folder_id) when.push(`dans « ${folders.get(r.folder_id) ?? "dossier " + r.folder_id} »${r.include_subfolders ? " (et sous-dossiers)" : ""}`);
  if (r.classification) when.push(`classé ${r.classification}`);
  if (r.file_extensions) when.push(`type ${r.file_extensions}`);
  if (r.name_contains) when.push(`nom contenant « ${r.name_contains} »`);
  if (r.mime_prefix) when.push(`MIME ${r.mime_prefix}…`);
  const then: string[] = [];
  if (r.set_classification) then.push(`classer ${r.set_classification}`);
  if (r.add_tags) then.push(`étiqueter ${r.add_tags}`);
  if (r.start_workflow_id) then.push(`lancer « ${wf.get(r.start_workflow_id) ?? "circuit " + r.start_workflow_id} »`);
  return {
    when: when.length ? when.join(", ") : "tout nouveau document",
    then: then.join(", "),
  };
}

function RuleDialog({
  rule,
  onClose,
  onSaved,
}: {
  rule: AutomationRule | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [f, setF] = React.useState<AutomationRuleInput>(() => {
    if (!rule) return EMPTY;
    const { id: _id, ...rest } = rule;
    void _id;
    return { ...EMPTY, ...rest };
  });
  const [busy, setBusy] = React.useState(false);
  const folders = useQuery({
    queryKey: ["folders-flat-org"],
    queryFn: () => getFoldersFlat({ orgScope: true }),
  });
  const workflows = useQuery({ queryKey: ["workflows"], queryFn: listWorkflows });
  const set = <K extends keyof AutomationRuleInput>(k: K, v: AutomationRuleInput[K]) =>
    setF((p) => ({ ...p, [k]: v }));

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    try {
      await saveAutomationRule(rule?.id ?? null, f);
      toast.success(rule ? "Règle modifiée" : "Règle créée");
      onSaved();
      onClose();
    } catch (err: unknown) {
      toast.error(getApiErrorMessage(err, "Enregistrement impossible"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{rule ? "Modifier la règle" : "Nouvelle règle"}</DialogTitle>
          <DialogDescription>
            Quand un document arrive : si toutes les conditions renseignées sont vraies, les actions sont appliquées.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit}>
          <div className="flex flex-col gap-3 px-6 pb-5">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="ruleName">Nom</Label>
              <Input id="ruleName" value={f.name} maxLength={150} onChange={(e) => set("name", e.target.value)} autoFocus />
            </div>
            <p className="text-sm font-medium">Si le document…</p>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ruleFolder">est dans le dossier</Label>
                <Select id="ruleFolder" value={f.folder_id ? String(f.folder_id) : ""} onChange={(e) => set("folder_id", e.target.value ? Number(e.target.value) : null)}>
                  <option value="">Tous</option>
                  {(folders.data ?? []).map((o) => (
                    <option key={o.id} value={o.id}>{o.path}</option>
                  ))}
                </Select>
              </div>
              <label className="flex items-end gap-2 pb-2 text-sm">
                <input type="checkbox" checked={f.include_subfolders} disabled={!f.folder_id} onChange={(e) => set("include_subfolders", e.target.checked)} />
                Inclure les sous-dossiers
              </label>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ruleClass">est classé</Label>
                <Select id="ruleClass" value={f.classification ?? ""} onChange={(e) => set("classification", e.target.value)}>
                  <option value="">Peu importe</option>
                  <option value="PUBLIC">PUBLIC</option>
                  <option value="INTERNE">INTERNE</option>
                  <option value="CONFIDENTIEL">CONFIDENTIEL</option>
                </Select>
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ruleExt">a pour extension</Label>
                <Input id="ruleExt" placeholder="pdf, docx" value={f.file_extensions ?? ""} onChange={(e) => set("file_extensions", e.target.value)} />
              </div>
              <div className="flex flex-col gap-1.5 sm:col-span-2">
                <Label htmlFor="ruleName2">a un nom contenant</Label>
                <Input id="ruleName2" placeholder="facture" value={f.name_contains ?? ""} onChange={(e) => set("name_contains", e.target.value)} />
              </div>
            </div>
            <p className="text-sm font-medium">Alors…</p>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ruleSetClass">classer en</Label>
                <Select id="ruleSetClass" value={f.set_classification ?? ""} onChange={(e) => set("set_classification", e.target.value)}>
                  <option value="">Ne pas changer</option>
                  <option value="PUBLIC">PUBLIC</option>
                  <option value="INTERNE">INTERNE</option>
                  <option value="CONFIDENTIEL">CONFIDENTIEL</option>
                </Select>
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ruleTags">ajouter les étiquettes</Label>
                <Input id="ruleTags" placeholder="facture, à traiter" value={f.add_tags ?? ""} onChange={(e) => set("add_tags", e.target.value)} />
              </div>
              <div className="flex flex-col gap-1.5 sm:col-span-2">
                <Label htmlFor="ruleWf">lancer le circuit</Label>
                <Select id="ruleWf" value={f.start_workflow_id ? String(f.start_workflow_id) : ""} onChange={(e) => set("start_workflow_id", e.target.value ? Number(e.target.value) : null)}>
                  <option value="">Aucun</option>
                  {(workflows.data ?? []).filter((w) => w.is_active !== false).map((w) => (
                    <option key={w.id} value={w.id}>{w.name}</option>
                  ))}
                </Select>
                <p className="text-xs text-muted-foreground">
                  Le circuit est lancé au nom du propriétaire du document.
                </p>
              </div>
            </div>
            <div className="grid items-end gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="rulePrio">Priorité (plus petit = d&apos;abord)</Label>
                <Input id="rulePrio" type="number" min={1} value={f.priority} onChange={(e) => set("priority", Number(e.target.value) || 100)} />
              </div>
              <label className="flex items-center gap-2 pb-2 text-sm">
                <Switch checked={f.enabled} onCheckedChange={(v) => set("enabled", v)} aria-label="Règle active" />
                Règle active
              </label>
            </div>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={busy}>Annuler</Button>
            <Button type="submit" disabled={busy || f.name.trim().length < 2}>{busy ? "Enregistrement…" : "Enregistrer"}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function RunsDialog({ rule, onClose }: { rule: AutomationRule; onClose: () => void }) {
  const { data, isLoading } = useQuery({
    queryKey: ["automation-runs", rule.id],
    queryFn: () => listAutomationRuns(rule.id),
  });
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Historique : {rule.name}</DialogTitle>
          <DialogDescription>Les 50 derniers documents traités.</DialogDescription>
        </DialogHeader>
        <div className="px-6 pb-6">
          {isLoading ? (
            <ListSkeleton rows={3} />
          ) : (data ?? []).length === 0 ? (
            <p className="text-sm text-muted-foreground">Aucun document traité pour l&apos;instant.</p>
          ) : (
            <ul className="space-y-2 text-sm">
              {(data ?? []).map((r) => (
                <li key={r.id} className="rounded-md border border-border p-2">
                  <div className="flex items-center justify-between gap-2">
                    <Link className="font-medium underline-offset-2 hover:underline" href={`/documents/${r.document_id}`}>
                      Document #{r.document_id}
                    </Link>
                    <Badge tone={r.status === "ok" ? "success" : r.status === "error" ? "danger" : "neutral"}>
                      {r.status === "ok" ? "Appliquée" : r.status === "error" ? "Erreur" : "En cours"}
                    </Badge>
                  </div>
                  <p className="mt-1 text-muted-foreground">{r.detail || "—"}</p>
                  <p className="text-xs text-muted-foreground">{new Date(r.created_at).toLocaleString("fr-FR")}</p>
                </li>
              ))}
            </ul>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}

export default function AutomatisationsPage() {
  const qc = useQueryClient();
  const confirm = useConfirm();
  const rules = useQuery({ queryKey: ["automation-rules"], queryFn: listAutomationRules });
  const folders = useQuery({ queryKey: ["folders-flat-org"], queryFn: () => getFoldersFlat({ orgScope: true }) });
  const workflows = useQuery({ queryKey: ["workflows"], queryFn: listWorkflows });
  const [editing, setEditing] = React.useState<AutomationRule | "new" | null>(null);
  const [history, setHistory] = React.useState<AutomationRule | null>(null);

  const folderMap = React.useMemo(() => new Map((folders.data ?? []).map((x) => [x.id, x.path])), [folders.data]);
  const wfMap = React.useMemo(() => new Map((workflows.data ?? []).map((x) => [x.id, x.name])), [workflows.data]);
  const refresh = () => void qc.invalidateQueries({ queryKey: ["automation-rules"] });

  const toggle = async (r: AutomationRule, enabled: boolean) => {
    try {
      const { id: _id, ...rest } = r;
      void _id;
      await saveAutomationRule(r.id, { ...rest, enabled });
      refresh();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Modification impossible"));
    }
  };

  const remove = async (r: AutomationRule) => {
    const ok = await confirm({
      title: "Supprimer la règle",
      description: `Supprimer « ${r.name} » ? Les documents déjà traités ne changent pas.`,
      confirmLabel: "Supprimer",
      destructive: true,
    });
    if (!ok) return;
    try {
      await deleteAutomationRule(r.id);
      toast.success("Règle supprimée");
      refresh();
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Suppression impossible"));
    }
  };

  const list = rules.data ?? [];
  return (
    <PageFrame>
      <PageHeader
        title="Automatisations"
        description="Classer, étiqueter et lancer un circuit automatiquement quand un document arrive."
        icon={<Lightning className="h-6 w-6" />}
        actions={<Button onClick={() => setEditing("new")}>Nouvelle règle</Button>}
      />
      {rules.isError && <ErrorBanner message={getApiErrorMessage(rules.error, "Chargement impossible")} />}
      <PagePanel title="Règles" subtitle={rules.isLoading ? "Chargement…" : `${list.length} règle(s)`}>
        {rules.isLoading ? (
          <ListSkeleton rows={3} />
        ) : list.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            Aucune règle. Exemple : « tout PDF dont le nom contient facture → étiquette facture et circuit Engagement de dépense ».
          </p>
        ) : (
          <ul className="space-y-2">
            {list.map((r) => {
              const s = summary(r, folderMap, wfMap);
              return (
                <li key={r.id} className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-3">
                  <Switch checked={r.enabled} onCheckedChange={(v) => void toggle(r, v)} aria-label={`Activer ${r.name}`} />
                  <div className="min-w-0 flex-1">
                    <p className="font-medium">{r.name}</p>
                    <p className="text-sm text-muted-foreground">
                      Si {s.when} → {s.then}
                    </p>
                  </div>
                  <Button size="icon" variant="ghost" aria-label={`Historique de ${r.name}`} onClick={() => setHistory(r)}>
                    <ClockCounterClockwise className="h-4 w-4" />
                  </Button>
                  <Button size="icon" variant="ghost" aria-label={`Modifier ${r.name}`} onClick={() => setEditing(r)}>
                    <PencilSimple className="h-4 w-4" />
                  </Button>
                  <Button size="icon" variant="ghost" aria-label={`Supprimer ${r.name}`} onClick={() => void remove(r)}>
                    <Trash className="h-4 w-4" />
                  </Button>
                </li>
              );
            })}
          </ul>
        )}
      </PagePanel>
      {editing && (
        <RuleDialog rule={editing === "new" ? null : editing} onClose={() => setEditing(null)} onSaved={refresh} />
      )}
      {history && <RunsDialog rule={history} onClose={() => setHistory(null)} />}
    </PageFrame>
  );
}
