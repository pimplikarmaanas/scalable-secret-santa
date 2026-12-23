import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import { useLocation, useNavigate, useParams } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Event, InviteResult, Participant, SanteeVideo } from '../api/types';
import { useHost } from '../auth/host';
import { Avatar } from '../components/Avatar';
import { Button, ButtonLink, IconButton } from '../components/Button';
import { Card } from '../components/Card';
import { Dialog, DialogItem, DialogList } from '../components/Dialog';
import { Chip, EmptyState, Loading, Notice } from '../components/Feedback';
import { TextField } from '../components/Form';
import { Doodle, Icon, type IconName } from '../components/Icon';
import { PigeonGiftTag, PigeonNapping } from '../components/Mascot';
import { PageHeading } from '../components/Text';
import { errorText, useToast } from '../components/Toast';
import { HostLayout } from '../layouts/HostLayout';
import { HostNav } from '../layouts/HostNav';
import { cn } from '../lib/cn';
import { duration, eventDay, firstName, people, shortDate, whenLabel } from '../lib/format';
import { SENDER } from '../lib/email';
import { useAsync } from '../lib/useAsync';
import type { CreatedState } from './CreateEvent';
import { BackLink } from '../events/DeleteEvent';

const MIN_PEOPLE = 3;

interface EventData { event: Event; participants: Participant[] }
type DialogState = { kind: 'none' } | { kind: 'draw' } | { kind: 'add' } | { kind: 'remove'; person: Participant };
type NoticeState = { tone: 'pine' | 'gold' | 'red'; text: ReactNode; emailed?: boolean } | null;

export interface SavedState { saved: { emailsQueued: number } }

