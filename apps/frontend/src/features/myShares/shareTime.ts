import type { MyShare } from './api';

export const minuteMs = 60_000;
export const hourMs = 60 * minuteMs;
export const dayMs = 24 * hourMs;
export const expiringSoonMs = 3 * dayMs;

export function shareDeadline(item: MyShare) {
  return 'expires' in item ? item.expires * 1000 : item.closedAt * 1000 + 90 * dayMs;
}

// datetime-local has no timezone. Convert both ways using the device offset at the chosen date.
export function dateTimeInputValue(date: Date) {
  return new Date(date.getTime() - date.getTimezoneOffset() * minuteMs).toISOString().slice(0, 16);
}

export function readFutureExpiration(value: string, originalExpiry: number, now: number) {
  const date = new Date(value);
  if (!Number.isFinite(date.getTime()) || dateTimeInputValue(date) !== value) return null;

  const originalDate = new Date(originalExpiry * 1000);
  // Avoid changing seconds or reinterpreting a repeated local time when the input is unchanged.
  const timestamp = value === dateTimeInputValue(originalDate) ? originalDate.getTime() : date.getTime();
  return timestamp > now ? Math.floor(timestamp / 1000) : null;
}
