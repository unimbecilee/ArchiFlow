"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { ArrowLeft } from "@phosphor-icons/react";
import type { AxiosError } from "axios";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PageFrame } from "@/components/layout/page-frame";
import { PageHeader } from "@/components/layout/page-header";
import { PagePanel } from "@/components/layout/page-panel";
import { ErrorBanner } from "@/components/layout/error-banner";
import {
  DEFAULT_SETTINGS,
  WorkflowEditor,
  defaultStep,
  toSettingsPayload,
  toStepsPayload,
  type FormSettings,
  type FormStep,
} from "@/components/workflows/workflow-editor";
import { useAuthStore } from "@/store/auth-store";
import { adminCreateWorkflow } from "@/services/admin-workflows.service";
import type { AdminCreateWorkflowPayload } from "@/types/workflows";

export default function AdminWorkflowNewPage() {
  const router = useRouter();
  const { user } = useAuthStore();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [steps, setSteps] = useState<FormStep[]>([defaultStep(1)]);
  const [settings, setSettings] = useState<FormSettings>(DEFAULT_SETTINGS);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    if (user && user.role !== "admin") router.replace("/");
  }, [user, router]);

  const onSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErr(null);
    setBusy(true);
    const payload: AdminCreateWorkflowPayload = {
      name: name.trim(),
      description: description.trim(),
      is_active: true,
      ...toSettingsPayload(settings),
      steps: toStepsPayload(steps),
    };
    try {
      const created = await adminCreateWorkflow(payload);
      router.replace(`/admin/workflows/${created.id}`);
    } catch (ex: unknown) {
      const ae = ex as AxiosError<{ error?: string }>;
      setErr(ae.response?.data?.error || "Création échouée");
    } finally {
      setBusy(false);
    }
  };

  if (user?.role !== "admin") return null;

  return (
    <PageFrame>
      <PageHeader
        eyebrow="Administration"
        title="Nouveau workflow"
        description="Définissez les étapes, leurs approbateurs, leurs délais, leurs conditions et l'automatisation du circuit"
        actions={
          <Button variant="outline" size="sm" asChild>
            <Link href="/admin/workflows" className="gap-1">
              <ArrowLeft className="h-4 w-4" /> Liste
            </Link>
          </Button>
        }
      />
      <PagePanel title="Définition">
        {err && <ErrorBanner message={err} />}
        <form onSubmit={onSubmit} className="space-y-8">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-2 sm:col-span-2">
              <Label htmlFor="wf-name">Nom</Label>
              <Input id="wf-name" value={name} onChange={(e) => setName(e.target.value)} required />
            </div>
            <div className="flex flex-col gap-2 sm:col-span-2">
              <Label htmlFor="wf-desc">Description</Label>
              <Input id="wf-desc" value={description} onChange={(e) => setDescription(e.target.value)} />
            </div>
          </div>
          <WorkflowEditor steps={steps} setSteps={setSteps} settings={settings} setSettings={setSettings} />
          <Button type="submit" disabled={busy || !name.trim()}>
            {busy ? "Création…" : "Créer le workflow"}
          </Button>
        </form>
      </PagePanel>
    </PageFrame>
  );
}
