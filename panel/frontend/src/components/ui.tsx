import React, { createContext, useCallback, useContext, useEffect, useId, useRef, useState } from 'react';
import { AlertTriangle, ArrowDown, ArrowUp, ArrowUpDown, Check, CheckCircle2, Copy, Inbox, Loader2, X, XCircle } from 'lucide-react';
import { usePrefs } from '../lib/i18n';
import { copyText, cx } from '../lib/utils';


/** OBSIDIAN BLUE brand mark: a node route forming an M (secure proxy path).
 *  Source files: frontend/src/assets/logo.svg (+ logo-mono.svg). */
export function BrandLogo({ className }: { className?: string }) {
  const uid = useId().replace(/[^a-zA-Z0-9]/g, '');
  const grad = `brandGrad-${uid}`;
  return (
    <svg viewBox="0 0 48 48" className={className} role="img" aria-label="MTProxy" fill="none">
      <defs>
        <linearGradient id={grad} x1="8" y1="6" x2="40" y2="42" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#2563FF" />
          <stop offset="55%" stopColor="#398BFF" />
          <stop offset="100%" stopColor="#22D3EE" />
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="44" height="44" rx="13" fill="#091225" />
      <rect x="2.75" y="2.75" width="42.5" height="42.5" rx="12.25" stroke={`url(#${grad})`} strokeOpacity=".55" strokeWidth="1.5" />
      <path d="M13 35V15l11 12 11-12v20" stroke={`url(#${grad})`} strokeWidth="4.4" strokeLinecap="round" strokeLinejoin="round" fill="none" />
      <circle cx="13" cy="15" r="3.1" fill="#EDF4FF" />
      <circle cx="35" cy="15" r="3.1" fill="#22D3EE" />
      <circle cx="24" cy="27" r="2.6" fill="#091225" stroke="#EDF4FF" strokeWidth="1.8" />
    </svg>
  );
}

/* ---------------- Button ---------------- */
type BtnVariant = 'primary' | 'secondary' | 'danger' | 'ghost' | 'outline';
export function Button(props: React.ButtonHTMLAttributes<HTMLButtonElement> & { variant?: BtnVariant; size?: 'sm' | 'md'; loading?: boolean }) {
  const { variant = 'primary', size = 'md', loading, className, children, disabled, type = 'button', ...rest } = props;
  const base = 'inline-flex items-center justify-center gap-2 font-semibold rounded-xl transition-all duration-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-electric/70 focus-visible:ring-offset-2 focus-visible:ring-offset-transparent disabled:opacity-50 disabled:pointer-events-none whitespace-nowrap active:scale-[.98]';
  const sizes = size === 'sm' ? 'px-3 py-1.5 text-[13px]' : 'px-4 py-2.5 text-sm';
  const variants: Record<BtnVariant, string> = {
    primary: 'bg-brand-gradient text-white shadow-glow hover:shadow-glow hover:brightness-110 hover:-translate-y-px',
    secondary: 'bg-slate-100/80 hover:bg-slate-200/80 text-slate-800 dark:bg-obsidian-elevated dark:hover:bg-slate-800 dark:text-slate-100 border border-slate-200/70 dark:border-slate-800',
    danger: 'bg-gradient-to-l from-red-600 to-red-500 hover:brightness-110 text-white shadow-[0_6px_22px_-6px_rgba(244,63,94,.55)] hover:-translate-y-px',
    ghost: 'hover:bg-brand-50 dark:hover:bg-obsidian-elevated text-slate-600 hover:text-brand-700 dark:text-slate-300 dark:hover:text-brand-300',
    outline: 'border border-slate-300/80 dark:border-slate-700 hover:border-brand-400/60 hover:bg-brand-50/70 dark:hover:bg-obsidian-elevated dark:hover:border-brand-500/40 text-slate-700 dark:text-slate-200 bg-white/70 dark:bg-obsidian-card/60 backdrop-blur',
  };
  return (
    <button type={type} className={cx(base, sizes, variants[variant], className)} disabled={disabled || loading} aria-busy={loading || undefined} {...rest}>
      {loading && <Loader2 className="w-4 h-4 animate-spin shrink-0" />}
      {children}
    </button>
  );
}

