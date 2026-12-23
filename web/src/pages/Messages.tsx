import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { useSearchParams } from 'react-router';
import { api, ApiError } from '../api/client';
import type { Message } from '../api/types';
import { useGuest } from '../auth/guest';
import { Button } from '../components/Button';
import { Loading, Notice } from '../components/Feedback';
import { inputClass } from '../components/Form';
import { PigeonFlying, PigeonMailbox } from '../components/Mascot';
import { errorText, useToast } from '../components/Toast';
import { Tabs } from '../components/Toggle';
import { GuestLayout } from '../layouts/GuestLayout';
import { cn } from '../lib/cn';
import { firstName, messageTime } from '../lib/format';
import { readNoteDraft, saveNoteDraft } from '../lib/noteDraft';
import { UnreadDot } from '../components/UnreadDot';
import { UnwrapFirst } from '../components/UnwrapFirst';
import { setUnread, useUnread, type Unread } from '../lib/unread';
import { isUnwrapped } from '../lib/unwrap';
import { useAsync } from '../lib/useAsync';

type With = 'santee' | 'santa';
const MAX = 2000;
const POLL_MS = 15_000;
const IDEAS = ['Dark or milk chocolate?', 'Any allergies?', 'Cozy or practical?'];

export default function Messages() {
  const { data } = useGuest();
  const { event, me } = data;
  const drawn = event.status === 'assigned';
  const [params, setParams] = useSearchParams();
  const which: With = params.get('with') === 'santa' ? 'santa' : 'santee';
  const setWhich = (w: With) => setParams(w === 'santee' ? {} : { with: w }, { replace: true });

  const santee = useAsync(
    () => (drawn ? api<{ santee: { name: string } }>('guest', 'GET', '/v1/me/santee').then((r) => r.santee.name) : Promise.resolve(null)),
    [drawn],
  );

  if (!drawn || (santee.error instanceof ApiError && santee.error.code === 'NOT_ASSIGNED')) {
    return (
      <GuestLayout name={me.name}>
        <div className="flex flex-col items-center gap-3 rounded-card border-2 border-card-border bg-surface px-[18px] py-6 text-center">
          <PigeonMailbox size={130} label="The pigeon waving from a mailbox" />
          <h1 className="m-0 font-head text-[22px] font-semibold">Messages open after the draw</h1>
          <p className="m-0 text-[15px] leading-normal text-muted">Once names are drawn you can message your santee anonymously, and your Secret Santa can message you.</p>
        </div>
      </GuestLayout>
    );
  }
  if (santee.data === undefined) {
    return (
      <GuestLayout name={me.name}>
        {santee.error !== undefined ? (
          <div className="flex flex-col items-start gap-3">
            <Notice tone="red">{errorText(santee.error).title} {errorText(santee.error).detail}</Notice>
            <Button variant="secondary" size="sm" icon="refresh" onClick={() => void santee.reload()}>Try again</Button>
          </div>
        ) : <Loading />}
      </GuestLayout>
    );
  }

  const santeeName = santee.data && isUnwrapped(event.eventId, me.participantId, santee.data) ? santee.data : null;
  return <Threads which={which} setWhich={setWhich} santeeName={santeeName} meName={me.name}
    eventId={event.eventId} meId={me.participantId} />;
}

