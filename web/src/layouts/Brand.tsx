import { Link } from 'react-router';
import { Pigeon } from '../components/Mascot';

/** The pigeon and "Flockmas" wordmark. A link home unless `to` is null. */
export function Brand({ to = '/', small }: { to?: string | null; small?: boolean }) {
  const inner = (
    <>
      <Pigeon size={small ? 34 : 38} />
      <span className={small ? 'font-head text-[20px] font-semibold' : 'font-head text-[22px] font-semibold'}>Flockmas</span>
    </>
  );
  return to === null ? (
    <div className="flex items-center gap-2">{inner}</div>
  ) : (
    <Link to={to} aria-label="Flockmas home" className="flex items-center gap-2 text-ink no-underline">{inner}</Link>
  );
}
