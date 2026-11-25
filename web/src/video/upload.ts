import type { Upload } from '../api/types';

// Choosing and uploading a video: the same checks and steps as the old
// public/video.html test page. The API limits: mp4, mov or webm, up to 1 GB;
// the converter cuts anything past 2 minutes.

export const MAX_SECONDS = 120;
export const MAX_BYTES = 1024 * 1024 * 1024;

const TYPES: Record<string, string> = { mp4: 'video/mp4', m4v: 'video/mp4', mov: 'video/quicktime', webm: 'video/webm' };
const ALLOWED = new Set(Object.values(TYPES));

/** The content type the API accepts for a file, or '' if it isn't one. */
export function contentTypeOf(file: Blob & { name?: string }): string {
  const base = file.type.split(';')[0];
  if (ALLOWED.has(base)) return base;
  const ext = (file.name?.split('.').pop() ?? '').toLowerCase();
  return TYPES[ext] ?? '';
}

/** The file's length in seconds, read from the file. Null if it doesn't say (some WebMs). */
export function durationOf(file: Blob): Promise<number | null> {
  return new Promise((resolve) => {
    const el = document.createElement('video');
    const url = URL.createObjectURL(file);
    let settled = false;
    const done = (d: number | null) => {
      if (settled) return;
      settled = true;
      URL.revokeObjectURL(url);
      resolve(d);
    };
    el.preload = 'metadata';
    el.onloadedmetadata = () => done(Number.isFinite(el.duration) ? el.duration : null);
    el.onerror = () => done(null);
    setTimeout(() => done(null), 8000);
    el.src = url;
  });
}

/** Why a file can't be sent, in words for the guest, or null if it's fine. */
export async function checkFile(file: Blob & { name?: string }): Promise<{ type: string; seconds: number | null } | { problem: string }> {
  const type = contentTypeOf(file);
  if (!type) return { problem: "That file isn't a video we can use. Pick an MP4, MOV or WebM." };
  if (file.size > MAX_BYTES) return { problem: 'That video is over 1 GB. Try a shorter clip, or record at 1080p instead of 4K.' };
  if (file.size === 0) return { problem: 'That file is empty. Try recording again.' };
  const seconds = await durationOf(file);
  if (seconds !== null && seconds > MAX_SECONDS + 1) {
    const m = Math.floor(seconds / 60);
    const s = String(Math.round(seconds % 60)).padStart(2, '0');
    return { problem: `That video is ${m}:${s} long. Keep it under 2 minutes, or trim it on your phone first.` };
  }
  return { type, seconds };
}

/**
 * Sends the file to S3 with the presigned form from POST /v1/me/video/upload.
 * Returns the request so it can be cancelled.
 */
export function postToS3(upload: Upload, file: Blob, fileName: string, onProgress: (fraction: number) => void): { done: Promise<void>; cancel: () => void } {
  const xhr = new XMLHttpRequest();
  const done = new Promise<void>((resolve, reject) => {
    const form = new FormData();
    for (const [k, v] of Object.entries(upload.fields)) form.append(k, v);
    form.append('file', file, fileName); // S3 needs the file last
    xhr.open('POST', upload.url);
    xhr.upload.onprogress = (e) => { if (e.lengthComputable) onProgress(e.loaded / e.total); };
    xhr.onload = () => (xhr.status >= 200 && xhr.status < 300 ? resolve() : reject(new Error(`refused (${xhr.status})`)));
    xhr.onerror = () => reject(new Error('network'));
    xhr.onabort = () => reject(new DOMException('cancelled', 'AbortError'));
    xhr.send(form);
  });
  return { done, cancel: () => xhr.abort() };
}

/** "28.4 MB" */
export function megabytes(bytes: number): string {
  return `${(bytes / 1048576).toFixed(1)} MB`;
}
