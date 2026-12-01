/** @type {import('next').NextConfig} */
// Rewrites are baked at `next build` (standalone). Docker: INTERNAL_API_URL=http://backend:5000
const apiProxyTarget = (
  process.env.INTERNAL_API_URL ||
  process.env.NEXT_PUBLIC_API_URL ||
  'http://localhost:5010'
).replace(/\/$/, '');

const nextConfig = {
  async rewrites() {
    return [
      {
        source: '/api/:path*',
        destination: `${apiProxyTarget}/api/:path*`,
      },
    ];
  },
  output: 'standalone',
  experimental: {
    // Le proxy tronque les corps au-delà de cette limite (10 Mo par défaut) :
    // couvrir le POST classique de 20 Mo. Les fichiers plus gros vont au stockage.
    middlewareClientMaxBodySize: '25mb',
    // Les envois de nouvelles versions passent par le proxy : ne pas couper après 30 s.
    proxyTimeout: 60 * 60 * 1000,
  },
};

module.exports = nextConfig;
