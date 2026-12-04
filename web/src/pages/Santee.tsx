import { api, ApiError } from '../api/client';
import type { WishItem } from '../api/types';
import { WishCard } from '../components/WishCard';
import { useGuest } from '../auth/guest';
import { Button, ButtonLink } from '../components/Button';
import { Loading, Notice } from '../components/Feedback';
import { Doodle, Icon } from '../components/Icon';
import { PigeonFlying, PigeonMailbox } from '../components/Mascot';
import { errorText } from '../components/Toast';
import { GuestLayout } from '../layouts/GuestLayout';
import { eventDay, firstName } from '../lib/format';
import { UnwrapFirst } from '../components/UnwrapFirst';
import { isUnwrapped } from '../lib/unwrap';
import { useAsync } from '../lib/useAsync';

export default function Santee() {
  const { data } = useGuest();
  const { event, me } = data;
  const drawn = event.status === 'assigned';
  const santee = useAsync(
    () => (drawn
      ? api<{ santee: { name: string }; wishlist: WishItem[] }>('guest', 'GET', '/v1/me/santee').then((r) => ({ ...r.santee, wishlist: r.wishlist }))
      : Promise.resolve(null)),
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
    body = (
      <UnwrapFirst>Their name is still wrapped up on your home page. Open it somewhere nobody's peeking.</UnwrapFirst>
    );
  } else {
    const { name, wishlist } = santee.data;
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
        {wishlist.length > 0 ? (
          <section aria-labelledby="santee-list-h" className="flex flex-col gap-3">
            <h2 id="santee-list-h" className="m-0 font-head text-[20px] font-semibold">
              {first}'s wishlist{' '}
              <span className="font-body text-[15px] font-bold text-muted">
                · {wishlist.length === 1 ? '1 idea' : `${wishlist.length} ideas, favorite first`}
              </span>
            </h2>
            <ol className="m-0 flex list-none flex-col gap-3 p-0">
              {wishlist.map((w, i) => <WishCard key={w.itemId} item={w} index={i} budget={event.budget} />)}
            </ol>
          </section>
        ) : (
          <div className="flex flex-col items-center gap-3 rounded-card border-2 border-card-border bg-surface px-[18px] py-6 text-center">
            <PigeonFlying size={120} label="The pigeon flying with an envelope" />
            <strong className="font-head text-[20px] font-semibold">{first} hasn't added anything yet</strong>
            <span className="text-[15px] leading-normal text-muted">Send an anonymous message to ask what they'd like. It arrives signed “Your Secret Santa”.</span>
          </div>
        )}
        <ButtonLink to="/me/messages" icon="chat" className="min-h-[54px] text-[17px]">Ask {first} a question</ButtonLink>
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
