"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import { Prohibit, UserSwitch } from "@phosphor-icons/react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PageFrame } from "@/components/layout/page-frame";
import { PageHeader } from "@/components/layout/page-header";
import { PagePanel } from "@/components/layout/page-panel";
import { ListSkeleton } from "@/components/layout/list-skeleton";
import { ErrorBanner } from "@/components/layout/error-banner";
import { EmptyState } from "@/components/layout/empty-state";
import { useConfirm } from "@/components/feedback/confirm-provider";
import { getApiErrorMessage } from "@/lib/api-error";
import { formatDateTime, roleLabel } from "@/lib/workflow-labels";
import {
  createDelegation,
  listDelegateCandidates,
  listDelegations,
  revokeDelegation,
} from "@/services/workflows.service";
import type { DelegateCandidate, WorkflowDelegation } from "@/types/workflows";
import { useAuthStore } from "@/store/auth-store";

function today(offsetDays = 0): string {
  const d = new Date(Date.now() + offsetDays * 86_400_000);
  return d.toISOString().slice(0, 10);
}

export default function DelegationsPage() {
  const confirm = useConfirm();
  const { user } = useAuthStore();
  const [items, setItems] = useState<WorkflowDelegation[]>([]);
  const [candidates, setCandidates] = useState<DelegateCandidate[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [delegateId, setDelegateId] = useState("");
  const [startAt, setStartAt] = useState(today());
  const [endAt, setEndAt] = useState(today(7));
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);

  const canDelegate = ["admin", "manager", "validator"].includes(user?.role ?? "");

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [rows, cands] = await Promise.all([
        listDelegations(),
        listDelegateCandidates().catch(() => []),
      ]);
      setItems(rows);
      setCandidates(cands);
    } catch (e) {
      setError(getApiErrorMessage(e, "Erreur de chargement"));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const given = useMemo(() => items.filter((d) => d.direction === "donnee"), [items]);
  const received = useMemo(() => items.filter((d) => d.direction === "recue"), [items]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!delegateId) return;
    setBusy(true);
    setError(null);
    try {
      await createDelegation({
        delegate_id: Number(delegateId),
        start_at: startAt || undefined,
        end_at: endAt,
        reason: reason.trim() || undefined,
      });
      toast.success("Délégation enregistrée");
      setReason("");
      setDelegateId("");
      await load();
    } catch (ex) {
      setError(getApiErrorMessage(ex, "Délégation impossible"));
    } finally {
      setBusy(false);
    }
  };

  const revoke = async (d: WorkflowDelegation) => {
    const ok = await confirm({
      title: "Révoquer la délégation",
      description: `${d.delegate_email ?? "Le délégué"} ne pourra plus décider à votre place.`,
      confirmLabel: "Révoquer",
      destructive: true,
    });
    if (!ok) return;
    try {
      await revokeDelegation(d.id);
      toast.success("Délégation révoquée");
      await load();
    } catch (ex) {
      toast.error(getApiErrorMessage(ex, "Révocation impossible"));
    }
  };

  const row = (d: WorkflowDelegation) => (
    <li
      key={d.id}
      className="flex flex-col gap-2 rounded-2xl border border-border bg-card p-4 sm:flex-row sm:items-center sm:justify-between"
    >
      <div className="min-w-0 space-y-0.5 text-sm">
        <p className="font-medium text-foreground">
          {d.direction === "donnee" ? d.delegate_email : d.delegator_email}
          <span
            className={`ml-2 rounded-full px-2 py-0.5 text-[11px] font-medium ${
              d.revoked_at
                ? "bg-muted text-muted-foreground"
                : d.active
                  ? "bg-accent-soft text-accent-soft-foreground"
                  : "bg-warning-soft text-warning-soft-foreground"
            }`}
          >
            {d.revoked_at ? "Révoquée" : d.active ? "En vigueur" : "Hors période"}
          </span>
        </p>
        <p className="text-xs text-muted-foreground">
          Du {formatDateTime(d.start_at)} au {formatDateTime(d.end_at)}
          {d.reason ? ` · ${d.reason}` : ""}
        </p>
      </div>
      {d.direction === "donnee" && !d.revoked_at && (
        <Button size="sm" variant="outline" className="gap-1.5" onClick={() => void revoke(d)}>
          <Prohibit className="h-4 w-4" /> Révoquer
        </Button>
      )}
    </li>
  );

  return (
    <PageFrame>
      <PageHeader
        title="Délégations"
        description="Confiez vos validations à un collègue pendant une absence. Il décide à votre place, la décision est tracée « par délégation » et la séparation des tâches s'applique aux deux personnes."
        icon={<UserSwitch className="h-5 w-5" weight="regular" />}
      />
      {error && <ErrorBanner message={error} />}

      {canDelegate && (
        <PagePanel title="Nouvelle délégation" subtitle="Durée maximale : 90 jours">
          <form onSubmit={submit} className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5 sm:col-span-2">
              <Label>Délégué</Label>
              <select
                className="h-10 rounded-xl border border-border bg-card px-3 text-sm"
                value={delegateId}
                onChange={(e) => setDelegateId(e.target.value)}
                required
              >
                <option value="">Choisir une personne…</option>
                {candidates.map((c) => (
                  <option key={c.id} value={c.id}>
                    {[c.first_name, c.last_name].filter(Boolean).join(" ") || c.email} · {c.email} ·{" "}
                    {roleLabel(c.role)}
                  </option>
                ))}
              </select>
            </div>
            <div className="flex flex-col gap-1.5">
              <Label>Du</Label>
              <Input type="date" value={startAt} onChange={(e) => setStartAt(e.target.value)} />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label>Au (inclus)</Label>
              <Input type="date" value={endAt} min={startAt} onChange={(e) => setEndAt(e.target.value)} required />
            </div>
            <div className="flex flex-col gap-1.5 sm:col-span-2">
              <Label>Motif (optionnel)</Label>
              <Input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Congés, mission…" />
            </div>
            <div className="sm:col-span-2">
              <Button type="submit" disabled={busy || !delegateId}>
                {busy ? "Enregistrement…" : "Déléguer mes validations"}
              </Button>
            </div>
          </form>
        </PagePanel>
      )}

      {loading ? (
        <ListSkeleton rows={3} />
      ) : (
        <>
          <PagePanel title="Délégations données" subtitle={`${given.length}`}>
            {given.length === 0 ? (
              <EmptyState
                title="Aucune délégation donnée"
                description="Vos validations ne sont déléguées à personne."
                icon={<UserSwitch className="h-6 w-6" weight="regular" />}
              />
            ) : (
              <ul className="space-y-3">{given.map(row)}</ul>
            )}
          </PagePanel>
          <PagePanel title="Délégations reçues" subtitle={`${received.length}`}>
            {received.length === 0 ? (
              <p className="text-sm text-muted-foreground">Personne ne vous a délégué ses validations.</p>
            ) : (
              <ul className="space-y-3">{received.map(row)}</ul>
            )}
          </PagePanel>
        </>
      )}
    </PageFrame>
  );
}
