import { useState, type ReactNode } from 'react';
import { Avatar } from '../components/Avatar';
import { Button, ButtonLink, IconButton } from '../components/Button';
import { Card, StepHeading } from '../components/Card';
import { Dialog, DialogItem, DialogList } from '../components/Dialog';
import { Chip, EmptyState, Loading, Notice, Skeleton, Spinner } from '../components/Feedback';
import { TextAreaField, TextField } from '../components/Form';
import { Doodle, Icon, type IconName } from '../components/Icon';
import { GiftBox, Pigeon, PigeonFlying, PigeonGiftTag, PigeonMailbox, PigeonNapping } from '../components/Mascot';
import { PageHeading } from '../components/Text';
import { Segmented, Switch, Tabs } from '../components/Toggle';
import { useToast } from '../components/Toast';
import { ApiError } from '../api/client';
import { HostLayout } from '../layouts/HostLayout';
import { duration, whenLabel } from '../lib/format';

const icons: IconName[] = ['alert', 'arrowDown', 'arrowLeft', 'arrowRight', 'book', 'calendar', 'camera', 'chat', 'check', 'chevronDown', 'chevronUp',
  'clock', 'download', 'external', 'eye', 'gift', 'google', 'home', 'info', 'link', 'list', 'lock', 'mail', 'mug', 'pencil', 'people', 'pin',
  'play', 'plus', 'refresh', 'send', 'sparkle', 'swap', 'tag', 'trash', 'unlock', 'upload', 'video', 'videoOff', 'x'];

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-3">
      <h2 className="m-0 font-head text-[24px] font-semibold">{title}</h2>
      {children}
    </section>
  );
}

