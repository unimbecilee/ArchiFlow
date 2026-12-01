import type { Metadata } from "next";
import { connection } from "next/server";
import { headers } from "next/headers";
import { GeistMono } from "geist/font/mono";
import { GeistSans } from "geist/font/sans";
import { AppProviders } from "./providers";
import { OfflineBanner } from "@/components/layout/offline-banner";
// La CSP bloque la feuille injectee par sonner : on la sert avec l'application.
import "sonner/dist/styles.css";
import "./globals.css";

export const metadata: Metadata = {
  title: "ArchiFlow - Gestion Electronique de Documents",
  description:
    "Systeme de gestion electronique de documents moderne et performant",
};

export default async function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  // Nonce CSP = rendu dynamique obligatoire (sinon scripts Next sans nonce → page cassée).
  await connection();
  const nonce = (await headers()).get("x-nonce") ?? undefined;

  return (
    <html
      lang="fr"
      className={`${GeistSans.variable} ${GeistMono.variable}`}
      suppressHydrationWarning
    >
      <body className="min-h-[100dvh] bg-background font-sans antialiased">
        <OfflineBanner />
        <AppProviders nonce={nonce}>{children}</AppProviders>
      </body>
    </html>
  );
}
