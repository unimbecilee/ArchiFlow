"use client";

import {
  Trash,
  ArrowCounterClockwise,
  Star,
} from "@phosphor-icons/react";
import { useMemo } from "react";
import { toast } from "sonner";
import type { CrudBulkAction, CrudRowAction } from "@/components/crud";
import type { Document } from "@/types/documents";
import { removeFavorite } from "@/services/favorites.service";

export function useFavoriteDocumentActions(onChanged: () => void): {
  bulkActions: CrudBulkAction<Document>[];
} {
  const bulkActions = useMemo<CrudBulkAction<Document>[]>(
    () => [
      {
        id: "unfavorite-bulk",
        label: "Retirer des favoris",
        icon: <Star className="h-4 w-4" />,
        onClick: async (items) => {
          const results = await Promise.allSettled(
            items.map((d) => removeFavorite(d.id)),
          );
          if (results.some((r) => r.status === "rejected")) {
            toast.error("Certains favoris n'ont pas pu être retirés");
          } else {
            toast.success("Favoris retirés");
          }
          onChanged();
        },
      },
    ],
    [onChanged],
  );

  return { bulkActions };
}

export function buildTrashDocumentActions(
  onRestore: (id: number) => Promise<void>,
  onPurge?: (id: number) => Promise<void>,
  onBulkPurge?: (items: Document[]) => Promise<void>,
): {
  rowActions: CrudRowAction<Document>[];
  bulkActions: CrudBulkAction<Document>[];
} {
  return {
    rowActions: [
      {
        id: "restore",
        label: "Restaurer",
        icon: <ArrowCounterClockwise className="h-4 w-4" />,
        onClick: (doc) => void onRestore(doc.id),
      },
      ...(onPurge
        ? [
            {
              id: "purge",
              label: "Purger définitivement",
              icon: <Trash className="h-4 w-4" />,
              destructive: true,
              onClick: (doc: Document) => void onPurge(doc.id),
            },
          ]
        : []),
    ],
    bulkActions: [
      {
        id: "restore-bulk",
        label: "Restaurer",
        icon: <ArrowCounterClockwise className="h-4 w-4" />,
        onClick: async (items) => {
          await Promise.all(items.map((d) => onRestore(d.id)));
        },
      },
      ...(onBulkPurge || onPurge
        ? [
            {
              id: "purge-bulk",
              label: "Purger définitivement",
              icon: <Trash className="h-4 w-4" />,
              destructive: true,
              onClick: async (items: Document[]) => {
                if (onBulkPurge) {
                  await onBulkPurge(items);
                  return;
                }
                if (onPurge) {
                  await Promise.all(items.map((d) => onPurge(d.id)));
                }
              },
            },
          ]
        : []),
    ],
  };
}
