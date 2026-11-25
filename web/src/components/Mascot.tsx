// The Flockmas pigeon (Main.dc.html, "Mascot poses"), drawn from the design's
// own paths. The hat and scarf use the theme's red, so they brighten to berry
// in dark mode as the design shows.

const INK = '#2A1E16';
const RED = 'var(--fm-primary)';

const outline = {
  fill: 'none',
  stroke: INK,
  strokeWidth: 1.6,
  strokeLinejoin: 'round',
  strokeLinecap: 'round',
} as const;

/** The standing pigeon in its 64×64 box. `scarf` also colors the scarf tail. */
function Bird({ hat = RED, scarf = RED, wing }: { hat?: string; scarf?: string; wing?: boolean }) {
  return (
    <>
      <path d="M12 40 L4 35 L6 45 Z" fill="#FFFFFF" />
      <ellipse cx="28" cy="41" rx="18" ry="13" fill="#FFFFFF" />
      <path d="M16 39 Q26 31 36 40 Q26 46 16 39 Z" fill="#DCE7F2" />
      {wing && (
        <>
          <path d="M24 36 Q19 20 29 13 Q32 25 35 34 Z" fill="#DCE7F2" />
          <path d="M17 14 l-4 -2 M16 20 l-5 0" />
        </>
      )}
      <circle cx="43" cy="25" r="10" fill="#FFFFFF" />
      <path d="M52 25 L60 27.5 L52 30 Z" fill="#D69A2D" />
      <circle cx="46.5" cy="26" r="1.6" fill={INK} stroke="none" />
      <path d="M35 21 C36 10 30 6 24 8 C31 5 45 6 51 19 Z" fill={hat} />
      <circle cx="23" cy="8.5" r="3.5" fill="#FFFFFF" />
      <path d="M33 22 Q43 15 53 19.5 L53.5 23.5 Q43 19 33.5 26 Z" fill="#FFFFFF" />
      <path d="M35 32 Q43 37 51 31 L51 35 Q43 41 35 36 Z" fill={scarf} />
      <path d="M39 36 L37 45 L41 45 L42 37" fill={scarf} />
      <path d="M24 54 L23 59 M32 54 L33 59" />
    </>
  );
}

/** Just the hat (for the sleeping and flying poses, where the head is redrawn). */
function Hat() {
  return (
    <>
      <path d="M35 21 C36 10 30 6 24 8 C31 5 45 6 51 19 Z" fill={RED} />
      <circle cx="23" cy="8.5" r="3.5" fill="#FFFFFF" />
      <path d="M33 22 Q43 15 53 19.5 L53.5 23.5 Q43 19 33.5 26 Z" fill="#FFFFFF" />
    </>
  );
}

interface ArtProps {
  size?: number;
  /** Alt text. Without it the art is decorative and hidden from screen readers. */
  label?: string;
  className?: string;
}

function a11y(label?: string) {
  return label ? { role: 'img', 'aria-label': label } : { 'aria-hidden': true as const };
}

/** Standing: logo, headers, landing hero. */
export function Pigeon({ size = 38, label, className, hat, scarf, flip, strokeWidth = 1.6 }: ArtProps & {
  /** Colors: the landing hero uses pine and gold scarves; the app icon a pine hat. */
  hat?: string;
  scarf?: string;
  flip?: boolean;
  strokeWidth?: number;
}) {
  return (
    <svg width={size} height={size} viewBox="0 0 64 64" {...outline} strokeWidth={strokeWidth} {...a11y(label)}
      className={className} style={flip ? { transform: 'scaleX(-1)' } : undefined}>
      <Bird hat={hat} scarf={scarf ?? hat} />
    </svg>
  );
}

/** Napping on a gift: link expired, quiet times, before the unlock. */
export function PigeonNapping({ size = 150, label, className }: ArtProps) {
  return (
    <svg width={size} height={(size * 80) / 88} viewBox="0 0 88 80" {...outline} {...a11y(label)} className={className}>
      <rect x="14" y="50" width="56" height="26" rx="3" fill="#A3202A" />
      <rect x="38" y="50" width="8" height="26" fill="#D69A2D" />
      <rect x="10" y="43" width="64" height="9" rx="2" fill="#C23A44" />
      <rect x="38" y="43" width="8" height="9" fill="#D69A2D" />
      <path d="M23 34 L14 30 L16 39 Z" fill="#FFFFFF" />
      <ellipse cx="40" cy="35" rx="18" ry="9" fill="#FFFFFF" />
      <path d="M28 33 Q38 27 48 34 Q38 39 28 33 Z" fill="#DCE7F2" />
      <circle cx="55" cy="29" r="8.5" fill="#FFFFFF" />
      <path d="M62.5 29 L68 31 L62.5 33 Z" fill="#D69A2D" />
      <path d="M54 29 Q56.5 31 59 29" />
      <g transform="translate(55 29) scale(0.85) translate(-43 -25)"><Hat /></g>
      <path d="M47 34 Q55 38 62 33 L62 36 Q55 41 47 37 Z" fill={RED} />
      <text x="72" y="18" fontFamily="Caveat, cursive" fontSize="12" fontWeight="700" fill="#6B5A4A" stroke="none">z</text>
      <text x="80" y="10" fontFamily="Caveat, cursive" fontSize="9" fontWeight="700" fill="#6B5A4A" stroke="none">z</text>
    </svg>
  );
}

