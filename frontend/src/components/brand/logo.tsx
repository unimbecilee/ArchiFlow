
/**
 * Marque ArchiFlow : une feuille au coin plié (le document) dont l'ouverture dessine
 * un « A ». Dessin propre à l'application, identique en thème clair et sombre.
 */
export function LogoMark({
  size = 36,
  className,
}: {
  size?: number;
  className?: string;
}) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 64 64"
      role="img"
      aria-label="ArchiFlow"
      className={className}
    >
      <title>ArchiFlow</title>
      <rect width="64" height="64" rx="14" fill="#0f3d33" />
      <rect x="0.75" y="0.75" width="62.5" height="62.5" rx="13.25" fill="none" stroke="#ffffff" strokeOpacity="0.22" strokeWidth="1.5" />
      <path
        fillRule="evenodd"
        fill="#eaf4f0"
        d="M16 10H39L50 21V54H16ZM32.5 20.5 23.5 45H28.8L30.4 40.6H36.6L38.2 45H43.5L34.5 20.5ZM33.5 28.6 35.3 35.8H31.7Z"
      />
      <path d="M39 10V21H50Z" fill="#34d3a4" />
    </svg>
  );
}

export function Logo({
  size = 36,
  subtitle,
  tone = "default",
  className,
}: {
  size?: number;
  subtitle?: string;
  tone?: "default" | "inverse" | "sidebar";
  className?: string;
}) {
  return (
    <div className={`flex items-center gap-2.5 ${className ?? ""}`}>
      <LogoMark size={size} />
      <div className="leading-tight">
        <p
          className={`text-[15px] font-semibold tracking-[-0.01em] ${
            tone === "inverse" ? "text-white" : tone === "sidebar" ? "text-sidebar-foreground" : "text-foreground"
          }`}
        >
          Archi<span className="font-normal opacity-70">Flow</span>
        </p>
        {subtitle && (
          <p
            className={`text-[11px] ${
              tone === "inverse" ? "text-white/55" : tone === "sidebar" ? "text-sidebar-muted" : "text-muted-foreground"
            }`}
          >
            {subtitle}
          </p>
        )}
      </div>
    </div>
  );
}