export function IconButton(props: React.ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  const { label, className, children, type = 'button', ...rest } = props;
  return (
    <button type={type} aria-label={label} title={label}
      className={cx('inline-flex shrink-0 items-center justify-center w-9 h-9 rounded-xl text-slate-500 hover:text-brand-700 hover:bg-brand-50 dark:text-slate-400 dark:hover:text-brand-300 dark:hover:bg-obsidian-elevated transition-all duration-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-electric/70 active:scale-95', className)}
      {...rest}>{children}</button>
  );
}

/* ---------------- Card / Badge ---------------- */
export function Card({ className, children }: { className?: string; children: React.ReactNode }) {
  return <div className={cx('min-w-0 max-w-full glass-surface border border-slate-200/70 dark:border-slate-800/90 rounded-3xl shadow-card dark:shadow-card-dark transition-shadow duration-300', className)}>{children}</div>;
}
export function CardHeader({ title, sub, action }: { title: React.ReactNode; sub?: React.ReactNode; action?: React.ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-3 px-5 pt-5 pb-3">
      <div className="min-w-0">
        <h3 className="font-extrabold tracking-tight text-slate-900 dark:text-white text-[15px]">{title}</h3>
        {sub && <p className="text-[13px] text-slate-500 dark:text-slate-400 mt-0.5">{sub}</p>}
      </div>
      {action && <div className="shrink-0 max-w-full">{action}</div>}
    </div>
  );
}

type BadgeTone = 'green' | 'red' | 'amber' | 'slate' | 'blue' | 'violet';
export function Badge({ tone = 'slate', children, className }: { tone?: BadgeTone; children: React.ReactNode; className?: string }) {
  const tones: Record<BadgeTone, string> = {
    green: 'bg-emerald-50 text-emerald-700 ring-emerald-200 dark:bg-emerald-500/10 dark:text-emerald-300 dark:ring-emerald-500/30',
    red: 'bg-red-50 text-red-700 ring-red-200 dark:bg-red-500/10 dark:text-red-300 dark:ring-red-500/30',
    amber: 'bg-amber-50 text-amber-700 ring-amber-200 dark:bg-amber-500/10 dark:text-amber-300 dark:ring-amber-500/30',
    slate: 'bg-slate-100/80 text-slate-600 ring-slate-200 dark:bg-obsidian-elevated dark:text-slate-300 dark:ring-slate-700',
    blue: 'bg-brand-50 text-brand-700 ring-brand-200 dark:bg-brand-500/10 dark:text-brand-300 dark:ring-brand-500/30',
    violet: 'bg-violet-50 text-violet-700 ring-violet-200 dark:bg-violet-500/10 dark:text-violet-300 dark:ring-violet-500/30',
  };
  return <span className={cx('inline-flex max-w-full items-center gap-1 px-2.5 py-0.5 rounded-full text-xs font-semibold ring-1 ring-inset whitespace-nowrap backdrop-blur-sm', tones[tone], className)}>{children}</span>;
}

export function statusTone(status: string): BadgeTone {
  const s = status.toLowerCase();
  if (['active', 'running', 'ok', 'healthy', 'success', 'enabled', 'online', 'applied'].includes(s)) return 'green';
  if (['expired', 'stopped', 'failed', 'failure', 'fail', 'error', 'critical', 'disabled', 'revoked', 'offline', 'unhealthy'].includes(s)) return 'red';
  if (['suspended', 'warning', 'warn', 'expiring', 'inactive', 'degraded', 'pending'].includes(s)) return 'amber';
  if (['maintenance', 'rolled_back'].includes(s)) return 'violet';
  if (s === 'unknown') return 'blue';
  return 'slate';
}

/* ---------------- Forms ---------------- */
const inputCls = 'w-full min-w-0 max-w-full rounded-xl border border-slate-300/80 dark:border-slate-700 bg-white/80 dark:bg-obsidian-bg2/80 backdrop-blur px-3.5 py-2.5 text-base sm:text-sm font-medium text-slate-900 dark:text-slate-100 placeholder:text-slate-500 dark:placeholder:text-slate-500 shadow-[inset_0_1px_2px_rgba(10,40,110,.05)] focus:outline-none focus:ring-2 focus:ring-electric/60 focus:border-electric disabled:opacity-50 transition-all duration-200 hover:border-slate-300 dark:hover:border-slate-600';

