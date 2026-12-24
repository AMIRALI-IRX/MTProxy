import { Suspense, lazy, useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity, Archive, Gauge, HeartPulse, Languages, LogOut, Menu, Moon, Network,
  PanelLeft, ScrollText, Search, Server, Settings as SettingsIcon, Sun, Tag, UserCircle, Users, X,
} from 'lucide-react';
import { ApiError, api, errMsg, setCsrf, setUnauthorizedHandler } from './lib/api';
import { usePrefs, type TKey } from './lib/i18n';
import type { User } from './lib/types';
import { cx } from './lib/utils';
import { BrandLogo, Button, Dialog, ErrorState, IconButton, Input, PageLoading, Spinner, useToast } from './components/ui';
import { BrandLinks, useBranding } from './components/BrandLinks';
import Login from './pages/Login';
const Dashboard = lazy(() => import('./pages/Dashboard'));
const Proxies = lazy(() => import('./pages/Proxies'));
const Nodes = lazy(() => import('./pages/Nodes'));
const Sponsored = lazy(() => import('./pages/Sponsored'));
const Traffic = lazy(() => import('./pages/Traffic'));
const Admins = lazy(() => import('./pages/Admins'));
const Settings = lazy(() => import('./pages/Settings'));
const Backups = lazy(() => import('./pages/Backups'));
const Logs = lazy(() => import('./pages/Logs'));
const Ports = lazy(() => import('./pages/Ports'));
const Health = lazy(() => import('./pages/Health'));
const Account = lazy(() => import('./pages/Account'));

type Page = 'dashboard' | 'proxies' | 'nodes' | 'sponsored' | 'traffic' | 'admins' | 'settings'
  | 'backups' | 'logs' | 'ports' | 'health' | 'account';

interface NavItem { page: Page; label: TKey; icon: React.ReactNode; permission?: string; group?: TKey }

const NAV: NavItem[] = [
  { page: 'dashboard', label: 'dashboard', icon: <Gauge className="w-5 h-5" />, permission: 'monitoring.view' },
  { page: 'proxies', label: 'navProxies', icon: <Network className="w-5 h-5" />, permission: 'proxies.view', group: 'navGroupManage' },
  { page: 'nodes', label: 'navNodes', icon: <Server className="w-5 h-5" />, permission: 'nodes.view', group: 'navGroupManage' },
  { page: 'sponsored', label: 'navSponsored', icon: <Tag className="w-5 h-5" />, permission: 'sponsored.manage', group: 'navGroupManage' },
  { page: 'traffic', label: 'traffic', icon: <Activity className="w-5 h-5" />, permission: 'traffic.view', group: 'navGroupManage' },
  { page: 'ports', label: 'navPorts', icon: <Network className="w-5 h-5 rotate-90" />, permission: 'monitoring.view', group: 'navGroupManage' },
  { page: 'admins', label: 'admins', icon: <Users className="w-5 h-5" />, permission: 'admins.manage', group: 'navGroupSystem' },
  { page: 'backups', label: 'backups', icon: <Archive className="w-5 h-5" />, permission: 'backups.manage', group: 'navGroupSystem' },
  { page: 'logs', label: 'logsAudit', icon: <ScrollText className="w-5 h-5" />, permission: 'monitoring.view', group: 'navGroupSystem' },
  { page: 'health', label: 'health', icon: <HeartPulse className="w-5 h-5" />, permission: 'monitoring.view', group: 'navGroupSystem' },
  { page: 'settings', label: 'settings', icon: <SettingsIcon className="w-5 h-5" />, permission: 'settings.manage', group: 'navGroupSystem' },
  { page: 'account', label: 'myAccount', icon: <UserCircle className="w-5 h-5" />, group: 'navGroupSystem' },
];

const PAGE_TITLES: Record<Page, TKey> = {
  dashboard: 'dashboard', proxies: 'proxies', nodes: 'nodes', sponsored: 'sponsored',
  traffic: 'traffic', admins: 'admins', settings: 'settings', backups: 'backups',
  logs: 'logsAudit', ports: 'ports', health: 'health', account: 'myAccount',
};

