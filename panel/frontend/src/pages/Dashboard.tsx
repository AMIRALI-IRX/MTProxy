import { useCallback, useEffect, useRef, useState } from 'react';
import {
  Activity, AlertTriangle, ArrowDownToLine, ArrowUpFromLine, Clock, Cpu, HardDrive,
  Info, Link2, MemoryStick, Play, RefreshCw, RotateCw, Server, Square, Users,
} from 'lucide-react';
import { Area, AreaChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { api, errMsg, wsUrl } from '../lib/api';
import { usePrefs } from '../lib/i18n';
import type { HistorySample, LinksResponse, ProxyStatus } from '../lib/types';
import { fmtBytes, fmtDate, fmtPercent, fmtRate, fmtTime, fmtUptime } from '../lib/utils';
import {
  Badge, Button, Card, CardHeader, ConfirmDialog, EmptyState, ErrorState, LinkPair,
  Num, PageHeader, PageLoading, StaleBanner, StatCard, maskLink, statusTone, useToast,
} from '../components/ui';

type ServiceAction = 'start' | 'restart' | 'stop';

export default function Dashboard({ canManage }: { canManage: boolean }) {
  const { t, lang } = usePrefs();
  const toast = useToast();
  const [status, setStatus] = useState<ProxyStatus | null>(null);
  const [links, setLinks] = useState<LinksResponse | null>(null);
  const [history, setHistory] = useState<HistorySample[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [live, setLive] = useState(false);
  const [confirm, setConfirm] = useState<ServiceAction | null>(null);
  const [acting, setActing] = useState(false);
  const wsRef = useRef<WebSocket | null>(null);
  const pollRef = useRef<number | null>(null);
  const fetchSeq = useRef(0);
  const [refreshing, setRefreshing] = useState(false);
  // net_in/net_out are cumulative counters; derive a rate from two samples.
  const prevCounters = useRef<{ at: number; inn: number; out: number } | null>(null);
  const [rates, setRates] = useState<{ inn: number | null; out: number | null }>({ inn: null, out: null });
  const noteStatus = useCallback((s: ProxyStatus) => {
    const now = Date.now();
    const prev = prevCounters.current;
    if (prev && now > prev.at) {
      const dt = (now - prev.at) / 1000;
      setRates({
        inn: s.net_in >= prev.inn ? (s.net_in - prev.inn) / dt : null,
        out: s.net_out >= prev.out ? (s.net_out - prev.out) / dt : null,
      });
    }
    prevCounters.current = { at: now, inn: s.net_in, out: s.net_out };
    setStatus(s);
  }, []);

  const fetchAll = useCallback(async (quiet = false) => {
    const mySeq = ++fetchSeq.current;
    if (!quiet) setLoading(true); else setRefreshing(true);
    try {
      const [s, l, h] = await Promise.all([
        api.get<ProxyStatus>('/proxy/status'),
        api.get<LinksResponse>('/proxy/links').catch(() => null),
        api.get<{ samples: HistorySample[] }>('/host/history?limit=120').catch(() => ({ samples: [] })),
      ]);
      if (fetchSeq.current !== mySeq) return; // a newer refresh won
      noteStatus(s); setLinks(l); setHistory(h.samples ?? []); setError(null);
    } catch (e) { if (fetchSeq.current === mySeq) setError(errMsg(e)); }
    finally { if (fetchSeq.current === mySeq) { setLoading(false); setRefreshing(false); } }
  }, [noteStatus]);

  useEffect(() => { void fetchAll(); }, [fetchAll]);

  // Live monitoring over WebSocket, REST polling fallback.
  useEffect(() => {
    let closed = false;
    let retryTimer: number | undefined;
    const startPolling = () => {
      if (pollRef.current !== null) return;
      pollRef.current = window.setInterval(() => { void fetchAll(true); }, 10000);
    };
    const stopPolling = () => {
      if (pollRef.current !== null) { clearInterval(pollRef.current); pollRef.current = null; }
    };
    const connect = () => {
      if (closed) return;
      let ws: WebSocket;
      try { ws = new WebSocket(wsUrl('/ws/monitoring')); } catch { startPolling(); return; }
      wsRef.current = ws;
      ws.onopen = () => { setLive(true); stopPolling(); };
      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(String(ev.data)) as { type?: string; data?: ProxyStatus };
          if (msg.type === 'status' && msg.data) { noteStatus(msg.data); setError(null); }
        } catch { /* ignore malformed frames */ }
      };
      ws.onclose = () => {
        setLive(false);
        if (!closed) { startPolling(); retryTimer = window.setTimeout(connect, 15000); }
      };
      ws.onerror = () => { try { ws.close(); } catch { /* noop */ } };
    };
    connect();
    // Refresh links/history occasionally even while WS is live.
    const slow = window.setInterval(() => {
      if (closed) return;
      api.get<LinksResponse>('/proxy/links').then((l) => { if (!closed) setLinks(l); }).catch(() => {});
      api.get<{ samples: HistorySample[] }>('/host/history?limit=120')
        .then((h) => { if (!closed) setHistory(h.samples ?? []); }).catch(() => {});
    }, 60000);
    return () => {
      closed = true;
      if (retryTimer) clearTimeout(retryTimer);
      clearInterval(slow); stopPolling();
      wsRef.current?.close();
    };
  }, [fetchAll, noteStatus]);

  const runAction = async () => {
    if (!confirm) return;
    setActing(true);
    try {
      const res = await api.post<{ ok: boolean; message?: string }>(`/proxy/${confirm}`);
      toast(res.ok ? 'success' : 'error', res.message || (confirm === 'start' ? t('serviceStarted') : confirm === 'restart' ? t('serviceRestarted') : t('serviceStopped')));
      setConfirm(null);
      await fetchAll(true);
    } catch (e) { toast('error', errMsg(e)); }
    finally { setActing(false); }
  };

  if (loading && !status) return <><PageHeader title={t('dashboard')} sub={t('liveMonitoring')} /><PageLoading /></>;
  if (error && !status) return <><PageHeader title={t('dashboard')} /><ErrorState message={error} onRetry={() => fetchAll()} /></>;
  if (!status) return null;

  const host = status.host;
  const chartData = history.map((s) => ({
    time: fmtTime(s.ts, lang),
    cpu: s.host_cpu !== undefined ? +s.host_cpu.toFixed(1) : undefined,
    mem: s.host_mem !== undefined ? +s.host_mem.toFixed(1) : undefined,
  }));

  return (
    <div>
      <PageHeader title={t('dashboard')} sub={t('liveMonitoring')}
        action={<>
          <Badge tone={live ? 'green' : 'amber'}>
            <span className={`w-1.5 h-1.5 rounded-full ${live ? 'bg-emerald-500 animate-pulse' : 'bg-amber-500'}`} />
            {live ? t('live') : t('polling')}
          </Badge>
          <Button variant="outline" size="sm" loading={refreshing} onClick={() => fetchAll(true)}><RefreshCw className="w-4 h-4" />{t('refresh')}</Button>
        </>} />
      {error && status && <StaleBanner message={error} onRetry={() => fetchAll(true)} />}

      {/* Service status + controls */}
      <Card className="p-5 mb-4">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-4 min-w-0">
            <span className={`w-12 h-12 rounded-2xl flex items-center justify-center shrink-0 ${status.running ? 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/10 dark:text-emerald-400' : 'bg-red-50 text-red-600 dark:bg-red-500/10 dark:text-red-400'}`}>
              <Server className="w-6 h-6" />
            </span>
            <div className="min-w-0">
              <div className="flex items-center gap-2 flex-wrap">
                <h2 className="font-bold text-slate-900 dark:text-white">{t('serviceStatus')}</h2>
                <Badge tone={status.running ? 'green' : 'red'}>{status.running ? t('running') : t('stopped')}</Badge>
                {status.version && <Badge tone="slate">{t('version')} <span dir="ltr">{status.version}</span></Badge>}
              </div>
              <p className="text-[13px] leading-5 text-slate-500 dark:text-slate-400 mt-0.5 break-words">
                <Num>{status.container || 'mtproxy'}</Num>
                {host?.cpu_model ? <> · <Num>{host.cpu_model}</Num></> : null}
                {host?.cores ? <> · <Num>{host.cores}</Num> {t('cores')}</> : null}
                {host?.kernel ? <> · {t('kernel')} <Num>{host.kernel}</Num></> : null}
                {status.nodes_total !== undefined
                  ? <> · {t('online')}: <Num>{status.nodes_online ?? 0}/{status.nodes_total}</Num></> : null}
              </p>
            </div>
          </div>
          {canManage && (
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="secondary" disabled={status.running} onClick={() => setConfirm('start')}><Play className="w-4 h-4" />{t('start')}</Button>
              <Button size="sm" variant="secondary" onClick={() => setConfirm('restart')}><RotateCw className="w-4 h-4" />{t('restart')}</Button>
              <Button size="sm" variant="danger" disabled={!status.running} onClick={() => setConfirm('stop')}><Square className="w-4 h-4" />{t('stop')}</Button>
            </div>
          )}
        </div>
      </Card>

      {/* Stat cards */}
      <div className="grid grid-cols-2 xl:grid-cols-4 gap-3 sm:gap-4 mb-4">
        <StatCard icon={<Cpu className="w-5 h-5" />} label={t('cpu')} value={fmtPercent(host?.cpu_percent)}
          sub={`${t('containerCpu')}: ${fmtPercent(status.cpu)}`} percent={host?.cpu_percent} />
        <StatCard icon={<MemoryStick className="w-5 h-5" />} label={t('ram')} value={fmtPercent(host?.mem_percent)}
          sub={`${fmtBytes(host?.mem_used)} ${t('ofTotal')} ${fmtBytes(host?.mem_total)}`} percent={host?.mem_percent}
          tone="bg-violet-50 text-violet-700 dark:bg-violet-500/10 dark:text-violet-300" />
        <StatCard icon={<HardDrive className="w-5 h-5" />} label={t('disk')} value={fmtPercent(host?.disk_percent)}
          sub={`${fmtBytes(host?.disk_used)} ${t('ofTotal')} ${fmtBytes(host?.disk_total)}`} percent={host?.disk_percent}
          tone="bg-sky-50 text-sky-700 dark:bg-sky-500/10 dark:text-sky-300" />
        <StatCard icon={<Clock className="w-5 h-5" />} label={t('uptime')} value={<span className="text-lg sm:text-2xl">{fmtUptime(host?.uptime_seconds, lang)}</span>}
          sub={<>{t('containerMem')}: <Num>{fmtPercent(status.mem)}</Num></>}
          tone="bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-300" />
        <StatCard icon={<ArrowDownToLine className="w-5 h-5" />} label={t('download')} value={<Num>{fmtRate(rates.inn)}</Num>}
          sub={<>{t('totalDownload')}: <Num>{fmtBytes(status.net_in)}</Num></>}
          tone="bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300" />
        <StatCard icon={<ArrowUpFromLine className="w-5 h-5" />} label={t('upload')} value={<Num>{fmtRate(rates.out)}</Num>}
          sub={<>{t('totalUpload')}: <Num>{fmtBytes(status.net_out)}</Num></>}
          tone="bg-rose-50 text-rose-700 dark:bg-rose-500/10 dark:text-rose-300" />
        <StatCard icon={<Users className="w-5 h-5" />} label={t('activeProxies')} value={status.active_proxies}
          sub={`${t('totalProxies')}: ${status.total_proxies}`} />
        <StatCard icon={<Activity className="w-5 h-5" />} label={t('inactiveProxies')}
          value={Math.max(0, status.total_proxies - status.active_proxies)}
          sub={status.attention?.length ? `${status.attention.length} ${t('needsAttention')}` : t('allGood')}
          tone="bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300" />
      </div>

      <div className="grid lg:grid-cols-3 gap-4 mb-4">
        {/* Load chart */}
        <Card className="min-w-0 lg:col-span-2">
          <CardHeader title={t('loadHistory')} sub={`${t('hostCpu')} / ${t('hostMem')} (%)`} />
          <div className="min-w-0 overflow-hidden px-2 pb-4 h-64" dir="ltr">
            {chartData.length === 0 ? <EmptyState title={t('noData')} /> : (
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={chartData} margin={{ top: 8, right: 16, left: -12, bottom: 0 }}>
                  <defs>
                    <linearGradient id="cpuFill" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="#398BFF" stopOpacity={0.35} /><stop offset="100%" stopColor="#398BFF" stopOpacity={0.02} />
                    </linearGradient>
                    <linearGradient id="memFill" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="#8b5cf6" stopOpacity={0.35} /><stop offset="100%" stopColor="#8b5cf6" stopOpacity={0.02} />
                    </linearGradient>
                  </defs>
                  <CartesianGrid strokeDasharray="3 3" stroke="#8193B2" strokeOpacity={0.18} />
                  <XAxis dataKey="time" tickLine={false} axisLine={false} minTickGap={40} />
                  <YAxis domain={[0, 100]} tickLine={false} axisLine={false} tickFormatter={(v: number) => `${v}%`} />
                  <Tooltip formatter={(v: number, name: string) => [`${v}%`, name]}
                    contentStyle={{ borderRadius: 14, border: '1px solid var(--chart-tooltip-border)', background: 'var(--chart-tooltip-bg)', color: 'var(--chart-tooltip-text)', fontSize: 12, boxShadow: '0 18px 40px -16px rgba(2,8,30,.45)' }} />
                  <Legend wrapperStyle={{ fontSize: 12 }} />
                  <Area type="monotone" dataKey="cpu" name={t('hostCpu')} stroke="#398BFF" strokeWidth={2} fill="url(#cpuFill)" connectNulls />
                  <Area type="monotone" dataKey="mem" name={t('hostMem')} stroke="#8b5cf6" strokeWidth={2} fill="url(#memFill)" connectNulls />
                </AreaChart>
              </ResponsiveContainer>
            )}
          </div>
        </Card>

        {/* Needs attention */}
        <Card>
          <CardHeader title={<span className="inline-flex items-center gap-2"><AlertTriangle className="w-4 h-4 text-amber-500" />{t('needsAttention')}</span>} />
          <div className="px-5 pb-5">
            {!status.attention?.length ? (
              <p className="text-sm text-slate-500 dark:text-slate-400 py-6 text-center">{t('allGood')}</p>
            ) : (
              <ul className="divide-y divide-slate-50 dark:divide-slate-800">
                {status.attention.map((a) => (
                  <li key={a.id} className="py-3 flex items-center justify-between gap-3">
                    <div className="min-w-0">
                      <div className="text-sm font-medium text-slate-800 dark:text-slate-100 truncate">{a.name}</div>
                      <div className="text-xs text-slate-500 dark:text-slate-400">{a.expires_at ? `${t('expiresAt')}: ${fmtDate(a.expires_at, lang)}` : t('noExpiry')}</div>
                    </div>
                    <Badge tone={statusTone(a.status)}>{t((['active', 'suspended', 'expired', 'inactive'].includes(a.status) ? a.status : 'unknown') as 'active')}</Badge>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </Card>
      </div>

      {/* Connection links */}
      <Card>
        <CardHeader title={<span className="inline-flex items-center gap-2"><Link2 className="w-4 h-4 text-brand-600" />{t('connectionLinks')}</span>}
          sub={t('connectionLinksHint')}
          action={links ? <Badge tone="slate">{t('secretCount')}: {links.secret_count ?? links.links.length}</Badge> : undefined} />
        <div className="px-5 pb-5">
          {links && links.links.length > 0 && !links.links.some((l) => l.secure_domain) && (
            <div className="mb-4 flex gap-2.5 rounded-xl bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-amber-800 dark:text-amber-200 text-[13px] px-4 py-3">
              <Info className="w-4 h-4 shrink-0 mt-0.5" /><span>{t('noDomainHint')}</span>
            </div>
          )}
          {!links?.links?.length ? <EmptyState title={t('noLinks')} /> : (
            <ul className="space-y-3">
              {links.links.map((l) => (
                <li key={l.index} className="rounded-2xl border border-slate-100 dark:border-slate-800 p-4">
                  <div className="flex flex-wrap items-center justify-between gap-3">
                    <div className="min-w-0">
                      <div className="text-sm font-semibold text-slate-800 dark:text-slate-100">
                        <Num>#{l.index}</Num>{l.node_name ? <> · {l.node_name}</> : null}
                        {l.port ? <> · {t('port')} <Num>{l.port}</Num></> : null}
                      </div>
                      <div className="text-xs text-slate-500 dark:text-slate-400 truncate max-w-[420px]" dir="ltr" style={{ textAlign: 'start' }}>{maskLink(l.secure_domain || l.secure_ip || l.secure)}</div>
                    </div>
                    <LinkPair linkIp={l.secure_ip} linkDomain={l.secure_domain} linkClassic={l.classic} />
                  </div>
                </li>
              ))}
            </ul>
          )}
          <p className="mt-4 flex gap-2 text-xs leading-5 text-slate-500 dark:text-slate-400">
            <Info className="w-3.5 h-3.5 shrink-0 mt-0.5" />{t('trafficNote')}
          </p>
        </div>
      </Card>

      <ConfirmDialog open={confirm !== null} danger={confirm === 'stop'} loading={acting}
        message={confirm === 'start' ? t('startConfirm') : confirm === 'restart' ? t('restartConfirm') : t('stopConfirm')}
        confirmLabel={confirm === 'start' ? t('start') : confirm === 'restart' ? t('restart') : t('stop')}
        onConfirm={runAction} onClose={() => setConfirm(null)} />
    </div>
  );
}
