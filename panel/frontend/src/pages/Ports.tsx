import { useState } from 'react';
import { CheckCircle2, Network, RefreshCw, Search, XCircle } from 'lucide-react';
import { api, errMsg } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs } from '../lib/i18n';
import {
  Badge, Button, Card, CardHeader, EmptyState, ErrorState, Field, Input, PageHeader,
  PageLoading, StaleBanner, rowCls, tableWrapCls, tdCls, theadCls, Th, useToast,
} from '../components/ui';

interface PortsResponse {
  published: { container: string; ports: string; status: string; node?: string }[];
  used_ports: number[];
  proxy_port?: number;
  check?: { port: number; available?: boolean; detail?: string } | null;
}

export default function Ports() {
  const { t } = usePrefs();
  const toast = useToast();
  const { data, loading, error, reload } = useAsync(() => api.get<PortsResponse>('/ports'), []);
  const [checkPort, setCheckPort] = useState('');
  const [checking, setChecking] = useState(false);
  const [checkResult, setCheckResult] = useState<{ port: number; inUse: boolean; byPanel?: boolean } | null>(null);

  const runCheck = async () => {
    const port = Number(checkPort);
    if (!Number.isInteger(port) || !(port === 443 || (port >= 1024 && port <= 65535))) {
      toast('error', t('invalidPort')); return;
    }
    setChecking(true);
    try {
      const res = await api.get<PortsResponse>(`/ports?check=${port}`);
      const byPanel = (res.used_ports ?? []).includes(port);
      const inUse = byPanel || (res.check && typeof res.check.available === 'boolean'
        ? !res.check.available
        : false);
      setCheckResult({ port, inUse, byPanel });
    } catch (e) { toast('error', errMsg(e)); }
    finally { setChecking(false); }
  };

  if (loading && !data) return <><PageHeader title={t('ports')} sub={t('portsSub')} /><PageLoading /></>;
  if (error && !data) return <><PageHeader title={t('ports')} /><ErrorState message={error} onRetry={() => reload()} /></>;

  return (
    <div>
      <PageHeader title={t('ports')} sub={t('portsSub')}
        action={<Button variant="outline" size="sm" onClick={() => reload(true)}><RefreshCw className="w-4 h-4" />{t('refresh')}</Button>} />
      {error && data && <StaleBanner message={error} onRetry={() => reload(true)} />}

      <div className="grid min-w-0 lg:grid-cols-3 gap-4 items-start">
        <Card className="lg:col-span-2">
          <CardHeader title={<span className="inline-flex items-center gap-2"><Network className="w-4 h-4 text-brand-600" />{t('publishedPorts')}</span>}
            action={data?.proxy_port ? <Badge tone="blue">{t('proxyPort')}: <span dir="ltr">{data.proxy_port}</span></Badge> : undefined} />
          {!data?.published?.length ? <EmptyState title={t('noPublished')} /> : (
            <div className={tableWrapCls}>
              <table className="w-full min-w-[480px]">
                <thead className={theadCls}><tr><Th>{t('container')}</Th><Th>{t('node')}</Th><Th>{t('ports')}</Th><Th>{t('deploymentStatus')}</Th></tr></thead>
                <tbody>
                  {data.published.map((p, i) => (
                    <tr key={i} className={rowCls}>
                      <td className={tdCls + ' font-medium'} dir="ltr" style={{ textAlign: 'start' }}>{p.container}</td>
                      <td className={tdCls}>{p.node || '—'}</td>
                      <td className={tdCls} dir="ltr" style={{ textAlign: 'start' }}>{p.ports}</td>
                      <td className={tdCls}>
                        <Badge tone={p.status === 'applied' ? 'green' : p.status === 'failed' ? 'red' : 'amber'}>
                          {p.status === 'applied' ? t('applied') : p.status === 'failed' ? t('failed')
                            : p.status === 'pending' ? t('pending') : t('unknown')}
                        </Badge>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {!!data?.used_ports?.length && (
            <div className="px-5 py-4 border-t border-slate-50 dark:border-slate-800">
              <div className="text-xs font-semibold text-slate-500 dark:text-slate-400 mb-2">{t('usedPorts')}</div>
              <div className="flex flex-wrap gap-1.5" dir="ltr">
                {[...data.used_ports].sort((a, b) => a - b).map((p) => (
                  <Badge key={p} tone={p === data.proxy_port ? 'blue' : 'slate'}>{p}</Badge>
                ))}
              </div>
            </div>
          )}
        </Card>

        <Card>
          <CardHeader title={t('checkPort')} />
          <div className="px-5 pb-5 space-y-4">
            <Field label={t('port')}>
              <Input type="number" min={1} max={65535} value={checkPort}
                onChange={(e) => setCheckPort(e.target.value)} dir="ltr" className="text-start"
                placeholder="443"
                onKeyDown={(e) => { if (e.key === 'Enter') runCheck(); }} />
            </Field>
            <Button onClick={runCheck} loading={checking} disabled={!checkPort} className="w-full">
              <Search className="w-4 h-4" />{t('check')}
            </Button>
            {checkResult && (
              <div className={`flex items-center gap-2.5 rounded-2xl px-4 py-3 text-sm font-medium ${
                checkResult.inUse
                  ? 'bg-red-50 dark:bg-red-500/10 text-red-700 dark:text-red-300 border border-red-200 dark:border-red-500/30'
                  : 'bg-emerald-50 dark:bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border border-emerald-200 dark:border-emerald-500/30'}`}>
                {checkResult.inUse ? <XCircle className="w-5 h-5 shrink-0" /> : <CheckCircle2 className="w-5 h-5 shrink-0" />}
                <span><b dir="ltr">{checkResult.port}</b> — {checkResult.byPanel ? t('portUsedByPanel')
                  : checkResult.inUse ? t('portInUse') : t('portFree')}</span>
              </div>
            )}
          </div>
        </Card>
      </div>
    </div>
  );
}
