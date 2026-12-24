import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity, ArrowRightLeft, CheckCircle2, ChevronDown, Copy, Globe, Info, MoreVertical,
  PauseCircle, Pencil, PlayCircle, Plus, RefreshCw, RotateCw, Search, Server, Trash2, Users, XCircle,
} from 'lucide-react';
import { Area, AreaChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { api, errMsg } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs } from '../lib/i18n';
import type { ApplyResult, NodesResponse, ProxyNode, Subscription, TrafficPoint } from '../lib/types';
import { copyText, cx, daysLeft, fmtBytes, fmtDate, fmtRelative, fmtTime } from '../lib/utils';
import {
  Badge, Button, Card, ConfirmDialog, Dialog, EmptyState, ErrorState, Field, IconButton,
  Input, LinkPair, Num, PageHeader, PageLoading, StaleBanner, Select, StatCard, SwitchRow, Textarea, Th, maskLink,
  rowCls, statusTone, tableWrapCls, tdCls, theadCls, useToast,
} from '../components/ui';
import {
  NodeSelect, deploymentStatusKey, isValidNodeSelection, nodeSelectionBody, type NodeSelection,
} from '../components/NodeSelect';

interface ProxyForm {
  name: string; days: string; note: string; port_name: string; volume_gb: string;
  users: string; ip_limit: string; coefficient: string; port: string; active: boolean;
}
const emptyForm: ProxyForm = {
  name: '', days: '30', note: '', port_name: '', volume_gb: '0',
  users: '1', ip_limit: '0', coefficient: '1', port: '443', active: true,
};

function statusLabel(t: ReturnType<typeof usePrefs>['t'], s: string) {
  return t((['active', 'suspended', 'expired', 'inactive', 'disabled'].includes(s) ? s : 'unknown') as 'active');
}

