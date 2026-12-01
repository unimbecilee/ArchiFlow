"use client";

import { PencilLine } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { getEditSession } from "@/services/edit-session.service";

/** Bandeau « en cours d'édition » : qui édite, et rappel que le document se libère ensuite. */
export function EditLockBanner({ docId }: { docId: number }) {
  const { data } = useQuery({
    queryKey: ["edit-session", docId],
    queryFn: () => getEditSession(docId),
    refetchInterval: 15_000,
    refetchOnWindowFocus: true,
  });
  if (!data?.active) return null;
  const names = data.editors.map((e) => e.name).join(", ");
  return (
    <div
      role="status"
      className="flex items-start gap-2 rounded-xl border border-warning/30 bg-warning-soft px-4 py-3 text-sm text-warning-soft-foreground"
    >
      <PencilLine className="mt-0.5 h-4 w-4 shrink-0" weight="bold" />
      <p>
        {data.me_editing
          ? `Édition en cours${data.editors.length > 1 ? ` avec ${names}` : ""}. Les autres personnes n'ont pas accès au document tant que vous n'avez pas fermé l'éditeur.`
          : `Document en cours d'édition par ${names}. Il sera de nouveau accessible à la fin de l'édition.`}
      </p>
    </div>
  );
}
