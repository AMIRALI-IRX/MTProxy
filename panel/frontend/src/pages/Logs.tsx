import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Eraser, Pause, Play, RefreshCw, ScrollText, Search, ShieldCheck } from 'lucide-react';
import { api, errMsg, wsUrl } from '../lib/api';
import { usePrefs } from '../lib/i18n';
import type { AuditEntry } from '../lib/types';
import { cx, fmtDate } from '../lib/utils';
import {
  Badge, Button, Card, EmptyState, ErrorState, Input, PageHeader, PageLoading, Select,
  rowCls, statusTone, tableWrapCls, tdCls, theadCls, Th,
} from '../components/ui';

export default function Logs({ canAudit }: { canAudit: boolean }) {
  const { t } = usePrefs();
  const [tab, setTab] = useState<'logs' | 'audit'>('logs');
  return (
    <div>
      <PageHeader title={t('logsAudit')} sub={t('logsSub')} />
      <div className="inline-flex max-w-full overflow-x-auto rounded-2xl glass-surface border border-slate-200/70 dark:border-slate-800 p-1 mb-4 shadow-card" role="tablist">
        <button type="button" role="tab" aria-selected={tab === 'logs'} onClick={() => setTab('logs')}
          className={cx('inline-flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-medium transition',
            tab === 'logs' ? 'bg-brand-gradient text-white shadow-glow' : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-100')}>
          <ScrollText className="w-4 h-4" />{t('serviceLogs')}
        </button>
        {canAudit && (
          <button type="button" role="tab" aria-selected={tab === 'audit'} onClick={() => setTab('audit')}
            className={cx('inline-flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-medium transition',
              tab === 'audit' ? 'bg-brand-gradient text-white shadow-glow' : 'text-slate-500 hover:text-slate-800 dark:hover:text-slate-100')}>
            <ShieldCheck className="w-4 h-4" />{t('auditLog')}
          </button>
        )}
      </div>
      {tab === 'logs' ? <ServiceLogs /> : <AuditLog />}
    </div>
  );
}

function ServiceLogs() {
  const { t } = usePrefs();
  const [lines, setLines] = useState<string[]>([]);
  const [query, setQuery] = useState('');
  const [streaming, setStreaming] = useState(true);
  const [live, setLive] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const boxRef = useRef<HTMLDivElement>(null);
  const streamingRef = useRef(streaming); streamingRef.current = streaming;

  const fetchLogs = useCallback(async () => {
    try {
      const res = await api.get<{ lines: string }>('/proxy/logs?lines=300');
      setLines((res.lines ?? '').split('\n').filter((l) => l.length > 0).slice(-500));
      setError(null);
    } catch (e) { setError(errMsg(e)); }
    finally { setLoading(false); }
  }, []);

  useEffect(() => { void fetchLogs(); }, [fetchLogs]);

  useEffect(() => {
    if (!streaming) { setLive(false); return; }
    let closed = false;
    let ws: WebSocket | null = null;
    let retry: ReturnType<typeof setTimeout> | null = null;
    let attempt = 0;
    const connect = () => {
      if (closed) return;
      try { ws = new WebSocket(wsUrl('/ws/logs')); } catch { schedule(); return; }
      ws.onopen = () => { attempt = 0; setLive(true); };
      ws.onmessage = (ev) => {
        try {
          const msg = JSON.parse(String(ev.data)) as { type?: string; line?: string };
          if (msg.type === 'log' && msg.line) {
            setLines((prev) => [...prev.slice(-499), msg.line as string]);
          }
        } catch {
          setLines((prev) => [...prev.slice(-499), String(ev.data)]);
        }
      };
      ws.onclose = () => { setLive(false); schedule(); };
      ws.onerror = () => { try { ws?.close(); } catch { /* noop */ } };
    };
    const schedule = () => {
      if (closed) return;
      attempt += 1;
      retry = setTimeout(connect, Math.min(15000, 1000 * 2 ** Math.min(attempt, 4)));
    };
    // Catch up first, then stream: fetching after connecting would
    // overwrite lines that arrived over the socket meanwhile.
    void fetchLogs().then(() => { if (!closed) connect(); });
    return () => { closed = true; if (retry) clearTimeout(retry); ws?.close(); };
  }, [streaming, fetchLogs]);

  const stickRef = useRef(true);
  useEffect(() => {
    const box = boxRef.current;
    if (streamingRef.current && box && stickRef.current) box.scrollTop = box.scrollHeight;
  }, [lines]);

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    return q ? lines.filter((l) => l.toLowerCase().includes(q)) : lines;
  }, [lines, query]);

  if (loading && lines.length === 0) return <PageLoading />;
  if (error && lines.length === 0) return <ErrorState message={error} onRetry={fetchLogs} />;

  return (
    <Card>
      <div className="flex flex-wrap items-center gap-3 px-5 pt-5 pb-4">
        <div className="relative min-w-0 flex-1 basis-52">
          <Search className="w-[18px] h-[18px] absolute start-3.5 top-1/2 -translate-y-1/2 text-slate-500 dark:text-slate-400" />
          <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('searchLogs')} aria-label={t('searchLogs')} className="ps-10" />
        </div>
        <Badge tone={streaming && live ? 'green' : 'amber'}>
          <span className={cx('w-1.5 h-1.5 rounded-full', streaming && live ? 'bg-emerald-500 animate-pulse' : 'bg-amber-500')} />
          {!streaming ? t('paused') : live ? t('liveStream') : t('paused')}
        </Badge>
        <Button size="sm" variant="secondary" onClick={() => setStreaming(!streaming)}>
          {streaming ? <><Pause className="w-4 h-4" />{t('pauseStream')}</> : <><Play className="w-4 h-4" />{t('resumeStream')}</>}
        </Button>
        <Button size="sm" variant="outline" onClick={() => { void fetchLogs(); }}>
          <RefreshCw className="w-4 h-4" />{t('refresh')}
        </Button>
        <Button size="sm" variant="ghost" onClick={() => setLines([])}>
          <Eraser className="w-4 h-4" />{t('clearLogs')}
        </Button>
      </div>
      <div ref={boxRef} dir="ltr" onScroll={(e) => {
          const el = e.currentTarget;
          stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
        }}
        className="mx-5 mb-5 h-[520px] overflow-auto rounded-2xl bg-slate-950 text-slate-200 p-4 font-mono text-xs leading-5 whitespace-pre-wrap break-all">
        {shown.length === 0
          ? <span className="text-slate-500">{t('noLogs')}</span>
          : shown.map((l, i) => <div key={i}>{l}</div>)}
      </div>
    </Card>
  );
}