export default function Dashboard() {
  const { eventId = '' } = useParams();
  const location = useLocation();
  const navigate = useNavigate();
  const toast = useToast();
  const { state: hostState } = useHost();
  const hostEmail = hostState.status === 'in' ? hostState.host.email.toLowerCase() : '';

  const data = useAsync(() => api<EventData>('host', 'GET', `/v1/events/${eventId}`), [eventId]);
  const drawn = data.data?.event.status === 'assigned';
  const videos = useAsync(
    () => (drawn ? api<{ videos: SanteeVideo[] }>('host', 'GET', `/v1/events/${eventId}/videos`).then((r) => r.videos) : Promise.resolve([])),
    [eventId, drawn],
  );

  const [dialog, setDialog] = useState<DialogState>({ kind: 'none' });
  const [notice, setNotice] = useState<NoticeState>(() => noticeFromNavigation(location.state));
  const [sending, setSending] = useState<string | null>(null);
  const [justSent, setJustSent] = useState<string | null>(null);

  useEffect(() => {
    if (location.state) navigate(location.pathname, { replace: true, state: null });
  }, [location.state, location.pathname, navigate]);

  if (data.error instanceof ApiError && data.error.code === 'NOT_FOUND') {
    return (
      <HostLayout right={<HostNav />}>
        <EmptyState className="mt-10 bg-surface py-10" art={<PigeonNapping label="The pigeon napping on a gift" />} level={1} title="We couldn't find that event"
          action={<ButtonLink to="/events" className="mt-2">Back to my events</ButtonLink>}>
          It may have been deleted, or it belongs to another host.
        </EmptyState>
      </HostLayout>
    );
  }
  if (!data.data) {
    return (
      <HostLayout right={<HostNav />}>
        {data.error !== undefined ? (
          <div className="flex flex-col items-start gap-3">
            <Notice tone="red">{errorText(data.error).title} {errorText(data.error).detail}</Notice>
            <Button variant="secondary" size="sm" icon="refresh" onClick={() => void data.reload()}>Try again</Button>
          </div>
        ) : <Loading label="Loading your event…" />}
      </HostLayout>
    );
  }

  const { event, participants } = data.data;
  const sorted = [...participants].sort((a, b) => a.name.localeCompare(b.name));
  const total = participants.length;
  const opened = participants.filter((p) => p.joined).length;
  const notInvited = participants.filter((p) => !p.invitedAt);
  const playable = (videos.data ?? []).filter((v) => v.playable).length;
  const reload = async () => { await Promise.all([data.reload(), drawn ? videos.reload() : Promise.resolve()]); };

  const sendDrawEmails = async () => {
    setSending('draw');
    try {
      await api('host', 'POST', `/v1/events/${eventId}/assign`);
      await reload();
      setNotice({ tone: 'pine', text: 'Everyone has been emailed that their Secret Santee is ready.', emailed: true });
    } catch (err) {
      toast.show(err);
    } finally {
      setSending(null);
    }
  };

  const sendUnlockEmails = async () => {
    setSending('unlock');
    try {
      await api('host', 'POST', `/v1/events/${eventId}/unlock`);
      await reload();
      setNotice({ tone: 'pine', text: 'Everyone has been emailed that the videos are unlocked.', emailed: true });
    } catch (err) {
      toast.show(err);
    } finally {
      setSending(null);
    }
  };

  const invite = async (ids: string[], key: string) => {
    setSending(key);
    try {
      const r = await api<InviteResult>('host', 'POST', `/v1/events/${eventId}/invites`, { participantIds: ids });
      await data.reload();
      if (r.failed.length) {
        const missed = participants.filter((p) => r.failed.includes(p.participantId)).map((p) => firstName(p.name));
        setNotice({ tone: 'gold', text: `Invites emailed to ${people(r.invited)}, but not to ${missed.join(', ')}. Try them again.`, emailed: true });
      } else if (ids.length === 1) {
        const p = participants.find((x) => x.participantId === ids[0]);
        const name = firstName(p?.name ?? 'them');
        setNotice({ tone: 'pine', text: p?.invitedAt ? `New link emailed to ${name}. Their old link no longer works.` : `Invite emailed to ${name}.`, emailed: true });
        setJustSent(ids[0]);
        setTimeout(() => setJustSent((cur) => (cur === ids[0] ? null : cur)), 4000);
      } else {
        setNotice({ tone: 'pine', text: `Invites emailed to ${people(ids.length)}.`, emailed: true });
      }
    } catch (err) {
      toast.show(err);
    } finally {
      setSending(null);
    }
  };

  return (
    <HostLayout right={<HostNav />}>
      <Doodle name="star" size={28} rotate={-8} at={{ left: 'calc(100% - 70px)', top: 30 }} />
      <BackLink to="/events">My events</BackLink>

      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="flex flex-col gap-2">
          <PageHeading eyebrow="you're hosting">{event.name}</PageHeading>
          <EventChips event={event} />
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          {drawn && event.assignedAt && (
            <Chip tone="pine" icon="check" className="min-h-12 px-4 text-[15px]">Names drawn {shortDate(event.assignedAt)}</Chip>
          )}
          <ButtonLink to={`/events/${eventId}/edit`} variant="secondary" size="sm" icon="pencil" className="min-h-12 px-5">Edit event</ButtonLink>
        </div>
      </div>

      {notice && (
        <Notice tone={notice.tone} icon={notice.tone === 'pine' ? 'check' : undefined}>
          {notice.text}
          {notice.emailed && <span className="mt-1 block text-[14px] font-normal opacity-85">Can't find it? Ask them to check their spam or junk folder, or search their email for {SENDER}.</span>}
        </Notice>
      )}

      {drawn && event.drawEmailsPending && (
        <div role="alert" className="flex flex-wrap items-center justify-between gap-3.5 rounded-card border-2 border-card-border bg-gold-soft px-5 py-4 text-gold-ink">
          <div className="flex items-center gap-3">
            <Icon name="mail" size={26} />
            <div className="flex flex-col">
              <strong className="font-head text-[20px] font-semibold">The draw emails didn't go out</strong>
              <span className="text-[14px]">Names are drawn, but nobody has been emailed about it yet.</span>
            </div>
          </div>
          <Button size="sm" className="min-h-[50px]" busy={sending === 'draw'} disabled={sending !== null} onClick={() => void sendDrawEmails()}>
            Send them now
          </Button>
        </div>
      )}

      {event.unlockEmailsPending && (
        <div role="alert" className="flex flex-wrap items-center justify-between gap-3.5 rounded-card border-2 border-card-border bg-gold-soft px-5 py-4 text-gold-ink">
          <div className="flex items-center gap-3">
            <Icon name="mail" size={26} />
            <div className="flex flex-col">
              <strong className="font-head text-[20px] font-semibold">The unlock emails didn't go out</strong>
              <span className="text-[14px]">The videos are unlocked, but nobody has been emailed about it yet.</span>
            </div>
          </div>
          <Button size="sm" className="min-h-[50px]" busy={sending === 'unlock'} disabled={sending !== null} onClick={() => void sendUnlockEmails()}>
            Send them now
          </Button>
        </div>
      )}

      <div className="flex flex-wrap gap-3.5 *:flex-[1_1_140px]">
        <Stat value={total} label="in the flock" />
        <Stat value={opened} label="opened their link" />
        <Stat value={total - opened} label="haven't opened yet" />
        {drawn && <Stat value={`${playable} of ${total}`} label="santees have a video" />}
      </div>

      {notInvited.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3.5 rounded-card border-2 border-card-border bg-gold-soft px-5 py-4 text-gold-ink">
          <div className="flex items-center gap-3">
            <Icon name="mail" size={26} />
            <div className="flex flex-col">
              <strong className="font-head text-[20px] font-semibold">
                {notInvited.length === 1 ? `${firstName(notInvited[0].name)} hasn't been sent a link` : `${notInvited.length} people haven't been sent their link`}
              </strong>
              <span className="text-[14px]">They can't join or see their santee until you send it.</span>
            </div>
          </div>
          <Button size="sm" className="min-h-[50px]" busy={sending === 'all'} disabled={sending !== null}
            onClick={() => void invite(notInvited.map((p) => p.participantId), 'all')}>
            {notInvited.length === 1 ? 'Send 1 invite' : `Send ${notInvited.length} invites`}
          </Button>
        </div>
      )}

      <div className="flex flex-wrap items-start gap-6">
        <section aria-labelledby="flock-h" className="flex min-w-0 flex-[2_1_560px] flex-col gap-2 rounded-card border-2 border-card-border bg-surface px-[22px] py-5">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 id="flock-h" className="m-0 font-head text-[24px] font-semibold">The flock · {total}</h2>
            {!drawn && <Button variant="text" icon="plus" onClick={() => setDialog({ kind: 'add' })}>Add person</Button>}
          </div>
          <p className="m-0 text-[14px] text-muted">
            {drawn ? 'Names are drawn, so the flock is set: nobody can be added or removed. ' : ''}Resending an invite emails a fresh link. Their old link stops working.
          </p>
          {total === 0 ? (
            <EmptyState className="mt-2" title="Nobody here yet">Add everyone who's in the exchange. Names are drawn once there are at least 3.</EmptyState>
          ) : (
            <ol aria-label="Participants" className="m-0 flex list-none flex-col p-0">
              {sorted.map((p, i) => (
                <li key={p.participantId} className="flex flex-wrap items-center gap-3 border-b border-dashed border-line py-3">
                  <Avatar name={p.name} index={i} size={42} />
                  <div className="flex min-w-0 flex-[1_1_180px] flex-col">
                    <span className="text-[16px] font-extrabold">
                      {p.name}{p.email.toLowerCase() === hostEmail && <span className="font-bold text-muted"> (you)</span>}
                    </span>
                    <span className="truncate text-[14px] text-muted">{p.email}</span>
                  </div>
                  {p.joined ? <Chip tone="pine" className="min-w-[108px] max-sm:order-2">Opened link</Chip>
                    : p.invitedAt ? <Chip className="min-w-[108px] max-sm:order-2">Invited</Chip>
                      : <Chip tone="dashed" className="min-w-[108px] max-sm:order-2">Not invited</Chip>}
                  <Button variant={p.invitedAt ? 'outline' : 'primary'} size="xs"
                    className={cn('min-w-[120px] max-sm:order-2', !p.invitedAt && 'px-3.5 font-body text-[14px] font-extrabold shadow-none', justSent === p.participantId && 'bg-pine-soft')}
                    busy={sending === p.participantId} disabled={sending !== null}
                    aria-label={justSent === p.participantId ? `Sent! New link for ${p.name}` : `${p.invitedAt ? 'Resend invite' : 'Send invite'} to ${p.name}`}
                    onClick={() => void invite([p.participantId], p.participantId)}>
                    {justSent === p.participantId ? 'Sent!' : p.invitedAt ? 'Resend invite' : 'Send invite'}
                  </Button>
                  {!drawn && <IconButton icon="trash" label={`Remove ${p.name}`} onClick={() => setDialog({ kind: 'remove', person: p })} />}
                </li>
              ))}
            </ol>
          )}
        </section>

        <aside className="flex min-w-0 flex-[1_1_300px] flex-col gap-4">
          {!drawn ? (
            <Card night className="relative items-center gap-3 overflow-hidden text-center">
              <div aria-hidden="true" className="absolute top-[10%] left-[12%] size-[5px] rounded-full bg-white opacity-70" />
              <div aria-hidden="true" className="absolute top-[16%] left-[84%] size-1.5 rounded-full bg-white opacity-70" />
              <PigeonNapping label="The pigeon napping on a gift, waiting for the draw" />
              <h2 className="m-0 font-head text-[26px] font-semibold">Ready to draw names?</h2>
              <p className="m-0 text-[15px] leading-normal text-night-muted">
                {opened} of {total} have opened their link. Draw once everyone's in: after that, nobody can be added or removed.
              </p>
              <Button size="lg" className="w-full" disabled={total < MIN_PEOPLE} onClick={() => setDialog({ kind: 'draw' })}>Draw names</Button>
              <p className="m-0 text-[14px] text-night-muted">
                {total < MIN_PEOPLE ? `Needs at least 3 people. Add ${MIN_PEOPLE - total} more.` : 'Needs at least 3 people.'}
              </p>
            </Card>
          ) : (
            <PartyCard event={event} />
          )}
          {drawn && <VideosBoard videos={videos.data} loading={videos.loading && !videos.data} failed={videos.error !== undefined && !videos.data} retry={() => void videos.reload()} />}
        </aside>
      </div>

      <DrawDialog open={dialog.kind === 'draw'} event={event} total={total} notInvited={notInvited}
        onClose={() => setDialog({ kind: 'none' })}
        onDone={async () => { setDialog({ kind: 'none' }); await reload(); setNotice({ tone: 'pine', text: 'Names drawn. Everyone has been emailed a link to unwrap their Secret Santee.', emailed: true }); }} />
      <AddDialog open={dialog.kind === 'add' && !drawn} eventId={eventId}
        onClose={() => setDialog({ kind: 'none' })}
        onDone={async (name, invited) => {
          setDialog({ kind: 'none' });
          await reload();
          const first = firstName(name);
          setNotice(invited ? { tone: 'pine', text: `${first} is in. ${first}'s invite is on its way.`, emailed: true }
            : { tone: 'gold', text: `${first} is in, but the invite didn't send. Use “Send invite” to try again.` });
        }} />
      {dialog.kind === 'remove' && !drawn && (
        <RemoveDialog eventId={eventId} person={dialog.person}
          onClose={() => setDialog({ kind: 'none' })}
          onDone={async () => {
            const first = firstName(dialog.person.name);
            setDialog({ kind: 'none' });
            await reload();
            setNotice({ tone: 'pine', text: `${first} was removed.` });
          }} />
      )}
    </HostLayout>
  );
}

