import { useEffect, useState } from 'react';
import { api } from '../lib/api';
import { usePrefs } from '../lib/i18n';
import type { Branding } from '../lib/types';
import { cx } from '../lib/utils';

/* Official brand glyphs as inline SVG (no external assets). */
export function GithubIcon({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={className} fill="currentColor" aria-hidden="true">
      <path d="M12 .297c-6.63 0-12 5.373-12 12 0 5.303 3.438 9.8 8.205 11.385.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-3.338.724-4.042-1.61-4.042-1.61C4.422 18.07 3.633 17.7 3.633 17.7c-1.087-.744.084-.729.084-.729 1.205.084 1.838 1.236 1.838 1.236 1.07 1.835 2.809 1.305 3.495.998.108-.776.417-1.305.76-1.605-2.665-.3-5.466-1.332-5.466-5.93 0-1.31.465-2.38 1.235-3.22-.135-.303-.54-1.523.105-3.176 0 0 1.005-.322 3.3 1.23.96-.267 1.98-.399 3-.405 1.02.006 2.04.138 3 .405 2.28-1.552 3.285-1.23 3.285-1.23.645 1.653.24 2.873.12 3.176.765.84 1.23 1.91 1.23 3.22 0 4.61-2.805 5.625-5.475 5.92.42.36.81 1.096.81 2.22 0 1.606-.015 2.896-.015 3.286 0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12Z" />
    </svg>
  );
}


let cache: Branding | null = null;
let inflight: Promise<Branding> | null = null;
let generation = 0;
const listeners = new Set<() => void>();

/** Call after saving settings so footer/login/about links refresh live. */
export function invalidateBranding() {
  cache = null;
  inflight = null;
  generation += 1; // an older in-flight response must not refill the cache
  listeners.forEach((fn) => fn());
}

/** Only an https://github.com/... profile/repo link is ever rendered. */
export function safeGithubUrl(raw?: string): string | null {
  if (!raw) return null;
  try {
    const u = new URL(raw.trim());
    if (u.protocol !== 'https:' || u.hostname !== 'github.com') return null;
    if (u.username || u.password) return null;
    return u.toString();
  } catch { return null; }
}

export function useBranding(): Branding {
  const [branding, setBranding] = useState<Branding>(cache ?? {});
  useEffect(() => {
    let alive = true;
    const load = () => {
      if (cache) { setBranding(cache); return; }
      const gen = generation;
      inflight ??= api.get<Branding>('/public/branding')
        .then((b) => { if (gen === generation) cache = b; return b; })
        .catch(() => { if (gen === generation) inflight = null; return {} as Branding; });
      inflight.then((b) => { if (alive) setBranding(b); });
    };
    load();
    listeners.add(load);
    return () => { alive = false; listeners.delete(load); };
  }, []);
  return branding;
}

/** Owner GitHub profile link. Hidden when unset in Settings. */
export function BrandLinks({ className, withLabels = false }: { className?: string; withLabels?: boolean }) {
  const { t } = usePrefs();
  const branding = useBranding();
  const href = safeGithubUrl(branding.github_url);
  if (!href) return null;
  const links = [{ href, label: t('github'), icon: <GithubIcon className="w-[18px] h-[18px]" /> }];
  return (
    <div className={cx('flex items-center gap-1.5', className)}>
      {links.map((link) => (
        <a key={link.href} href={link.href} target="_blank" rel="noopener noreferrer"
          aria-label={link.label} title={link.label}
          className={cx(
            'inline-flex items-center justify-center gap-2 rounded-xl text-slate-500 hover:text-brand-700 hover:bg-brand-50 dark:text-slate-400 dark:hover:text-brand-300 dark:hover:bg-obsidian-elevated transition-all duration-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-electric/70 active:scale-95',
            withLabels ? 'px-3 py-2 text-[13px] font-bold border border-slate-200/80 dark:border-slate-700/80' : 'w-9 h-9',
          )}>
          {link.icon}
          {withLabels && <span>{link.label}</span>}
        </a>
      ))}
    </div>
  );
}
