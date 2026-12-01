"use client";

import * as React from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { ClockCounterClockwise, DownloadSimple, MagnifyingGlass } from "@phosphor-icons/react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select } from "@/components/ui/select";
import { PageFrame } from "@/components/layout/page-frame";
import { PageHeader } from "@/components/layout/page-header";
import { PagePanel } from "@/components/layout/page-panel";
import { ListSkeleton } from "@/components/layout/list-skeleton";
import { ErrorBanner } from "@/components/layout/error-banner";
import { WorkflowHistoryList } from "@/components/workflows/workflow-history-list";
import { getApiErrorMessage } from "@/lib/api-error";
import { listWorkflows } from "@/services/workflows.service";
import {
  exportWorkflowHistory,
  getWorkflowHistory,
  type HistoryEntry,
  type HistoryFilters,
} from "@/services/workflow-history.service";

const PAGE = 50;

const EMPTY: HistoryFilters = {
  q: "",
  workflow_id: 0,
  status: "",
  category: "",
  decision: "",
  from: "",
  to: "",
};

export default function HistoriqueWorkflowsPage() {
  const [filters, setFilters] = React.useState<HistoryFilters>(EMPTY);
  const [debouncedQ, setDebouncedQ] = React.useState("");
  const [rows, setRows] = React.useState<HistoryEntry[]>([]);
  const [total, setTotal] = React.useState(0);
  const [loading, setLoading] = React.useState(true);
  const [loadingMore, setLoadingMore] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);
  const [exporting, setExporting] = React.useState(false);

  const workflows = useQuery({ queryKey: ["workflows"], queryFn: listWorkflows });

  React.useEffect(() => {
    const t = window.setTimeout(() => setDebouncedQ(filters.q ?? ""), 350);
    return () => window.clearTimeout(t);
  }, [filters.q]);

  const effective = React.useMemo<HistoryFilters>(
    () => ({ ...filters, q: debouncedQ }),
    [filters, debouncedQ],
  );

  React.useEffect(() => {
    let alive = true;
    setLoading(true);
    setError(null);
    getWorkflowHistory(effective, PAGE, 0)
      .then((r) => {
        if (!alive) return;
        setRows(r.rows);
        setTotal(r.total);
      })
      .catch((e: unknown) => alive && setError(getApiErrorMessage(e, "Chargement impossible")))
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, [effective]);

  const more = async () => {
    setLoadingMore(true);
    try {
      const r = await getWorkflowHistory(effective, PAGE, rows.length);
      setRows((prev) => [...prev, ...r.rows]);
      setTotal(r.total);
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Chargement impossible"));
    } finally {
      setLoadingMore(false);
    }
  };

  const doExport = async () => {
    setExporting(true);
    try {
      await exportWorkflowHistory(effective);
    } catch (e: unknown) {
      toast.error(getApiErrorMessage(e, "Export impossible"));
    } finally {
      setExporting(false);
    }
  };

  const set = <K extends keyof HistoryFilters>(k: K, v: HistoryFilters[K]) =>
    setFilters((p) => ({ ...p, [k]: v }));
  const dirty = JSON.stringify(filters) !== JSON.stringify(EMPTY);

  return (
    <PageFrame>
      <PageHeader
        eyebrow="Workflows"
        title="Historique"
        description="Tout ce qui s'est passé dans les circuits de validation : qui a fait quoi, quand, avec les commentaires et les preuves."
        icon={<ClockCounterClockwise className="h-6 w-6" weight="duotone" />}
        actions={
          <Button variant="outline" className="gap-1.5" onClick={() => void doExport()} disabled={exporting || total === 0}>
            <DownloadSimple className="h-4 w-4" />
            {exporting ? "Export…" : "Exporter en CSV"}
          </Button>
        }
      />

      <PagePanel title="Filtres" subtitle={dirty ? "Filtres actifs" : "Tout afficher"}>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <div className="flex flex-col gap-1.5 sm:col-span-2">
            <Label htmlFor="hq">Rechercher</Label>
            <div className="relative">
              <MagnifyingGlass className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                id="hq"
                className="pl-9"
                placeholder="Personne, document, commentaire, étape…"
                value={filters.q ?? ""}
                onChange={(e) => set("q", e.target.value)}
              />
            </div>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="hwf">Circuit</Label>
            <Select id="hwf" value={filters.workflow_id ? String(filters.workflow_id) : ""} onChange={(e) => set("workflow_id", e.target.value ? Number(e.target.value) : 0)}>
              <option value="">Tous</option>
              {(workflows.data ?? []).map((w) => (
                <option key={w.id} value={w.id}>{w.name}</option>
              ))}
            </Select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="hst">État de la validation</Label>
            <Select id="hst" value={filters.status ?? ""} onChange={(e) => set("status", e.target.value)}>
              <option value="">Tous</option>
              <option value="EN_COURS">En cours</option>
              <option value="A_CORRIGER">À corriger</option>
              <option value="APPROUVE">Approuvé</option>
              <option value="REJETE">Rejeté</option>
              <option value="ANNULE">Annulé</option>
            </Select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="hcat">Type d&apos;événement</Label>
            <Select id="hcat" value={filters.category ?? ""} onChange={(e) => set("category", e.target.value)}>
              <option value="">Tous</option>
              <option value="decision">Décisions</option>
              <option value="flow">Cycle de vie (lancement, reprise, fin)</option>
              <option value="consultation">Consultations du document</option>
              <option value="automatic">Événements automatiques</option>
            </Select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="hdec">Décision</Label>
            <Select id="hdec" value={filters.decision ?? ""} onChange={(e) => set("decision", e.target.value)}>
              <option value="">Toutes</option>
              <option value="APPROUVE">Approuvé</option>
              <option value="REJETE">Rejeté</option>
              <option value="RENVOYE">Renvoyé pour correction</option>
            </Select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="hfrom">Du</Label>
            <Input id="hfrom" type="date" value={filters.from ?? ""} onChange={(e) => set("from", e.target.value)} />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="hto">Au</Label>
            <Input id="hto" type="date" value={filters.to ?? ""} onChange={(e) => set("to", e.target.value)} />
          </div>
        </div>
        {dirty && (
          <Button variant="ghost" size="sm" className="mt-3" onClick={() => setFilters(EMPTY)}>
            Réinitialiser les filtres
          </Button>
        )}
      </PagePanel>

      {error && <ErrorBanner message={error} />}

      <PagePanel
        title="Événements"
        subtitle={loading ? "Chargement…" : `${total} événement${total > 1 ? "s" : ""}`}
      >
        {loading ? (
          <ListSkeleton rows={5} />
        ) : (
          <>
            <WorkflowHistoryList entries={rows} empty="Aucun événement ne correspond à ces critères." />
            {rows.length < total && (
              <div className="mt-4 flex justify-center">
                <Button variant="outline" onClick={() => void more()} disabled={loadingMore}>
                  {loadingMore ? "Chargement…" : `Afficher plus (${total - rows.length} restants)`}
                </Button>
              </div>
            )}
          </>
        )}
      </PagePanel>
    </PageFrame>
  );
}
