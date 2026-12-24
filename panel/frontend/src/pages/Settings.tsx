import { useEffect, useState } from 'react';
import { AlertTriangle, Archive, BadgeCheck, Globe, Info, RefreshCw, Save, Server, Tag, Timer } from 'lucide-react';
import { api, errMsg } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs } from '../lib/i18n';
import type { Settings as SettingsType, SettingsUpdateResponse } from '../lib/types';
import {
  Badge, Button, Card, CardHeader, ConfirmDialog, ErrorState, Field, Input, PageHeader,
  PageLoading, StaleBanner, SwitchRow, useToast,
} from '../components/ui';
import { BrandLinks, invalidateBranding } from '../components/BrandLinks';

export default function Settings({ onGoSponsored }: { onGoSponsored?: () => void }) {
  const { t } = usePrefs();
  const toast = useToast();
  const { data, loading, error, reload } = useAsync(() => api.get<SettingsType>('/settings'), []);

  const [domain, setDomain] = useState('');
  const [serverIp, setServerIp] = useState('');
  const [interval, setIntervalValue] = useState('60');
  const [autoEnabled, setAutoEnabled] = useState(false);
  const [autoHours, setAutoHours] = useState('24');
  const [autoKeep, setAutoKeep] = useState('7');
  const [encrypt, setEncrypt] = useState(false);
  const [githubUrl, setGithubUrl] = useState('');
  const [saving, setSaving] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [masterAsProxy, setMasterAsProxy] = useState(true);
  const [masterSaving, setMasterSaving] = useState(false);
  const [masterWarning, setMasterWarning] = useState<string | null>(null);
  const [confirmMasterOff, setConfirmMasterOff] = useState(false);
  const masterActiveProxies = data?.master_node_active_proxies ?? 0;

  useEffect(() => {
    if (!data || dirty) return; // never overwrite unsaved edits on refresh
    setDomain(data.public_domain ?? '');
    setServerIp(data.server_ip ?? '');
    setIntervalValue(String(data.sample_interval ?? 60));
    setAutoEnabled(!!data.auto_backup_enabled);
    setAutoHours(String(data.auto_backup_hours ?? 24));
    setAutoKeep(String(data.auto_backup_keep ?? 7));
    setEncrypt(!!data.backup_encrypt);
    setMasterAsProxy(data.master_as_proxy_node ?? true);
    setGithubUrl(data.github_url ?? '');
  }, [data, dirty]);

  const applyMasterAsProxy = async (value: boolean) => {
    setMasterSaving(true);
    try {
      const res = await api.put<SettingsUpdateResponse>('/settings', { master_as_proxy_node: value });
      setMasterAsProxy(value);
      if (res?.warning) { setMasterWarning(res.warning); toast('info', res.warning); }
      else setMasterWarning(null);
      if (res?.apply && !res.apply.applied) {
        toast('error', `${t('applyWarning')}${res.apply.detail ? ` — ${res.apply.detail}` : ''}`);
      } else {
        toast('success', t('settingsSaved'));
      }
      await reload(true);
    } catch (e) { toast('error', errMsg(e)); }
    finally { setMasterSaving(false); }
  };

  const toggleMasterAsProxy = (value: boolean) => {
    // Turning it off while proxies still run on the master needs an explicit
    // confirmation; nothing is deleted or moved automatically.
    if (!value && masterActiveProxies > 0) { setConfirmMasterOff(true); return; }
    void applyMasterAsProxy(value);
  };

  const save = async () => {
    const iv = Number(interval);
    if (!Number.isInteger(iv) || iv < 15 || iv > 3600) { toast('error', t('sampleIntervalHint')); return; }
    const hours = Number(autoHours);
    const keep = Number(autoKeep);
    if (!Number.isInteger(hours) || !Number.isInteger(keep)
      || !(hours >= 1 && hours <= 720) || !(keep >= 1 && keep <= 365)) { toast('error', t('invalidNumber')); return; }
    const gh = githubUrl.trim();
    if (gh && !/^https:\/\/github\.com\/[A-Za-z0-9_.-]+(\/[A-Za-z0-9_.-]+)?\/?$/.test(gh)) {
      toast('error', t('githubUrlHint')); return;
    }
    setSaving(true);
    try {
      await api.put('/settings', {
        public_domain: domain.trim(),
        server_ip: serverIp.trim(),
        sample_interval: iv,
        auto_backup_enabled: autoEnabled,
        auto_backup_hours: hours,
        auto_backup_keep: keep,
        backup_encrypt: encrypt,
        github_url: githubUrl.trim(),
      });
      setDirty(false);
      invalidateBranding();
      toast('success', t('settingsSaved'));
      await reload(true);
    } catch (e) { toast('error', errMsg(e)); }
    finally { setSaving(false); }
  };

  if (loading && !data) return <><PageHeader title={t('settings')} sub={t('settingsSub')} /><PageLoading /></>;
  if (error && !data) return <><PageHeader title={t('settings')} /><ErrorState message={error} onRetry={() => reload()} /></>;

  return (
    <div>
      <PageHeader title={t('settings')} sub={t('settingsSub')}
        action={<>
          <Button variant="outline" size="sm" onClick={() => { if (dirty) { toast('info', t('unsavedChanges')); return; } void reload(true); }}><RefreshCw className="w-4 h-4" />{t('refresh')}</Button>
          <Button size="sm" onClick={save} loading={saving}><Save className="w-4 h-4" />{t('save')}</Button>
        </>} />
      {error && data && <StaleBanner message={error} onRetry={() => reload(true)} />}

      <div className="grid min-w-0 lg:grid-cols-2 gap-4 items-start" onChangeCapture={(e) => { if (!(e.target as HTMLElement).closest('[data-no-dirty]')) setDirty(true); }}>
        <Card className="lg:col-span-2">
          <CardHeader title={<span className="inline-flex items-center gap-2"><Server className="w-4 h-4 text-brand-600" />{t('nodes')}</span>} />
          <div className="px-5 pb-5" data-no-dirty>
            <SwitchRow label={t('masterAsProxyNode')} hint={t('masterAsProxyNodeHint')}
              checked={masterAsProxy} onChange={toggleMasterAsProxy} disabled={masterSaving} />
            {masterActiveProxies > 0 && (
              <div className="mt-2 flex items-center gap-2 text-sm text-slate-600 dark:text-slate-300">
                <Badge tone="blue">{t('masterNode')}: {masterActiveProxies} {t('activeProxies')}</Badge>
              </div>
            )}
            {(!masterAsProxy && masterActiveProxies > 0) || masterWarning ? (
              <div role="alert" className="mt-3 flex gap-2.5 rounded-2xl bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-amber-800 dark:text-amber-200 text-[13px] leading-6 px-4 py-3">
                <AlertTriangle className="w-4 h-4 shrink-0 mt-1" />
                <span>
                  {!masterAsProxy && masterActiveProxies > 0 && (
                    <><b>{masterActiveProxies}</b> {t('masterNodeActiveWarning')}</>
                  )}
                  {masterWarning && <span className="block">{masterWarning}</span>}
                </span>
              </div>
            ) : null}
          </div>
        </Card>

        <Card>
          <CardHeader title={<span className="inline-flex items-center gap-2"><Globe className="w-4 h-4 text-brand-600" />{t('connectionLinks')}</span>} />
          <div className="px-5 pb-5 space-y-4">
            <Field label={t('publicDomain')} hint={t('publicDomainHint')}>
              <Input value={domain} onChange={(e) => setDomain(e.target.value)} dir="ltr" className="text-start"
                placeholder="proxy.example.com" autoComplete="off" />
            </Field>
            <Field label={t('serverIp')} hint={t('serverIpHint')}>
              <Input value={serverIp} onChange={(e) => setServerIp(e.target.value)} dir="ltr" className="text-start"
                placeholder={data?.server_ip_detected || '203.0.113.10'} autoComplete="off" />
            </Field>
            {data?.server_ip_detected && (
              <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-slate-50 dark:bg-slate-800/60 px-4 py-3">
                <span className="text-sm text-slate-600 dark:text-slate-300">
                  {t('detectedIp')}: <b dir="ltr">{data.server_ip_detected}</b>
                </span>
                <Button size="sm" variant="secondary" onClick={() => { setServerIp(data.server_ip_detected ?? ''); setDirty(true); }}>
                  {t('useDetected')}
                </Button>
              </div>
            )}
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-slate-50 dark:bg-slate-800/60 px-4 py-3">
              <span className="inline-flex items-center gap-2 text-sm text-slate-600 dark:text-slate-300">
                <Tag className="w-4 h-4 text-brand-600" />{t('tagState')}
              </span>
              <span className="flex items-center gap-2">
                <Badge tone={data?.proxy_tag_configured ? 'green' : 'amber'}>
                  {data?.proxy_tag_configured ? <><BadgeCheck className="w-3.5 h-3.5" />{t('tagConfigured')}</> : t('tagNotConfigured')}
                </Badge>
                {onGoSponsored && <Button size="sm" variant="ghost" onClick={onGoSponsored}>{t('manageInSponsored')}</Button>}
              </span>
            </div>
          </div>
        </Card>


        <Card>
          <CardHeader title={<span className="inline-flex items-center gap-2"><Info className="w-4 h-4 text-brand-600" />{t('about')}</span>} sub={t('aboutHint')} />
          <div className="px-5 pb-5 space-y-4">
            <Field label={t('githubUrl')} hint={t('githubUrlHint')}>
              <Input value={githubUrl} onChange={(e) => setGithubUrl(e.target.value)} dir="ltr" className="text-start"
                placeholder="https://github.com/AMIRALI-IRX" autoComplete="off" inputMode="url" />
            </Field>
            <BrandLinks withLabels />
          </div>
        </Card>

        <div className="space-y-4">
          <Card>
            <CardHeader title={<span className="inline-flex items-center gap-2"><Timer className="w-4 h-4 text-brand-600" />{t('traffic')}</span>} />
            <div className="px-5 pb-5">
              <Field label={t('sampleInterval')} hint={t('sampleIntervalHint')}>
                <Input type="number" min={15} max={3600} value={interval}
                  onChange={(e) => setIntervalValue(e.target.value)} dir="ltr" className="text-start" />
              </Field>
            </div>
          </Card>

          <Card>
            <CardHeader title={<span className="inline-flex items-center gap-2"><Archive className="w-4 h-4 text-brand-600" />{t('autoBackup')}</span>} />
            <div className="px-5 pb-5 space-y-2">
              <SwitchRow label={t('autoBackupEnabled')} checked={autoEnabled}
                onChange={(v) => { setAutoEnabled(v); setDirty(true); }} />
              <div className="grid grid-cols-2 gap-4 pt-2">
                <Field label={t('autoBackupHours')}>
                  <Input type="number" min={1} value={autoHours} disabled={!autoEnabled}
                    onChange={(e) => setAutoHours(e.target.value)} dir="ltr" className="text-start" />
                </Field>
                <Field label={t('autoBackupKeep')}>
                  <Input type="number" min={1} value={autoKeep} disabled={!autoEnabled}
                    onChange={(e) => setAutoKeep(e.target.value)} dir="ltr" className="text-start" />
                </Field>
              </div>
              <SwitchRow label={t('backupEncrypt')} checked={encrypt}
                onChange={(v) => { setEncrypt(v); setDirty(true); }} />
            </div>
          </Card>

          <Button onClick={save} loading={saving} className="w-full sm:w-auto"><Save className="w-4 h-4" />{t('save')}</Button>
        </div>
      </div>

      <ConfirmDialog open={confirmMasterOff} danger loading={masterSaving}
        message={`${masterActiveProxies} ${t('masterNodeActiveWarning')}`}
        confirmLabel={t('confirm')}
        onClose={() => setConfirmMasterOff(false)}
        onConfirm={async () => { setConfirmMasterOff(false); await applyMasterAsProxy(false); }} />
    </div>
  );
}