export function Field({ label, hint, error, children, controlId }: {
  label: string; hint?: string; error?: string; children: React.ReactNode;
  /** Id of the real control when it is wrapped (icon overlays etc.). */
  controlId?: string;
}) {
  const id = useId();
  const hintId = hint || error ? `${id}-hint` : undefined;
  const isControl = React.isValidElement(children) && typeof children.type !== 'string'
    && children.type !== React.Fragment;
  const childId = isControl ? (children.props as Record<string, unknown>).id as string | undefined : undefined;
  const labelFor = controlId ?? childId ?? (isControl ? id : undefined);
  const child = isControl
    ? React.cloneElement(children as React.ReactElement<Record<string, unknown>>, {
        id: childId ?? id,
        'aria-describedby': (children.props as Record<string, unknown>)['aria-describedby'] ?? hintId,
        'aria-invalid': error ? true : (children.props as Record<string, unknown>)['aria-invalid'],
      })
    : children;
  return (
    <div className="block min-w-0">
      <label htmlFor={labelFor} className="block text-[13px] font-bold text-slate-700 dark:text-slate-200 mb-1.5">{label}</label>
      {child}
      {hint && !error && <span id={hintId} className="block text-xs text-slate-500 dark:text-slate-400 mt-1">{hint}</span>}
      {error && <span id={hintId} role="alert" className="block text-xs text-red-600 dark:text-red-400 mt-1">{error}</span>}
    </div>
  );
}
export function Input(props: React.InputHTMLAttributes<HTMLInputElement>) {
  return <input {...props} className={cx(inputCls, props.className)} />;
}
export function Textarea(props: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea {...props} className={cx(inputCls, 'min-h-[76px] resize-y', props.className)} />;
}
export function Select(props: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return <select {...props} className={cx(inputCls, 'appearance-none pe-9 bg-[url(\'data:image/svg+xml;charset=utf-8,%3Csvg xmlns=%22http://www.w3.org/2000/svg%22 width=%2214%22 height=%2214%22 viewBox=%220 0 24 24%22 fill=%22none%22 stroke=%22%238193b2%22 stroke-width=%222.4%22%3E%3Cpath d=%22m6 9 6 6 6-6%22/%3E%3C/svg%3E\')] bg-no-repeat bg-[position:right_0.7rem_center] rtl:bg-[position:left_0.7rem_center]', props.className)} />;
}

