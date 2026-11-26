// Shapes returned by the API (docs/API.md).

export interface Host {
  hostId: string;
  email: string;
  /** Missing until the host sets one: ask for it (PATCH /v1/auth/me). */
  name?: string;
  provider: 'google' | 'email';
}

export interface Event {
  eventId: string;
  name: string;
  date?: string; // YYYY-MM-DD
  time?: string; // HH:MM, in timeZone
  timeZone?: string; // IANA, e.g. America/New_York
  location?: string;
  virtual: boolean;
  callUrl?: string;
  budget?: string;
  notes?: string;
  videoRequired: boolean;
  status: 'draft' | 'assigned';
  createdAt: string;
  assignedAt?: string;
  /** Names are drawn but the draw emails didn't queue: drawing again sends them. */
  drawEmailsPending?: boolean;
  participantCount: number;
  revealed: number;
  videosUnlockedAt?: string;
}

/** The fields of POST /v1/events and PATCH /v1/events/{id}. */
export type EventInput = Partial<Pick<Event,
  'name' | 'date' | 'time' | 'timeZone' | 'location' | 'virtual' | 'callUrl' | 'budget' | 'notes' | 'videoRequired'>>;

export interface Participant {
  participantId: string;
  name: string;
  email: string;
  joined: boolean;
  /** Missing until their first invite is sent. */
  invitedAt?: string;
}

export type VideoStatus = 'uploading' | 'processing' | 'ready' | 'failed';

/** A santa's own video (GET /v1/me/video). */
export interface MyVideo {
  status: VideoStatus;
  error?: string;
  durationSec?: number;
  /** The MP4 that plays now; may be from an earlier upload than `status`. */
  url?: string;
  updatedAt: string;
}

/** One row of the host's status board (GET …/videos). */
export interface SanteeVideo {
  santeeName: string;
  status: VideoStatus;
  playable: boolean;
  durationSec?: number;
}

export interface PairVideo {
  url: string;
  downloadUrl?: string;
  durationSec: number;
}

export interface Pair {
  santaName: string;
  santeeName: string;
  video: PairVideo | null;
  /** Only on GET /v1/me/pairs. */
  mine?: boolean;
  forMe?: boolean;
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

/** GET /v1/me: the guest's own view of the event. */
export interface GuestMe {
  event: Event;
  me: Participant;
  /** Only the host's name, if they've set one. */
  host: { name?: string };
}

/** `POST /v1/events/{id}/invites`: how many were sent, and who couldn't be (try them again). */
export interface InviteResult { invited: number; failed: string[] }
