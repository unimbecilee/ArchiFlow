"use client";

import * as React from "react";
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import {
  CaretRight,
  FileText,
  Folder,
  FolderOpen,
} from "@phosphor-icons/react";
import { cn } from "@/lib/utils";
import {
  getFolderBreadcrumb,
  getFolders,
  getMyDocuments,
} from "@/services/documents.service";

const STALE = 10_000;

type Props = {
  currentFolderId: number | null;
  currentDocId?: number | null;
  onSelectFolder: (id: number | null) => void;
  className?: string;
};

type Shared = Props & {
  open: Set<number>;
  toggle: (id: number) => void;
};

function Row({
  depth,
  active,
  children,
  onClick,
  label,
}: {
  depth: number;
  active?: boolean;
  children: React.ReactNode;
  onClick: () => void;
  label: string;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={label}
      aria-current={active ? "true" : undefined}
      className={cn(
        "flex min-w-0 flex-1 items-center gap-1.5 rounded-md py-1 pr-2 text-left text-sm transition-colors",
        active
          ? "bg-accent-soft font-medium text-accent-soft-foreground"
          : "text-foreground/85 hover:bg-accent",
      )}
      style={{ paddingLeft: 4 + depth * 0 }}
    >
      {children}
    </button>
  );
}

/** Contenu d'un dossier : sous-dossiers puis documents (chargés à l'ouverture). */
function Children({ parentId, depth, ...s }: Shared & { parentId: number | null; depth: number }) {
  const folders = useQuery({
    queryKey: ["tree-folders", parentId],
    queryFn: () => getFolders(parentId),
    staleTime: STALE,
  });
  const docs = useQuery({
    queryKey: ["tree-docs", parentId],
    queryFn: () => getMyDocuments(parentId),
    staleTime: STALE,
  });
  const router = useRouter();
  if (folders.isPending || docs.isPending) {
    return (
      <p className="py-1 text-xs text-muted-foreground" style={{ paddingLeft: 22 + depth * 14 }}>
        Chargement…
      </p>
    );
  }
  const subs = folders.data ?? [];
  const files = docs.data?.documents ?? [];
  if (subs.length === 0 && files.length === 0) {
    return (
      <p className="py-1 text-xs text-muted-foreground" style={{ paddingLeft: 22 + depth * 14 }}>
        Dossier vide
      </p>
    );
  }
  return (
    <ul role="group">
      {subs.map((f) => (
        <FolderNode key={f.id} folder={f} depth={depth} {...s} />
      ))}
      {files.map((d) => (
        <li key={d.id}>
          <div className="flex items-center" style={{ paddingLeft: 22 + depth * 14 }}>
            <Row
              depth={0}
              label={`Ouvrir le document ${d.titre}`}
              active={s.currentDocId === d.id}
              onClick={() => router.push(`/documents/${d.id}`)}
            >
              <FileText className="h-4 w-4 shrink-0 text-muted-foreground" />
              <span className="truncate" title={d.titre}>
                {d.titre}
              </span>
            </Row>
          </div>
        </li>
      ))}
      {docs.data?.next_cursor && (
        <li style={{ paddingLeft: 22 + depth * 14 }}>
          <button
            type="button"
            className="py-1 text-xs text-primary hover:underline"
            onClick={() => s.onSelectFolder(parentId)}
          >
            Voir tous les documents…
          </button>
        </li>
      )}
    </ul>
  );
}

function FolderNode({
  folder,
  depth,
  ...s
}: Shared & { folder: { id: number; name: string }; depth: number }) {
  const isOpen = s.open.has(folder.id);
  const active = s.currentFolderId === folder.id;
  return (
    <li>
      <div className="flex items-center" style={{ paddingLeft: depth * 14 }}>
        <button
          type="button"
          aria-label={isOpen ? `Replier ${folder.name}` : `Déplier ${folder.name}`}
          aria-expanded={isOpen}
          onClick={() => s.toggle(folder.id)}
          className="flex h-6 w-5 shrink-0 items-center justify-center rounded text-muted-foreground hover:text-foreground"
        >
          <CaretRight className={cn("h-3.5 w-3.5 transition-transform", isOpen && "rotate-90")} weight="bold" />
        </button>
        <Row
          depth={0}
          active={active}
          label={`Ouvrir le dossier ${folder.name}`}
          onClick={() => {
            if (!isOpen) s.toggle(folder.id);
            s.onSelectFolder(folder.id);
          }}
        >
          {isOpen ? (
            <FolderOpen className="h-4 w-4 shrink-0 text-primary" weight="fill" />
          ) : (
            <Folder className="h-4 w-4 shrink-0 text-primary" weight="fill" />
          )}
          <span className="truncate" title={folder.name}>
            {folder.name}
          </span>
        </Row>
      </div>
      {isOpen && <Children parentId={folder.id} depth={depth + 1} {...s} />}
    </li>
  );
}

/** Arborescence cliquable : dossiers dépliables et documents, pour se déplacer vite. */
export function ExplorerTree(props: Props) {
  const [open, setOpen] = React.useState<Set<number>>(new Set());
  const toggle = React.useCallback((id: number) => {
    setOpen((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }, []);

  // Déplie le chemin jusqu'au dossier courant (ou jusqu'au dossier du document affiché).
  const { currentFolderId } = props;
  React.useEffect(() => {
    if (currentFolderId == null) return;
    let alive = true;
    getFolderBreadcrumb(currentFolderId)
      .then((crumbs) => {
        if (!alive) return;
        setOpen((prev) => new Set([...prev, ...crumbs.map((c) => c.id)]));
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [currentFolderId]);

  const rootActive = props.currentFolderId == null && props.currentDocId == null;
  return (
    <nav aria-label="Arborescence" className={cn("text-sm", props.className)}>
      <div className="flex items-center">
        <Row
          depth={0}
          active={rootActive}
          label="Ouvrir la racine"
          onClick={() => props.onSelectFolder(null)}
        >
          <FolderOpen className="h-4 w-4 shrink-0 text-primary" weight="fill" />
          <span className="font-medium">Mes documents</span>
        </Row>
      </div>
      <Children parentId={null} depth={0} {...props} open={open} toggle={toggle} />
    </nav>
  );
}