export function Switch({ checked, onChange, label, disabled }: { checked: boolean; onChange: (v: boolean) => void; label?: string; disabled?: boolean }) {
  return (
    <button type="button" role="switch" aria-checked={checked} aria-label={label} disabled={disabled}
      onClick={() => onChange(!checked)}
      className={cx('relative inline-flex h-6 w-11 shrink-0 items-center rounded-full transition-all duration-300 focus:outline-none focus-visible:ring-2 focus-visible:ring-electric/70 disabled:opacity-40',
        checked ? 'bg-brand-gradient shadow-glow' : 'bg-slate-300 dark:bg-slate-700')}>
      <span className={cx('inline-block h-5 w-5 transform rounded-full bg-white shadow-md transition-transform duration-300',
        checked ? 'translate-x-[22px] rtl:-translate-x-[22px]' : 'translate-x-[2px] rtl:-translate-x-[2px]')} />
    </button>
  );
}
export function SwitchRow({ label, hint, checked, onChange, disabled }: { label: string; hint?: string; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean }) {
  return (
    <div className="flex items-center justify-between gap-4 py-2">
      <div className="min-w-0">
        <div className="text-sm font-medium text-slate-800 dark:text-slate-200">{label}</div>
        {hint && <div className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">{hint}</div>}
      </div>
      <Switch checked={checked} onChange={onChange} label={label} disabled={disabled} />
    </div>
  );
}

/* ---------------- Dialog ---------------- */
let scrollLocks = 0;
export function Dialog({ open, onClose, title, children, footer, wide, dismissible = true }: {
  open: boolean; onClose: () => void; title: React.ReactNode; children: React.ReactNode; footer?: React.ReactNode; wide?: boolean; dismissible?: boolean;
}) {
  const { t } = usePrefs();
  const titleId = useId();
  const boxRef = useRef<HTMLDivElement>(null);
  // Callers pass inline onClose arrows; depending on their identity would
  // re-run this effect (and steal focus) on every keystroke in the dialog.
  const onCloseRef = useRef(onClose); onCloseRef.current = onClose;
  const dismissibleRef = useRef(dismissible); dismissibleRef.current = dismissible;
  useEffect(() => {
    if (!open) return;
    const prevFocus = document.activeElement as HTMLElement | null;
    const box = boxRef.current;
    const focusables = () => Array.from(box?.querySelectorAll<HTMLElement>(
      'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])') ?? []);
    const firstField = box?.querySelector<HTMLElement>(
      '[autofocus], input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled])');
    (firstField ?? box)?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && dismissibleRef.current) onCloseRef.current();
      if (e.key === 'Tab') {
        const items = focusables();
        if (items.length === 0) return;
        const first = items[0]; const last = items[items.length - 1];
        if (!items.includes(document.activeElement as HTMLElement)) {
          e.preventDefault(); (e.shiftKey ? last : first).focus();
        } else if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
        else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
      }
    };
    document.addEventListener('keydown', onKey);
    scrollLocks += 1;
    document.body.style.overflow = 'hidden';
    return () => {
      document.removeEventListener('keydown', onKey);
      scrollLocks = Math.max(0, scrollLocks - 1);
      if (scrollLocks === 0) document.body.style.overflow = '';
      prevFocus?.focus?.();
    };
  }, [open]);
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-end sm:items-center justify-center p-0 sm:p-4">
      <div className="absolute inset-0 bg-obsidian-bg/60 backdrop-blur-sm" onClick={() => { if (dismissible) onClose(); }} />
      <div ref={boxRef} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}
        className={cx('relative w-full min-w-0 outline-none glass-surface border border-slate-200/80 dark:border-slate-700/70 shadow-pop rounded-t-3xl sm:rounded-3xl max-h-[92dvh] flex flex-col animate-dialogIn',
          wide ? 'sm:max-w-2xl' : 'sm:max-w-lg')}>
        <div className="flex items-center justify-between gap-3 px-5 sm:px-6 pt-5 pb-3">
          <h2 id={titleId} className="min-w-0 break-words font-extrabold tracking-tight text-slate-900 dark:text-white text-base">{title}</h2>
          <IconButton label={t('close')} onClick={onClose} disabled={!dismissible}><X className="w-5 h-5" /></IconButton>
        </div>
        <div className="px-5 sm:px-6 pb-5 overflow-y-auto overflow-x-hidden min-w-0">{children}</div>
        {footer && <div className="px-5 sm:px-6 py-4 border-t border-slate-100 dark:border-slate-800 flex flex-wrap justify-end gap-2">{footer}</div>}
      </div>
    </div>
  );
}

export function ConfirmDialog({ open, title, message, confirmLabel, danger, loading, onConfirm, onClose }: {
  open: boolean; title?: string; message: string; confirmLabel?: string; danger?: boolean; loading?: boolean;
  onConfirm: () => void; onClose: () => void;
}) {
  const { t } = usePrefs();
  return (
    <Dialog open={open} onClose={onClose} dismissible={!loading} title={title ?? t('areYouSure')}
      footer={<>
        <Button variant="outline" onClick={onClose} disabled={loading}>{t('cancel')}</Button>
        <Button variant={danger ? 'danger' : 'primary'} onClick={onConfirm} loading={loading}>{confirmLabel ?? t('confirm')}</Button>
      </>}>
      <div className="flex gap-3">
        <span className={cx('shrink-0 w-10 h-10 rounded-full flex items-center justify-center', danger ? 'bg-red-50 text-red-600 dark:bg-red-500/10' : 'bg-amber-50 text-amber-600 dark:bg-amber-500/10')}>
          <AlertTriangle className="w-5 h-5" />
        </span>
        <p className="text-sm leading-6 text-slate-600 dark:text-slate-300">{message}</p>
      </div>
    </Dialog>
  );
}

