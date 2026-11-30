import type { ReactNode } from 'react';
import { Link } from 'react-router';
import { useHost } from '../auth/host';
import { buttonClass, ButtonLink } from '../components/Button';
import { Doodle, Icon, type IconName } from '../components/Icon';
import { Pigeon, PigeonGiftTag, PigeonNapping } from '../components/Mascot';
import { cn } from '../lib/cn';
import { ThemeToggle } from '../components/ThemeToggle';

// Landing.dc.html. "Create an event" goes to /events/new, which sends a
// signed-out visitor through sign-in and back.

const PINE = '#2F5D3A';
const GOLD = '#D69A2D';

export default function Landing() {
  const { state } = useHost();
  const signedIn = state.status === 'in';

  return (
    <div className="paper min-h-screen">
      <nav aria-label="Main" className="mx-auto flex max-w-[1120px] flex-wrap items-center justify-between gap-4 px-6 py-5">
        <Link to="/" aria-label="Flockmas home" className="flex items-center gap-2.5 text-ink no-underline">
          <Pigeon size={40} strokeWidth={2} />
          <span className="font-head text-[24px] font-semibold">Flockmas</span>
        </Link>
        <div className="flex flex-wrap items-center gap-2">
          <ThemeToggle />
          <a href="#how" className="inline-flex min-h-11 items-center px-3.5 text-[16px] font-bold text-ink no-underline">How it works</a>
          <Link to={signedIn ? '/events' : '/signin'}
            className="inline-flex min-h-11 items-center rounded-btn2 border-2 border-ink px-[18px] text-[16px] font-extrabold text-ink no-underline">
            {signedIn ? 'My events' : 'Host sign in'}
          </Link>
        </div>
      </nav>

      <main>
        {/* Hero */}
        <section className="relative mx-auto flex max-w-[1120px] flex-wrap items-center gap-14 px-6 pt-10 pb-20">
          <Doodle name="star" size={26} rotate={-12} at={{ left: '46%', top: 6 }} />
          <Doodle name="snowflake" size={22} rotate={10} at={{ left: 24, top: '94%' }} />
          <Doodle name="squiggle" size={34} at={{ left: '30%', top: '95%' }} />

          <div className="flex min-w-0 flex-[1_1_420px] flex-col gap-6">
            <span className="inline-flex items-center gap-2 self-start rounded-full bg-primary-soft px-3.5 py-2 text-[14px] font-extrabold text-primary-text">
              <Icon name="sparkle" size={16} />
              Secret Santa, minus the spreadsheet
            </span>
            <h1 className="m-0 font-head text-[clamp(40px,6vw,64px)] leading-[1.02] font-semibold tracking-[-0.01em]">
              Secret Santa for your whole flock.
            </h1>
            <p className="m-0 max-w-[34ch] text-[20px] leading-normal text-muted">
              Run a gift exchange with friends, family or coworkers. Everyone joins from a personal link, no sign-up needed.
            </p>
            <div className="flex flex-wrap items-center gap-3">
              <ButtonLink to="/events/new" className="min-h-14 px-[30px] text-[19px]">Create an event</ButtonLink>
              <a href="#how" className={buttonClass('secondary', 'md', 'min-h-14 px-6')}>See how it works</a>
            </div>
            <p className="m-0 flex items-center gap-2 text-[15px] text-muted">
              <Icon name="lock" size={18} />
              Only the host makes an account. Nobody sees who drew whom until the party.
            </p>
          </div>

          <HeroScene />
        </section>

        {/* How it works */}
        <section id="how" aria-labelledby="how-h" className="relative mx-auto flex max-w-[1120px] scroll-mt-6 flex-col gap-8 px-6 pt-6 pb-20">
          <Doodle name="holly" size={36} rotate={8} at={{ left: 'calc(100% - 64px)', top: 20 }} />
          <Doodle name="snowflake" size={20} rotate={-8} at={{ left: 'calc(100% - 110px)', top: 64 }} />
          <div className="flex flex-col gap-2">
            <h2 id="how-h" className="m-0 font-head text-[40px] font-semibold">How it works</h2>
            <p className="m-0 text-[18px] text-muted">Three steps, about as long as it takes to wrap one present.</p>
          </div>
          <div className="flex flex-wrap gap-6">
            <Step n={1} icon="calendar" title="Create your event">
              Pick a name, date, place and gift budget, then add everyone by name and email.
            </Step>
            <Step n={2} icon="link" title="Share personal links">
              Each person gets their own link by email. They tap it and they're in, no sign-up needed.
            </Step>
            <Step n={3} icon="gift" title="Draw names, reveal at the party">
              One tap draws names and everyone unwraps their Secret Santee on their phone. At the party, you reveal who had whom, one pair at a time.
            </Step>
          </div>
        </section>

        {/* Who sees what */}
        <section aria-labelledby="who-h" className="relative mx-auto max-w-[1120px] px-6 pb-20">
          <Doodle name="star" size={24} rotate={-6} at={{ left: 4, top: -14 }} />
          <Doodle name="gift" size={30} rotate={-10} at={{ left: '42%', bottom: 28 }} />
          <Doodle name="snowflake" size={20} rotate={14} at={{ right: 2, bottom: 40 }} />
          <div className="flex flex-col gap-6 rounded-[28px] border-2 border-dashed border-muted bg-surface2 p-8">
            <div className="flex flex-wrap items-center justify-between gap-5">
              <div className="flex max-w-[560px] flex-col gap-1.5">
                <span className="font-hand text-[28px] leading-none font-bold text-primary-text">no peeking</span>
                <h2 id="who-h" className="m-0 font-head text-[36px] font-semibold">Who sees what</h2>
                <p className="m-0 text-[17px] leading-normal text-muted">Every screen in Flockmas says who can see it. Here's the short version.</p>
              </div>
              <PigeonNapping label="The pigeon napping on a gift, keeping the secret" />
            </div>
            <div className="flex flex-wrap gap-5">
              <Who icon="people" tint="bg-gold-soft text-gold-text" title="Your host"
                can="Who opened their link and which santees have a video waiting. They can resend anyone's invite."
                cant="Who drew whom, until they reveal the pairs at the party." />
              <Who icon="gift" tint="bg-primary-soft text-primary-text" title="Your Secret Santa"
                can="Your name, your wishlist, and the messages you send back."
                cant="Anything you haven't shared, and who else is in on it." />
              <Who icon="eye" tint="bg-pine-soft text-pine" title="You"
                can="Your santee, their wishlist and your Secret Santa's messages. Videos open at the party, once the host unlocks them."
                cant="Who your Secret Santa is, until the party reveal. Their messages are signed “Your Secret Santa”." />
            </div>
          </div>
        </section>

        {/* Call to action */}
        <section className="relative mx-auto max-w-[1120px] px-6 pb-16">
          <Doodle name="holly" size={34} rotate={8} at={{ left: 0, bottom: 12 }} />
          <Doodle name="squiggle" size={36} at={{ right: '30%', bottom: 18 }} />
          <div className="flex flex-wrap items-center justify-between gap-6 rounded-[28px] bg-primary px-9 py-10 text-white">
            <div className="flex flex-wrap items-center gap-[18px]">
              <PigeonGiftTag size={120} label="The pigeon holding a gift tag in its beak" />
              <h2 className="m-0 font-head text-[34px] font-semibold">Ready to gather the flock?</h2>
            </div>
            {/* Cream on cranberry in both themes, as designed. */}
            <Link to="/events/new"
              className="inline-flex min-h-14 items-center rounded-btn border-2 border-[#2A1E16] bg-[#FFFDF8] px-[30px] font-head text-[19px] font-semibold text-[#2A1E16] no-underline shadow-[3px_3px_0_#2A1E16]">
              Create an event
            </Link>
          </div>
        </section>
      </main>

      <footer className="relative mx-auto flex max-w-[1120px] flex-wrap justify-between gap-4 px-6 pb-10 text-[15px] text-muted">
        <Doodle name="star" size={18} rotate={10} at={{ left: '35%', top: -6 }} />
        <Doodle name="snowflake" size={20} rotate={-12} at={{ right: '38%', top: -2 }} />
        <span>flockmas.xyz</span>
        <span>Made for gift exchanges of every size</span>
      </footer>
    </div>
  );
}

