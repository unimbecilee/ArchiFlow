"use client";

import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { FormError } from "@/components/auth/public-card";

export function LinkPasswordForm({
  error,
  busy,
  onSubmit,
}: {
  error: string | null;
  busy: boolean;
  onSubmit: (password: string) => void;
}) {
  const [password, setPassword] = useState("");
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit(password);
      }}
    >
      <FormError message={error} />
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="linkPassword">Mot de passe du lien</Label>
        <Input
          id="linkPassword"
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          required
          autoFocus
        />
      </div>
      <Button type="submit" className="w-full" disabled={busy}>
        {busy ? "Vérification…" : "Ouvrir"}
      </Button>
    </form>
  );
}