/** Mailbox wave: before the draw, "we'll email you", invites. */
export function PigeonMailbox({ size = 150, label, className }: ArtProps) {
  return (
    <svg width={size} height={(size * 80) / 88} viewBox="0 0 88 80" {...outline} {...a11y(label)} className={className}>
      <rect x="42" y="68" width="8" height="12" fill="#6B5A4A" />
      <path d="M28 68 V52 Q28 40 46 40 Q64 40 64 52 V68 Z" fill="#2F5D3A" />
      <path d="M36 57 H56" stroke="#FFFDF8" />
      <rect x="64" y="46" width="2" height="14" fill={INK} />
      <rect x="66" y="46" width="9" height="5" fill="#A3202A" />
      <g transform="translate(30 4.6) scale(0.6)"><Bird wing /></g>
    </svg>
  );
}

/** Gift tag delivery: empty lists, the reveal, "no events yet". */
export function PigeonGiftTag({ size = 96, label, className, to = 'To: you' }: ArtProps & { to?: string }) {
  return (
    <svg width={size} height={(size * 72) / 88} viewBox="0 0 88 72" {...outline} {...a11y(label)} className={className}>
      <g transform="translate(2 8)"><Bird /></g>
      <path d="M62 35 Q66 41 69 45" />
      <path d="M64 45 L80 45 L85 51.5 L80 58 L64 58 Z" fill="#FFFDF8" />
      <circle cx="80" cy="51.5" r="1.3" />
      <text x="66" y="54" fontFamily="Caveat, cursive" fontSize="7" fontWeight="700" fill="#A3202A" stroke="none">{to}</text>
    </svg>
  );
}

/** Flying with a note: messages, "nothing here yet". */
export function PigeonFlying({ size = 150, label, className }: ArtProps) {
  return (
    <svg width={size} height={size} viewBox="0 0 64 64" {...outline} {...a11y(label)} className={className}>
      <path d="M14 35 L5 31 L7 40 Z" fill="#FFFFFF" />
      <ellipse cx="30" cy="36" rx="17" ry="9" fill="#FFFFFF" />
      <path d="M22 32 Q19 12 36 7 Q34 22 34 33 Z" fill="#DCE7F2" />
      <circle cx="46" cy="29" r="9" fill="#FFFFFF" />
      <path d="M54 28 L61 30 L54 32 Z" fill="#D69A2D" />
      <circle cx="49" cy="28" r="1.5" fill={INK} stroke="none" />
      <g transform="translate(46 29) scale(0.9) translate(-43 -25)"><Hat /></g>
      <path d="M38 35 Q45 39 52 34 L52 37 Q45 42 38 38 Z" fill={RED} />
      <path d="M28 44 L27 47 M34 44 L35 47" />
      <rect x="21" y="47" width="20" height="13" rx="1" fill="#FFFDF8" />
      <path d="M21 47 L31 54 L41 47" />
      <path d="M4 20 h6 M2 26 h5" />
    </svg>
  );
}

/** The wrapped Secret Santee on the guest home. `open` lifts the lid off. */
export function GiftBox({ open = false, className }: { open?: boolean; className?: string }) {
  return (
    <svg width="170" height="160" viewBox="0 0 160 150" aria-hidden="true" className={className ?? 'animate-wiggle origin-[50%_90%]'}>
      <ellipse cx="80" cy="142" rx="56" ry="6" fill="rgba(0,0,0,.3)" />
      <rect x="22" y="62" width="116" height="78" rx="8" fill="#A3202A" />
      <rect x="72" y="62" width="16" height="78" fill="#D69A2D" />
      <rect x="22" y="62" width="116" height="8" fill="rgba(0,0,0,.18)" />
      <g className={open ? 'fm-lid open' : 'fm-lid'}>
        <rect x="14" y="44" width="132" height="24" rx="6" fill="#D23A44" />
        <rect x="72" y="44" width="16" height="24" fill="#D69A2D" />
        <path d="M80 44 C60 18 44 34 66 44 Z" fill="#D69A2D" stroke="#A87418" strokeWidth="2" strokeLinejoin="round" />
        <path d="M80 44 C100 18 116 34 94 44 Z" fill="#D69A2D" stroke="#A87418" strokeWidth="2" strokeLinejoin="round" />
      </g>
    </svg>
  );
}
