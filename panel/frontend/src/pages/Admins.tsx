import { useState } from 'react';
import { KeyRound, LogOut, Pencil, Plus, RefreshCw, Search, ShieldCheck, Trash2, UserCheck, UserX } from 'lucide-react';
import { api, errMsg } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs, type TKey } from '../lib/i18n';
import { ALL_PERMISSIONS, ROLE_PRESETS, type User } from '../lib/types';
import { fmtDate } from '../lib/utils';
import {
  Badge, Button, Card, ConfirmDialog, Dialog, EmptyState, ErrorState, Field, IconButton,
  Input, PageHeader, PageLoading, StaleBanner, Select, SwitchRow, rowCls, tableWrapCls, tdCls, theadCls, Th, useToast,
} from '../components/ui';

const ROLES = ['super_admin', 'admin', 'operator', 'read_only'];

export default function Admins({ me }: { me: User }) {
  const { t, lang } = usePrefs();
  const toast = useToast();
  const { data, loading, error, reload } = useAsync(() => api.get<{ admins: User[] }>('/admins'), []);
  const [query, setQuery] = useState('');
  const admins = (data?.admins ?? []).filter((u) =>
    !query.trim() || u.username.toLowerCase().includes(query.trim().toLowerCase()) ||
    u.role.toLowerCase().includes(query.trim().toLowerCase()));

  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<User | null>(null);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState('operator');
  const [quota, setQuota] = useState('0');
  const [perms, setPerms] = useState<string[]>(ROLE_PRESETS.operator);
  const [formError, setFormError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [confirm, setConfirm] = useState<{ message: string; danger?: boolean; run: () => Promise<void> } | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);
  const [resetFor, setResetFor] = useState<User | null>(null);
  const [resetPw, setResetPw] = useState('');
  const [resetBusy, setResetBusy] = useState(false);

  const openCreate = () => {
    setEditing(null); setUsername(''); setPassword(''); setRole('operator');
    setQuota('0'); setPerms(ROLE_PRESETS.operator); setFormError(null); setFormOpen(true);
  };
  const openEdit = (u: User) => {
    setEditing(u); setUsername(u.username); setPassword(''); setRole(u.role);
    setQuota(String(u.quota_gb ?? 0)); setPerms(u.permissions ?? []); setFormError(null); setFormOpen(true);
  };
  const changeRole = (r: string) => { setRole(r); setPerms(ROLE_PRESETS[r] ?? []); };
  const togglePerm = (p: string, v: boolean) =>
    setPerms((prev) => v ? [...new Set([...prev, p])] : prev.filter((x) => x !== p));

  const submit = async () => {
    if (!editing && (!username.trim() || !password)) { setFormError(t('required')); return; }
    if (!editing && password.length < 8) { setFormError(t('passwordMinHint')); return; }
    const quotaGb = quota.trim() === '' ? NaN : Number(quota);
    if (!isFinite(quotaGb) || quotaGb < 0) { setFormError(t('invalidNumber')); return; }
    setSaving(true); setFormError(null);
    try {
      if (editing) {
        await api.put(`/admins/${encodeURIComponent(editing.username)}`, {
          role, quota_gb: quotaGb, permissions: perms,
        });
        toast('success', t('adminUpdated'));
      } else {
        await api.post('/admins', {
          username: username.trim(), password, role,
          quota_gb: quotaGb, permissions: perms,
        });
        toast('success', t('adminCreated'));
      }
      setFormOpen(false);
      await reload(true);
    } catch (e) { setFormError(errMsg(e)); }
    finally { setSaving(false); }
  };

  const ask = (message: string, danger: boolean, run: () => Promise<void>) => setConfirm({ message, danger, run });

  const doReset = async () => {
    if (!resetFor || !resetPw) return;
    if (resetPw.length < 8) { toast('error', t('passwordMinHint')); return; }
    setResetBusy(true);
    try {
      await api.put(`/admins/${encodeURIComponent(resetFor.username)}`, { password: resetPw });
      toast('success', t('passwordReset'));
      setResetFor(null); setResetPw('');
    } catch (e) { toast('error', errMsg(e)); }
    finally { setResetBusy(false); }
  };

  if (loading && !data) return <><PageHeader title={t('admins')} sub={t('adminsSub')} /><PageLoading /></>;
  if (error && !data) return <><PageHeader title={t('admins')} /><ErrorState message={error} onRetry={() => reload()} /></>;

  return (
    <div>
      <PageHeader title={t('admins')} sub={t('adminsSub')}
        action={<>
          <Button variant="outline" size="sm" onClick={() => reload(true)}><RefreshCw className="w-4 h-4" />{t('refresh')}</Button>
          <Button size="sm" onClick={openCreate}><Plus className="w-4 h-4" />{t('newAdmin')}</Button>
        </>} />
      {error && data && <StaleBanner message={error} onRetry={() => reload(true)} />}

      <Card>
        <div className="px-5 pt-5 pb-4">
          <div className="relative max-w-md">
            <Search className="w-[18px] h-[18px] absolute start-3.5 top-1/2 -translate-y-1/2 text-slate-500 dark:text-slate-400" />
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('search')} aria-label={t('search')} className="ps-10" />
          </div>
        </div>
        {admins.length === 0 ? <EmptyState title={query ? t('noResults') : t('noData')} /> : (
          <div className={tableWrapCls}>
            <table className="w-full min-w-[820px]">
              <thead className={theadCls}><tr>
                <Th>{t('username')}</Th><Th>{t('role')}</Th><Th>{t('quotaUsed')}</Th>
                <Th>{t('proxyCount')}</Th><Th>{t('lastLogin')}</Th><Th>{t('status')}</Th>
                <Th className="text-end">{t('actions')}</Th>
              </tr></thead>
              <tbody>
                {admins.map((u) => (
                  <tr key={String(u.id) + u.username} className={rowCls}>
                    <td className={tdCls}>
                      <div className="flex items-center gap-2.5">
                        <span className="w-9 h-9 rounded-xl bg-brand-50 dark:bg-brand-500/10 text-brand-700 dark:text-brand-300 font-bold flex items-center justify-center uppercase">
                          {u.username.slice(0, 1)}
                        </span>
                        <div>
                          <div className="font-semibold text-slate-900 dark:text-white" dir="ltr" style={{ textAlign: 'start' }}>{u.username}</div>
                          <div className="text-xs text-slate-500 dark:text-slate-400">{t('createdAt')}: {fmtDate(u.created_at, lang)}</div>
                        </div>
                      </div>
                    </td>
                    <td className={tdCls}>
                      <Badge tone={u.role === 'super_admin' ? 'violet' : u.role === 'admin' ? 'blue' : 'slate'}>
                        {t((ROLES.includes(u.role) ? u.role : 'admin') as TKey)}
                      </Badge>
                      {u.env_managed && <Badge tone="amber">{t('envManaged')}</Badge>}
                    </td>
                    <td className={tdCls}>
                      {(u.quota_gb ?? 0) > 0 ? `${u.quota_used_gb ?? 0} / ${u.quota_gb} GB` : t('unlimited')}
                    </td>
                    <td className={tdCls}>{u.proxy_count ?? '—'}</td>
                    <td className={tdCls}>{u.last_login ? fmtDate(u.last_login, lang) : t('never')}</td>
                    <td className={tdCls}>
                      <Badge tone={u.disabled ? 'red' : 'green'}>{u.disabled ? t('disabled') : t('active')}</Badge>
                    </td>
                    <td className={tdCls + ' text-end'}>
                      <div className="flex justify-end gap-0.5">
                        {!u.env_managed && (
                          <IconButton label={t('edit')} onClick={() => openEdit(u)}><Pencil className="w-[18px] h-[18px]" /></IconButton>
                        )}
                        {!u.env_managed && (
                          <IconButton label={t('resetPassword')} onClick={() => { setResetFor(u); setResetPw(''); }}><KeyRound className="w-[18px] h-[18px]" /></IconButton>
                        )}
                        {u.username !== me.username && (
                          <IconButton label={t('revokeSessions')}
                            onClick={() => ask(t('revokeConfirm'), false, async () => {
                              await api.post(`/admins/${encodeURIComponent(u.username)}/revoke-sessions`);
                              toast('success', t('sessionsRevoked'));
                            })}>
                            <LogOut className="w-[18px] h-[18px]" />
                          </IconButton>
                        )}
                        {u.username !== me.username && !u.env_managed && (
                          <IconButton label={u.disabled ? t('enableAccount') : t('disableAccount')}
                            onClick={() => ask(u.disabled ? t('enableAccount') + '؟' : t('disableAccount') + '؟', !u.disabled, async () => {
                              await api.put(`/admins/${encodeURIComponent(u.username)}`, { disabled: !u.disabled });
                              toast('success', u.disabled ? t('accountEnabled') : t('accountDisabled'));
                              await reload(true);
                            })}>
                            {u.disabled ? <UserCheck className="w-[18px] h-[18px]" /> : <UserX className="w-[18px] h-[18px]" />}
                          </IconButton>
                        )}
                        {u.username !== me.username && !u.env_managed && (
                          <IconButton label={t('delete')} className="!text-red-500 hover:!bg-red-50 dark:hover:!bg-red-500/10"
                            onClick={() => ask(t('deleteAdminConfirm'), true, async () => {
                              await api.del(`/admins/${encodeURIComponent(u.username)}`);
                              toast('success', t('deleted'));
                              await reload(true);
                            })}>
                            <Trash2 className="w-[18px] h-[18px]" />
                          </IconButton>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Dialog open={formOpen} onClose={() => setFormOpen(false)} wide
        title={editing ? `${t('editAdmin')} — ${editing.username}` : t('createAdmin')}
        footer={<>
          <Button variant="outline" onClick={() => setFormOpen(false)} disabled={saving}>{t('cancel')}</Button>
          <Button onClick={submit} loading={saving}>{editing ? t('save') : t('create')}</Button>
        </>}>
        <div className="space-y-4">
          {formError && <div role="alert" className="rounded-xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-sm px-4 py-3 break-words">{formError}</div>}
          <div className="grid sm:grid-cols-2 gap-4">
            {!editing && (
              <>
                <Field label={t('username')} hint={t('usernameHint')}>
                  <Input value={username} onChange={(e) => setUsername(e.target.value)} dir="ltr" className="text-start" autoComplete="off" autoFocus />
                </Field>
                <Field label={t('password')} hint={t('passwordMinHint')}>
                  <Input type="password" value={password} onChange={(e) => setPassword(e.target.value)} dir="ltr" className="text-start" autoComplete="new-password" />
                </Field>
              </>
            )}
            <Field label={t('role')} hint={t('rolePresetHint')}>
              <Select value={role} onChange={(e) => changeRole(e.target.value)}
                disabled={!!editing && editing.username === me.username}>
                {ROLES.map((r) => (
                  <option key={r} value={r} disabled={r === 'super_admin' && me.role !== 'super_admin'}>
                    {t(r as TKey)}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label={t('quota')}>
              <Input type="number" min={0} step="any" value={quota} onChange={(e) => setQuota(e.target.value)} dir="ltr" className="text-start" />
            </Field>
          </div>
          <div>
            <h4 className="flex items-center gap-2 text-sm font-bold text-slate-800 dark:text-slate-100 mb-1">
              <ShieldCheck className="w-4 h-4 text-brand-600" />{t('customPermissions')}
            </h4>
            <div className="grid sm:grid-cols-2 gap-x-6">
              {ALL_PERMISSIONS.map((p) => (
                <SwitchRow key={p} label={t(`perm.${p}` as TKey)} checked={perms.includes(p)}
                  onChange={(v) => togglePerm(p, v)} />
              ))}
            </div>
          </div>
        </div>
      </Dialog>

      <Dialog open={resetFor !== null} onClose={() => setResetFor(null)}
        title={`${t('resetPassword')}${resetFor ? ` — ${resetFor.username}` : ''}`}
        footer={<>
          <Button variant="outline" onClick={() => setResetFor(null)} disabled={resetBusy}>{t('cancel')}</Button>
          <Button onClick={doReset} loading={resetBusy} disabled={!resetPw}>{t('save')}</Button>
        </>}>
        <Field label={t('newPassword')} hint={t('passwordMinHint')}>
          <Input type="password" value={resetPw} onChange={(e) => setResetPw(e.target.value)}
            dir="ltr" className="text-start" autoComplete="new-password" autoFocus />
        </Field>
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
