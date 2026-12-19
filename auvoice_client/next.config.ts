import type { NextConfig } from 'next';

const nextConfig: NextConfig = {
  env: {
    NEXT_PUBLIC_SARVAM_API_KEY:
      process.env.NEXT_PUBLIC_SARVAM_API_KEY || process.env.SARVAM_API_KEY || '',
    NEXT_PUBLIC_SARVAM_ORG_ID:
      process.env.NEXT_PUBLIC_SARVAM_ORG_ID || process.env.SARVAM_ORG_ID || '',
    NEXT_PUBLIC_SARVAM_WORKSPACE_ID:
      process.env.NEXT_PUBLIC_SARVAM_WORKSPACE_ID || process.env.SARVAM_WORKSPACE_ID || '',
    NEXT_PUBLIC_SARVAM_APP_ID:
      process.env.NEXT_PUBLIC_SARVAM_APP_ID || process.env.SARVAM_APP_ID || '',
  },
};

export default nextConfig;
