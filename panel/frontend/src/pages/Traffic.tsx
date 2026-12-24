import { useMemo, useState } from 'react';
import { ArrowDownToLine, ArrowUpFromLine, Download, Info, RefreshCw } from 'lucide-react';
import { Area, AreaChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { api, downloadFile, errMsg } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs } from '../lib/i18n';
import type { HistorySample, Subscription } from '../lib/types';
import { cx, fmtBytes, fmtRate, fmtTime } from '../lib/utils';
import {
  Button, Card, CardHeader, EmptyState, ErrorState, Num, PageHeader, PageLoading, StaleBanner, StatCard,
  rowCls, tableWrapCls, tdCls, theadCls, Th, useToast,
} from '../components/ui';

const RANGES = [1, 6, 24] as const;

export default function Traffic() {
  const { t, lang } = usePrefs();
  const toast = useToast();
  const [hours, setHours] = useState<number>(24);
  const [exporting, setExporting] = useState(false);

  // History samples are cumulative counters; derive per-interval deltas within range.
  const history = useAsync(
    () => api.get<{ samples: HistorySample[] }>('/traffic/history?limit=2000'), []);
  const subs = useAsync(
    () => api.get<{ subscriptions: Subscription[] }>('/subscriptions'), []);
  const perProxy = useAsync(async () => {
    const list = subs.data?.subscriptions ?? [];
    const rows = await Promise.all(list.slice(0, 32).map(async (s) => {
      try {
        const r = await api.get<{ totals: { in: number; out: number } }>(`/subscriptions/${s.id}/traffic?hours=24`);
        return { sub: s, in: r.totals?.in ?? 0, out: r.totals?.out ?? 0 };
      } catch { return { sub: s, in: null as number | null, out: null as number | null }; }
    }));
    return rows.sort((a, b) => ((b.in ?? -1) + (b.out ?? -1)) - ((a.in ?? -1) + (a.out ?? -1)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [(subs.data?.subscriptions ?? []).map((s) => s.id).join(',')]);

  const { chart, totalIn, totalOut } = useMemo(() => {
    const samples = [...(history.data?.samples ?? [])].sort((a, b) => a.ts.localeCompare(b.ts));
    const cutoff = Date.now() - hours * 3600_000;
    const firstIn = samples.findIndex((s) => new Date(s.ts).getTime() >= cutoff);
    const inRange = firstIn === -1 ? [] : samples.slice(Math.max(0, firstIn - 1));
    let ti = 0, to = 0;
    const points: { time: string; in: number; out: number }[] = [];
    for (let i = 1; i < inRange.length; i++) {
      const prev = inRange[i - 1], cur = inRange[i];
      // Counter reset (container restart) → count current value as the delta.
      const din = (cur.net_in ?? 0) >= (prev.net_in ?? 0) ? (cur.net_in ?? 0) - (prev.net_in ?? 0) : (cur.net_in ?? 0);
      const dout = (cur.net_out ?? 0) >= (prev.net_out ?? 0) ? (cur.net_out ?? 0) - (prev.net_out ?? 0) : (cur.net_out ?? 0);
      ti += din; to += dout;
      points.push({ time: fmtTime(cur.ts, lang), in: din, out: dout });
    }
    return { chart: points, totalIn: ti, totalOut: to };
  }, [history.data, hours, lang]);

  const exportCsv = async () => {
    setExporting(true);
    try { await downloadFile(`/traffic/export.csv?hours=${hours}`, 'traffic.csv'); }
    catch (e) { toast('error', errMsg(e)); }
    finally { setExporting(false); }
  };

  if (history.loading && !history.data) return <><PageHeader title={t('traffic')} sub={t('trafficSub')} /><PageLoading /></>;
  if (history.error && !history.data) return <><PageHeader title={t('traffic')} /><ErrorState message={history.error} onRetry={() => history.reload()} /></>;

  const rangeLabel = (h: number) => h === 1 ? t('lastHour') : h === 6 ? t('last6Hours') : t('last24Hours');
  const sortedSamples = [...(history.data?.samples ?? [])].sort((a, b) => a.ts.localeCompare(b.ts));
  const lastSample = sortedSamples[sortedSamples.length - 1];
  const prevSample = sortedSamples[sortedSamples.length - 2];
  const liveRate = (key: 'net_in' | 'net_out') => {
    if (!lastSample || !prevSample) return null;
    // A stale last sample is not a live rate.
    if (Date.now() - new Date(lastSample.ts).getTime() > 10 * 60_000) return null;
    const dt = (new Date(lastSample.ts).getTime() - new Date(prevSample.ts).getTime()) / 1000;
    if (!(dt > 0)) return null;
    const delta = (lastSample[key] ?? 0) >= (prevSample[key] ?? 0)
      ? (lastSample[key] ?? 0) - (prevSample[key] ?? 0) : (lastSample[key] ?? 0);
    return delta / dt;
  };

  return (
    <div>
      <PageHeader title={t('traffic')} sub={t('trafficSub')}
        action={<>
          <Button variant="outline" size="sm" onClick={() => { history.reload(true); subs.reload(true); }}>
            <RefreshCw className="w-4 h-4" />{t('refresh')}
          </Button>
          <Button size="sm" onClick={exportCsv} loading={exporting}><Download className="w-4 h-4" />{t('exportCsv')}</Button>
        </>} />

      {history.error && history.data && <StaleBanner message={history.error} onRetry={() => history.reload(true)} />}
      <div className="inline-flex max-w-full overflow-x-auto rounded-2xl glass-surface border border-slate-200/70 dark:border-slate-800 p-1 mb-4 shadow-card" role="tablist">
        {RANGES.map((h) => (
          <button key={h} type="button" role="tab" aria-selected={hours === h} onClick={() => setHours(h)}
            className={cx('px-4 py-2 rounded-xl text-sm font-medium transition',
              hours === h ? 'bg-brand-gradient text-white shadow-glow' : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-100')}>
            {rangeLabel(h)}
          </button>
        ))}
      </div>

      <div className="grid grid-cols-2 xl:grid-cols-4 gap-3 sm:gap-4 mb-4">
        <StatCard icon={<ArrowDownToLine className="w-5 h-5" />} label={t('totalDownload')} value={fmtBytes(totalIn)}
          tone="bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300" />
        <StatCard icon={<ArrowUpFromLine className="w-5 h-5" />} label={t('totalUpload')} value={fmtBytes(totalOut)}
          tone="bg-rose-50 text-rose-700 dark:bg-rose-500/10 dark:text-rose-300" />
        <StatCard icon={<ArrowDownToLine className="w-5 h-5" />} label={`${t('download')} (${t('live')})`}
          value={liveRate('net_in') !== null ? fmtRate(liveRate('net_in')) : '—'} sub={t('inbound')} />
        <StatCard icon={<ArrowUpFromLine className="w-5 h-5" />} label={`${t('upload')} (${t('live')})`}
          value={liveRate('net_out') !== null ? fmtRate(liveRate('net_out')) : '—'} sub={t('outbound')} />
      </div>

      <Card className="mb-4">
        <CardHeader title={t('trafficChart')} sub={rangeLabel(hours)} />
        <div className="min-w-0 overflow-hidden px-2 pb-4 h-80" dir="ltr">
          {chart.length === 0 ? <EmptyState title={t('noTrafficData')} /> : (
            <ResponsiveContainer width="100%" height="100%">
              <AreaChart data={chart} margin={{ top: 8, right: 16, left: 8, bottom: 0 }}>
                <defs>
                  <linearGradient id="inFill" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="#22D3EE" stopOpacity={0.35} /><stop offset="100%" stopColor="#22D3EE" stopOpacity={0.02} />
                  </linearGradient>
                  <linearGradient id="outFill" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="#f43f5e" stopOpacity={0.3} /><stop offset="100%" stopColor="#f43f5e" stopOpacity={0.02} />
                  </linearGradient>
                </defs>
                <CartesianGrid strokeDasharray="3 3" stroke="#8193B2" strokeOpacity={0.18} />
                <XAxis dataKey="time" tickLine={false} axisLine={false} minTickGap={40} />
                <YAxis tickLine={false} axisLine={false} tickFormatter={(v: number) => fmtBytes(v)} width={76} />
                <Tooltip formatter={(v: number, name: string) => [fmtBytes(v), name]}
                  contentStyle={{ borderRadius: 14, border: '1px solid var(--chart-tooltip-border)', background: 'var(--chart-tooltip-bg)', color: 'var(--chart-tooltip-text)', fontSize: 12, boxShadow: '0 18px 40px -16px rgba(2,8,30,.45)' }} />
                <Legend wrapperStyle={{ fontSize: 12 }} />
                <Area type="monotone" dataKey="in" name={t('inbound')} stroke="#22D3EE" strokeWidth={2} fill="url(#inFill)" />
                <Area type="monotone" dataKey="out" name={t('outbound')} stroke="#f43f5e" strokeWidth={2} fill="url(#outFill)" />
              </AreaChart>
            </ResponsiveContainer>
          )}
        </div>
        <p className="px-5 pb-4 flex gap-2 text-xs leading-5 text-slate-500 dark:text-slate-400">
          <Info className="w-3.5 h-3.5 shrink-0 mt-0.5" />{t('trafficNote')}
        </p>
      </Card>

      <Card>
        <CardHeader title={t('perProxyUsage')} sub={(subs.data?.subscriptions?.length ?? 0) > 32 ? t('perProxyCapNote') : t('perProxyNote')} />
        {subs.error && !subs.data ? (
          <ErrorState message={subs.error} onRetry={() => subs.reload()} />
        ) : perProxy.loading && !perProxy.data ? (
          <div className="px-5 pb-5"><div className="h-32 rounded-2xl bg-slate-100 dark:bg-slate-800 animate-pulse" /></div>
        ) : !perProxy.data?.length ? (
          <EmptyState title={t('noProxies')} />
        ) : (
          <div className={tableWrapCls}>
            <table className="w-full min-w-[560px]">
              <thead className={theadCls}><tr>
                <Th>{t('title')}</Th><Th>{t('port')}</Th><Th>{t('inbound')}</Th><Th>{t('outbound')}</Th><Th>{t('volume')}</Th>
              </tr></thead>
              <tbody>
                {perProxy.data.map(({ sub, in: inn, out }) => (
                  <tr key={sub.id} className={rowCls}>
                    <td className={cx(tdCls, 'font-semibold text-slate-900 dark:text-white')}>{sub.name}</td>
                    <td className={tdCls}><span dir="ltr">{sub.port}</span></td>
                    <td className={tdCls}>{inn === null ? '—' : <Num>{fmtBytes(inn)}</Num>}</td>
                    <td className={tdCls}>{out === null ? '—' : <Num>{fmtBytes(out)}</Num>}</td>
                    <td className={tdCls}>{sub.volume_gb > 0 ? <Num>{sub.volume_gb} GB</Num> : t('unlimited')}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}
