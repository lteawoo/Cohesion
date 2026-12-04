export function formatMediaTime(seconds: number) {
  const total = Math.floor(seconds);
  const minutes = Math.floor(total / 60);
  const parts = minutes >= 60 ? [Math.floor(minutes / 60), minutes % 60] : [minutes];
  return [...parts, total % 60].map((part, i) => i ? String(part).padStart(2, '0') : part).join(':');
}