export default function Proxies({ canManage }: { canManage: boolean }) {
  const { t, lang } = usePrefs();
  const toast = useToast();
  const { data, loading, error, reload } = useAsync(
    () => api.get<{ subscriptions: Subscription[] }>('/subscriptions'), []);
  const subs = useMemo(() => data?.subscriptions ?? [], [data]);

  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [sort, setSort] = useState<{ key: string; dir: 1 | -1 }>({ key: 'created_at', dir: -1 });
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Subscription | null>(null);
  const [form, setForm] = useState<ProxyForm>(emptyForm);
  const [formError, setFormError] = useState<string | null>(null);
  const [initialDays, setInitialDays] = useState('');
  const [saving, setSaving] = useState(false);
  const [createdLinks, setCreatedLinks] = useState<Subscription[] | null>(null);
  const [confirm, setConfirm] = useState<{ message: string; danger?: boolean; run: () => Promise<void> } | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);
  const [menuFor, setMenuFor] = useState<number | null>(null);
  const [trafficFor, setTrafficFor] = useState<Subscription | null>(null);
  // Node picker data — loaded fresh each time the create/move dialog opens.
  const [nodes, setNodes] = useState<ProxyNode[] | null>(null);
  const [nodesLoading, setNodesLoading] = useState(false);
  const [nodesError, setNodesError] = useState<string | null>(null);
  const [nodeSel, setNodeSel] = useState<NodeSelection>('');
  const [moveFor, setMoveFor] = useState<Subscription | null>(null);
  const [moveSel, setMoveSel] = useState<NodeSelection>('');
  const [moveError, setMoveError] = useState<string | null>(null);
  const [moving, setMoving] = useState(false);

  const nodesSeq = useRef(0);
  const loadNodes = async () => {
    const mySeq = ++nodesSeq.current;
    // Never let the picker validate against a previous opening's node list.
    setNodes(null); setNodesLoading(true); setNodesError(null);
    try {
      const res = await api.get<NodesResponse>('/nodes');
      if (nodesSeq.current === mySeq) setNodes(res.nodes ?? []);
    } catch (e) { if (nodesSeq.current === mySeq) setNodesError(errMsg(e)); }
    finally { if (nodesSeq.current === mySeq) setNodesLoading(false); }
  };
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onDoc = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) setMenuFor(null);
    };
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setMenuFor(null); };
    document.addEventListener('mousedown', onDoc);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDoc);
      document.removeEventListener('keydown', onKey);
    };
  }, []);

  // Drop ids that no longer exist (deleted elsewhere / after a bulk op).
  useEffect(() => {
    setSelected((prev) => {
      const alive = new Set(subs.map((s) => s.id));
      const next = new Set([...prev].filter((id) => alive.has(id)));
      return next.size === prev.size ? prev : next;
    });
  }, [subs]);

  const onSort = (key: string) => setSort((s) => s.key === key ? { key, dir: s.dir === 1 ? -1 : 1 } : { key, dir: 1 });

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    let rows = subs.filter((s) =>
      (statusFilter === 'all' || s.status === statusFilter) &&
      (!q || s.name.toLowerCase().includes(q) || String(s.port).includes(q) ||
        (s.created_by ?? '').toLowerCase().includes(q) || (s.note ?? '').toLowerCase().includes(q) ||
        (s.node_name ?? '').toLowerCase().includes(q)));
    const val = (s: Subscription): string | number => {
      switch (sort.key) {
        case 'name': return s.name.toLowerCase();
        case 'port': return s.port;
        case 'volume_gb': return s.volume_gb;
        case 'status': return s.status;
        case 'node_name': return (s.node_name ?? '').toLowerCase();
        case 'expires_at': return s.expires_at ?? '9999';
        default: return s.created_at ?? '';
      }
    };
    rows = [...rows].sort((a, b) => {
      const va = val(a), vb = val(b);
      return (va < vb ? -1 : va > vb ? 1 : 0) * sort.dir;
    });
    return rows;
  }, [subs, query, statusFilter, sort]);

  const counts = useMemo(() => ({
    total: subs.length,
    active: subs.filter((s) => s.status === 'active').length,
    suspended: subs.filter((s) => s.status === 'suspended').length,
    expired: subs.filter((s) => s.status === 'expired').length,
  }), [subs]);
  const hasDomain = subs.some((s) => s.public_domain || s.link_domain);

  const toggleSelect = (id: number) => setSelected((prev) => {
    const next = new Set(prev);
    if (next.has(id)) next.delete(id); else next.add(id);
    return next;
  });
  const allFilteredSelected = filtered.length > 0 && filtered.every((s) => selected.has(s.id));
  const toggleAll = () => setSelected((prev) => {
    const next = new Set(prev);
    if (allFilteredSelected) filtered.forEach((s) => next.delete(s.id));
    else filtered.forEach((s) => next.add(s.id));
    return next;
  });

  const reportApply = (apply?: ApplyResult) => {
    if (apply && !apply.applied) {
      toast('error', `${t('applyWarning')}${apply.failed_ports?.length ? `: ${apply.failed_ports.join(', ')}` : ''}${apply.detail ? ` — ${apply.detail}` : ''}`);
    }
  };

  const openCreate = () => {
    setEditing(null); setForm(emptyForm); setFormError(null);
    setNodeSel(''); setFormOpen(true); void loadNodes();
  };
  const openEdit = (s: Subscription) => {
    setEditing(s); setFormError(null);
    const dl = daysLeft(s.expires_at);
    setInitialDays(s.expires_at ? String(Math.max(0, dl ?? 0)) : '');
    setForm({
      name: s.name, days: s.expires_at ? String(Math.max(0, dl ?? 0)) : '', note: s.note ?? '',
      port_name: s.port_name ?? '', volume_gb: String(s.volume_gb ?? 0),
      users: String(s.user_count ?? 1), ip_limit: String(s.ip_limit ?? 0),
      coefficient: String(s.coefficient ?? 1), port: String(s.port ?? 443),
      active: s.status === 'active',
    });
    setFormOpen(true);
  };

  const submitForm = async () => {
    const port = Number(form.port);
    if (!Number.isInteger(port) || !(port === 443 || (port >= 1024 && port <= 65535))) { setFormError(t('invalidPort')); return; }
    if (form.name.trim().length > 128 || form.note.length > 1000 || form.port_name.length > 64) {
      setFormError(t('badRequest')); return;
    }
    const nodeBody = editing ? null : nodeSelectionBody(nodeSel);
    if (!editing && (!nodeBody || !isValidNodeSelection(nodeSel, nodes))) {
      setFormError(t('nodeRequired')); return;
    }
    // Empty days = no expiry. On edit that must be sent as 0, because an
    // omitted days field means "keep the current expiry" to the backend.
    const days = form.days.trim() === '' ? (editing ? 0 : undefined) : Number(form.days);
    const volume = form.volume_gb.trim() === '' ? NaN : Number(form.volume_gb);
    const users = form.users.trim() === '' ? NaN : Number(form.users);
    const ipLimit = form.ip_limit.trim() === '' ? NaN : Number(form.ip_limit);
    const coefficient = form.coefficient.trim() === '' ? NaN : Number(form.coefficient);
    if ((days !== undefined && (!Number.isInteger(days) || days < 0 || days > 36500))
      || !isFinite(volume) || volume < 0 || volume > 1e7
      || !Number.isInteger(users) || users < 1 || users > 16
      || !Number.isInteger(ipLimit) || ipLimit < 0 || ipLimit > 100000
      || !isFinite(coefficient) || coefficient <= 0 || coefficient > 1000) {
      setFormError(t('invalidNumber')); return;
    }
    const body = {
      ...(nodeBody ?? {}),
      name: form.name.trim(),
      // On edit, only send days when the admin actually changed it, so an
      // unrelated edit never shifts the expiry origin.
      days: editing && form.days === initialDays ? undefined : days,
      note: form.note, port_name: form.port_name,
      volume_gb: volume, users, ip_limit: ipLimit, coefficient,
      port, active: form.active,
    };
    setSaving(true); setFormError(null);
    try {
      if (editing) {
        const res = await api.put<{ subscriptions: Subscription[]; apply: ApplyResult }>(`/subscriptions/${editing.id}`, body);
        toast('success', t('proxyUpdated')); reportApply(res.apply);
        setFormOpen(false);
      } else {
        const res = await api.post<{ subscription: Subscription; subscriptions: Subscription[]; apply: ApplyResult }>('/subscriptions', body);
        toast('success', t('proxyCreated')); reportApply(res.apply);
        setFormOpen(false);
        setCreatedLinks(res.subscriptions?.length ? res.subscriptions : [res.subscription]);
      }
      await reload(true);
    } catch (e) { setFormError(errMsg(e)); }
    finally { setSaving(false); }
  };

  const rowAction = async (s: Subscription, op: 'suspend' | 'reactivate' | 'renew' | 'delete') => {
    setMenuFor(null);
    try {
      const res = await api.post<{ ok: boolean; apply: ApplyResult }>(`/subscriptions/${s.id}/${op}`);
      toast('success', op === 'suspend' ? t('suspendedOk') : op === 'reactivate' ? t('reactivatedOk') : op === 'renew' ? t('renewedOk') : t('deleted'));
      reportApply(res.apply);
      setSelected((prev) => { const n = new Set(prev); n.delete(s.id); return n; });
      await reload(true);
    } catch (e) { toast('error', errMsg(e)); }
  };

  const bulk = (op: 'suspend' | 'reactivate' | 'delete') => {
    const ids = [...selected];
    setConfirm({
      message: `${t('bulkConfirm')} (${ids.length} ${t('items')})`, danger: op === 'delete',
      run: async () => {
        const res = await api.post<{ ok: boolean; apply: ApplyResult }>('/subscriptions/bulk', { ids, op });
        toast('success', t('bulkDone')); reportApply(res.apply);
        setSelected(new Set());
        await reload(true);
      },
    });
  };

  const openMove = (s: Subscription) => {
    setMenuFor(null); setMoveFor(s); setMoveSel(''); setMoveError(null);
    void loadNodes();
  };

  const submitMove = async () => {
    if (!moveFor) return;
    const nodeBody = nodeSelectionBody(moveSel);
    if (!nodeBody || !isValidNodeSelection(moveSel, nodes, moveFor.node_id)) {
      setMoveError(t('nodeRequired')); return;
    }
    setMoving(true); setMoveError(null);
    try {
      const res = await api.post<{ ok: boolean; message?: string; deployment?: { status?: string } }>(
        `/subscriptions/${moveFor.id}/move`, nodeBody);
      toast(res.ok === false ? 'error' : 'success',
        res.message || `${t('moveSuccess')}${res.deployment?.status ? ` — ${t('deploymentStatus')}: ${t(deploymentStatusKey(res.deployment.status))}` : ''}`);
      setMoveFor(null);
      await reload(true);
    } catch (e) { setMoveError(errMsg(e)); }
    finally { setMoving(false); }
  };

  const copyLink = async (link?: string | null) => {
    setMenuFor(null);
    if (!link) return;
    const ok = await copyText(link);
    toast(ok ? 'success' : 'error', ok ? t('copied') : t('copyFailed'));
  };

  const testConnection = async (s: Subscription) => {
    setMenuFor(null);
    toast('info', t('testing'));
    try {
      const res = await api.post<{ ok: boolean; latency_ms?: number; detail?: string }>(`/subscriptions/${s.id}/test`);
      if (res.ok) toast('success', `${t('testOk')}${res.latency_ms !== undefined ? ` — ${t('latency')}: ${res.latency_ms} ${t('ms')}` : ''}`);
      else toast('error', `${t('testFailed')}${res.detail ? `: ${res.detail}` : ''}`);
    } catch (e) { toast('error', errMsg(e)); }
  };

  if (loading && !data) return <><PageHeader title={t('proxies')} sub={t('proxiesSub')} /><PageLoading /></>;
  if (error && !data) return <><PageHeader title={t('proxies')} /><ErrorState message={error} onRetry={() => reload()} /></>;

  return (
    <div>
      <PageHeader title={t('proxies')} sub={t('proxiesSub')}
        action={<>
          <Button variant="outline" size="sm" onClick={() => reload(true)}><RefreshCw className="w-4 h-4" />{t('refresh')}</Button>
          {canManage && <Button size="sm" onClick={openCreate}><Plus className="w-4 h-4" />{t('newProxy')}</Button>}
        </>} />
      {error && data && <StaleBanner message={error} onRetry={() => reload(true)} />}

      <div className="grid grid-cols-2 xl:grid-cols-4 gap-3 sm:gap-4 mb-4">
        <StatCard icon={<Users className="w-5 h-5" />} label={t('totalProxies')} value={counts.total} />
        <StatCard icon={<CheckCircle2 className="w-5 h-5" />} label={t('activeProxies')} value={counts.active}
          tone="bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300" />
        <StatCard icon={<PauseCircle className="w-5 h-5" />} label={t('suspended')} value={counts.suspended}
          tone="bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-300" />
        <StatCard icon={<XCircle className="w-5 h-5" />} label={t('expired')} value={counts.expired}
          tone="bg-red-50 text-red-700 dark:bg-red-500/10 dark:text-red-300" />
      </div>

      {!hasDomain && subs.length > 0 && (
        <div className="mb-4 flex gap-2.5 rounded-2xl bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-amber-800 dark:text-amber-200 text-[13px] px-4 py-3">
          <Info className="w-4 h-4 shrink-0 mt-0.5" /><span>{t('noDomainHint')}</span>
        </div>
      )}

      <Card>
        <div className="flex flex-wrap items-center gap-3 px-5 pt-5 pb-4">
          <div className="relative min-w-0 flex-1 basis-52">
            <Search className="w-[18px] h-[18px] absolute start-3.5 top-1/2 -translate-y-1/2 text-slate-500 dark:text-slate-400" />
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('searchProxies')} aria-label={t('searchProxies')} className="ps-10" />
          </div>
          <Select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)} aria-label={t('filterStatus')} className="!w-auto max-w-full">
            <option value="all">{t('filterStatus')}: {t('all')}</option>
            <option value="active">{t('active')}</option>
            <option value="suspended">{t('suspended')}</option>
            <option value="expired">{t('expired')}</option>
            <option value="inactive">{t('inactive')}</option>
          </Select>
          <span className="text-xs text-slate-500 dark:text-slate-400">{t('showing')} {filtered.length} / {subs.length} {t('items')}</span>
        </div>

        {canManage && selected.size > 0 && (
          <div className="mx-5 mb-4 flex flex-wrap items-center gap-2 rounded-2xl bg-brand-50 dark:bg-brand-500/10 border border-brand-100 dark:border-brand-500/20 px-4 py-3">
            <span className="text-sm font-semibold text-brand-800 dark:text-brand-200">{selected.size} {t('bulkSelected')}</span>
            <span className="flex-1" />
            <Button size="sm" variant="secondary" onClick={() => bulk('suspend')}><PauseCircle className="w-4 h-4" />{t('bulkSuspend')}</Button>
            <Button size="sm" variant="secondary" onClick={() => bulk('reactivate')}><PlayCircle className="w-4 h-4" />{t('bulkReactivate')}</Button>
            <Button size="sm" variant="danger" onClick={() => bulk('delete')}><Trash2 className="w-4 h-4" />{t('bulkDelete')}</Button>
            <Button size="sm" variant="ghost" onClick={() => setSelected(new Set())}>{t('clearSelection')}</Button>
          </div>
        )}

        {subs.length === 0 ? (
          <EmptyState title={t('noProxies')} hint={t('noProxiesHint')}
            action={canManage ? <Button onClick={openCreate}><Plus className="w-4 h-4" />{t('newProxy')}</Button> : undefined} />
        ) : filtered.length === 0 ? (
          <EmptyState title={t('noResults')} />
        ) : (
          <div className={tableWrapCls} ref={menuRef}>
            <table className="w-full min-w-[880px] text-[13px] [&_td]:px-3 [&_th]:px-3">
              <thead className={theadCls}>
                <tr>
                  {canManage && (
                    <th className="px-4 py-3 w-10">
                      <input type="checkbox" aria-label={t('selectAll')} checked={allFilteredSelected} onChange={toggleAll}
                        className="w-4 h-4 rounded accent-brand-600 cursor-pointer" />
                    </th>
                  )}
                  <Th sortKey="name" sort={sort} onSort={onSort}>{t('title')}</Th>
                  <Th sortKey="status" sort={sort} onSort={onSort}>{t('status')}</Th>
                  <Th sortKey="node_name" sort={sort} onSort={onSort}>{t('proxyNode')}</Th>
                  <Th sortKey="port" sort={sort} onSort={onSort}>{t('port')}</Th>
                  <Th sortKey="volume_gb" sort={sort} onSort={onSort}>{t('volume')}</Th>
                  <Th>{t('users')} / IP</Th>
                  <Th sortKey="expires_at" sort={sort} onSort={onSort}>{t('expiresAt')}</Th>
                  <Th>{t('connectionLinks')}</Th>
                  <Th className="sticky end-0 z-10 bg-slate-50/95 text-end shadow-[-8px_0_12px_-10px_rgba(10,40,110,.45)] rtl:shadow-[8px_0_12px_-10px_rgba(10,40,110,.45)] dark:bg-obsidian-bg2/95">{t('actions')}</Th>
                </tr>
              </thead>
              <tbody>
                {filtered.map((s, rowIdx) => {
                  const dl = daysLeft(s.expires_at);
                  return (
                    <tr key={s.id} className={rowCls}>
                      {canManage && (
                        <td className="px-4 py-3.5">
                          <input type="checkbox" aria-label={s.name} checked={selected.has(s.id)} onChange={() => toggleSelect(s.id)}
                            className="w-4 h-4 rounded accent-brand-600 cursor-pointer" />
                        </td>
                      )}
                      <td className={tdCls}>
                        <div className="max-w-[200px] break-words font-semibold text-slate-900 dark:text-white">{s.name}</div>
                        <div className="text-xs text-slate-500 dark:text-slate-400 max-w-[200px] truncate" title={s.note || undefined}>
                          {s.created_by ? `${t('createdBy')}: ${s.created_by}` : ''}
                          {s.secret_hint ? ` · ${t('secretHint')}: ${s.secret_hint}` : ''}
                          {s.note ? ` · ${s.note}` : ''}
                        </div>
                      </td>
                      <td className={tdCls}><Badge tone={statusTone(s.status)}>{statusLabel(t, s.status)}</Badge></td>
                      <td className={tdCls}>
                        <div className="inline-flex items-center gap-1.5 font-medium text-slate-800 dark:text-slate-100">
                          <Server className="w-3.5 h-3.5 text-brand-600 shrink-0" />
                          {s.node_name || '—'}
                        </div>
                        <div className="mt-1 flex flex-wrap items-center gap-1.5">
                          <Badge className="whitespace-normal text-start leading-4" tone={statusTone(s.deployment_status ?? 'unknown')}>
                            {t('deploymentStatus')}: {t(deploymentStatusKey(s.deployment_status))}
                          </Badge>
                          {s.last_synced_at && (
                            <span className="text-xs text-slate-500 dark:text-slate-400">
                              {t('lastSynced')}: {fmtRelative(s.last_synced_at, lang)}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className={tdCls}><span dir="ltr">{s.port}</span>{s.port_name ? <span className="text-xs text-slate-500 dark:text-slate-400"> ({s.port_name})</span> : null}</td>
                      <td className={tdCls}>{s.volume_gb > 0 ? <Num>{s.volume_gb} GB</Num> : t('unlimited')}
                        <span className="text-xs text-slate-500 dark:text-slate-400"> · <Num>×{s.coefficient}</Num></span></td>
                      <td className={tdCls}><Num>{s.user_count}</Num> / {s.ip_limit > 0 ? <Num>{s.ip_limit}</Num> : t('unlimited')}</td>
                      <td className={tdCls}>
                        {s.expires_at ? (
                          <>
                            <div>{fmtDate(s.expires_at, lang)}</div>
                            <div className={cx('text-xs', dl !== null && dl < 0 ? 'text-red-500' : dl !== null && dl <= 3 ? 'text-amber-500' : 'text-slate-500 dark:text-slate-400')}>
                              {dl !== null && dl >= 0 ? `${dl} ${t('daysLeft')}` : t('expired')}
                            </div>
                          </>
                        ) : t('noExpiry')}
                      </td>
                      <td className={tdCls}>
                        <div className="flex gap-1.5 whitespace-nowrap">
                          {s.link_ip && <Button size="sm" variant="secondary" onClick={() => copyLink(s.link_ip)}><Copy className="w-3.5 h-3.5" />IP</Button>}
                          {s.link_domain && <Button size="sm" variant="secondary" onClick={() => copyLink(s.link_domain)}><Globe className="w-3.5 h-3.5" />{t('domainShort')}</Button>}
                          {!s.link_ip && !s.link_domain && <span className="text-slate-500 dark:text-slate-400">—</span>}
                        </div>
                      </td>
                      <td className={cx(tdCls, 'sticky end-0 z-10 bg-white/95 text-end shadow-[-8px_0_12px_-10px_rgba(10,40,110,.45)] rtl:shadow-[8px_0_12px_-10px_rgba(10,40,110,.45)] dark:bg-obsidian-card/95')}>
                        <IconButton label={t('actions')} aria-haspopup="menu" aria-expanded={menuFor === s.id}
                          onClick={() => setMenuFor(menuFor === s.id ? null : s.id)}>
                          <MoreVertical className="w-5 h-5" />
                        </IconButton>
                        {menuFor === s.id && (
                          <div role="menu" className={cx('absolute end-3 z-30 w-60 max-w-[80vw] rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 shadow-2xl py-1.5 text-start animate-[dialogIn_.15s_ease-out]',
                            rowIdx >= filtered.length - 2 && filtered.length > 2 ? 'bottom-12' : 'top-12')}>
                            {s.link_ip && <MenuItem icon={<Copy className="w-4 h-4" />} label={t('copyIpLink')} onClick={() => copyLink(s.link_ip)} />}
                            {s.link_domain && <MenuItem icon={<Globe className="w-4 h-4" />} label={t('copyDomainLink')} onClick={() => copyLink(s.link_domain)} />}
                            {s.link_classic && <MenuItem icon={<Copy className="w-4 h-4" />} label={t('copyClassicLink')} onClick={() => copyLink(s.link_classic)} />}
                            <MenuItem icon={<Activity className="w-4 h-4" />} label={t('testConnection')} onClick={() => testConnection(s)} />
                            <MenuItem icon={<ChevronDown className="w-4 h-4 rotate-[-90deg]" />} label={t('trafficDetail')} onClick={() => { setMenuFor(null); setTrafficFor(s); }} />
                            {canManage && <>
                              <div className="my-1 border-t border-slate-100 dark:border-slate-800" />
                              <MenuItem icon={<Pencil className="w-4 h-4" />} label={t('edit')} onClick={() => { setMenuFor(null); openEdit(s); }} />
                              <MenuItem icon={<ArrowRightLeft className="w-4 h-4" />} label={t('moveToNode')} onClick={() => openMove(s)} />
                              <MenuItem icon={<RotateCw className="w-4 h-4" />} label={t('renew')} onClick={() => rowAction(s, 'renew')} />
                              {s.status === 'suspended'
                                ? <MenuItem icon={<PlayCircle className="w-4 h-4" />} label={t('reactivate')} onClick={() => rowAction(s, 'reactivate')} />
                                : <MenuItem icon={<PauseCircle className="w-4 h-4" />} label={t('suspend')} onClick={() => rowAction(s, 'suspend')} />}
                              <MenuItem danger icon={<Trash2 className="w-4 h-4" />} label={t('delete')}
                                onClick={() => { setMenuFor(null); setConfirm({ message: t('deleteProxyConfirm'), danger: true, run: () => rowAction(s, 'delete') }); }} />
                            </>}
                          </div>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
        <p className="px-5 py-4 flex gap-2 text-xs leading-5 text-slate-500 dark:text-slate-400 border-t border-slate-50 dark:border-slate-800">
          <Info className="w-3.5 h-3.5 shrink-0 mt-0.5" />{t('trafficNote')}
        </p>
      </Card>

      {/* Create / edit dialog */}
      <Dialog open={formOpen} onClose={() => setFormOpen(false)} wide
        title={editing ? t('editProxy') : t('createProxy')}
        footer={<>
          <Button variant="outline" onClick={() => setFormOpen(false)} disabled={saving}>{t('cancel')}</Button>
          <Button onClick={submitForm} loading={saving}
            disabled={!editing && !isValidNodeSelection(nodeSel, nodes)}>
            {editing ? t('save') : t('create')}
          </Button>
        </>}>
        <div className="space-y-4">
          {formError && <div role="alert" className="rounded-xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-sm px-4 py-3 break-words">{formError}</div>}
          {!editing ? (
            <NodeSelect nodes={nodes} loading={nodesLoading} error={nodesError}
              onRetry={() => void loadNodes()} value={nodeSel} onChange={setNodeSel} />
          ) : (
            <div className="flex flex-wrap items-center gap-2 rounded-2xl bg-slate-50 dark:bg-slate-800/60 px-4 py-3 text-sm text-slate-600 dark:text-slate-300">
              <Server className="w-4 h-4 text-brand-600" />
              <span>{t('currentNode')}: <b className="text-slate-900 dark:text-white">{editing.node_name || '—'}</b></span>
              <Badge tone={statusTone(editing.deployment_status ?? 'unknown')}>
                {t('deploymentStatus')}: {t(deploymentStatusKey(editing.deployment_status))}
              </Badge>
              <span className="text-xs text-slate-500 dark:text-slate-400">{t('moveFromActions')}</span>
            </div>
          )}
          <div className="grid sm:grid-cols-2 gap-4">
            <Field label={t('proxyTitle')} hint={t('proxyTitleHint')}>
              <Input value={form.name} placeholder={t('proxyTitlePlaceholder')} onChange={(e) => setForm({ ...form, name: e.target.value })} autoFocus />
            </Field>
            <Field label={t('validityDays')} hint={t('noExpiry') + ': ' + t('leaveEmpty')}>
              <Input type="number" min={0} value={form.days} onChange={(e) => setForm({ ...form, days: e.target.value })} dir="ltr" className="text-start" />
            </Field>
            <Field label={t('planVolume')}>
              <Input type="number" min={0} step="any" value={form.volume_gb} onChange={(e) => setForm({ ...form, volume_gb: e.target.value })} dir="ltr" className="text-start" />
            </Field>
            <Field label={t('userCount')} hint={t('maxUsersHint')}>
              <Input type="number" min={1} max={16} value={form.users} onChange={(e) => setForm({ ...form, users: e.target.value })} dir="ltr" className="text-start" />
            </Field>
            <Field label={`${t('ipCount')} (0 = ${t('unlimited')})`}>
              <Input type="number" min={0} value={form.ip_limit} onChange={(e) => setForm({ ...form, ip_limit: e.target.value })} dir="ltr" className="text-start" />
            </Field>
            <Field label={t('coefficient')}>
              <Input type="number" min={0} step="any" value={form.coefficient} onChange={(e) => setForm({ ...form, coefficient: e.target.value })} dir="ltr" className="text-start" />
            </Field>
            <Field label={t('customPort')} hint={t('invalidPort')}>
              <Input type="number" value={form.port} onChange={(e) => setForm({ ...form, port: e.target.value })} dir="ltr" className="text-start" />
            </Field>
            <Field label={t('portName')}>
              <Input value={form.port_name} onChange={(e) => setForm({ ...form, port_name: e.target.value })} />
            </Field>
          </div>
          <Field label={t('note')}>
            <Textarea value={form.note} onChange={(e) => setForm({ ...form, note: e.target.value })} />
          </Field>
          <SwitchRow label={editing ? t('activeState') : t('activeOnCreate')} checked={form.active} onChange={(v) => setForm({ ...form, active: v })} />
        </div>
      </Dialog>

      {/* Created links dialog */}
      <Dialog open={createdLinks !== null} onClose={() => setCreatedLinks(null)} title={t('yourLinks')}
        footer={<Button onClick={() => setCreatedLinks(null)}>{t('close')}</Button>}>
        <p className="text-sm text-slate-500 dark:text-slate-400 mb-4">{t('yourLinksHint')}</p>
        <div className="space-y-3">
          {(createdLinks ?? []).map((s) => (
            <div key={s.id} className="rounded-2xl border border-slate-100 dark:border-slate-800 p-4">
              <div className="font-semibold text-slate-900 dark:text-white text-sm mb-1">{s.name}</div>
              <div className="flex flex-wrap items-center gap-1.5 mb-2">
                {s.node_name && (
                  <span className="inline-flex items-center gap-1 text-xs text-slate-500 dark:text-slate-400">
                    <Server className="w-3.5 h-3.5 text-brand-600" />{s.node_name}
                  </span>
                )}
                <Badge tone={statusTone(s.deployment_status ?? 'unknown')}>
                  {t('deploymentStatus')}: {t(deploymentStatusKey(s.deployment_status))}
                </Badge>
              </div>
              <div className="text-xs text-slate-500 dark:text-slate-400 truncate mb-3" dir="ltr" style={{ textAlign: 'start' }}>{maskLink(s.link_domain || s.link_ip || s.link_secure)}</div>
              <LinkPair linkIp={s.link_ip} linkDomain={s.link_domain} linkClassic={s.link_classic} />
            </div>
          ))}
        </div>
      </Dialog>

      <Dialog open={moveFor !== null} onClose={() => setMoveFor(null)}
        title={moveFor ? `${t('moveToNode')} — ${moveFor.name}` : t('moveToNode')}
        footer={<>
          <Button variant="outline" onClick={() => setMoveFor(null)} disabled={moving}>{t('cancel')}</Button>
          <Button onClick={submitMove} loading={moving}
            disabled={!isValidNodeSelection(moveSel, nodes, moveFor?.node_id)}>
            <ArrowRightLeft className="w-4 h-4" />{t('moveToNode')}
          </Button>
        </>}>
        <div className="space-y-4">
          <p className="text-sm leading-6 text-slate-500 dark:text-slate-400">{t('moveHint')}</p>
          {moveFor?.node_name && (
            <div className="flex flex-wrap items-center gap-2 text-sm text-slate-600 dark:text-slate-300">
              <Server className="w-4 h-4 text-brand-600" />
              <span>{t('currentNode')}: <b className="text-slate-900 dark:text-white">{moveFor.node_name}</b></span>
              <Badge tone={statusTone(moveFor.deployment_status ?? 'unknown')}>
                {t('deploymentStatus')}: {t(deploymentStatusKey(moveFor.deployment_status))}
              </Badge>
            </div>
          )}
          {moveError && (
            <div role="alert" className="rounded-xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-sm px-4 py-3 break-words">{moveError}</div>
          )}
          <NodeSelect nodes={nodes} loading={nodesLoading} error={nodesError}
            onRetry={() => void loadNodes()} value={moveSel} onChange={setMoveSel}
            label={t('destinationNode')} excludeNodeId={moveFor?.node_id} />
        </div>
      </Dialog>

      {trafficFor && <TrafficDialog sub={trafficFor} onClose={() => setTrafficFor(null)} />}

      <ConfirmDialog open={confirm !== null} message={confirm?.message ?? ''} danger={confirm?.danger}
        loading={confirmBusy}
        onClose={() => setConfirm(null)}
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

function MenuItem({ icon, label, onClick, danger }: { icon: React.ReactNode; label: string; onClick: () => void; danger?: boolean }) {
  return (
    <button type="button" role="menuitem" onClick={onClick}
      className={cx('w-full flex items-center gap-2.5 px-4 py-2 text-sm text-start transition',
        danger ? 'text-red-600 hover:bg-red-50 dark:hover:bg-red-500/10' : 'text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800')}>
      {icon}{label}
    </button>
  );
}

function TrafficDialog({ sub, onClose }: { sub: Subscription; onClose: () => void }) {
  const { t, lang } = usePrefs();
  const { data, loading, error, reload } = useAsync(
    () => api.get<{ points: TrafficPoint[]; totals: { in: number; out: number } }>(`/subscriptions/${sub.id}/traffic?hours=24`),
    [sub.id]);
  // Points are cumulative port counters; chart per-interval deltas.
  const rawPoints = [...(data?.points ?? [])].sort((a, b) => a.ts.localeCompare(b.ts));
  const chart = rawPoints.slice(1).map((p, i) => {
    const prev = rawPoints[i];
    return {
      time: fmtTime(p.ts, lang),
      in: p.in >= prev.in ? p.in - prev.in : p.in,
      out: p.out >= prev.out ? p.out - prev.out : p.out,
    };
  });
  return (
    <Dialog open onClose={onClose} wide title={`${t('trafficDetail')} — ${sub.name}`}
      footer={<Button variant="outline" onClick={onClose}>{t('close')}</Button>}>
      {loading ? <PageLoading /> : error ? <ErrorState message={error} onRetry={() => reload()} /> : (
        <div className="space-y-4">
          <div className="grid grid-cols-2 gap-3">
            <StatCard icon={<Activity className="w-5 h-5" />} label={t('totalIn')} value={fmtBytes(data?.totals.in)} />
            <StatCard icon={<Activity className="w-5 h-5" />} label={t('totalOut')} value={fmtBytes(data?.totals.out)}
              tone="bg-rose-50 text-rose-700 dark:bg-rose-500/10 dark:text-rose-300" />
          </div>
          <div className="h-64 min-w-0 overflow-hidden" dir="ltr">
            {chart.length === 0 ? <EmptyState title={t('noTrafficData')} /> : (
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={chart} margin={{ top: 8, right: 16, left: 8, bottom: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" stroke="#8193B2" strokeOpacity={0.18} />
                  <XAxis dataKey="time" tickLine={false} axisLine={false} minTickGap={40} />
                  <YAxis tickLine={false} axisLine={false} tickFormatter={(v: number) => fmtBytes(v)} width={72} />
                  <Tooltip formatter={(v: number, name: string) => [fmtBytes(v), name]}
                    contentStyle={{ borderRadius: 14, border: '1px solid var(--chart-tooltip-border)', background: 'var(--chart-tooltip-bg)', color: 'var(--chart-tooltip-text)', fontSize: 12, boxShadow: '0 18px 40px -16px rgba(2,8,30,.45)' }} />
                  <Legend wrapperStyle={{ fontSize: 12 }} />
                  <Area type="monotone" dataKey="in" name={t('inbound')} stroke="#398BFF" strokeWidth={2} fill="#398BFF" fillOpacity={0.18} />
                  <Area type="monotone" dataKey="out" name={t('outbound')} stroke="#f43f5e" strokeWidth={2} fill="#f43f5e" fillOpacity={0.14} />
                </AreaChart>
              </ResponsiveContainer>
            )}
          </div>
          <p className="flex gap-2 text-xs leading-5 text-slate-500 dark:text-slate-400"><Info className="w-3.5 h-3.5 shrink-0 mt-0.5" />{t('perProxyNote')}</p>
        </div>
      )}
    </Dialog>
  );
}
