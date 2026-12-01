"use client";

import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { ArrowLeft, FloppyDisk } from "@phosphor-icons/react";
import type { AxiosError } from "axios";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PageFrame } from "@/components/layout/page-frame";
import { PageHeader } from "@/components/layout/page-header";
import { PagePanel } from "@/components/layout/page-panel";
import { ListSkeleton } from "@/components/layout/list-skeleton";
import { ErrorBanner } from "@/components/layout/error-banner";
import { useAuthStore } from "@/store/auth-store";
import {
  DEFAULT_SETTINGS,
  WorkflowEditor,
  defaultStep,
  settingsFromWorkflow,
  stepsFromWorkflow,
  toSettingsPayload,
  toStepsPayload,
  type FormSettings,
  type FormStep,
} from "@/components/workflows/workflow-editor";
import {
  adminDeleteWorkflow,
  adminGetWorkflow,
  adminUpdateWorkflow,
} from "@/services/admin-workflows.service";
import type { AdminUpdateWorkflowPayload } from "@/types/workflows";
import { useConfirm } from "@/components/feedback/confirm-provider";
import { toast } from "sonner";

export default function AdminWorkflowEditPage() {
  const router = useRouter();
  const params = useParams();
  const confirm = useConfirm();
  const id = typeof params?.id === "string" ? parseInt(params.id, 10) : NaN;

  const { user } = useAuthStore();
  const [loading, setLoading] = useState(true);
  const [protectedWf, setProtectedWf] = useState(false);
  const [instanceCount, setInstanceCount] = useState(0);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [isActive, setIsActive] = useState(true);
  const [steps, setSteps] = useState<FormStep[]>([defaultStep(1)]);
  const [settings, setSettings] = useState<FormSettings>(DEFAULT_SETTINGS);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [loadErr, setLoadErr] = useState<string | null>(null);

  useEffect(() => {
    if (user && user.role !== "admin") router.replace("/");
  }, [user, router]);

  const load = useCallback(async () => {
    if (Number.isNaN(id)) return;
    setLoading(true);
    setErr(null);
    setLoadErr(null);
    try {
      const res = await adminGetWorkflow(id);
      const w = res.workflow;
      setProtectedWf(res.protected);
      setInstanceCount(res.instance_count);
      setName(w.name);
      setDescription(w.description ?? "");
      setIsActive(w.is_active);
      setSteps(stepsFromWorkflow(w));
      setSettings(settingsFromWorkflow(w));
    } catch {
      setLoadErr("Workflow introuvable");
    } finally {
      setLoading(false);
    }
  }, [id]);

  useEffect(() => {
    load();
  }, [load]);

  const stepsLocked = protectedWf || instanceCount > 0;
  const nameLocked = protectedWf;

  const onSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (Number.isNaN(id)) return;
    setErr(null);
    setBusy(true);
    const payload: AdminUpdateWorkflowPayload = {
      name: name.trim(),
      description: description.trim(),
      is_active: protectedWf ? true : isActive,
      ...(protectedWf ? {} : toSettingsPayload(settings)),
      ...(stepsLocked ? {} : { steps: toStepsPayload(steps) }),
    };
    try {
      await adminUpdateWorkflow(id, payload);
      await load();
    } catch (ex) {
      const axiosErr = ex as AxiosError<{ error?: string }>;
      setErr(
        String(
          axiosErr.response?.data?.error ??
            axiosErr.message ??
            "Enregistrement echoue",
        ),
      );
    } finally {
      setBusy(false);
    }
  };

  const onDelete = async () => {
    if (Number.isNaN(id) || protectedWf || instanceCount > 0) return;
    if (
      !(await confirm({
        title: "Supprimer le workflow",
        description: "Supprimer ce workflow ? Operation definitive.",
        confirmLabel: "Supprimer",
        destructive: true,
      }))
    ) {
      return;
    }
    try {
      await adminDeleteWorkflow(id);
      toast.success("Workflow supprime");
      router.replace("/admin/workflows");
    } catch {
      toast.error("Suppression impossible");
    }
  };

  if (user?.role !== "admin") return null;

  if (Number.isNaN(id)) {
    return (
      <PageFrame>
        <PagePanel title="Erreur">ID invalide</PagePanel>
      </PageFrame>
    );
  }

  if (!loading && loadErr) {
    return (
      <PageFrame>
        <PageHeader
          eyebrow="Administration"
          title="Workflow"
          actions={
            <Button variant="outline" size="sm" asChild>
              <Link href="/admin/workflows">Liste</Link>
            </Button>
          }
        />
        <PagePanel title=" ">
          <ErrorBanner message={loadErr} />
        </PagePanel>
      </PageFrame>
    );
  }

  return (
    <PageFrame>
      <PageHeader
        eyebrow="Administration"
        title={loading ? "Chargement…" : name}
        description={`ID ${id} · ${protectedWf ? "Workflow systeme (etapes fixes)" : "Workflow personnalise"}`}
        actions={
          <div className="flex gap-2">
            <Button variant="outline" size="sm" asChild>
              <Link href="/admin/workflows" className="gap-1">
                <ArrowLeft className="h-4 w-4" /> Liste
              </Link>
            </Button>
          </div>
        }
      />

      {protectedWf && (
        <p className="-mt-6 mb-6 rounded-xl bg-warning-soft px-4 py-3 text-sm text-warning-soft-foreground">
          Nom, désactivation, étapes et réglages d'automatisation sont protégés : ce circuit système est mis à niveau automatiquement par la plateforme.
        </p>
      )}
      {!protectedWf && instanceCount > 0 && (
        <p className="-mt-6 mb-6 rounded-xl bg-muted px-4 py-3 text-sm text-foreground">
          {instanceCount} instance(s) existe(nt) — métadonnées modifiables,
          étapes verrouillées.
        </p>
      )}

      <PagePanel title="Edition">
        {err && <ErrorBanner message={err} />}
        {loading ? (
          <ListSkeleton rows={6} />
        ) : (
          <form onSubmit={onSave} className="space-y-8">
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="flex flex-col gap-2 sm:col-span-2">
                <Label htmlFor="wf-name">Nom</Label>
                <Input
                  id="wf-name"
                  value={name}
                  disabled={nameLocked}
                  onChange={(e) => setName(e.target.value)}
                  required
                />
              </div>
              <div className="flex flex-col gap-2 sm:col-span-2">
                <Label htmlFor="wf-desc">Description</Label>
                <Input
                  id="wf-desc"
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                />
              </div>
              <div className="flex flex-col gap-2">
                <label className="flex items-center gap-2 text-sm text-foreground">
                  <input
                    type="checkbox"
                    className="h-4 w-4 rounded border-border text-primary"
                    checked={isActive}
                    disabled={protectedWf}
                    onChange={(e) => setIsActive(e.target.checked)}
                  />
                  Actif (nouveaux departs autorises si coche et etapes
                  coherentes)
                </label>
              </div>
            </div>

            <WorkflowEditor
              steps={steps}
              setSteps={setSteps}
              settings={settings}
              setSettings={setSettings}
              stepsLocked={stepsLocked}
              settingsLocked={protectedWf}
            />

            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={busy} className="gap-1.5">
                <FloppyDisk className="h-4 w-4" /> Enregistrer
              </Button>
              {!protectedWf && instanceCount === 0 && (
                <Button
                  type="button"
                  variant="outline"
                  className="text-destructive-soft-foreground"
                  onClick={onDelete}
                >
                  Supprimer
                </Button>
              )}
            </div>
          </form>
        )}
      </PagePanel>
    </PageFrame>
  );
}
