import { useState } from 'react';
import { BadgeCheck, Info, ListOrdered, RefreshCw, Save, Tag } from 'lucide-react';
import { api, errMsg } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs } from '../lib/i18n';
import type { SponsoredInfo } from '../lib/types';
import { Badge, Button, Card, CardHeader, ErrorState, Field, Input, PageHeader, PageLoading, StaleBanner, useToast } from '../components/ui';

export default function Sponsored() {
  const { t, lang } = usePrefs();
  const toast = useToast();
  const { data, loading, error, reload } = useAsync(
    () => api.get<SponsoredInfo>(`/sponsored?lang=${lang}`), [lang]);
  const [tag, setTag] = useState('');
  const [tagError, setTagError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const save = async () => {
    const value = tag.replace(/\s+/g, '');
    if (!/^[0-9a-fA-F]{32}$/.test(value)) { setTagError(t('tagInvalid')); return; }
    setSaving(true); setTagError(null);
    try {
      const res = await api.put<{ ok?: boolean; apply?: { applied: boolean; detail?: string } }>(
        '/sponsored/tag', { proxy_tag: value });
      if (res.apply && !res.apply.applied) {
        toast('error', `${t('applyWarning')}${res.apply.detail ? ` — ${res.apply.detail}` : ''}`);
      } else {
        toast('success', t('tagSaved'));
      }
      setTag('');
      await reload(true);
    } catch (e) { toast('error', errMsg(e)); }
    finally { setSaving(false); }
  };

  if (loading && !data) return <><PageHeader title={t('sponsored')} sub={t('sponsoredSub')} /><PageLoading /></>;
  if (error && !data) return <><PageHeader title={t('sponsored')} /><ErrorState message={error} onRetry={() => reload()} /></>;

  return (
    <div>
      <PageHeader title={t('sponsored')} sub={t('sponsoredSub')}
        action={<Button variant="outline" size="sm" onClick={() => reload(true)}><RefreshCw className="w-4 h-4" />{t('refresh')}</Button>} />
      {error && data && <StaleBanner message={error} onRetry={() => reload(true)} />}
      <div className="grid min-w-0 lg:grid-cols-2 gap-4 items-start">
        <Card>
          <CardHeader title={<span className="inline-flex items-center gap-2"><Tag className="w-4 h-4 text-brand-600" />{t('tagStatus')}</span>}
            action={<Badge tone={data?.tag_configured ? 'green' : 'amber'}>
              {data?.tag_configured ? <><BadgeCheck className="w-3.5 h-3.5" />{t('tagConfigured')}</> : t('tagNotConfigured')}
            </Badge>} />
          <div className="px-5 pb-5 space-y-4">
            <p className="flex gap-2 text-[13px] leading-6 text-slate-500 dark:text-slate-400">
              <Info className="w-4 h-4 shrink-0 mt-1" />{t('sponsoredHint')}
            </p>
            <dl className="grid grid-cols-2 gap-3 text-sm">
              <div className="rounded-2xl bg-slate-50 dark:bg-slate-800/60 p-3.5">
                <dt className="text-xs text-slate-500 dark:text-slate-400 mb-1">{t('registrationServer')}</dt>
                <dd className="font-semibold break-all" dir="ltr" style={{ textAlign: 'start' }}>{data?.registration_server || data?.server || '—'}</dd>
              </div>
              <div className="rounded-2xl bg-slate-50 dark:bg-slate-800/60 p-3.5">
                <dt className="text-xs text-slate-500 dark:text-slate-400 mb-1">{t('registrationPort')}</dt>
                <dd className="font-semibold" dir="ltr" style={{ textAlign: 'start' }}>{data?.registration_port ?? data?.port ?? '—'}</dd>
              </div>
              {data?.first_secret_hint && (
                <div className="rounded-2xl bg-slate-50 dark:bg-slate-800/60 p-3.5 col-span-2 flex items-center justify-between gap-3">
                  <div className="min-w-0">
                    <dt className="text-xs text-slate-500 dark:text-slate-400 mb-1">{t('firstSecret')}</dt>
                    <dd className="font-semibold truncate" dir="ltr" style={{ textAlign: 'start' }}>{data.first_secret_hint}</dd>
                  </div>
                </div>
              )}
            </dl>
            <Field label={t('tagLabel')} error={tagError ?? undefined}>
              <Input value={tag} onChange={(e) => setTag(e.target.value)} dir="ltr" className="text-start font-mono"
                placeholder="0123456789abcdef0123456789abcdef" autoComplete="off" spellCheck={false} />
            </Field>
            <Button onClick={save} loading={saving} disabled={!tag.trim()}><Save className="w-4 h-4" />{t('saveTag')}</Button>
          </div>
        </Card>

        <Card>
          <CardHeader title={<span className="inline-flex items-center gap-2"><ListOrdered className="w-4 h-4 text-brand-600" />{t('registrationSteps')}</span>} />
          <div className="px-5 pb-5">
            {data?.steps?.length ? (
              <ol className="space-y-3">
                {data.steps.map((step, i) => (
                  <li key={i} className="flex gap-3">
                    <span className="shrink-0 w-7 h-7 rounded-full bg-brand-50 dark:bg-brand-500/10 text-brand-700 dark:text-brand-300 font-bold text-[13px] flex items-center justify-center">{i + 1}</span>
                    <p className="text-sm leading-6 text-slate-600 dark:text-slate-300 pt-0.5 break-words">{step}</p>
                  </li>
                ))}
              </ol>
            ) : <p className="text-sm text-slate-500 dark:text-slate-400 py-6 text-center">{t('noData')}</p>}
          </div>
        </Card>
      </div>
    </div>
  );
}
