import { useMemo } from 'react';

// Light snow falling and stars twinkling, for the night-sky screens (the
// party reveal). Pure CSS; still for anyone who prefers reduced motion.
// Positions come from a fixed seed, so they don't jump on re-render.

function seeded(seed: number) {
  let s = seed;
  return () => {
    s = (s * 16807) % 2147483647;
    return (s - 1) / 2147483646;
  };
}

export function NightSky({ flakes = 46, stars = 22, sparkles = 14 }: { flakes?: number; stars?: number; sparkles?: number }) {
  const { snow, twinkles, bright } = useMemo(() => {
    const r = seeded(20261218);
    return {
      snow: Array.from({ length: flakes }, () => ({
        left: r() * 100,
        size: 2 + r() * 4,
        duration: 9 + r() * 12,
        delay: -r() * 20, // start mid-fall, so the sky isn't empty at first
        drift: (r() - 0.5) * 60,
        opacity: 0.35 + r() * 0.5,
        still: 5 + r() * 90, // where it rests with reduced motion
      })),
      twinkles: Array.from({ length: stars }, () => ({
        left: r() * 100,
        top: r() * 85,
        size: 2 + r() * 3,
        duration: 2.5 + r() * 3.5,
        delay: -r() * 6,
      })),
      // Four-pointed stars, gathered across the top of the sky.
      bright: Array.from({ length: sparkles }, (_, i) => ({
        left: (i + 0.15 + r() * 0.7) * (100 / sparkles),
        top: 2 + r() * 34,
        size: 10 + r() * 12,
        duration: 2.2 + r() * 2.6,
        delay: -r() * 5,
      })),
    };
  }, [flakes, stars, sparkles]);

  return (
    <div aria-hidden="true" className="pointer-events-none absolute inset-0 overflow-hidden">
      {bright.map((b, i) => (
        <svg key={`b${i}`} className="fm-sparkle absolute" viewBox="0 0 24 24" width={b.size} height={b.size}
          style={{ left: `${b.left}%`, top: `${b.top}%`, animationDuration: `${b.duration}s`, animationDelay: `${b.delay}s` }}>
          <path d="M12 1.5 L13.7 10.3 L22.5 12 L13.7 13.7 L12 22.5 L10.3 13.7 L1.5 12 L10.3 10.3 Z" fill="#F8E8C6" />
        </svg>
      ))}
      {twinkles.map((t, i) => (
        <span key={`t${i}`} className="fm-twinkle absolute rounded-full bg-white"
          style={{ left: `${t.left}%`, top: `${t.top}%`, width: t.size, height: t.size, animationDuration: `${t.duration}s`, animationDelay: `${t.delay}s` }} />
      ))}
      {snow.map((f, i) => (
        <span key={`s${i}`} className="fm-snow absolute -top-3 rounded-full bg-white"
          style={{
            left: `${f.left}%`, width: f.size, height: f.size, opacity: f.opacity,
            animationDuration: `${f.duration}s`, animationDelay: `${f.delay}s`,
            ['--fm-drift' as string]: `${f.drift}px`,
            ['--fm-still' as string]: f.still,
          }} />
      ))}
    </div>
  );
}
