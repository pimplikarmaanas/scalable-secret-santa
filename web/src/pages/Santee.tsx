import { api, ApiError } from '../api/client';
import { useGuest } from '../auth/guest';
import { Button, ButtonLink } from '../components/Button';
import { Loading, Notice } from '../components/Feedback';
import { Doodle, Icon } from '../components/Icon';
import { GiftBox, PigeonFlying, PigeonMailbox } from '../components/Mascot';
import { errorText } from '../components/Toast';
import { GuestLayout } from '../layouts/GuestLayout';
import { eventDay, firstName } from '../lib/format';
import { isUnwrapped } from '../lib/unwrap';
import { useAsync } from '../lib/useAsync';

// Santee.dc.html, without the wishlist for now (it's later work): who you're
// buying for, the budget and date, and a way to ask them a question.
export default function Santee() {
  const { data } = useGuest();
  const { event, me } = data;
  const drawn = event.status === 'assigned';
  const santee = useAsync(
    () => (drawn ? api<{ santee: { name: string } }>('guest', 'GET', '/v1/me/santee').then((r) => r.santee) : Promise.resolve(null)),
    [drawn],
  );

  let body;
  if (!drawn || (santee.error instanceof ApiError && santee.error.code === 'NOT_ASSIGNED')) {
    body = (
      <div className="flex flex-col items-center gap-3 rounded-card border-2 border-card-border bg-surface px-[18px] py-6 text-center">
        <PigeonMailbox size={130} label="The pigeon waving from a mailbox" />
        <h1 className="m-0 font-head text-[22px] font-semibold">Names haven't been drawn yet</h1>
        <p className="m-0 text-[15px] leading-normal text-muted">Your Secret Santee shows up here once your host draws names. We'll email you when it's time.</p>
      </div>
    );
  } else if (santee.error !== undefined) {
    body = (
      <div className="flex flex-col items-start gap-3">
        <Notice tone="red">{errorText(santee.error).title} {errorText(santee.error).detail}</Notice>
        <Button variant="secondary" size="sm" icon="refresh" onClick={() => void santee.reload()}>Try again</Button>
      </div>
    );
  } else if (!santee.data) {
    body = <Loading label="Finding your Secret Santee…" />;
  } else if (!isUnwrapped(event.eventId, me.participantId, santee.data.name)) {
    // Keep the name for the unwrap on the home page.
    body = (
      <div className="flex flex-col items-center gap-3 rounded-[28px] border-2 border-night-border bg-night px-5 py-6 text-center text-[#F1F4FA]">
        <GiftBox className="h-[120px] w-auto" />
        <h1 className="m-0 font-head text-[24px] font-semibold">Unwrap your Secret Santee first</h1>
        <p className="m-0 max-w-[30ch] text-[15px] leading-[1.45] text-[#C9D1E3]">Their name is still wrapped up on your home page. Open it somewhere nobody's peeking.</p>
        <ButtonLink to="/me" icon="gift" className="min-h-14 w-full text-[18px]">Go unwrap it</ButtonLink>
      </div>
    );
  } else {
    const name = santee.data.name;
    const first = firstName(name);
    const day = eventDay(event);
    body = (
      <>
        <div className="flex flex-col gap-0.5">
          <span className="font-hand text-[26px] leading-none font-bold text-primary-text">You're buying for</span>
          <h1 className="m-0 font-head text-[30px] leading-[1.1] font-semibold">{name}</h1>
        </div>
        <Notice tone="plain" icon="lock" className="px-3.5 text-[14px]">
          <strong>Read-only.</strong> {first} can't tell who's looking. Nobody finds out you're {first}'s Secret Santa until the party reveal.
        </Notice>
        {(event.budget || day) && (
          <div className="flex flex-wrap gap-2">
            {event.budget && (
              <span className="inline-flex items-center gap-1.5 rounded-full bg-gold-soft px-3 py-[7px] text-[14px] font-extrabold text-gold-text">
                <Icon name="tag" size={16} />Up to {event.budget}
              </span>
            )}
            {day && (
              <span className="inline-flex items-center gap-1.5 rounded-full bg-surface2 px-3 py-[7px] text-[14px] font-extrabold">
                <Icon name="calendar" size={16} />Swap on {day}
              </span>
            )}
          </div>
        )}
        <div className="flex flex-col items-center gap-3 rounded-card border-2 border-card-border bg-surface px-[18px] py-6 text-center">
          <PigeonFlying size={120} label="The pigeon flying with an envelope" />
          <strong className="font-head text-[20px] font-semibold">Not sure what {first} would like?</strong>
          <span className="text-[15px] leading-normal text-muted">Send an anonymous note to ask. It arrives signed “Your Secret Santa”.</span>
        </div>
        <ButtonLink to="/me/notes" icon="chat" className="min-h-[54px] text-[17px]">Ask {first} a question</ButtonLink>
      </>
    );
  }

  return (
    <GuestLayout name={me.name}>
      <Doodle name="star" size={22} rotate={-10} at={{ right: 46, top: 16 }} />
      {body}
    </GuestLayout>
  );
}