function Threads({ which, setWhich, santeeName, meName, eventId, meId }: {
  which: With;
  setWhich: (w: With) => void;
  santeeName: string | null;
  meName: string;
  eventId: string;
  meId: string;
}) {
  const santeeFirst = santeeName ? firstName(santeeName) : null;
  const locked = which === 'santee' && !santeeName;
  const thread = useThread(which, !locked);
  const unread = useUnread();
  const toast = useToast();
  const [drafts, setDrafts] = useState<Record<With, string>>(() => ({
    santee: readNoteDraft(eventId, meId, 'santee'), santa: readNoteDraft(eventId, meId, 'santa'),
  }));
  const draft = drafts[which];
  const setDraft = (to: With, text: string) => {
    setDrafts((ds) => ({ ...ds, [to]: text }));
    saveNoteDraft(eventId, meId, to, text);
  };
  const now = useRef({ which, drafts });
  now.current = { which, drafts };
  const [sending, setSending] = useState(false);
  const inputId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const endRef = useRef<HTMLDivElement>(null);
  const count = thread.messages?.length ?? 0;

  useEffect(() => { endRef.current?.scrollIntoView({ block: 'end' }); }, [count, which]);

  const send = async (e?: FormEvent) => {
    e?.preventDefault();
    const to = which;
    const body = draft.trim();
    if (!body || sending) return;
    setSending(true);
    // Not kept while it sends: coming back to this page mid-send would offer the same note again.
    saveNoteDraft(eventId, meId, to, '');
    try {
      const r = await api<{ message: Message }>('guest', 'POST', '/v1/me/messages', { with: to, body });
      // The guest may have switched threads, or typed more, while it was sending.
      if (now.current.which === to) thread.add(r.message);
      setDrafts((ds) => (ds[to].trim() === body ? { ...ds, [to]: '' } : ds));
      if (readNoteDraft(eventId, meId, to).trim() === body) saveNoteDraft(eventId, meId, to, '');
    } catch (err) {
      if (!readNoteDraft(eventId, meId, to)) saveNoteDraft(eventId, meId, to, now.current.drafts[to]);
      toast.show(err);
    } finally {
      setSending(false);
      inputRef.current?.focus();
    }
  };

  const toLabel = santeeFirst ? `To ${santeeFirst}` : 'To my santee';
  const composeLabel = which === 'santee' ? `Message to ${santeeFirst}, sent as Your Secret Santa` : 'Reply to your Secret Santa';
  const placeholder = which === 'santee' ? `Message ${santeeFirst} anonymously…` : 'Reply to your Secret Santa…';

  const footer = locked ? undefined : (
    <form onSubmit={(e) => void send(e)} className="mx-auto flex max-w-[560px] flex-col gap-1 px-3 py-2.5">
      <div className="flex items-center gap-2">
        <label htmlFor={inputId} className="sr-only">{composeLabel}</label>
        <input id={inputId} ref={inputRef} value={draft} maxLength={MAX} autoComplete="off" placeholder={placeholder}
          onChange={(e) => setDraft(which, e.target.value)} className={cn(inputClass, 'min-h-12 flex-1 bg-paper')} />
        <Button type="submit" aria-label="Send" busy={sending} disabled={!draft.trim()} className="size-12 shrink-0 px-0" size="xs" icon={sending ? undefined : 'send'} />
      </div>
      {draft.length > MAX - 200 && <span className="text-right text-[12px] font-bold text-muted" aria-live="polite">{MAX - draft.length} characters left</span>}
    </form>
  );

  return (
    <GuestLayout name={meName} footer={footer} className="gap-3.5 pt-4 pb-4">
      <h1 className="sr-only">Messages</h1>
      <Tabs label="Which conversation" idPrefix="messages" value={which} onChange={setWhich}
        options={[
          { value: 'santee', label: <>{toLabel}{unread.santee && <UnreadDot label="new replies" />}</> },
          { value: 'santa', label: <>From my Santa{unread.santa && <UnreadDot />}</> },
        ]} />

      <div id={`messages-panel-${which}`} role="tabpanel" aria-labelledby={`messages-tab-${which}`} className="flex flex-col gap-3.5">
        {locked ? (
          <UnwrapFirst>Then you can message them here, as “Your Secret Santa”. Your Santa's messages are in the other tab.</UnwrapFirst>
        ) : (
          <>
            <Notice tone="plain" icon="lock" className="px-3.5 text-[14px]">
              {which === 'santee'
                ? <>You appear as <strong>Your Secret Santa</strong>. {santeeFirst} won't see your name until the party reveal.</>
                : <>You're chatting with <strong>your Secret Santa</strong>. They see your name; you'll find out theirs at the party reveal.</>}
            </Notice>

            {thread.error !== undefined && !thread.messages ? (
              <div className="flex flex-col items-start gap-3">
                <Notice tone="red">{errorText(thread.error).title} {errorText(thread.error).detail}</Notice>
                <Button variant="secondary" size="sm" icon="refresh" onClick={() => void thread.reload()}>Try again</Button>
              </div>
            ) : !thread.messages ? <Loading label="Loading messages…" /> : thread.messages.length === 0 ? (
              <div className="flex flex-col items-center gap-2.5 px-2 pt-2 text-center">
                <PigeonFlying size={110} label="The pigeon flying with an empty envelope" />
                <strong className="font-head text-[20px] font-semibold">{which === 'santee' ? 'No messages yet' : 'Nothing from your Santa yet'}</strong>
                <span className="text-[15px] leading-normal text-muted">
                  {which === 'santee'
                    ? <>Ask {santeeFirst} something. You will show up as “Your Secret Santa”.</>
                    : 'When your Secret Santa writes, it lands here. You can reply without knowing who they are.'}
                </span>
                {which === 'santee' && (
                  <div className="flex flex-wrap justify-center gap-2 pt-1">
                    {IDEAS.map((q) => (
                      <button key={q} type="button" onClick={() => { setDraft(which, q); inputRef.current?.focus(); }}
                        className="min-h-11 rounded-full border-2 border-dashed border-muted bg-surface px-3.5 text-[14px] font-bold text-ink">
                        {q}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            ) : (
              <ol aria-label="Messages" aria-live="polite" className="m-0 flex list-none flex-col gap-3 p-0">
                {thread.messages.map((m) => {
                  const mine = m.from === 'me';
                  const who = mine
                    ? which === 'santee' ? 'You, as Your Secret Santa' : 'You'
                    : which === 'santee' ? santeeFirst : 'Your Secret Santa';
                  return (
                    <li key={m.messageId} className={cn('flex flex-col gap-1', mine ? 'items-end' : 'items-start')}>
                      <span className="text-[12px] font-extrabold text-muted">{who} · {messageTime(m.sentAt)}</span>
                      <p className={cn('m-0 max-w-[78%] border-2 border-card-border px-3.5 py-2.5 text-[15px] leading-[1.45] break-words whitespace-pre-line',
                        mine ? 'rounded-[18px_6px_18px_18px] bg-primary text-white' : 'rounded-[6px_18px_18px_18px] bg-surface text-ink')}>
                        {m.body}
                      </p>
                    </li>
                  );
                })}
              </ol>
            )}
            <div ref={endRef} />
          </>
        )}
      </div>
    </GuestLayout>
  );
}

function useThread(which: With, enabled: boolean) {
  const [messages, setMessages] = useState<Message[] | undefined>();
  const [error, setError] = useState<unknown>();
  const latest = useRef(0);

  const load = useCallback(async () => {
    if (!enabled) return;
    const id = ++latest.current;
    try {
      const r = await api<{ messages: Message[]; unread: Unread }>('guest', 'GET', `/v1/me/messages?with=${which}`);
      setUnread(r.unread);
      if (id === latest.current) { setMessages(r.messages); setError(undefined); }
    } catch (e) {
      if (id === latest.current) setError(e);
    }
  }, [which, enabled]);

  useEffect(() => {
    setMessages(undefined);
    setError(undefined);
    void load();
    const tick = window.setInterval(() => { if (document.visibilityState === 'visible') void load(); }, POLL_MS);
    const back = () => { if (document.visibilityState === 'visible') void load(); };
    document.addEventListener('visibilitychange', back);
    return () => { window.clearInterval(tick); document.removeEventListener('visibilitychange', back); };
  }, [load]);

  const add = (m: Message) => setMessages((ms) => (ms?.some((x) => x.messageId === m.messageId) ? ms : [...(ms ?? []), m]));
  return { messages, error, reload: load, add };
}
