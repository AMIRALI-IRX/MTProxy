import { useState } from 'react';
import { KeyRound, LogOut, Plus, RefreshCw, ShieldCheck, Trash2, User as UserIcon } from 'lucide-react';
import { api, errMsg, setCsrf } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs, type TKey } from '../lib/i18n';
import type { ApiToken, User } from '../lib/types';
import { fmtDate } from '../lib/utils';
import {
  Badge, Button, Card, CardHeader, ConfirmDialog, CopyButton, Dialog, EmptyState, ErrorState,
  Field, IconButton, Input, Num, PageHeader, PageLoading, StaleBanner, rowCls, tableWrapCls, tdCls, theadCls, Th, useToast,
} from '../components/ui';
import { BrandLinks, useBranding } from '../components/BrandLinks';

export default function Account({ me, onUserChange, onSignedOut }: {
  me: User; onUserChange: (u: User) => void; onSignedOut: () => void;
}) {
  const { t, lang } = usePrefs();
  const toast = useToast();
  const branding = useBranding();
  const tokens = useAsync(() => api.get<{ tokens: ApiToken[] }>('/admins/me/tokens'), []);

  const [newUsername, setNewUsername] = useState('');
  const [usernamePw, setUsernamePw] = useState('');
  const [savingUsername, setSavingUsername] = useState(false);
  const [currentPw, setCurrentPw] = useState('');
  const [newPw, setNewPw] = useState('');
  const [confirmPw, setConfirmPw] = useState('');
  const [savingPw, setSavingPw] = useState(false);
  const [tokenName, setTokenName] = useState('');
  const [minting, setMinting] = useState(false);
  const [minted, setMinted] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<{ message: string; danger?: boolean; run: () => Promise<void> } | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);

  const changeUsername = async () => {
    if (!newUsername.trim() || !usernamePw) { toast('error', t('required')); return; }
    setSavingUsername(true);
    try {
      const res = await api.put<{ user?: User; csrf_token?: string }>('/admins/me/username',
        { username: newUsername.trim(), current_password: usernamePw });
      // The backend rotates the session + CSRF token on credential change.
      if (res.csrf_token) setCsrf(res.csrf_token);
      toast('success', t('usernameChanged'));
      onUserChange(res.user ?? { ...me, username: newUsername.trim() });
      setNewUsername(''); setUsernamePw('');
    } catch (e) { toast('error', errMsg(e)); }
    finally { setSavingUsername(false); }
  };

  const changePassword = async () => {
    if (!currentPw || !newPw) { toast('error', t('required')); return; }
    if (newPw !== confirmPw) { toast('error', t('passwordMismatch')); return; }
    if (newPw.length < 8) { toast('error', t('passwordMinHint')); return; }
    setSavingPw(true);
    try {
      const res = await api.put<{ csrf_token?: string }>('/admins/me/password',
        { current_password: currentPw, new_password: newPw });
      if (res.csrf_token) setCsrf(res.csrf_token);
      toast('success', t('passwordChanged'));
      setCurrentPw(''); setNewPw(''); setConfirmPw('');
    } catch (e) { toast('error', errMsg(e)); }
    finally { setSavingPw(false); }
  };

  const mint = async () => {
    if (minting) return;
    if (!tokenName.trim()) { toast('error', t('required')); return; }
    if (tokenName.trim().length > 64) { toast('error', t('badRequest')); return; }
    setMinting(true);
    try {
      const res = await api.post<{ token: string; id: number | string; name: string }>('/admins/me/tokens', { name: tokenName.trim() });
      setMinted(res.token);
      setTokenName('');
      toast('success', t('tokenCreated'));
      await tokens.reload(true);
    } catch (e) { toast('error', errMsg(e)); }
    finally { setMinting(false); }
  };

  return (
    <div>
      <PageHeader title={t('myAccount')} sub={t('accountSub')} />

      <Card className="p-5 mb-4">
        <div className="flex flex-wrap items-center gap-4">
          <span className="w-14 h-14 rounded-3xl bg-brand-gradient text-white font-extrabold text-xl flex items-center justify-center uppercase shadow-glow">
            {me.username.slice(0, 1)}
          </span>
          <div className="min-w-0">
            <div className="font-extrabold text-slate-900 dark:text-white text-lg" dir="ltr" style={{ textAlign: 'start' }}>{me.username}</div>
            <div className="flex flex-wrap items-center gap-2 mt-1">
              <Badge tone="violet">{t((['super_admin', 'admin', 'operator', 'read_only'].includes(me.role) ? me.role : 'admin') as TKey)}</Badge>
              {me.env_managed && <Badge tone="amber">{t('envManaged')}</Badge>}
            {me.env_managed && (
              <span className="w-full text-xs leading-5 text-slate-500 dark:text-slate-400">{t('envManagedHint')}</span>
            )}
              <span className="text-xs text-slate-500 dark:text-slate-400">
                {t('quotaUsed')}: {(me.quota_gb ?? 0) > 0 ? `${me.quota_used_gb ?? 0} / ${me.quota_gb} GB` : t('unlimited')}
                {me.last_login ? ` · ${t('lastLogin')}: ${fmtDate(me.last_login, lang)}` : ''}
              </span>
            </div>
          </div>
        </div>
        <div className="flex flex-wrap gap-1.5 mt-4">
          {(me.permissions ?? []).map((p) => {
            const key = `perm.${p}` as TKey;
            const label = t(key);
            return (
              <Badge key={p} tone="slate"><ShieldCheck className="w-3 h-3" />
                {label === key ? <Num>{p}</Num> : label}
              </Badge>
            );
          })}
        </div>
      </Card>

      <div className="grid min-w-0 lg:grid-cols-2 gap-4 items-start mb-4">
        <Card>
          <CardHeader title={<span className="inline-flex items-center gap-2"><UserIcon className="w-4 h-4 text-brand-600" />{t('changeUsername')}</span>} />
          <div className="px-5 pb-5 space-y-4">
            <Field label={t('newUsername')}>
              <Input value={newUsername} onChange={(e) => setNewUsername(e.target.value)} dir="ltr" className="text-start" autoComplete="off" />
            </Field>
            <Field label={t('currentPassword')}>
              <Input type="password" value={usernamePw} onChange={(e) => setUsernamePw(e.target.value)} dir="ltr" className="text-start" autoComplete="current-password" />
            </Field>
            <Button onClick={changeUsername} loading={savingUsername} disabled={!!me.env_managed || !newUsername.trim() || !usernamePw}>{t('save')}</Button>
          </div>
        </Card>

        <Card>
          <CardHeader title={<span className="inline-flex items-center gap-2"><KeyRound className="w-4 h-4 text-brand-600" />{t('changePassword')}</span>} />
          <div className="px-5 pb-5 space-y-4">
            <Field label={t('currentPassword')}>
              <Input type="password" value={currentPw} onChange={(e) => setCurrentPw(e.target.value)} dir="ltr" className="text-start" autoComplete="current-password" />
            </Field>
            <Field label={t('newPassword')}>
              <Input type="password" value={newPw} onChange={(e) => setNewPw(e.target.value)} dir="ltr" className="text-start" autoComplete="new-password" />
            </Field>
            <Field label={t('confirmPassword')}>
              <Input type="password" value={confirmPw} onChange={(e) => setConfirmPw(e.target.value)} dir="ltr" className="text-start" autoComplete="new-password" />
            </Field>
            <Button onClick={changePassword} loading={savingPw} disabled={!!me.env_managed || !currentPw || !newPw}>{t('save')}</Button>
          </div>
        </Card>
      </div>

      <Card className="mb-4">
        <CardHeader title={t('apiTokens')} sub={t('apiTokensHint')}
          action={<Button variant="outline" size="sm" onClick={() => tokens.reload(true)}><RefreshCw className="w-4 h-4" />{t('refresh')}</Button>} />
        <div className="px-5 pb-5">
          {tokens.error && tokens.data && <StaleBanner message={tokens.error} onRetry={() => tokens.reload(true)} />}
          <div className="flex flex-wrap gap-3 mb-4">
            <div className="min-w-0 flex-1 basis-52">
              <Input value={tokenName} aria-label={t('tokenName')} maxLength={64} onChange={(e) => setTokenName(e.target.value)} placeholder={t('tokenName')}
                onKeyDown={(e) => { if (e.key === 'Enter') mint(); }} />
            </div>
            <Button onClick={mint} loading={minting} disabled={!tokenName.trim()}><Plus className="w-4 h-4" />{t('mintToken')}</Button>
          </div>
          {tokens.loading && !tokens.data ? <PageLoading />
            : tokens.error && !tokens.data ? <ErrorState message={tokens.error} onRetry={() => tokens.reload()} />
            : !tokens.data?.tokens?.length ? <EmptyState title={t('noTokens')} />
            : (
              <div className={tableWrapCls}>
                <table className="w-full min-w-[560px]">
                  <thead className={theadCls}><tr>
                    <Th>{t('name')}</Th><Th>{t('createdAt')}</Th><Th>{t('lastUsed')}</Th><Th>{t('status')}</Th><Th className="text-end">{t('actions')}</Th>
                  </tr></thead>
                  <tbody>
                    {tokens.data.tokens.map((tok) => (
                      <tr key={String(tok.id)} className={rowCls}>
                        <td className={tdCls + ' font-medium'}>{tok.name}</td>
                        <td className={tdCls}>{fmtDate(tok.created_at, lang)}</td>
                        <td className={tdCls}>{tok.last_used_at ? fmtDate(tok.last_used_at, lang) : t('never')}</td>
                        <td className={tdCls}><Badge tone={tok.revoked ? 'red' : 'green'}>{tok.revoked ? t('revoked') : t('active')}</Badge></td>
                        <td className={tdCls + ' text-end'}>
                          {!tok.revoked && (
                            <IconButton label={t('revoke')} className="!text-red-500 hover:!bg-red-50 dark:hover:!bg-red-500/10"
                              onClick={() => setConfirm({
                                message: t('revokeTokenConfirm'), danger: true,
                                run: async () => {
                                  await api.del(`/admins/me/tokens/${encodeURIComponent(String(tok.id))}`);
                                  toast('success', t('tokenRevoked'));
                                  await tokens.reload(true);
                                },
                              })}>
                              <Trash2 className="w-[18px] h-[18px]" />
                            </IconButton>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
        </div>
      </Card>

      <Card className="p-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="font-bold text-slate-900 dark:text-white">{t('mySessions')}</h3>
            <p className="text-[13px] text-slate-500 dark:text-slate-400 mt-0.5">{t('signOutEverywhereConfirm')}</p>
          </div>
          <Button variant="danger"
            onClick={() => setConfirm({
              message: t('signOutEverywhereConfirm'), danger: true,
              run: async () => {
                await api.post('/admins/me/revoke-sessions');
                toast('success', t('sessionsRevoked'));
                onSignedOut();
              },
            })}>
            <LogOut className="w-4 h-4" />{t('signOutEverywhere')}
          </Button>
        </div>
      </Card>

      <Card className="p-5 mt-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="font-bold text-slate-900 dark:text-white">{t('about')}</h3>
            <p className="text-[13px] text-slate-500 dark:text-slate-400 mt-0.5">
              {t('appName')}{branding.version ? <> · {t('panelVersion')} <span dir="ltr">{branding.version}</span></> : null}
            </p>
          </div>
          <BrandLinks withLabels />
        </div>
      </Card>

      <Dialog open={minted !== null} onClose={() => setMinted(null)} dismissible={false} title={t('tokenCreated')}
        footer={<Button onClick={() => setMinted(null)}>{t('close')}</Button>}>
        <p className="text-sm text-amber-700 dark:text-amber-300 bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 rounded-xl px-4 py-3 mb-4">{t('tokenOnce')}</p>
        <div className="rounded-2xl bg-slate-950 text-emerald-300 font-mono text-[13px] p-4 break-all" dir="ltr">{minted}</div>
        <div className="mt-4">{minted && <CopyButton text={minted} label={t('copy')} size="md" />}</div>
      </Dialog>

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
