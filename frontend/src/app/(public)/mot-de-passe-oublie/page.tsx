"use client";

import { useState } from "react";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { FormError, PublicCard } from "@/components/auth/public-card";
import {
  publicError,
  requestPasswordReset,
} from "@/services/public-links.service";

export default function MotDePasseOubliePage() {
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [message, setMessage] = useState<string | null>(null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      setMessage(await requestPasswordReset(email.trim()));
    } catch (err) {
      setError(publicError(err, "Demande impossible"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <PublicCard
      title="Mot de passe oublié"
      subtitle="Recevez par e-mail un lien pour en choisir un nouveau."
    >
      {message ? (
        <p role="status" className="text-sm text-foreground">
          {message} Le lien est valable 1 heure ; pensez à vérifier les
          indésirables.
        </p>
      ) : (
        <form onSubmit={submit} className="space-y-4">
          <FormError message={error} />
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="email">Adresse e-mail</Label>
            <Input
              id="email"
              type="email"
              autoComplete="username"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              required
              autoFocus
            />
          </div>
          <Button type="submit" className="w-full" disabled={busy}>
            {busy ? "Envoi…" : "Envoyer le lien"}
          </Button>
        </form>
      )}
      <p className="mt-5 text-center text-sm">
        <Link href="/login" className="font-medium text-primary hover:underline">
          Retour à la connexion
        </Link>
      </p>
    </PublicCard>
  );
}
