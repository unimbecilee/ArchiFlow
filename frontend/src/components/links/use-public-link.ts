"use client";

import { useCallback, useEffect, useState } from "react";
import { passwordRequired, publicError } from "@/services/public-links.service";

/** Ouvre un lien public ; demande le mot de passe seulement si le serveur l'exige. */
export function usePublicLink<T>(
  token: string,
  open: (token: string, password: string) => Promise<T>,
) {
  const [data, setData] = useState<T | null>(null);
  const [needsPassword, setNeedsPassword] = useState(false);
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(true);

  const load = useCallback(
    async (value: string) => {
      setBusy(true);
      setError(null);
      try {
        setData(await open(token, value));
        setPassword(value);
        setNeedsPassword(false);
      } catch (err) {
        if (passwordRequired(err)) {
          setNeedsPassword(true);
          // Premier affichage : pas de message d'erreur avant toute saisie.
          if (value) setError("Mot de passe incorrect.");
        } else {
          setData(null);
          setNeedsPassword(false);
          setError(publicError(err, "Lien indisponible"));
        }
      } finally {
        setBusy(false);
      }
    },
    [open, token],
  );

  useEffect(() => {
    void load("");
  }, [load]);

  /** Redemande un ticket et les compteurs à jour. */
  const refresh = useCallback(() => load(password), [load, password]);

  return { data, needsPassword, error, busy, load, refresh };
}