/* ---------------- Toasts ---------------- */
interface Toast { id: number; kind: 'success' | 'error' | 'info'; message: string }
const ToastCtx = createContext<(kind: Toast['kind'], message: string) => void>(() => {});
export const useToast = () => useContext(ToastCtx);

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const { t } = usePrefs();
  const [toasts, setToasts] = useState<Toast[]>([]);
  const idRef = useRef(0);
  const timers = useRef(new Map<number, ReturnType<typeof setTimeout>>());
  const dismiss = useCallback((id: number) => {
    const timer = timers.current.get(id);
    if (timer) { clearTimeout(timer); timers.current.delete(id); }
    setToasts((prev) => prev.filter((x) => x.id !== id));
  }, []);
  const push = useCallback((kind: Toast['kind'], message: string) => {
    const id = ++idRef.current;
    setToasts((prev) => [...prev.slice(-4), { id, kind, message }]);
    timers.current.set(id, setTimeout(() => dismiss(id), kind === 'error' ? 8000 : 4500));
  }, [dismiss]);
  useEffect(() => () => { timers.current.forEach(clearTimeout); timers.current.clear(); }, []);
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div className="fixed bottom-4 inset-x-4 sm:inset-x-auto sm:end-4 z-[60] flex flex-col gap-2 sm:w-96 pointer-events-none" aria-live="polite">
        {toasts.map((toast) => (
          <div key={toast.id} role={toast.kind === 'error' ? 'alert' : undefined} className="pointer-events-auto flex items-start gap-2.5 rounded-2xl bg-obsidian-elevated/95 backdrop-blur-md text-white px-4 py-3 shadow-pop border border-slate-700/80 animate-dialogIn">
            {toast.kind === 'success' ? <CheckCircle2 className="w-5 h-5 text-emerald-400 shrink-0" />
              : toast.kind === 'error' ? <XCircle className="w-5 h-5 text-red-400 shrink-0" />
              : <AlertTriangle className="w-5 h-5 text-amber-400 shrink-0" />}
            <p className="text-sm leading-5 break-words min-w-0 flex-1">{toast.message}</p>
            <button type="button" aria-label={t('close')} onClick={() => dismiss(toast.id)}
              className="shrink-0 p-1 rounded-lg text-slate-500 dark:text-slate-400 hover:text-white focus:outline-none focus-visible:ring-2 focus-visible:ring-electric/70">
              <X className="w-4 h-4" />
            </button>
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}

/* ---------------- States / misc ---------------- */
export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cx('w-5 h-5 animate-spin text-brand-600', className)} />;
}
export function PageLoading() {
  const { t } = usePrefs();
  return (
    <div className="space-y-4" aria-label={t('loading')}>
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        {[0, 1, 2, 3].map((i) => <div key={i} className="skeleton h-28 rounded-3xl border border-slate-200/50 dark:border-slate-800/60" />)}
      </div>
      <div className="skeleton h-72 rounded-3xl border border-slate-200/50 dark:border-slate-800/60" />
      <div className="skeleton h-40 rounded-3xl border border-slate-200/50 dark:border-slate-800/60" />
    </div>
  );
}
export function ErrorState({ message, onRetry }: { message: string; onRetry?: () => void }) {
  const { t } = usePrefs();
  return (
    <Card className="p-10 text-center">
      <XCircle className="w-10 h-10 text-red-500 mx-auto mb-3" />
      <h3 className="font-bold text-slate-900 dark:text-white">{t('errorLoading')}</h3>
      <p className="text-sm text-slate-500 dark:text-slate-400 mt-1 break-words">{message}</p>
      {onRetry && <Button variant="outline" className="mt-4" onClick={onRetry}>{t('retry')}</Button>}
    </Card>
  );
}
export function EmptyState({ title, hint, action }: { title: string; hint?: string; action?: React.ReactNode }) {
  return (
    <div className="py-12 px-6 text-center">
      <span className="inline-flex w-14 h-14 rounded-2xl bg-brand-gradient-soft ring-1 ring-brand-200/70 dark:ring-brand-500/25 items-center justify-center mb-3">
        <Inbox className="w-7 h-7 text-brand-600 dark:text-brand-300" />
      </span>
      <h3 className="font-extrabold text-slate-800 dark:text-slate-100">{title}</h3>
      {hint && <p className="text-sm text-slate-500 dark:text-slate-400 mt-1 max-w-md mx-auto">{hint}</p>}
      {action && <div className="mt-4">{action}</div>}
    </div>
  );
}