export default function App() {
  const { t, lang, setLang, theme, setTheme } = usePrefs();
  const branding = useBranding();
  const toast = useToast();
  const [user, setUser] = useState<User | null>(null);
  const [booting, setBooting] = useState(true);
  const [page, setPage] = useState<Page>('dashboard');
  const [drawer, setDrawer] = useState(false);
  const [bootError, setBootError] = useState<string | null>(null);
  const [loggingOut, setLoggingOut] = useState(false);
  const [collapsed, setCollapsed] = useState(() => {
    try { return localStorage.getItem('mtproxy-sidebar-collapsed') === '1'; } catch { return false; }
  });
  const toggleCollapsed = () => setCollapsed((v) => {
    try { localStorage.setItem('mtproxy-sidebar-collapsed', v ? '0' : '1'); } catch { /* ignore */ }
    return !v;
  });
  const [palette, setPalette] = useState(false);
  const [paletteQuery, setPaletteQuery] = useState('');
  const [paletteIndex, setPaletteIndex] = useState(0);

  const signOutLocal = useCallback(() => { setUser(null); setCsrf(''); setPage('dashboard'); }, []);

  useEffect(() => {
    setUnauthorizedHandler(() => { signOutLocal(); });
    return () => setUnauthorizedHandler(null);
  }, [signOutLocal]);

  const boot = useCallback(() => {
    setBooting(true); setBootError(null);
    api.get<{ user: User; csrf_token: string }>('/auth/me')
      .then((res) => { setCsrf(res.csrf_token); setUser(res.user); })
      .catch((e) => {
        setUser(null);
        // A dead session goes to login; a network/server failure must not
        // masquerade as "signed out" — offer a retry instead.
        if (!(e instanceof ApiError) || (e.status !== 401 && e.status !== 403)) {
          setBootError(errMsg(e));
        }
      })
      .finally(() => setBooting(false));
  }, []);
  useEffect(() => { boot(); }, [boot]);

  const has = useCallback((perm?: string) => !perm || (user?.permissions ?? []).includes(perm), [user]);
  const visibleNav = useMemo(() => NAV.filter((n) => has(n.permission)), [has]);

  useEffect(() => {
    if (user && !visibleNav.some((n) => n.page === page)) {
      setPage(visibleNav[0]?.page ?? 'account');
    }
  }, [user, visibleNav, page]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!user) return;
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setPaletteQuery('');
        setPalette((v) => !v);
      }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [user]);

  useEffect(() => {
    document.title = user ? `${t(PAGE_TITLES[page])} · ${t('appName')}` : t('appName');
  }, [t, page, user]);

  const logout = async () => {
    if (loggingOut) return;
    setLoggingOut(true);
    try { await api.post('/auth/logout'); } catch { /* session may already be gone */ }
    setLoggingOut(false);
    signOutLocal();
    toast('info', t('logout'));
  };

  // Mobile drawer: Escape closes, page scroll locks while it is open.
  useEffect(() => {
    if (!drawer) return;
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setDrawer(false); };
    document.addEventListener('keydown', onKey);
    const prev = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => { document.removeEventListener('keydown', onKey); document.body.style.overflow = prev; };
  }, [drawer]);

  if (booting) {
    return (
      <div className="min-h-dvh flex flex-col items-center justify-center gap-4">
        <BrandLogo className="w-16 h-16 drop-shadow-[0_10px_28px_rgba(37,99,255,.45)] animate-fadeUp" />
        <Spinner className="w-6 h-6" />
        <span className="text-sm text-slate-500">{t('loading')}</span>
      </div>
    );
  }

  if (!user && bootError) {
    return (
      <div className="min-h-dvh flex items-center justify-center px-4">
        <div className="w-full max-w-md">
          <ErrorState message={bootError} onRetry={boot} />
        </div>
      </div>
    );
  }
  if (!user) return <Login onLogin={(u) => { setUser(u); setPage('dashboard'); }} />;

  const go = (p: Page) => { setPage(p); setDrawer(false); };

  const renderSidebar = (mini: boolean) => (
    <div className="flex h-full min-h-0 flex-col overflow-hidden">
      <div className={cx('flex items-center gap-3 h-[72px] border-b border-slate-200/60 dark:border-slate-800/80 shrink-0', mini ? 'justify-center px-2' : 'px-5')}>
        <BrandLogo className="w-11 h-11 shrink-0 drop-shadow-[0_6px_18px_rgba(37,99,255,.45)]" />
        {!mini && (
          <div className="min-w-0 flex-1">
            <div className="font-extrabold tracking-tight text-slate-900 dark:text-white leading-tight truncate">{t('appName')}</div>
            <div className="text-xs text-slate-500 dark:text-slate-400 truncate">{t('tagline')}</div>
          </div>
        )}
        {!mini && (
          <IconButton label={t('close')} className="lg:hidden" onClick={() => setDrawer(false)}>
            <X className="w-5 h-5" />
          </IconButton>
        )}
      </div>
      <nav className={cx('min-h-0 flex-1 overflow-y-auto overflow-x-hidden py-3 space-y-1', mini ? 'px-2' : 'p-3')} aria-label={t('menu')}>
        {visibleNav.map((item, idx) => {
          const showGroup = !mini && item.group && item.group !== visibleNav[idx - 1]?.group;
          return (
            <div key={item.page}>
              {showGroup && (
                <div className="px-3.5 pt-3 pb-1 text-[11px] font-extrabold tracking-wide text-slate-500 dark:text-slate-500 uppercase">
                  {t(item.group!)}
                </div>
              )}
              <button onClick={() => go(item.page)} aria-current={page === item.page ? 'page' : undefined}
                aria-label={t(item.label)} title={mini ? t(item.label) : undefined}
                className={cx('group relative w-full flex items-center rounded-2xl text-sm font-semibold transition-all duration-300 text-start overflow-hidden',
                  mini ? 'justify-center px-0 py-3' : 'gap-3 px-3.5 py-2.5',
                  page === item.page
                    ? 'bg-brand-gradient text-white shadow-glow'
                    : 'text-slate-600 dark:text-slate-300 hover:bg-brand-50 dark:hover:bg-obsidian-elevated hover:text-brand-700 dark:hover:text-brand-200')}>
                {page === item.page && !mini && (
                  <span aria-hidden className="absolute start-0 inset-y-2 w-1 rounded-full bg-white/85 shadow-[0_0_10px_rgba(34,211,238,.9)]" />
                )}
                <span className={cx('shrink-0 transition-transform duration-300 group-hover:scale-110',
                  page === item.page && 'drop-shadow-[0_2px_6px_rgba(5,20,60,.45)]')}>{item.icon}</span>
                {!mini && <span className="truncate">{t(item.label)}</span>}
                {page === item.page && !mini && (
                  <span aria-hidden className="ms-auto w-1.5 h-1.5 rounded-full bg-polar animate-orbitPulse shrink-0" />
                )}
              </button>
            </div>
          );
        })}
      </nav>
      {/* Footer is pinned to the bottom (mt-auto); only the nav scrolls. */}
      <div className={cx('mt-auto shrink-0 border-t border-slate-200/60 bg-white/40 dark:border-slate-800/80 dark:bg-obsidian-sidebar/60', mini ? 'p-2' : 'p-3')}>
        <button onClick={() => go('account')} aria-label={t('myAccount')} title={mini ? user.username : undefined}
          className={cx('w-full flex items-center rounded-2xl hover:bg-brand-50 dark:hover:bg-obsidian-elevated transition-all duration-200 text-start',
            mini ? 'justify-center px-0 py-2' : 'gap-3 px-3 py-2')}>
          <span className="w-9 h-9 rounded-xl bg-brand-gradient text-white font-extrabold flex items-center justify-center uppercase shrink-0 shadow-glow">
            {(user.username || '?').slice(0, 1)}
          </span>
          {!mini && (
            <span className="min-w-0 flex-1">
              <span className="block text-sm font-semibold text-slate-800 dark:text-slate-100 truncate" dir="ltr" style={{ textAlign: 'start' }}>{user.username}</span>
              <span className="block text-xs text-slate-500 dark:text-slate-400 truncate">
                {t((['super_admin', 'admin', 'operator', 'read_only'].includes(user.role) ? user.role : 'admin') as TKey)}
              </span>
            </span>
          )}
        </button>
        <button onClick={logout} aria-label={t('logout')} title={mini ? t('logout') : undefined}
          className={cx('w-full flex items-center rounded-2xl text-sm font-semibold text-red-600 dark:text-red-400 hover:bg-red-50 dark:hover:bg-red-500/10 transition-all duration-200 text-start',
            mini ? 'justify-center px-0 py-2.5' : 'gap-3 px-3.5 py-2.5')}>
          <LogOut className="w-5 h-5 shrink-0" />{!mini && <span className="truncate">{t('logout')}</span>}
        </button>
        <div className={cx('mt-1 flex items-center gap-2 border-t border-slate-200/50 pt-2 dark:border-slate-800/70',
          mini ? 'flex-col justify-center' : 'justify-between px-1')}>
          {/* Expanded: icon + label. Collapsed: icon only, centred, tooltip. */}
          <BrandLinks withLabels={!mini} className={mini ? 'justify-center' : ''} />
          {branding.version && !mini && (
            <span className="shrink-0 truncate text-[11px] font-semibold text-slate-500 dark:text-slate-400">
              {t('panelVersion')} <span dir="ltr" className="num">{branding.version}</span>
            </span>
          )}
          {branding.version && mini && (
            <span dir="ltr" title={`${t('panelVersion')} ${branding.version}`}
              className="num max-w-full truncate text-[10px] font-semibold text-slate-500 dark:text-slate-400">
              {branding.version}
            </span>
          )}
        </div>
      </div>
    </div>
  );

  const currentLabel = PAGE_TITLES[page];

  return (
    <div className="min-h-dvh">
      {/* Desktop sidebar */}
      <aside className={cx('hidden lg:block fixed inset-y-0 start-0 bg-white/75 dark:bg-obsidian-sidebar/90 backdrop-blur-xl border-e border-slate-200/70 dark:border-slate-800/90 shadow-[12px_0_40px_-24px_rgba(10,40,110,.35)] rtl:shadow-[-12px_0_40px_-24px_rgba(10,40,110,.35)] z-40 transition-[width] duration-300 ease-out',
        collapsed ? 'w-20' : 'w-64')}>
        {renderSidebar(collapsed)}
      </aside>
      {/* Mobile drawer */}
      {drawer && (
        <div className="lg:hidden fixed inset-0 z-50">
          <div className="absolute inset-0 bg-obsidian-bg/60 backdrop-blur-sm" onClick={() => setDrawer(false)} />
          <aside className="absolute inset-y-0 start-0 w-72 max-w-[85vw] bg-white/90 dark:bg-obsidian-sidebar/95 backdrop-blur-xl border-e border-slate-200/70 dark:border-slate-800 shadow-pop animate-dialogIn">
            {renderSidebar(false)}
          </aside>
        </div>
      )}

      <div className={cx('min-w-0 transition-[padding] duration-300 ease-out', collapsed ? 'lg:ps-20' : 'lg:ps-64')}>
        <header className="sticky top-0 z-30 h-16 bg-white/70 dark:bg-obsidian-bg2/75 backdrop-blur-xl border-b border-slate-200/70 dark:border-slate-800/80 shadow-[0_10px_30px_-22px_rgba(10,40,110,.45)]">
          <div className="h-full px-4 sm:px-6 flex items-center gap-2 max-w-[1400px] mx-auto">
            <IconButton label={t('menu')} className="lg:hidden" onClick={() => setDrawer(true)} aria-expanded={drawer}>
              <Menu className="w-5 h-5" />
            </IconButton>
            <IconButton label={collapsed ? t('expandSidebar') : t('collapseSidebar')}
              className="hidden lg:inline-flex" onClick={toggleCollapsed} aria-expanded={!collapsed}>
              <PanelLeft className={cx('w-5 h-5 transition-transform duration-300', collapsed && 'rotate-180 rtl:-rotate-180')} />
            </IconButton>
            <h2 className="min-w-0 font-extrabold tracking-tight text-slate-900 dark:text-white truncate flex-1">{t(currentLabel)}</h2>
            <button type="button" onClick={() => { setPaletteQuery(''); setPalette(true); }}
              aria-label={t('commandSearch')} title={`${t('commandSearch')} (Ctrl+K)`}
              className="hidden sm:inline-flex items-center gap-2 h-9 px-3 rounded-xl border border-slate-200/80 dark:border-slate-700/80 text-[13px] font-semibold text-slate-500 dark:text-slate-400 hover:text-brand-700 dark:hover:text-brand-300 hover:bg-brand-50 dark:hover:bg-obsidian-elevated transition-all focus:outline-none focus-visible:ring-2 focus-visible:ring-electric/70">
              <Search className="w-4 h-4" />
              <span className="hidden md:inline">{t('search')}</span>
              <kbd dir="ltr" className="hidden md:inline text-[10px] font-bold bg-slate-100 dark:bg-obsidian-elevated border border-slate-200 dark:border-slate-700 rounded-md px-1.5 py-0.5">Ctrl K</kbd>
            </button>
            <IconButton label={t('commandSearch')} className="sm:hidden" onClick={() => { setPaletteQuery(''); setPalette(true); }}>
              <Search className="w-5 h-5" />
            </IconButton>
            <IconButton label={t('language')} onClick={() => setLang(lang === 'fa' ? 'en' : 'fa')}>
              <span className="flex items-center gap-1 text-xs font-bold">
                <Languages className="w-5 h-5" />{lang === 'fa' ? 'EN' : 'فا'}
              </span>
            </IconButton>
            <IconButton label={theme === 'dark' ? t('lightMode') : t('darkMode')}
              onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}>
              {theme === 'dark' ? <Sun className="w-5 h-5" /> : <Moon className="w-5 h-5" />}
            </IconButton>
            <IconButton label={t('logout')} onClick={logout} className="!text-red-500 hover:!bg-red-50 dark:hover:!bg-red-500/10">
              <LogOut className="w-5 h-5" />
            </IconButton>
          </div>
        </header>

        <main id="main-content" className="min-w-0 w-full px-4 sm:px-6 py-6 max-w-[1400px] mx-auto">
          <Suspense fallback={<PageLoading />}>
          {page === 'dashboard' && <Dashboard canManage={has('proxies.manage')} />}
          {page === 'proxies' && <Proxies canManage={has('proxies.manage')} />}
          {page === 'nodes' && <Nodes canManage={has('nodes.manage')} />}
          {page === 'sponsored' && <Sponsored />}
          {page === 'traffic' && <Traffic />}
          {page === 'admins' && <Admins me={user} />}
          {page === 'settings' && <Settings onGoSponsored={has('sponsored.manage') ? () => go('sponsored') : undefined} />}
          {page === 'backups' && <Backups />}
          {page === 'logs' && <Logs canAudit={has('audit.view')} />}
          {page === 'ports' && <Ports />}
          {page === 'health' && <Health />}
          {page === 'account' && (
            <Account me={user} onUserChange={setUser} onSignedOut={signOutLocal} />
          )}
          </Suspense>
        </main>
      </div>

      <Dialog open={palette} onClose={() => setPalette(false)} title={t('commandSearch')}>
        <div className="relative mb-3">
          <Search className="w-[18px] h-[18px] absolute start-3.5 top-1/2 -translate-y-1/2 text-slate-500 dark:text-slate-400" />
          <Input autoFocus value={paletteQuery}
            onChange={(e) => { setPaletteQuery(e.target.value); setPaletteIndex(0); }}
            placeholder={t('commandSearch')} className="ps-10" aria-label={t('commandSearch')}
            onKeyDown={(e) => {
              const q = paletteQuery.trim().toLowerCase();
              const items = visibleNav.filter((n) =>
                t(n.label).toLowerCase().includes(q) || t(PAGE_TITLES[n.page]).toLowerCase().includes(q));
              if (e.key === 'ArrowDown') { e.preventDefault(); setPaletteIndex((i) => Math.max(0, Math.min(i + 1, items.length - 1))); }
              else if (e.key === 'ArrowUp') { e.preventDefault(); setPaletteIndex((i) => Math.max(0, Math.min(i - 1, items.length - 1))); }
              else if (e.key === 'Enter' && items[Math.min(paletteIndex, items.length - 1)]) {
                setPalette(false); go(items[Math.min(paletteIndex, items.length - 1)].page);
              }
            }} />
        </div>
        <div className="space-y-1 max-h-[50dvh] overflow-y-auto" role="listbox" aria-label={t('menu')}>
          {visibleNav
            .filter((n) => { const q = paletteQuery.trim().toLowerCase();
              return t(n.label).toLowerCase().includes(q) || t(PAGE_TITLES[n.page]).toLowerCase().includes(q); })
            .map((item, idx) => (
              <button key={item.page} type="button" role="option" aria-selected={idx === paletteIndex}
                onMouseEnter={() => setPaletteIndex(idx)}
                onClick={() => { setPalette(false); go(item.page); }}
                className={cx('w-full flex items-center gap-3 px-3.5 py-2.5 rounded-2xl text-sm font-semibold text-start text-slate-700 dark:text-slate-200 hover:bg-brand-50 dark:hover:bg-obsidian-elevated focus:outline-none focus-visible:ring-2 focus-visible:ring-electric/70 transition-colors',
                  idx === paletteIndex && 'bg-brand-50 dark:bg-obsidian-elevated')}>
                <span className="text-brand-600 dark:text-brand-300">{item.icon}</span>
                {t(item.label)}
              </button>
            ))}
          {visibleNav.every((n) => { const q = paletteQuery.trim().toLowerCase();
              return !t(n.label).toLowerCase().includes(q) && !t(PAGE_TITLES[n.page]).toLowerCase().includes(q); }) && (
            <p className="text-sm text-slate-500 dark:text-slate-400 text-center py-6">{t('noResults')}</p>
          )}
        </div>
      </Dialog>
    </div>
  );
}
