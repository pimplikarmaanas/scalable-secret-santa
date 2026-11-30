import { Link } from 'react-router';
import { tokens } from '../api/client';
import { ButtonLink } from '../components/Button';
import { Doodle } from '../components/Icon';
import { PigeonNapping } from '../components/Mascot';
import { ThemeToggle } from '../components/ThemeToggle';
import { Brand } from '../layouts/Brand';

/** A mistyped or old address. Offers the way back that fits who's visiting. */
export default function NotFound() {
  const host = !!tokens.host();
  const guest = !!tokens.guest();
  return (
    <div className="paper flex min-h-screen flex-col">
      <header className="border-b border-line bg-surface">
        <div className="mx-auto flex max-w-[1120px] items-center justify-between gap-3 px-4 py-3 sm:px-6">
          <Brand />
          <ThemeToggle />
        </div>
      </header>
      <main className="relative mx-auto flex w-full max-w-[560px] flex-1 flex-col items-center justify-center gap-4 px-6 py-12 text-center">
        <Doodle name="snowflake" size={24} rotate={10} at={{ left: '6%', top: '14%' }} />
        <Doodle name="star" size={22} rotate={-14} at={{ right: '8%', top: '20%' }} />
        <PigeonNapping size={170} label="The pigeon napping on a gift" />
        <span className="font-hand text-[28px] leading-none font-bold text-primary-text">this page flew off</span>
        <h1 className="m-0 font-head text-[clamp(30px,5vw,40px)] leading-[1.1] font-semibold">We couldn't find that page</h1>
        <p className="m-0 text-[16px] leading-normal text-muted">The address may be mistyped, or the page has moved. Personal links come from your Flockmas emails.</p>
        <div className="flex flex-wrap justify-center gap-3">
          {guest && <ButtonLink to="/me">Back to your event</ButtonLink>}
          {host && <ButtonLink to="/events" variant={guest ? 'secondary' : 'primary'}>My events</ButtonLink>}
          {!host && !guest && <ButtonLink to="/">Go to Flockmas</ButtonLink>}
        </div>
        {(host || guest) && <Link to="/" className="text-[15px] font-extrabold text-muted">Flockmas home</Link>}
      </main>
    </div>
  );
}
