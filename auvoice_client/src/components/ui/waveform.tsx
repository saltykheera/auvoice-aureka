import { cn } from '../../lib/utils';

interface AudioWaveformProps {
  active: boolean;
  speaking: boolean;
  level: number;
  className?: string;
}

const BARS = [
  0.25, 0.45, 0.3, 0.6, 0.35, 0.75, 0.4, 0.9, 0.5, 0.7,
  0.35, 0.85, 0.45, 1.0, 0.55, 0.8, 0.4, 0.65, 0.3, 0.5, 0.25,
];

export function AudioWaveform({ active, speaking, level, className }: AudioWaveformProps) {
  const normalized = Math.max(0.2, Math.min(1, level / 100));

  return (
    <div
      className={cn('flex h-6 flex-1 items-center justify-center gap-[3px]', className)}
      aria-hidden="true"
    >
      {BARS.map((weight, idx) => {
        const heightPct = active
          ? speaking
            ? Math.round(22 + weight * normalized * 78)
            : Math.round(20 + weight * 28)
          : 20;

        return (
          <span
            key={idx}
            className={cn(
              'w-[2px] rounded-full transition-all duration-150',
              active
                ? speaking
                  ? 'bg-zinc-800'
                  : 'bg-zinc-400'
                : 'bg-zinc-300'
            )}
            style={{ height: `${heightPct}%` }}
          />
        );
      })}
    </div>
  );
}