/** Dev only (/dev/kit): every shared component, to check against the designs. */
export default function Kit() {
  const toast = useToast();
  const [where, setWhere] = useState<'person' | 'virtual'>('person');
  const [tab, setTab] = useState<'a' | 'b'>('a');
  const [on, setOn] = useState(true);
  const [dialog, setDialog] = useState<'none' | 'draw' | 'unlock'>('none');
  const [busy, setBusy] = useState(false);
  const when = whenLabel({ date: '2026-12-18', time: '18:30', timeZone: 'America/New_York' }, 'America/Los_Angeles');

  return (
    <HostLayout right={<><ButtonLink to="/events" variant="link">My events</ButtonLink><Avatar name="Priya Shah" label="Signed in as Priya Shah" /></>}>
      <Doodle name="star" at={{ right: 70, top: 30 }} rotate={-8} />
      <Doodle name="snowflake" size={20} at={{ right: 130, top: 70 }} rotate={-10} />
      <PageHeading eyebrow="the parts box">Component kit</PageHeading>

      <Section title="Buttons">
        <div className="flex flex-wrap items-center gap-3">
          <Button size="lg">Draw names</Button>
          <Button>Create an event</Button>
          <Button variant="secondary" icon="pencil">Edit event</Button>
          <Button variant="outline" size="sm">Resend invite</Button>
          <Button variant="text" icon="plus">Add person</Button>
          <Button variant="link">Use a different email</Button>
          <Button busy>Drawing…</Button>
          <Button disabled>Disabled</Button>
          <IconButton icon="trash" label="Remove Dana" />
        </div>
      </Section>

      <Section title="Chips and notices">
        <div className="flex flex-wrap gap-2">
          <Chip tone="pine">Opened link</Chip><Chip>Invited</Chip><Chip tone="dashed">Not invited</Chip>
          <Chip tone="pine">Ready · {duration(72)}</Chip><Chip tone="gold">Converting…</Chip><Chip tone="red">Didn't work</Chip>
          <Chip tone="pine" icon="check">Names drawn Nov 13</Chip>
        </div>
        <Notice tone="pine">Names drawn. Everyone has been emailed their santee.</Notice>
        <Notice tone="gold"><strong>Names are already drawn.</strong> Editing the details never changes who has whom.</Notice>
        <Notice tone="red"><strong>We couldn't use that video.</strong> Try a shorter clip.</Notice>
        <Notice tone="plain">You appear as <strong>Your Secret Santa</strong>. Jordan won't see your name until the party reveal.</Notice>
      </Section>

      <Section title="Form">
        <Card className="max-w-[560px]">
          <StepHeading n={1}>The event</StepHeading>
          <TextField label="Event name" defaultValue="Studio Flockmas 2026" />
          <div className="flex flex-wrap gap-3.5 *:flex-[1_1_170px]">
            <TextField label="Date" type="date" defaultValue="2026-12-18" />
            <TextField label="Time" type="time" defaultValue="18:30" />
          </div>
          <Segmented label="Where" value={where} onChange={setWhere}
            options={[{ value: 'person', label: 'In person', icon: 'pin' }, { value: 'virtual', label: 'Virtual', icon: 'video' }]} />
          <TextField label="Email" defaultValue="hana@example" error="That email is already in the flock." />
          <TextAreaField label="Rules or notes" optional help="Everyone sees this on their home page." defaultValue="Homemade gifts welcome." />
          <div className="flex items-start justify-between gap-3.5">
            <div className="flex flex-col gap-1">
              <span id="kit-sw" className="text-[15px] font-extrabold">Ask everyone for a video</span>
              <span className="text-[14px] text-muted">It plays at the party reveal.</span>
            </div>
            <Switch checked={on} onChange={setOn} labelledBy="kit-sw" />
          </div>
          <Tabs label="Which conversation" idPrefix="kit" value={tab} onChange={setTab}
            options={[{ value: 'a', label: 'To Jordan' }, { value: 'b', label: 'From my Santa' }]} />
        </Card>
      </Section>

      <Section title="Cards">
        <div className="flex flex-wrap items-start gap-4">
          <Card night className="max-w-[340px] items-center text-center">
            <span className="font-hand text-[28px] leading-none font-bold text-night-gold">party time, Dec 18</span>
            <h3 className="m-0 font-head text-[26px] font-semibold">Pairs stay hidden until the reveal</h3>
            <p className="m-0 text-[15px] text-night-muted">Even from you.</p>
            <Button className="w-full">Start the party reveal</Button>
          </Card>
          <Card lifted className="max-w-[340px]">
            <p className="m-0">Lifted card (sign-in).</p>
            <p className="m-0 text-muted">When: {when?.main} <br />{when?.hostLocal}</p>
          </Card>
          <div className="flex flex-col gap-2">
            {['Priya Shah', 'Maya Chen', 'Dana Wu'].map((n, i) => <Avatar key={n} name={n} index={i} size={42} />)}
          </div>
        </div>
      </Section>

      <Section title="Loading and empty">
        <div className="flex flex-wrap items-start gap-4">
          <Spinner size={24} />
          <div className="flex w-[260px] gap-3"><Skeleton className="size-16" /><div className="flex flex-1 flex-col gap-2"><Skeleton className="h-4" /><Skeleton className="h-4 w-2/3" /></div></div>
          <Loading className="py-2" />
          <EmptyState className="w-[320px]" art={<Icon name="video" size={40} strokeWidth={1.8} className="text-muted" />} title="No videos yet">
            When a Secret Santa starts a video, their santee's name shows up here.
          </EmptyState>
        </div>
      </Section>

      <Section title="Dialogs and toasts">
        <div className="flex flex-wrap gap-3">
          <Button onClick={() => setDialog('draw')}>Draw dialog</Button>
          <Button variant="secondary" onClick={() => setDialog('unlock')}>Unlock dialog</Button>
          <Button variant="outline" onClick={() => toast.show(new ApiError(409, 'CONFLICT', 'conflict'))}>Conflict toast</Button>
          <Button variant="outline" onClick={() => toast.show(new ApiError(0, 'NETWORK', ''), () => {})}>Network toast</Button>
        </div>
        <Dialog open={dialog === 'draw'} onClose={() => setDialog('none')} busy={busy} title="Draw names for Studio Flockmas?" art={<PigeonGiftTag />}
          actions={<>
            <Button variant="secondary" size="sm" onClick={() => setDialog('none')}>Not yet</Button>
            <Button size="sm" busy={busy} onClick={() => { setBusy(true); setTimeout(() => { setBusy(false); setDialog('none'); }, 900); }}>
              {busy ? 'Drawing…' : 'Yes, draw names'}
            </Button>
          </>}>
          <DialogList>
            <DialogItem icon={<Icon name="mail" className="mt-0.5 text-pine" />}>Each of the 10 people gets one Secret Santee, and everyone is emailed theirs.</DialogItem>
            <DialogItem icon={<Icon name="alert" className="mt-0.5 text-primary-text" />}><strong>You can't redo the whole draw.</strong> Names are drawn once.</DialogItem>
          </DialogList>
        </Dialog>
        <Dialog open={dialog === 'unlock'} alert onClose={() => setDialog('none')} title="Unlock videos for everyone?"
          actions={<><Button variant="secondary" size="sm" onClick={() => setDialog('none')}>Not yet</Button><Button size="sm">Unlock and email everyone</Button></>}>
          <p className="m-0"><strong>This can't be undone.</strong> Videos can't be locked again.</p>
        </Dialog>
      </Section>

      <Section title="Icons">
        <div className="flex flex-wrap gap-4 text-ink">
          {icons.map((n) => <span key={n} title={n} className="flex w-16 flex-col items-center gap-1 text-[11px] text-muted"><Icon name={n} size={24} className="text-ink" />{n}</span>)}
        </div>
      </Section>

      <Section title="Mascot">
        <div className="flex flex-wrap items-end gap-6">
          <Pigeon size={76} label="Standing" />
          <PigeonNapping label="Napping on a gift" />
          <PigeonGiftTag label="Gift tag" />
          <PigeonMailbox label="Mailbox wave" />
          <PigeonFlying label="Flying with a note" />
          <GiftBox />
        </div>
      </Section>
    </HostLayout>
  );
}
