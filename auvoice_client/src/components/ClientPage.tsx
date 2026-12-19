'use client';

import dynamic from 'next/dynamic';

const PipecatVoicePage = dynamic(
  () => import('@/components/PipecatVoicePage'),
  { ssr: false }
);

export default function ClientPage() {
  return <PipecatVoicePage />;
}
