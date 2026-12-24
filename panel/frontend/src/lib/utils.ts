export function fmtBytes(n: number | undefined | null): string {
  if (n === undefined || n === null || !isFinite(n)) return '—';
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  let v = Math.abs(n); let i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  const s = v >= 100 ? v.toFixed(0) : v >= 10 ? v.toFixed(1) : v.toFixed(2);
  return `${n < 0 ? '-' : ''}${s} ${units[i]}`;
}

export function fmtRate(bytesPerSec: number | undefined | null): string {
  if (bytesPerSec === undefined || bytesPerSec === null || !isFinite(bytesPerSec)) return '—';
  return `${fmtBytes(bytesPerSec)}/s`;
}

export function fmtPercent(n: number | undefined | null): string {
  if (n === undefined || n === null || !isFinite(n)) return '—';
  return `${n.toFixed(1)}%`;
}

export function fmtUptime(sec: number | undefined | null, lang: 'fa' | 'en'): string {
  if (sec === undefined || sec === null || !isFinite(sec) || sec < 0) return '—';
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
  if (lang === 'fa') return d > 0 ? `${d} روز و ${h} ساعت` : h > 0 ? `${h} ساعت و ${m} دقیقه` : `${m} دقیقه`;
  return d > 0 ? `${d}d ${h}h` : h > 0 ? `${h}h ${m}m` : `${m}m`;
}

export function fmtDate(iso: string | null | undefined, lang: 'fa' | 'en'): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (isNaN(d.getTime())) return iso;
  try {
    return new Intl.DateTimeFormat(lang === 'fa' ? 'fa-IR' : 'en-GB', {
      year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
    }).format(d);
  } catch { return d.toLocaleString(); }
}

export function fmtTime(iso: string, lang: 'fa' | 'en'): string {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return iso;
  try {
    return new Intl.DateTimeFormat(lang === 'fa' ? 'fa-IR' : 'en-GB', { hour: '2-digit', minute: '2-digit' }).format(d);
  } catch { return d.toLocaleTimeString(); }
}

/** Relative time like "5 minutes ago" / «۵ دقیقه پیش» for heartbeats and sync times. */
export function fmtRelative(iso: string | null | undefined, lang: 'fa' | 'en'): string {
  if (!iso) return '—';
  const ms = Date.now() - new Date(iso).getTime();
  if (isNaN(ms)) return iso;
  const sec = Math.max(0, Math.floor(ms / 1000));
  try {
    const rtf = new Intl.RelativeTimeFormat(lang === 'fa' ? 'fa-IR' : 'en', { numeric: 'auto' });
    if (sec < 60) return rtf.format(-sec, 'second');
    if (sec < 3600) return rtf.format(-Math.floor(sec / 60), 'minute');
    if (sec < 86400) return rtf.format(-Math.floor(sec / 3600), 'hour');
    return rtf.format(-Math.floor(sec / 86400), 'day');
  } catch {
    return fmtDate(iso, lang);
  }
}

export function daysLeft(iso: string | null | undefined): number | null {
  if (!iso) return null;
  const ms = new Date(iso).getTime() - Date.now();
  if (isNaN(ms)) return null;
  return Math.ceil(ms / 86400000);
}

export async function copyText(text: string): Promise<boolean> {
  try { await navigator.clipboard.writeText(text); return true; }
  catch {
    const ta = document.createElement('textarea');
    ta.value = text; ta.readOnly = true; ta.style.position = 'fixed'; ta.style.opacity = '0';
    document.body.appendChild(ta); ta.select();
    let ok = false;
    try { ok = document.execCommand('copy'); } catch { ok = false; }
    ta.remove(); return ok;
  }
}

export const cx = (...parts: (string | false | null | undefined)[]) => parts.filter(Boolean).join(' ');
