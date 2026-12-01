import { Archive } from "@phosphor-icons/react/dist/ssr";

/** Cadre des pages accessibles sans compte. */
export function PublicCard({
  title,
  subtitle,
  children,
  wide,
}: {
  title: string;
  subtitle?: string;
  children: React.ReactNode;
  wide?: boolean;
}) {
  return (
    <main className="flex min-h-[100dvh] items-center justify-center bg-background px-4 py-10">
      <div className={wide ? "w-full max-w-3xl" : "w-full max-w-md"}>
        <div className="mb-5 flex items-center justify-center gap-2.5">
          <span className="flex h-9 w-9 items-center justify-center rounded-xl bg-primary text-primary-foreground">
            <Archive className="h-5 w-5" weight="bold" />
          </span>
          <p className="text-sm font-semibold text-foreground">ArchiFlow</p>
        </div>
        <div className="rounded-2xl border border-border bg-card p-6 shadow-e2 sm:p-8">
          <h1 className="break-words text-xl font-semibold tracking-tight text-foreground">
            {title}
          </h1>
          {subtitle && (
            <p className="mt-1 text-sm text-muted-foreground">{subtitle}</p>
          )}
          <div className="mt-5">{children}</div>
        </div>
      </div>
    </main>
  );
}

export function FormError({ message }: { message: string | null }) {
  if (!message) return null;
  return (
    <p
      role="alert"
      className="rounded-xl border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive"
    >
      {message}
    </p>
  );
}