export function CopyButton({ text, label, size = 'sm', variant = 'secondary' }: { text: string; label: string; size?: 'sm' | 'md'; variant?: BtnVariant }) {
  const { t } = usePrefs(); const toast = useToast();
  const [done, setDone] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => () => { if (timer.current) clearTimeout(timer.current); }, []);
  const onCopy = async () => {
    const ok = await copyText(text);
    if (ok) {
      setDone(true); toast('success', t('copied'));
      if (timer.current) clearTimeout(timer.current);
      timer.current = setTimeout(() => setDone(false), 1800);
    } else toast('error', t('copyFailed'));
  };
  return (
    <Button variant={variant} size={size} onClick={onCopy} type="button">
      {done ? <Check className="w-4 h-4 text-emerald-500" /> : <Copy className="w-4 h-4" />}
      {label}
    </Button>
  );
}

/** Dual IP + domain link row used everywhere links appear. */
export function LinkPair({ linkIp, linkDomain, linkClassic }: { linkIp?: string | null; linkDomain?: string | null; linkClassic?: string | null }) {
  const { t } = usePrefs();
  if (!linkIp && !linkDomain && !linkClassic) return <span className="text-slate-500 dark:text-slate-400 text-sm">—</span>;
  return (
    <div className="flex flex-wrap gap-1.5">
      {linkIp && <CopyButton text={linkIp} label={t('copyIpLink')} />}
      {linkDomain && <CopyButton text={linkDomain} label={t('copyDomainLink')} />}
      {!linkDomain && linkIp && <span className="text-xs text-amber-600 dark:text-amber-400 self-center">{t('noDomainHint')}</span>}
      {linkClassic && <CopyButton text={linkClassic} label={t('copyClassicLink')} variant="ghost" />}
    </div>
  );
}

export function StatCard({ icon, label, value, sub, percent, tone }: {
  icon: React.ReactNode; label: string; value: React.ReactNode; sub?: React.ReactNode; percent?: number; tone?: string;
}) {
  const pct = percent === undefined || !isFinite(percent) ? undefined : Math.max(0, Math.min(100, percent));
  const barColor = pct === undefined ? '' : pct >= 90 ? 'bg-gradient-to-l from-red-600 to-red-500' : pct >= 75 ? 'bg-gradient-to-l from-amber-600 to-amber-500' : 'bg-brand-gradient';
  return (
    <Card className="min-w-0 p-4 sm:p-5 hover:-translate-y-0.5 hover:shadow-pop dark:hover:border-brand-500/30 transition-all duration-300">
      <div className="flex items-center justify-between gap-2">
        <span className="min-w-0 break-words text-[13px] font-bold leading-5 text-slate-500 dark:text-slate-400">{label}</span>
        <span className={cx('w-9 h-9 rounded-xl flex items-center justify-center shrink-0 ring-1 ring-inset ring-brand-200/60 dark:ring-brand-500/20', tone ?? 'bg-brand-gradient-soft text-brand-700 dark:text-brand-300')}>{icon}</span>
      </div>
      <div className="mt-2 min-w-0 break-words text-2xl font-extrabold tracking-tight text-slate-900 dark:text-white [font-variant-numeric:tabular-nums]" dir="auto" style={{ textAlign: 'start' }}>{value}</div>
      {sub && <div className="mt-1 min-w-0 break-words text-xs leading-5 text-slate-500 dark:text-slate-400">{sub}</div>}
      {pct !== undefined && (
        <div className="mt-3 h-1.5 rounded-full bg-slate-200/70 dark:bg-obsidian-bg2 overflow-hidden" role="progressbar" aria-valuenow={Math.round(pct)} aria-valuemin={0} aria-valuemax={100} aria-label={label}>
          <div className={cx('h-full rounded-full transition-all duration-700 ease-out', barColor)} style={{ width: `${pct}%` }} />
        </div>
      )}
    </Card>
  );
}