/** Three pigeons on a wire under the snow, with a gift tag. */
function HeroScene() {
  const flakes: Array<[string, string, number, number]> = [
    ['8%', '10%', 6, 0.8], ['22%', '24%', 4, 0.6], ['40%', '8%', 5, 0.7], ['61%', '18%', 7, 0.8],
    ['82%', '9%', 4, 0.6], ['90%', '30%', 6, 0.7], ['12%', '40%', 5, 0.5], ['72%', '38%', 4, 0.5],
  ];
  return (
    <div role="img" aria-label="Three white pigeons in red scarves on a wire under falling snow, beside a gift tag addressed from Your Secret Santa"
      className="relative h-[440px] min-w-0 flex-[1_1_380px] overflow-hidden rounded-[32px] border-2 border-night-border bg-night">
      {flakes.map(([left, top, size], i) => (
        <div key={left + top} className="fm-twinkle absolute rounded-full bg-white"
          style={{ left, top, width: size, height: size, animationDuration: `${2.4 + (i % 4) * 0.7}s`, animationDelay: `-${i * 0.6}s` }} />
      ))}
      <div className="absolute inset-x-0 top-[168px] h-0.5 bg-[#3A4767]" />
      <div className="absolute inset-x-0 top-[102px] flex justify-center gap-[22px]">
        <Pigeon size={76} strokeWidth={2} />
        <Pigeon size={76} strokeWidth={2} scarf={PINE} hat="var(--fm-primary)" />
        <Pigeon size={76} strokeWidth={2} scarf={GOLD} hat="var(--fm-primary)" flip />
      </div>
      {/* The tag stays cream in both themes, like a real gift tag. */}
      <div className="absolute bottom-10 left-1/2 -ml-[135px] flex w-[270px] -rotate-4 flex-col gap-1.5 rounded-card border-2 border-[#2A1E16] bg-[#FFFDF8] py-5 pr-[22px] pl-[34px] text-[#2A1E16] shadow-[4px_4px_0_#2A1E16]">
        <div className="absolute top-1/2 left-3 -mt-[5px] size-2.5 rounded-full border-2 border-[#E6D8C3]" />
        <span className="font-hand text-[28px] leading-none font-bold text-[#A3202A]">You're buying for</span>
        <span className="font-head text-[30px] leading-[1.1] font-semibold">Jordan</span>
        <span className="text-[15px] text-[#6B5A4A]">From: <strong className="text-[#A3202A]">Your Secret Santa</strong></span>
      </div>
    </div>
  );
}