function noticeFromNavigation(state: unknown): NoticeState {
  const s = state as Partial<CreatedState & SavedState> | null;
  if (s?.saved) {
    const n = s.saved.emailsQueued;
    return n > 0
      ? { tone: 'pine', text: `Saved. ${people(n)} ${n === 1 ? 'was' : 'were'} emailed the new details.`, emailed: true }
      : { tone: 'pine', text: 'Saved. Nothing guests are emailed about changed, so no emails went out.' };
  }
  if (!s?.created) return null;
  const { mode, invited, added, failed } = s.created;
  if (failed.length) {
    return { tone: 'red', text: <>Event created, but we couldn't add {failed.map((f) => `${f.name} (${f.reason.replace(/\.$/, '')})`).join(', ')}. Add them with “Add person”.</> };
  }
  if (mode === 'draft') return { tone: 'gold', text: 'Draft saved. Nobody has been emailed yet.' };
  if (!invited && added > 0) return { tone: 'gold', text: "Event created, but not all the invites were sent. Use “Send invites” below to finish." };
  return { tone: 'pine', text: `Event created. Invites are on their way to ${people(added)}.`, emailed: true };
}

function EventChips({ event }: { event: Event }) {
  const when = whenLabel(event);
  const chips: Array<{ icon: IconName; text: string }> = [];
  if (when) chips.push({ icon: 'calendar', text: when.main });
  if (event.virtual) chips.push({ icon: 'video', text: event.location ? `Online · ${event.location}` : 'Online' });
  else if (event.location) chips.push({ icon: 'pin', text: `In person · ${event.location}` });
  if (event.budget) chips.push({ icon: 'tag', text: `Up to ${event.budget}` });
  if (!chips.length) return null;
  return (
    <div className="flex flex-wrap gap-2">
      {chips.map((c) => (
        <span key={c.text} className="inline-flex items-center gap-1.5 rounded-full bg-surface2 px-3 py-[7px] text-[14px] font-extrabold">
          <Icon name={c.icon} size={16} />{c.text}
        </span>
      ))}
    </div>
  );
}

function Stat({ value, label }: { value: ReactNode; label: string }) {
  return (
    <div className="flex flex-col gap-0.5 rounded-card border-2 border-card-border bg-surface px-4 py-3.5">
      <span className="font-head text-[30px] leading-[1.1] font-semibold">{value}</span>
      <span className="text-[14px] font-bold text-muted">{label}</span>
    </div>
  );
}

function PartyCard({ event }: { event: Event }) {
  const day = eventDay(event);
  const base = `/events/${event.eventId}`;
  if (event.videosUnlockedAt) {
    return (
      <Card night className="items-center gap-3 text-center">
        <span className="font-hand text-[28px] leading-none font-bold text-night-gold">unwrapped at the party</span>
        <h2 className="m-0 font-head text-[26px] font-semibold">Videos unlocked</h2>
        <p className="m-0 text-[15px] leading-normal text-night-muted">
          Unlocked {shortDate(event.videosUnlockedAt)}. Everyone can see every pair and watch or download every video from their own link.
        </p>
        <ButtonLink to={`${base}/videos`} icon="eye" className="w-full min-h-14 text-[19px]">See every pair</ButtonLink>
        {event.revealed < event.participantCount && (
          <ButtonLink to={`${base}/party`} variant="secondary" icon="gift"
            className="w-full min-h-[50px] border-[#2A1E16] bg-[#FFFDF8] text-[17px] text-[#2A1E16]">
            Finish the party reveal
          </ButtonLink>
        )}
      </Card>
    );
  }
  return (
    <Card night className="items-center gap-3 text-center">
      <span className="font-hand text-[28px] leading-none font-bold text-night-gold">{day ? `party time, ${day.replace(/^\w+, /, '')}` : 'party time'}</span>
      <h2 className="m-0 font-head text-[26px] font-semibold">Pairs stay hidden until the reveal</h2>
      <p className="m-0 text-[15px] leading-normal text-night-muted">
        Even from you. At the party, reveal who had whom one pair at a time, each with its video. Then unlock the videos for everyone.
      </p>
      <ButtonLink to={`${base}/party`} icon="gift" className="w-full min-h-14 text-[19px]">
        {event.revealed > 0 ? 'Continue the party reveal' : 'Start the party reveal'}
      </ButtonLink>
      {event.revealed >= event.participantCount && (
        <ButtonLink to={`${base}/party?unlock=1`} variant="secondary" icon="unlock"
          className="w-full min-h-[50px] border-[#2A1E16] bg-[#FFFDF8] text-[17px] text-[#2A1E16]">
          Unlock videos for everyone
        </ButtonLink>
      )}
    </Card>
  );
}

function VideosBoard({ videos, loading, failed, retry }: { videos?: SanteeVideo[]; loading: boolean; failed: boolean; retry: () => void }) {
  return (
    <section aria-labelledby="vids-h" className="flex flex-col gap-2 rounded-card border-2 border-card-border bg-surface p-[18px]">
      <h2 id="vids-h" className="m-0 font-head text-[20px] font-semibold">Videos by santee</h2>
      {loading ? <Loading className="py-4" label="Loading videos…" /> : failed ? (
        <div className="flex flex-col items-start gap-2">
          <Notice tone="red">We couldn't load the videos.</Notice>
          <Button variant="secondary" size="xs" icon="refresh" onClick={retry}>Try again</Button>
        </div>
      ) : !videos?.length ? (
        <EmptyState art={<Icon name="video" size={40} strokeWidth={1.8} className="text-muted" />} title="No videos yet">
          When a Secret Santa starts a video, their santee's name shows up here.
        </EmptyState>
      ) : (
        <>
          <p className="m-0 text-[14px] leading-[1.45] text-muted">Santees with a video on the way. No santa names or links, so you can't watch ahead.</p>
          <ul className="m-0 flex list-none flex-col p-0">
            {videos.map((v, i) => (
              <li key={`${v.santeeName}-${i}`} className="flex min-h-10 items-center justify-between gap-2.5 border-b border-dashed border-line text-[15px]">
                <span className="font-bold">{v.santeeName}</span>
                {v.playable ? <Chip tone="pine" className="px-2.5 py-[3px]">Ready{v.youtube ? ' · YouTube' : v.durationSec ? ` · ${duration(v.durationSec)}` : ''}</Chip>
                  : v.status === 'uploading' ? <Chip tone="gold" className="px-2.5 py-[3px]">Uploading…</Chip>
                    : v.status === 'processing' ? <Chip tone="gold" className="px-2.5 py-[3px]">Converting…</Chip>
                      : <Chip tone="red" className="px-2.5 py-[3px]">{v.expired ? 'Expired' : "Didn't work"}</Chip>}
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}

function DrawDialog({ open, event, total, notInvited, onClose, onDone }: {
  open: boolean;
  event: Event;
  total: number;
  notInvited: Participant[];
  onClose: () => void;
  onDone: () => Promise<void>;
}) {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const draw = async () => {
    setBusy(true);
    try {
      if (notInvited.length) {
        const r = await api<InviteResult>('host', 'POST', `/v1/events/${event.eventId}/invites`, { participantIds: notInvited.map((p) => p.participantId) });
        if (r.failed.length) {
          const missed = notInvited.filter((p) => r.failed.includes(p.participantId)).map((p) => firstName(p.name));
          toast.show({ title: `Couldn't send ${missed.join(', ')} their link.`, detail: 'Names weren’t drawn. Try again.' });
          return;
        }
      }
      await api('host', 'POST', `/v1/events/${event.eventId}/assign`);
      await onDone();
    } catch (err) {
      toast.show(err);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog open={open} onClose={onClose} busy={busy} title={`Draw names for ${event.name}?`} art={<PigeonGiftTag />}
      actions={<>
        <Button variant="secondary" size="sm" onClick={onClose} disabled={busy}>Not yet</Button>
        <Button size="sm" busy={busy} onClick={() => void draw()}>{busy ? 'Drawing…' : 'Yes, draw names'}</Button>
      </>}>
      <DialogList>
        <DialogItem icon={<Icon name="gift" className="mt-0.5 text-pine" />}>Each of the {total} people gets one Secret Santee, and everyone is emailed a link to unwrap theirs.</DialogItem>
        {notInvited.length > 0 && (
          <DialogItem icon={<Icon name="mail" className="mt-0.5 text-gold-text" />}>
            {notInvited.length === 1 ? `${firstName(notInvited[0].name)} hasn't` : `${notInvited.length} people haven't`} been sent a link yet. It goes out now, with the draw.
          </DialogItem>
        )}
        <DialogItem icon={<Icon name="people" className="mt-0.5 text-gold-text" />}><strong>The flock is set after this.</strong> Nobody can be added or removed, so make sure everyone's in.</DialogItem>
        <DialogItem icon={<Icon name="lock" className="mt-0.5 text-gold-text" />}>You won't see who got whom until you reveal the pairs at the party.</DialogItem>
        <DialogItem icon={<Icon name="alert" className="mt-0.5 text-primary-text" />}><strong>You can't redo the whole draw.</strong> Names are drawn once.</DialogItem>
      </DialogList>
    </Dialog>
  );
}

const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

function AddDialog({ open, eventId, onClose, onDone }: {
  open: boolean;
  eventId: string;
  onClose: () => void;
  onDone: (name: string, invited: boolean) => Promise<void>;
}) {
  const toast = useToast();
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [errors, setErrors] = useState<{ name?: string; email?: string }>({});
  const [busy, setBusy] = useState(false);

  useEffect(() => { if (open) { setName(''); setEmail(''); setErrors({}); } }, [open]);
  const first = firstName(name.trim()) || 'They';

  const add = async (e?: FormEvent) => {
    e?.preventDefault();
    const errs: typeof errors = {};
    if (!name.trim()) errs.name = 'Add a name.';
    if (!email.trim()) errs.email = 'Add an email.';
    else if (!EMAIL.test(email.trim())) errs.email = "That doesn't look like an email address.";
    setErrors(errs);
    if (errs.name || errs.email) return;
    setBusy(true);
    try {
      const r = await api<{ participant: Participant }>('host', 'POST', `/v1/events/${eventId}/participants`, { name: name.trim(), email: email.trim() });
      let invited = true;
      try {
        await api('host', 'POST', `/v1/events/${eventId}/invites`, { participantIds: [r.participant.participantId] });
      } catch {
        invited = false;
      }
      await onDone(name.trim(), invited);
    } catch (err) {
      if (err instanceof ApiError && err.code === 'DUPLICATE_EMAIL') setErrors({ email: 'That email is already in the flock.' });
      else if (err instanceof ApiError && err.code === 'EVENT_FULL') setErrors({ email: 'An event can have up to 99 people.' });
      else if (err instanceof ApiError && err.code === 'VALIDATION_ERROR') setErrors({ email: errorText(err).title });
      else toast.show(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onClose={onClose} busy={busy} title="Add someone to the flock"
      actions={<>
        <Button variant="secondary" size="sm" onClick={onClose} disabled={busy}>Cancel</Button>
        <Button size="sm" busy={busy} onClick={() => void add()}>{busy ? 'Adding…' : 'Add and invite'}</Button>
      </>}>
      <form noValidate onSubmit={add} className="flex flex-col gap-4">
        <TextField label="Name" value={name} maxLength={100} autoFocus autoComplete="off" onChange={(e) => setName(e.target.value)} error={errors.name} />
        <TextField label="Email" type="email" inputMode="email" value={email} autoComplete="off" onChange={(e) => setEmail(e.target.value)} error={errors.email} />
        <p className="m-0 text-muted">{first === 'They' ? 'They get' : `${first} gets`} an invite link by email. Up to 99 people per event.</p>
        <button type="submit" hidden />
      </form>
    </Dialog>
  );
}

function RemoveDialog({ eventId, person, onClose, onDone }: {
  eventId: string;
  person: Participant;
  onClose: () => void;
  onDone: () => Promise<void>;
}) {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const first = firstName(person.name);
  const remove = async () => {
    setBusy(true);
    try {
      await api('host', 'DELETE', `/v1/events/${eventId}/participants/${person.participantId}`);
      await onDone();
    } catch (err) {
      toast.show(err);
      setBusy(false);
    }
  };
  return (
    <Dialog open alert onClose={onClose} busy={busy} title={`Remove ${first}?`}
      actions={<>
        <Button variant="secondary" size="sm" onClick={onClose} disabled={busy}>Keep {first}</Button>
        <Button size="sm" busy={busy} onClick={() => void remove()}>{busy ? 'Removing…' : `Remove ${first}`}</Button>
      </>}>
      <p className="m-0 text-[16px]">{first} leaves the event and their link stops working.</p>
      <p className="m-0 text-[14px] text-muted">Names need at least 3 people to be drawn.</p>
    </Dialog>
  );
}
