import { AlertTriangle, CheckCircle2, HeartPulse, RefreshCw, XCircle } from 'lucide-react';
import { api } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs, type TKey } from '../lib/i18n';
import type { HealthCheck } from '../lib/types';
import {
  Badge, Button, Card, CardHeader, EmptyState, ErrorState, PageHeader, PageLoading, StaleBanner, statusTone,
} from '../components/ui';

export default function Health() {
  const { t, lang } = usePrefs();
  const { data, loading, error, reload } = useAsync(
    () => api.get<{ overall: string; checks: HealthCheck[]; version?: string }>(`/health-checks?lang=${lang}`),
    [lang]);

  // Backend statuses are ok | warn | fail.
  const overallLabel = (s?: string) =>
    s === 'ok' || s === 'healthy' ? t('healthy')
    : s === 'warn' || s === 'warning' ? t('warning')
    : s === 'fail' || s === 'critical' || s === 'error' ? t('critical')
    : t('unknown');
  const icon = (s: string) =>
    s === 'ok' || s === 'healthy' ? <CheckCircle2 className="w-5 h-5 text-emerald-500" />
    : s === 'warn' || s === 'warning' ? <AlertTriangle className="w-5 h-5 text-amber-500" />
    : <XCircle className="w-5 h-5 text-red-500" />;
  const checkLabel = (key: string) => {
    const map: Record<string, TKey> = {
      database: 'checkDatabase', redis: 'checkRedis', nodes: 'checkNodes',
      master_node: 'checkMasterNode', instances: 'checkInstances',
      disk: 'checkDisk', backups: 'checkBackups',
    };
    return map[key] ? t(map[key]) : key;
  };

  if (loading && !data) return <><PageHeader title={t('health')} sub={t('healthSub')} /><PageLoading /></>;
  if (error && !data) return <><PageHeader title={t('health')} /><ErrorState message={error} onRetry={() => reload()} /></>;

  return (
    <div>
      <PageHeader title={t('health')} sub={t('healthSub')}
        action={<Button size="sm" onClick={() => reload()} loading={loading}><RefreshCw className="w-4 h-4" />{t('runChecks')}</Button>} />
      {error && data && <StaleBanner message={error} onRetry={() => reload(true)} />}

      <Card className="p-5 mb-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <span className="w-11 h-11 rounded-2xl bg-brand-50 dark:bg-brand-500/10 text-brand-700 dark:text-brand-300 flex items-center justify-center">
              <HeartPulse className="w-6 h-6" />
            </span>
            <div>
              <div className="text-[13px] text-slate-500 dark:text-slate-400">{t('overall')}</div>
              <div className="font-extrabold text-slate-900 dark:text-white">{overallLabel(data?.overall)}</div>
            </div>
          </div>
          <div className="flex items-center gap-2">
            <Badge tone={statusTone(data?.overall ?? '')}>{overallLabel(data?.overall)}</Badge>
            {data?.version && <Badge tone="slate">{t('version')} <span dir="ltr">{data.version}</span></Badge>}
          </div>
        </div>
      </Card>

      <Card>
        <CardHeader title={t('checkName')} />
        {!data?.checks?.length ? <EmptyState title={t('noData')} /> : (
          <ul className="px-5 pb-5 divide-y divide-slate-50 dark:divide-slate-800">
            {data.checks.map((c) => (
              <li key={c.key} className="py-3.5 flex items-start gap-3">
                <span className="shrink-0 mt-0.5">{icon(c.status)}</span>
                <div className="min-w-0 flex-1">
                  <div className="text-sm font-semibold text-slate-800 dark:text-slate-100" dir="auto">{checkLabel(c.key)}</div>
                  <div className="text-[13px] text-slate-500 dark:text-slate-400 break-words">{c.detail}</div>
                </div>
                <Badge tone={statusTone(c.status)}>{overallLabel(c.status)}</Badge>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  );
}
