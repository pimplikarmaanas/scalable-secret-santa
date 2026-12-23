export interface Host {
  hostId: string;
  email: string;
  name?: string;
  provider: 'google' | 'email';
}

export interface Event {
  eventId: string;
  name: string;
  date?: string;
  time?: string;
  timeZone?: string;
  location?: string;
  virtual: boolean;
  callUrl?: string;
  budget?: string;
  notes?: string;
  videoRequired: boolean;
  status: 'draft' | 'assigned';
  createdAt: string;
  assignedAt?: string;
  drawEmailsPending?: boolean;
  participantCount: number;
  revealed: number;
  videosUnlockedAt?: string;
  unlockEmailsPending?: boolean;
}

export type EventInput = Partial<Pick<Event,
  'name' | 'date' | 'time' | 'timeZone' | 'location' | 'virtual' | 'callUrl' | 'budget' | 'notes' | 'videoRequired'>>;

export interface Participant {
  participantId: string;
  name: string;
  email: string;
  joined: boolean;
  invitedAt?: string;
}

export type VideoStatus = 'uploading' | 'processing' | 'ready' | 'failed';

export interface MyVideo {
  status: VideoStatus;
  error?: string;
  durationSec?: number;
  url?: string;
  youtubeId?: string;
  expired?: boolean;
  updatedAt: string;
}

export interface SanteeVideo {
  santeeName: string;
  status: VideoStatus;
  playable: boolean;
  expired?: boolean;
  youtube?: boolean;
  durationSec?: number;
}

export interface PairVideo {
  url?: string;
  youtubeId?: string;
  downloadUrl?: string;
  durationSec: number;
}

export interface Pair {
  santaName: string;
  santeeName: string;
  video: PairVideo | null;
  mine?: boolean;
  forMe?: boolean;
}

export interface RevealSantee {
  santeeId: string;
  santeeName: string;
  santaId?: string;
  santaName?: string;
  video: PairVideo | null;
}

export interface Message {
  messageId: string;
  from: 'me' | 'them';
  body: string;
  sentAt: string;
}

export interface Upload {
  url: string;
  fields: Record<string, string>;
  maxBytes: number;
  expiresAt: string;
}

export interface GuestMe {
  event: Event;
  me: Participant;
  host: { name?: string };
}

export interface InviteResult { invited: number; failed: string[] }

export interface WishItem {
  itemId: string;
  title: string;
  url?: string;
  price?: string;
  note?: string;
}

export type WishInput = Omit<WishItem, 'itemId'>;

export interface SupercutFile {
  url: string;
  downloadUrl: string;
  durationSec: number;
  readyAt: string;
  expiresAt: string;
}

export type SkipReason = 'youtube' | 'expired' | 'missing' | 'failed';

export interface Supercut {
  status: 'building' | 'ready' | 'failed';
  clipsTotal: number;
  clipsDone: number;
  triesLeft: number;
  error?: string;
  startedAt: string;
  skipped: { santaName: string; santeeName: string; reason: SkipReason; youtubeId?: string }[];
  ready?: SupercutFile;
}
