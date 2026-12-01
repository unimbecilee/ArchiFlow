"use client";

import * as React from "react";
import { toast } from "sonner";
import {
  CheckCircle,
  Seal,
  SealWarning,
  Signature,
} from "@phosphor-icons/react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PagePanel } from "@/components/layout/page-panel";
import { getApiErrorMessage } from "@/lib/api-error";
import {
  getSignatures,
  signDocument,
  type SignatureReport,
} from "@/services/signatures.service";

const MEANINGS = ["Lu et approuvé", "Bon pour accord", "Certifié conforme"];

function fmt(iso: string) {
  return new Date(iso).toLocaleString("fr-FR", {
    dateStyle: "medium",
    timeStyle: "short",
  });
}

export function DocumentSignaturesPanel({
  docId,
  canSign,
}: {
  docId: number;
  canSign: boolean;
}) {
  const [report, setReport] = React.useState<SignatureReport | null>(null);
  const [error, setError] = React.useState("");
  const [open, setOpen] = React.useState(false);
  const [meaning, setMeaning] = React.useState(MEANINGS[0]);
  const [password, setPassword] = React.useState("");
  const [code, setCode] = React.useState("");
  const [busy, setBusy] = React.useState(false);

  const load = React.useCallback(async () => {
    try {
      setReport(await getSignatures(docId));
      setError("");
    } catch (e: unknown) {
      setError(getApiErrorMessage(e, "Vérification impossible"));
    }
  }, [docId]);

  React.useEffect(() => {
    void load();
  }, [load]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    try {
      await signDocument(docId, {
        password,
        meaning: meaning.trim(),
        mfa_code: code.trim() || undefined,
      });
      toast.success("Document signé");
      setOpen(false);
      setPassword("");
      setCode("");
      await load();
    } catch (err: unknown) {
      toast.error(getApiErrorMessage(err, "Signature impossible"));
    } finally {
      setBusy(false);
    }
  };

  const sigs = report?.signatures ?? [];
  const broken = report?.all_valid === false;

  return (
    <PagePanel
      compact
      title="Signatures et sceaux"
      subtitle="Preuve d'intégrité : empreinte du fichier + sceau serveur"
    >
      <div className="space-y-3">
        {error && <p className="text-sm text-destructive">{error}</p>}
        {report && sigs.length === 0 && (
          <p className="text-sm text-muted-foreground">
            Aucune signature pour l&apos;instant.
          </p>
        )}
        {broken && (
          <p
            role="alert"
            className="flex items-center gap-2 rounded-md border border-destructive/40 bg-destructive/10 p-2 text-sm text-destructive"
          >
            <SealWarning className="h-4 w-4 shrink-0" weight="bold" />
            Intégrité compromise : le fichier ou une signature a été modifié.
          </p>
        )}
        <ul className="space-y-2">
          {sigs.map((s) => {
            const ok = s.seal_valid && (!s.current_file || s.content_ok);
            return (
              <li
                key={s.id}
                className="rounded-md border border-border p-2 text-sm"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="flex items-center gap-1.5 font-medium">
                    {s.kind === "SCELLE" ? (
                      <Seal className="h-4 w-4" />
                    ) : (
                      <Signature className="h-4 w-4" />
                    )}
                    {s.kind === "SCELLE" ? "Sceau d'archivage" : s.signer_name}
                  </span>
                  <Badge tone={ok ? "success" : "danger"}>
                    {ok ? "Valide" : "Altérée"}
                  </Badge>
                </div>
                <p className="mt-1 text-muted-foreground">
                  {s.meaning} · v{s.version_number}
                  {!s.current_file && " (version antérieure)"} ·{" "}
                  {fmt(s.signed_at)}
                </p>
                <p
                  className="mt-1 truncate font-mono text-[11px] text-muted-foreground"
                  title={s.content_sha256}
                >
                  SHA-256 {s.content_sha256}
                </p>
              </li>
            );
          })}
        </ul>
        {report && sigs.length > 0 && !broken && (
          <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <CheckCircle className="h-3.5 w-3.5" />
            Vérifié le {fmt(report.checked_at)}
          </p>
        )}
        {canSign && !open && (
          <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
            Signer cette version
          </Button>
        )}
        {canSign && open && (
          <form onSubmit={submit} className="space-y-2">
            <Label htmlFor="sigMeaning">Portée de la signature</Label>
            <Input
              id="sigMeaning"
              list="sigMeanings"
              value={meaning}
              maxLength={255}
              onChange={(e) => setMeaning(e.target.value)}
            />
            <datalist id="sigMeanings">
              {MEANINGS.map((m) => (
                <option key={m} value={m} />
              ))}
            </datalist>
            <Label htmlFor="sigPassword">Votre mot de passe</Label>
            <Input
              id="sigPassword"
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            <Label htmlFor="sigCode">
              Code de double authentification (si activée)
            </Label>
            <Input
              id="sigCode"
              inputMode="numeric"
              autoComplete="one-time-code"
              value={code}
              onChange={(e) => setCode(e.target.value)}
            />
            <div className="flex gap-2">
              <Button
                type="submit"
                size="sm"
                disabled={busy || password === "" || meaning.trim().length < 3}
              >
                {busy ? "Signature…" : "Signer"}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => setOpen(false)}
              >
                Annuler
              </Button>
            </div>
          </form>
        )}
      </div>
    </PagePanel>
  );
}