export function PageHeader({ title, sub, action }: { title: string; sub?: string; action?: React.ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-3 mb-5 animate-fadeUp">
      <div className="flex min-w-0 flex-1 items-start gap-3">
        <span aria-hidden className="mt-1 w-1.5 h-9 rounded-full bg-brand-gradient shadow-glow shrink-0" />
        <div className="min-w-0">
        <h1 className="break-words text-xl sm:text-2xl font-extrabold text-slate-900 dark:text-white tracking-tight">{title}</h1>
        {sub && <p className="text-sm text-slate-500 dark:text-slate-400 mt-1">{sub}</p>}
        </div>
      </div>
      {action && <div className="flex max-w-full flex-wrap items-center gap-2">{action}</div>}
    </div>
  );
}

/** Sortable table header cell. */
export function Th({ children, sortKey, sort, onSort, className }: {
  children: React.ReactNode; sortKey?: string;
  sort?: { key: string; dir: 1 | -1 }; onSort?: (key: string) => void; className?: string;
}) {
  const active = sortKey && sort?.key === sortKey;
  return (
    <th scope="col" aria-sort={active ? (sort!.dir === 1 ? 'ascending' : 'descending') : undefined} className={cx('px-4 py-3 text-start text-xs font-bold uppercase tracking-wide text-slate-500 dark:text-slate-400 whitespace-nowrap', className)}>
      {sortKey && onSort ? (
        <button type="button" onClick={() => onSort(sortKey)} className={cx('inline-flex items-center gap-1 hover:text-slate-700 dark:hover:text-slate-200', active && 'text-brand-600 dark:text-brand-400')}>
          {children}
          {active ? (sort!.dir === 1 ? <ArrowUp className="w-3 h-3" /> : <ArrowDown className="w-3 h-3" />) : <ArrowUpDown className="w-3 h-3 opacity-50" />}
        </button>
      ) : children}
    </th>
  );
}
export const tdCls = 'px-4 py-3.5 text-sm text-slate-700 dark:text-slate-200 whitespace-nowrap';
export const tableWrapCls = 'table-scroll relative w-full';
export const theadCls = 'border-b border-slate-200/70 dark:border-slate-800 bg-slate-50/80 dark:bg-obsidian-bg2/70';
export const rowCls = 'border-b border-slate-100/80 dark:border-slate-800/50 last:border-0 hover:bg-brand-50/60 dark:hover:bg-obsidian-elevated/50 transition-colors duration-200';

/** Shown when a refresh failed but older data is still on screen. */
export function StaleBanner({ message, onRetry }: { message: string; onRetry?: () => void }) {
  const { t } = usePrefs();
  return (
    <div role="alert" className="mb-4 flex flex-wrap items-center gap-2.5 rounded-2xl bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-amber-800 dark:text-amber-200 text-[13px] leading-6 px-4 py-3">
      <AlertTriangle className="w-4 h-4 shrink-0" />
      <span className="min-w-0 flex-1 basis-48">{t('staleData')} <span className="opacity-80 break-words">{message}</span></span>
      {onRetry && <Button size="sm" variant="outline" onClick={onRetry}>{t('retry')}</Button>}
    </div>
  );
}

/** LTR-isolated number/unit run: keeps "1.2 GB / 4 GB" and "45%" in order
 *  inside RTL text instead of letting bidi reorder them. */
export function Num({ children, className }: { children: React.ReactNode; className?: string }) {
  return <span dir="ltr" className={cx('num', className)}>{children}</span>;
}

/** Display form of a proxy link with the secret masked; copy buttons keep
 *  the real link, screenshots of the panel must not leak the secret. */
export function maskLink(link?: string | null): string {
  if (!link) return '';
  return link.replace(/([?&]secret=)[^&]+/i, '$1••••••••');
}
