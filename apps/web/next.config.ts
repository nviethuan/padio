import type { NextConfig } from 'next';

const nextConfig: NextConfig = {
  output: 'export',
  images: { unoptimized: true },
  reactStrictMode: true,
  // Không tự sinh file hướng dẫn cho AI trong apps/web; rules nằm ở gốc repo.
  agentRules: false,
  experimental: { agentUpgrade: false },
};

export default nextConfig;