function AuditLog() {
  const { t, lang } = usePrefs();
  const [query, setQuery] = useState('');
  const [result, setResult] = useState('all');
  const [entries, setEntries] = useState<AuditEntry[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const auditSeq = useRef(0);
  const fetchAudit = useCallback(async (q: string, r: string) => {
    const mySeq = ++auditSeq.current;
    setLoading(true);
    try {
      const params = new URLSearchParams({ limit: '200' });
      if (q.trim()) params.set('q', q.trim());
      if (r !== 'all') params.set('result', r);
      const res = await api.get<{ entries: AuditEntry[] }>(`/audit?${params.toString()}`);
      if (auditSeq.current === mySeq) { setEntries(res.entries ?? []); setError(null); }
    } catch (e) { if (auditSeq.current === mySeq) setError(errMsg(e)); }
    finally { if (auditSeq.current === mySeq) setLoading(false); }
  }, []);

  useEffect(() => {
    const id = setTimeout(() => { void fetchAudit(query, result); }, 350);
    return () => clearTimeout(id);
  }, [query, result, fetchAudit]);

  return (
    <Card>
      <div className="flex flex-wrap items-center gap-3 px-5 pt-5 pb-4">
        <div className="relative min-w-0 flex-1 basis-52">
          <Search className="w-[18px] h-[18px] absolute start-3.5 top-1/2 -translate-y-1/2 text-slate-500 dark:text-slate-400" />
          <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('searchAudit')} aria-label={t('searchAudit')} className="ps-10" />
        </div>
        <Select value={result} onChange={(e) => setResult(e.target.value)} aria-label={t('filterResult')} className="!w-auto max-w-full">
          <option value="all">{t('filterResult')}: {t('all')}</option>
          <option value="success">{t('success')}</option>
          <option value="failure">{t('failure')}</option>
        </Select>
        <Button size="sm" variant="outline" onClick={() => fetchAudit(query, result)}>
          <RefreshCw className="w-4 h-4" />{t('refresh')}
        </Button>
      </div>
      {error && entries && (
        <div className="px-5 pb-2 text-sm text-red-600 dark:text-red-400" role="alert">{error}</div>
      )}
      {loading && !entries ? <div className="px-5 pb-5"><PageLoading /></div>
        : error && !entries ? <div className="px-5 pb-5"><ErrorState message={error} onRetry={() => fetchAudit(query, result)} /></div>
        : !entries?.length ? <EmptyState title={t('noAudit')} />
        : (
          <div className={tableWrapCls}>
            <table className="w-full min-w-[760px]">
              <thead className={theadCls}><tr>
                <Th>{t('time')}</Th><Th>{t('actor')}</Th><Th>{t('action')}</Th>
                <Th>{t('target')}</Th><Th>{t('result')}</Th><Th>{t('ip')}</Th>
              </tr></thead>
              <tbody>
                {entries.map((e) => (
                  <tr key={e.id} className={rowCls}>
                    <td className={tdCls}>{fmtDate(e.ts, lang)}</td>
                    <td className={tdCls + ' font-medium'} dir="ltr" style={{ textAlign: 'start' }}>{e.actor}</td>
                    <td className={tdCls} dir="ltr" style={{ textAlign: 'start' }}>{e.action}</td>
                    <td className={tdCls} dir="ltr" style={{ textAlign: 'start' }}>{e.target}</td>
                    <td className={tdCls}>
                      <Badge tone={statusTone(e.result)}>
                        {e.result === 'success' ? t('success') : e.result === 'failure' ? t('failure') : e.result}
                      </Badge>
                    </td>
                    <td className={tdCls} dir="ltr" style={{ textAlign: 'start' }}>{e.ip}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
    </Card>
  );
}