function Step({ n, icon, title, children }: { n: number; icon: IconName; title: string; children: ReactNode }) {
  return (
    <article className="flex min-w-0 flex-[1_1_280px] flex-col gap-3.5 rounded-card border-2 border-card-border bg-surface p-7 shadow-card">
      <div className="flex items-center gap-3">
        <span className="flex size-10 items-center justify-center rounded-full bg-primary font-head text-[20px] font-semibold text-white">{n}</span>
        <Icon name={icon} size={28} />
      </div>
      <h3 className="m-0 font-head text-[24px] font-semibold">{title}</h3>
      <p className="m-0 text-[17px] leading-normal text-muted">{children}</p>
    </article>
  );
}

function Who({ icon, tint, title, can, cant }: { icon: IconName; tint: string; title: string; can: string; cant: string }) {
  return (
    <div className="flex min-w-0 flex-[1_1_260px] flex-col gap-3 rounded-card border-2 border-card-border bg-surface p-[22px]">
      <div className="flex items-center gap-3">
        <span className={cn('flex size-12 shrink-0 items-center justify-center rounded-full border-2 border-card-border', tint)}>
          <Icon name={icon} size={24} />
        </span>
        <h3 className="m-0 font-head text-[22px] font-semibold">{title}</h3>
      </div>
      <div className="flex flex-col gap-1">
        <span className="flex items-center gap-1.5 text-[14px] font-extrabold text-pine"><Icon name="eye" size={16} />Can see</span>
        <p className="m-0 text-[16px] leading-normal">{can}</p>
      </div>
      <div className="flex flex-col gap-1 border-t border-dashed border-line pt-2.5">
        <span className="flex items-center gap-1.5 text-[14px] font-extrabold text-primary-text"><Icon name="lock" size={16} />Can't see</span>
        <p className="m-0 text-[16px] leading-normal text-muted">{cant}</p>
      </div>
    </div>
  );
}
