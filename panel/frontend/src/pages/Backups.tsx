import { useState } from 'react';
import { Archive, Download, Lock, LockOpen, Plus, RefreshCw, RotateCcw, Trash2 } from 'lucide-react';
import { api, downloadFile, errMsg } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs } from '../lib/i18n';
import type { Backup } from '../lib/types';
import { fmtBytes, fmtDate } from '../lib/utils';
import {
  Badge, Button, Card, ConfirmDialog, EmptyState, ErrorState, PageHeader, PageLoading, StaleBanner, useToast,
} from '../components/ui';

export default function Backups() {
  const { t, lang } = usePrefs();
  const toast = useToast();
  const { data, loading, error, reload } = useAsync(() => api.get<{ backups: Backup[] }>('/backups'), []);
  const backups = data?.backups ?? [];
  const [creating, setCreating] = useState(false);
  const [confirm, setConfirm] = useState<{ message: string; danger?: boolean; run: () => Promise<void> } | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);
  const [downloading, setDownloading] = useState<string | null>(null);

  const create = async () => {
    setCreating(true);
    try {
      const res = await api.post<{ ok: boolean; name: string }>('/backups');
      toast('success', `${t('backupCreated')}: ${res.name}`);
      await reload(true);
    } catch (e) { toast('error', errMsg(e)); }
    finally { setCreating(false); }
  };

  const download = async (b: Backup) => {
    setDownloading(b.name);
    try { await downloadFile(`/backups/${encodeURIComponent(b.name)}/download`, b.name); }
    catch (e) { toast('error', errMsg(e)); }
    finally { setDownloading(null); }
  };

  if (loading && !data) return <><PageHeader title={t('backups')} sub={t('backupsSub')} /><PageLoading /></>;
  if (error && !data) return <><PageHeader title={t('backups')} /><ErrorState message={error} onRetry={() => reload()} /></>;

  return (
    <div>
      <PageHeader title={t('backups')} sub={t('backupsSub')}
        action={<>
          <Button variant="outline" size="sm" onClick={() => reload(true)}><RefreshCw className="w-4 h-4" />{t('refresh')}</Button>
          <Button size="sm" onClick={create} loading={creating}><Plus className="w-4 h-4" />{t('createBackup')}</Button>
        </>} />
      {error && data && <StaleBanner message={error} onRetry={() => reload(true)} />}

      {backups.length === 0 ? (
        <Card><EmptyState title={t('noBackups')} hint={t('noBackupsHint')}
          action={<Button onClick={create} loading={creating}><Plus className="w-4 h-4" />{t('createBackup')}</Button>} /></Card>
      ) : (
        <div className="grid sm:grid-cols-2 xl:grid-cols-3 gap-4">
          {backups.map((b) => (
            <Card key={b.name} className="p-5 flex flex-col">
              <div className="flex items-start gap-3 mb-3">
                <span className="w-11 h-11 rounded-2xl bg-brand-50 dark:bg-brand-500/10 text-brand-700 dark:text-brand-300 flex items-center justify-center shrink-0">
                  <Archive className="w-5 h-5" />
                </span>
                <div className="min-w-0">
                  <div className="font-semibold text-slate-900 dark:text-white text-sm break-all" dir="ltr" style={{ textAlign: 'start' }}>{b.name}</div>
                  <div className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">{b.created_at ? fmtDate(b.created_at, lang) : '—'}</div>
                </div>
              </div>
              <div className="flex flex-wrap items-center gap-2 mb-3">
                <Badge tone="slate">{t('size')}: {fmtBytes(b.size)}</Badge>
                <Badge tone={b.encrypted ? 'green' : 'amber'}>
                  {b.encrypted ? <><Lock className="w-3 h-3" />{t('encrypted')}</> : <><LockOpen className="w-3 h-3" />{t('notEncrypted')}</>}
                </Badge>
              </div>
              {b.sha256 && (
                <div className="text-[11px] text-slate-500 dark:text-slate-400 break-all mb-4" dir="ltr" style={{ textAlign: 'start' }}>
                  {t('sha256')}: {b.sha256}
                </div>
              )}
              <div className="mt-auto flex flex-wrap gap-2">
                <Button size="sm" variant="secondary" loading={downloading === b.name} onClick={() => download(b)}>
                  <Download className="w-4 h-4" />{t('downloadBackup')}
                </Button>
                <Button size="sm" variant="outline"
                  onClick={() => setConfirm({
                    message: t('restoreConfirm'),
                    run: async () => {
                      const res = await api.post<{ ok: boolean; detail?: string; apply?: { applied: boolean; detail?: string } }>(
                        `/backups/${encodeURIComponent(b.name)}/restore`);
                      if (res.apply && !res.apply.applied) {
                        toast('error', `${t('applyWarning')}${res.apply.detail ? ` — ${res.apply.detail}` : ''}`);
                      } else {
                        toast('success', t('restored'));
                      }
                      await reload(true);
                    },
                  })}>
                  <RotateCcw className="w-4 h-4" />{t('restore')}
                </Button>
                <Button size="sm" variant="ghost" className="!text-red-500 hover:!bg-red-50 dark:hover:!bg-red-500/10"
                  onClick={() => setConfirm({
                    message: t('deleteBackupConfirm'), danger: true,
                    run: async () => {
                      await api.del(`/backups/${encodeURIComponent(b.name)}`);
                      toast('success', t('deleted'));
                      await reload(true);
                    },
                  })}>
                  <Trash2 className="w-4 h-4" />{t('delete')}
                </Button>
              </div>
            </Card>
          ))}
        </div>
      )}

      <ConfirmDialog open={confirm !== null} message={confirm?.message ?? ''} danger={confirm?.danger}
        loading={confirmBusy} onClose={() => setConfirm(null)}
        onConfirm={async () => {
          if (!confirm) return;
          setConfirmBusy(true);
          try { await confirm.run(); setConfirm(null); }
          catch (e) { toast('error', errMsg(e)); }
          finally { setConfirmBusy(false); }
        }} />
    </div>
  );
}
