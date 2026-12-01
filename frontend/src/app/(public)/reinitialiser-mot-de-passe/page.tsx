"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { FormError, PublicCard } from "@/components/auth/public-card";
import { publicError, resetPassword } from "@/services/public-links.service";

export default function ReinitialiserMotDePassePage() {
  // Le jeton arrive dans le fragment d'adresse, jamais transmis au serveur web.
  const [token, setToken] = useState<string | null>(null);
  const [password, setPassword] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const read = () =>
      setToken(
        new URLSearchParams(window.location.hash.slice(1)).get("token") ?? "",
      );
    read();
    window.addEventListener("hashchange", read);
    return () => window.removeEventListener("hashchange", read);
  }, []);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (password !== confirmation) {
      setError("Les deux mots de passe sont différents.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await resetPassword(token!, password);
      setDone(true);
      window.history.replaceState(null, "", window.location.pathname);
    } catch (err) {
      setError(publicError(err, "Réinitialisation impossible"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <PublicCard title="Nouveau mot de passe">
      {done ? (
        <div className="space-y-4">
          <p role="status" className="text-sm text-foreground">
            Votre mot de passe est modifié. Les sessions ouvertes ont été
            fermées.
          </p>
          <Button asChild className="w-full">
            <Link href="/login">Se connecter</Link>
          </Button>
        </div>
      ) : token === "" ? (
        <p className="text-sm text-muted-foreground">
          Ce lien est incomplet.{" "}
          <Link href="/mot-de-passe-oublie" className="text-primary underline">
            Refaire une demande
          </Link>
        </p>
      ) : (
        <form onSubmit={submit} className="space-y-4">
          <FormError message={error} />
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="password">Nouveau mot de passe</Label>
            <Input
              id="password"
              type="password"
              autoComplete="new-password"
              minLength={8}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
            />
            <p className="text-xs text-muted-foreground">
              8 caractères au minimum.
            </p>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="confirmation">Confirmation</Label>
            <Input
              id="confirmation"
              type="password"
              autoComplete="new-password"
              value={confirmation}
              onChange={(e) => setConfirmation(e.target.value)}
              required
            />
          </div>
          <Button type="submit" className="w-full" disabled={busy || !token}>
            {busy ? "Enregistrement…" : "Enregistrer"}
          </Button>
          <p className="text-center text-sm">
            <Link
              href="/mot-de-passe-oublie"
              className="text-primary hover:underline"
            >
              Demander un nouveau lien
            </Link>
          </p>
        </form>
      )}
    </PublicCard>
  );
}
