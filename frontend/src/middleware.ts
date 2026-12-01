import { NextResponse } from "next/server";
import type { NextRequest } from "next/server";

const CSP_HEADER = "Content-Security-Policy";

function generateNonce(): string {
  // Edge-safe base64 (évite Buffer hors Node).
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  let binary = "";
  for (const b of bytes) binary += String.fromCharCode(b);
  return btoa(binary);
}

/** Origine publique du stockage objet : le navigateur y envoie les parts d'upload. */
function storageOrigins(): string {
  const raw = (process.env.MINIO_PUBLIC_ENDPOINT || "localhost:9000").trim();
  const secure = process.env.MINIO_PUBLIC_USE_SSL === "true";
  const url = /^https?:\/\//.test(raw)
    ? raw
    : `${secure ? "https" : "http"}://${raw}`;
  try {
    const { protocol, host } = new URL(url);
    const origins = [`${protocol}//${host}`];
    if (host.startsWith("localhost:")) {
      origins.push(`${protocol}//${host.replace("localhost", "127.0.0.1")}`);
    }
    return origins.join(" ");
  } catch {
    return "";
  }
}

function buildCsp(nonce: string, isDev: boolean): string {
  // Office self-hébergé (profil Docker office) + SaaS OnlyOffice/Collabora.
  const officeFrameSrc = [
    "'self'",
    "http://localhost:9980",
    "http://localhost:9981",
    "http://127.0.0.1:9980",
    "http://127.0.0.1:9981",
    "https://*.onlyoffice.com",
    "https://*.collabora.com",
  ].join(" ");

  const officeConnect = [
    "http://localhost:9980",
    "http://localhost:9981",
    "http://127.0.0.1:9980",
    "http://127.0.0.1:9981",
  ].join(" ");

  // Scripts : nonce + strict-dynamic (pas de unsafe-inline).
  // En dev, unsafe-eval reste nécessaire pour le Fast Refresh / HMR webpack.
  const scriptSrc = isDev
    ? `script-src 'self' 'nonce-${nonce}' 'strict-dynamic' 'unsafe-eval'`
    : `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'`;

  // Styles : balises <style> via nonce ; attributs style={...} React via style-src-attr.
  const styleSrc = `style-src 'self' 'nonce-${nonce}'`;
  const styleSrcAttr = "style-src-attr 'unsafe-inline'";

  return [
    "default-src 'self'",
    scriptSrc,
    styleSrc,
    styleSrcAttr,
    "img-src 'self' data: blob: https:",
    "font-src 'self' data:",
    `connect-src 'self' ws: wss: https: ${officeConnect} ${storageOrigins()}`,
    `frame-src ${officeFrameSrc} blob:`,
    "media-src 'self' blob:",
    "worker-src 'self' blob:",
    "frame-ancestors 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    "object-src 'none'",
  ].join("; ");
}

export function middleware(request: NextRequest) {
  const nonce = generateNonce();
  const isDev = process.env.NODE_ENV !== "production";
  const csp = buildCsp(nonce, isDev);

  // Next extrait le nonce depuis la CSP (et x-nonce) sur la *requête* pendant le SSR.
  const requestHeaders = new Headers(request.headers);
  requestHeaders.set("x-nonce", nonce);
  requestHeaders.set(CSP_HEADER, csp);

  const response = NextResponse.next({
    request: { headers: requestHeaders },
  });

  response.headers.set(CSP_HEADER, csp);
  response.headers.set("X-Content-Type-Options", "nosniff");
  response.headers.set("X-Frame-Options", "DENY");
  response.headers.set("Referrer-Policy", "strict-origin-when-cross-origin");
  response.headers.set(
    "Permissions-Policy",
    "camera=(), microphone=(), geolocation=()",
  );

  return response;
}

export const config = {
  matcher: [
    {
      source:
        // /api est relayé tel quel : le middleware tronquerait les corps au-delà de 10 Mo.
        "/((?!api/|_next/static|_next/image|favicon.ico|robots.txt|sitemap.xml|.*\\.png$|.*\\.jpg$|.*\\.svg$|.*\\.ico$).*)",
      missing: [
        { type: "header", key: "next-router-prefetch" },
        { type: "header", key: "purpose", value: "prefetch" },
      ],
    },
  ],
};
