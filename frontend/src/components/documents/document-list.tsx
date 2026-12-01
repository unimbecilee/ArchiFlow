"use client";

import type { CrudBulkAction, CrudRowAction } from "@/components/crud";
import type { Document } from "@/types/documents";
import { DocumentCrudView } from "./document-crud-view";

type DocumentListProps = {
  documents: Document[];
  emptyMessage?: string;
  emptyDescription?: string;
  rowActions?: CrudRowAction<Document>[];
  onChanged?: () => void;
  bulkActions?: CrudBulkAction<Document>[];
  storageKey?: string;
  defaultViewMode?: "list" | "grid";
  onQuickPreview?: (doc: Document) => void;
};

export function DocumentList({
  documents,
  emptyMessage,
  emptyDescription,
  rowActions,
  onChanged,
  bulkActions,
  storageKey,
  defaultViewMode,
  onQuickPreview,
}: DocumentListProps) {
  return (
    <DocumentCrudView
      documents={documents}
      emptyMessage={emptyMessage}
      emptyDescription={emptyDescription}
      rowActions={rowActions}
      onChanged={onChanged}
      bulkActions={bulkActions}
      storageKey={storageKey}
      defaultViewMode={defaultViewMode}
      onQuickPreview={onQuickPreview}
    />
  );
}
