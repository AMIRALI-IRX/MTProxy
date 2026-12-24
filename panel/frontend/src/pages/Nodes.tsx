import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Activity, AlertTriangle, ArrowDownToLine, ArrowUpFromLine, Check, CheckCircle2,
  ClipboardList, Cpu, Gauge, HardDrive, KeyRound, Loader2, MapPin, MemoryStick,
  Pencil, Plus, Power, RefreshCw, RotateCw, Search, Server, ServerCog, ShieldCheck,
  ShieldOff, Terminal, Trash2, Wrench, XCircle,
} from 'lucide-react';
import {
  Area, AreaChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis,
} from 'recharts';
import { api, errMsg } from '../lib/api';
import { useAsync } from '../lib/hooks';
import { usePrefs, type TKey } from '../lib/i18n';
import type {
  InstallJob, InstallJobResponse, NodeAction, NodeActionResponse, NodeCreateResponse,
  NodeDetail, NodeWriteBody, NodesResponse, ProxyNode, SshInstallRequest,
  SshInstallResponse, SshTestRequest, SshTestResponse,
} from '../lib/types';
import { cx, fmtBytes, fmtDate, fmtPercent, fmtRelative, fmtTime, fmtUptime } from '../lib/utils';
import {
  Badge, Button, Card, CardHeader, CopyButton, Dialog, EmptyState, ErrorState, Field,
  Input, LinkPair, Num, PageHeader, PageLoading, Select, StaleBanner, StatCard, statusTone, Textarea,
  rowCls, tableWrapCls, tdCls, theadCls, Th, useToast,
} from '../components/ui';
import { nodeStatusKey } from '../components/NodeSelect';

const STATUS_ORDER: Record<string, number> = {
  online: 0, degraded: 1, pending: 2, maintenance: 3, unhealthy: 4, offline: 5,
};
const NODE_STATUSES = ['online', 'offline', 'degraded', 'unhealthy', 'maintenance', 'pending'] as const;

function deploymentKey(s?: string | null): TKey {
  if (s === 'applied') return 'applied';
  if (s === 'failed') return 'failed';
  if (s === 'rolled_back') return 'rolledBack';
  if (s === 'pending') return 'pending';
  return 'unknown';
}

function UsageBar({ label, pct, sub }: { label: string; pct?: number | null; sub?: React.ReactNode }) {
  const v = pct === undefined || pct === null || !isFinite(pct) ? null : Math.max(0, Math.min(100, pct));
  return (
    <div className="min-w-0">
      <div className="flex items-baseline justify-between gap-3 text-xs leading-5">
        <span className="min-w-0 truncate font-semibold text-slate-500 dark:text-slate-400">{label}</span>
        <Num className="shrink-0 text-[13px] font-bold text-slate-800 dark:text-slate-100">
          {v === null ? '—' : fmtPercent(v)}
        </Num>
      </div>
      <div className="mt-1 h-1.5 rounded-full bg-slate-200/70 dark:bg-obsidian-bg2 overflow-hidden"
        role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={100}
        aria-valuenow={v === null ? undefined : Math.round(v)}>
        <div className={cx('h-full rounded-full transition-all duration-500',
          v === null ? 'bg-slate-300 dark:bg-slate-700' : v >= 90 ? 'bg-gradient-to-l from-red-600 to-red-500' : v >= 75 ? 'bg-gradient-to-l from-amber-600 to-amber-500' : 'bg-brand-gradient')}
          style={{ width: `${v ?? 0}%` }} />
      </div>
      {sub && <div className="mt-1 text-end text-[11px] leading-4 text-slate-500 dark:text-slate-400">{sub}</div>}
    </div>
  );
}

function NodeBadges({ node }: { node: ProxyNode }) {
  const { t } = usePrefs();
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <Badge tone={statusTone(node.status)}>
        <span className={cx('w-1.5 h-1.5 rounded-full',
          node.status === 'online' ? 'bg-emerald-500' : node.status === 'offline' || node.status === 'unhealthy' ? 'bg-red-500' : 'bg-amber-500')} />
        {t(nodeStatusKey(node.status))}
      </Badge>
      {node.is_local && <Badge tone="violet">{t('masterNode')}</Badge>}
      {!node.enabled && <Badge tone="red">{t('disabled')}</Badge>}
      {node.maintenance && node.status !== 'maintenance' && <Badge tone="violet">{t('maintenance')}</Badge>}
    </span>
  );
}

interface NodeForm {
  name: string; host: string; public_ip: string; public_domain: string;
  management_port: string; location: string; os: string;
  max_configs: string; cpu_pct: string; ram_pct: string; disk_pct: string; bandwidth_mbps: string;
}
const emptyNodeForm: NodeForm = {
  name: '', host: '', public_ip: '', public_domain: '', management_port: '8443',
  location: '', os: '', max_configs: '100', cpu_pct: '85', ram_pct: '85', disk_pct: '90',
  bandwidth_mbps: '0',
};
function formFromNode(n: ProxyNode): NodeForm {
  return {
    name: n.name, host: n.host, public_ip: n.public_ip ?? '', public_domain: n.public_domain ?? '',
    management_port: String(n.management_port ?? 8443), location: n.location ?? '', os: n.os ?? '',
    max_configs: String(n.capacity?.max_configs ?? 100), cpu_pct: String(n.capacity?.cpu_pct ?? 85),
    ram_pct: String(n.capacity?.ram_pct ?? 85), disk_pct: String(n.capacity?.disk_pct ?? 90),
    bandwidth_mbps: String(n.capacity?.bandwidth_mbps ?? 0),
  };
}
function validateDetails(f: NodeForm, t: (k: TKey) => string): string | null {
  if (!f.name.trim() || !f.host.trim()) return t('required');
  if (f.name.trim().length > 128 || f.location.length > 128 || f.os.length > 128) return t('badRequest');
  const port = Number(f.management_port);
  if (!Number.isInteger(port) || port < 1 || port > 65535) return t('invalidManagementPort');
  return null;
}
function validateCapacity(f: NodeForm, t: (k: TKey) => string): string | null {
  const max = Number(f.max_configs);
  const bw = Number(f.bandwidth_mbps);
  const pcts = [f.cpu_pct, f.ram_pct, f.disk_pct].map((v) => Number(v));
  if (f.max_configs.trim() === '' || !Number.isInteger(max) || max < 0
    || f.bandwidth_mbps.trim() === '' || !isFinite(bw) || bw < 0
    || pcts.some((p) => !isFinite(p) || p < 1 || p > 100)) {
    return t('invalidCapacity');
  }
  return null;
}
function bodyFromForm(f: NodeForm): NodeWriteBody {
  return {
    name: f.name.trim(), host: f.host.trim(),
    public_ip: f.public_ip.trim(), public_domain: f.public_domain.trim(),
    management_port: parseInt(f.management_port, 10),
    location: f.location.trim(), os: f.os.trim(),
    capacity: {
      max_configs: Math.max(0, parseInt(f.max_configs, 10) || 0),
      cpu_pct: parseFloat(f.cpu_pct), ram_pct: parseFloat(f.ram_pct),
      disk_pct: parseFloat(f.disk_pct),
      bandwidth_mbps: Math.max(0, parseFloat(f.bandwidth_mbps) || 0),
    },
  };
}

function NodeDetailsFields({ form, setForm }: { form: NodeForm; setForm: (f: NodeForm) => void }) {
  const { t } = usePrefs();
  const set = (patch: Partial<NodeForm>) => setForm({ ...form, ...patch });
  return (
    <div className="grid sm:grid-cols-2 gap-4">
      <Field label={t('nodeName')}>
        <Input value={form.name} placeholder={t('nodeNamePlaceholder')} autoFocus
          onChange={(e) => set({ name: e.target.value })} />
      </Field>
      <Field label={t('host')} hint={t('nodeHostHint')}>
        <Input value={form.host} placeholder="203.0.113.20" dir="ltr" className="text-start" autoComplete="off"
          onChange={(e) => set({ host: e.target.value })} />
      </Field>
      <Field label={t('publicIp')} hint={t('publicIpHint')}>
        <Input value={form.public_ip} placeholder="203.0.113.20" dir="ltr" className="text-start" autoComplete="off"
          onChange={(e) => set({ public_ip: e.target.value })} />
      </Field>
      <Field label={t('publicDomain')} hint={t('nodeDomainHint')}>
        <Input value={form.public_domain} placeholder="de1.example.com" dir="ltr" className="text-start" autoComplete="off"
          onChange={(e) => set({ public_domain: e.target.value })} />
      </Field>
      <Field label={t('managementPort')} hint={t('managementPortHint')}>
        <Input type="number" min={1} max={65535} value={form.management_port} dir="ltr" className="text-start"
          onChange={(e) => set({ management_port: e.target.value })} />
      </Field>
      <Field label={t('location')}>
        <Input value={form.location} placeholder={t('locationPlaceholder')}
          onChange={(e) => set({ location: e.target.value })} />
      </Field>
      <Field label={t('operatingSystem')}>
        <Input value={form.os} placeholder={t('osPlaceholder')}
          onChange={(e) => set({ os: e.target.value })} />
      </Field>
    </div>
  );
}

function NodeCapacityFields({ form, setForm }: { form: NodeForm; setForm: (f: NodeForm) => void }) {
  const { t } = usePrefs();
  const set = (patch: Partial<NodeForm>) => setForm({ ...form, ...patch });
  const num = (label: string, key: keyof NodeForm, hint?: string, max?: number) => (
    <Field label={label} hint={hint}>
      <Input type="number" min={0} max={max} step="any" value={form[key]} dir="ltr" className="text-start"
        onChange={(e) => set({ [key]: e.target.value } as Partial<NodeForm>)} />
    </Field>
  );
  return (
    <div className="space-y-4">
      <div className="grid sm:grid-cols-2 gap-4">
        {num(t('maxConfigs'), 'max_configs', t('maxConfigsHint'))}
        {num(t('bandwidthMbps'), 'bandwidth_mbps')}
        {num(t('cpuThreshold'), 'cpu_pct', undefined, 100)}
        {num(t('ramThreshold'), 'ram_pct', undefined, 100)}
        {num(t('diskThreshold'), 'disk_pct', undefined, 100)}
      </div>
      <p className="flex gap-2 text-xs leading-5 text-slate-500 dark:text-slate-400">
        <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />{t('capacityHint')}
      </p>
    </div>
  );
}

/* ---------------- Automatic install over SSH ---------------- */
type AddMethod = 'ssh' | 'manual';
type SshAuthMethod = 'password' | 'private_key';
interface SshForm {
  ssh_port: string; username: string;
  password: string; private_key: string; central_url: string;
}
const emptySshForm: SshForm = {
  ssh_port: '22', username: 'root', password: '', private_key: '', central_url: '',
};
const INSTALL_STAGES: { stage: string; labelKey: TKey }[] = [
  { stage: 'connecting', labelKey: 'installStageConnecting' },
  { stage: 'checking', labelKey: 'installStageChecking' },
  { stage: 'prerequisites', labelKey: 'installStagePrerequisites' },
  { stage: 'installing_agent', labelKey: 'installStageInstallingAgent' },
  { stage: 'registering', labelKey: 'installStageRegistering' },
  { stage: 'health_check', labelKey: 'installStageHealthCheck' },
];

function validateManagementPort(form: NodeForm, t: (k: TKey) => string): string | null {
  const port = Number(form.management_port);
  return !Number.isInteger(port) || port < 1 || port > 65535 ? t('invalidManagementPort') : null;
}
function sshSecret(ssh: SshForm, auth: SshAuthMethod): string {
  return auth === 'password' ? ssh.password : ssh.private_key;
}
function validateSsh(
  form: NodeForm, ssh: SshForm, auth: SshAuthMethod, t: (k: TKey) => string,
): string | null {
  if (!form.name.trim() || !form.host.trim() || !ssh.username.trim()) return t('sshFieldsRequired');
  const port = parseInt(ssh.ssh_port, 10);
  if (!port || port < 1 || port > 65535 || String(port) !== ssh.ssh_port.trim()) return t('invalidSshPort');
  if (!sshSecret(ssh, auth).trim()) return t('sshSecretRequired');
  const central = ssh.central_url.trim();
  if (central) {
    try {
      const u = new URL(central);
      if (u.protocol !== 'http:' && u.protocol !== 'https:') return t('invalidCentralUrl');
    } catch { return t('invalidCentralUrl'); }
  }
  return null;
}

function AddMethodSelector({ method, onChange }: {
  method: AddMethod; onChange: (m: AddMethod) => void;
}) {
  const { t } = usePrefs();
  const options: { value: AddMethod; icon: React.ReactNode; title: string; hint: string }[] = [
    { value: 'ssh', icon: <Terminal className="w-5 h-5" />, title: t('addMethodSsh'), hint: t('addMethodSshHint') },
    { value: 'manual', icon: <ClipboardList className="w-5 h-5" />, title: t('addMethodManual'), hint: t('addMethodManualHint') },
  ];
  return (
    <div role="radiogroup" aria-label={t('addNode')} className="grid sm:grid-cols-2 gap-3 mb-5">
      {options.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={method === o.value}
          onClick={() => onChange(o.value)}
          className={cx('text-start rounded-2xl border p-4 transition-all duration-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-electric/70',
            method === o.value
              ? 'border-brand-500 ring-2 ring-brand-500/25 bg-brand-50/50 dark:bg-brand-500/10'
              : 'border-slate-200 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700 bg-white/60 dark:bg-obsidian-elevated/40')}>
          <span className="flex items-center gap-2 font-bold text-sm text-slate-900 dark:text-white">
            <span className={cx('w-9 h-9 rounded-xl flex items-center justify-center shrink-0',
              method === o.value ? 'bg-brand-gradient text-white shadow-glow' : 'bg-brand-gradient-soft text-brand-700 dark:text-brand-300')}>
              {o.icon}
            </span>
            {o.title}
            {method === o.value && <CheckCircle2 className="w-4 h-4 text-brand-600 dark:text-brand-300 ms-auto shrink-0" />}
          </span>
          <span className="block text-xs leading-5 text-slate-500 dark:text-slate-400 mt-2">{o.hint}</span>
        </button>
      ))}
    </div>
  );
}

function SshFields({ form, onForm, ssh, onSsh, auth, onAuth, testing, onTest, testResult, confirmed, onConfirmed }: {
  form: NodeForm;
  onForm: (patch: Partial<NodeForm>, invalidateTest: boolean) => void;
  ssh: SshForm;
  onSsh: (patch: Partial<SshForm>, invalidateTest: boolean) => void;
  auth: SshAuthMethod;
  onAuth: (a: SshAuthMethod) => void;
  testing: boolean;
  onTest: () => void;
  testResult: SshTestResponse | null;
  confirmed: boolean;
  onConfirmed: (v: boolean) => void;
}) {
  const { t } = usePrefs();
  const panelOrigin = typeof window !== 'undefined' ? window.location.origin : '';
  return (
    <div className="space-y-4">
      <div className="grid sm:grid-cols-2 gap-4">
        <Field label={t('nodeName')}>
          <Input value={form.name} placeholder={t('nodeNamePlaceholder')} autoFocus
            onChange={(e) => onForm({ name: e.target.value }, false)} />
        </Field>
        <Field label={t('host')} hint={t('nodeHostHint')}>
          <Input value={form.host} placeholder="203.0.113.20" dir="ltr" className="text-start" autoComplete="off"
            onChange={(e) => onForm({ host: e.target.value }, true)} />
        </Field>
        <Field label={t('sshPort')}>
          <Input type="number" min={1} max={65535} value={ssh.ssh_port} dir="ltr" className="text-start"
            onChange={(e) => onSsh({ ssh_port: e.target.value }, true)} />
        </Field>
        <Field label={t('sshUsername')}>
          <Input value={ssh.username} placeholder="root" dir="ltr" className="text-start" autoComplete="off"
            onChange={(e) => onSsh({ username: e.target.value }, true)} />
        </Field>
      </div>

      <div>
        <span className="block text-[13px] font-bold text-slate-700 dark:text-slate-200 mb-1.5">{t('sshAuthMethod')}</span>
        <div role="radiogroup" aria-label={t('sshAuthMethod')}
          className="inline-flex flex-wrap gap-1 rounded-2xl bg-slate-100/80 dark:bg-obsidian-bg2/80 border border-slate-200/70 dark:border-slate-800 p-1">
          {([['password', t('sshAuthPassword')], ['private_key', t('sshAuthPrivateKey')]] as [SshAuthMethod, string][]).map(([value, label]) => (
            <button key={value} type="button" role="radio" aria-checked={auth === value}
              onClick={() => onAuth(value)}
              className={cx('rounded-xl px-4 py-2 text-[13px] font-semibold transition-all duration-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-electric/70',
                auth === value
                  ? 'bg-brand-gradient text-white shadow-glow'
                  : 'text-slate-600 dark:text-slate-300 hover:bg-white/70 dark:hover:bg-obsidian-elevated')}>
              {label}
            </button>
          ))}
        </div>
      </div>

      {auth === 'password' ? (
        <Field label={t('sshPassword')}>
          <Input type="password" value={ssh.password} dir="ltr" className="text-start"
            autoComplete="new-password" name="node-ssh-secret"
            onChange={(e) => onSsh({ password: e.target.value }, true)} />
        </Field>
      ) : (
        <Field label={t('sshPrivateKey')} hint={t('sshPrivateKeyHint')}>
          <Textarea value={ssh.private_key} dir="ltr" rows={6} spellCheck={false}
            className="text-start font-mono text-xs leading-5" autoComplete="off" name="node-ssh-key"
            placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
            onChange={(e) => onSsh({ private_key: e.target.value }, true)} />
        </Field>
      )}

      <div role="note" className="flex gap-2.5 rounded-2xl bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-amber-800 dark:text-amber-200 text-[13px] leading-6 px-4 py-3">
        <ShieldCheck className="w-4 h-4 shrink-0 mt-1" /><span>{t('sshSecretNotice')}</span>
      </div>

      <div className="grid sm:grid-cols-2 gap-4">
        <Field label={t('location')}>
          <Input value={form.location} placeholder={t('locationPlaceholder')}
            onChange={(e) => onForm({ location: e.target.value }, false)} />
        </Field>
        <Field label={t('centralUrl')} hint={t('centralUrlHint')}>
          <Input value={ssh.central_url} placeholder={panelOrigin} dir="ltr" className="text-start" autoComplete="off"
            onChange={(e) => onSsh({ central_url: e.target.value }, false)} />
        </Field>
        <Field label={t('publicIp')} hint={t('publicIpHint')}>
          <Input value={form.public_ip} placeholder="203.0.113.20" dir="ltr" className="text-start" autoComplete="off"
            onChange={(e) => onForm({ public_ip: e.target.value }, false)} />
        </Field>
        <Field label={t('publicDomain')} hint={t('nodeDomainHint')}>
          <Input value={form.public_domain} placeholder="de1.example.com" dir="ltr" className="text-start" autoComplete="off"
            onChange={(e) => onForm({ public_domain: e.target.value }, false)} />
        </Field>
        <Field label={t('managementPort')} hint={t('managementPortHint')}>
          <Input type="number" min={1} max={65535} value={form.management_port} dir="ltr" className="text-start"
            onChange={(e) => onForm({ management_port: e.target.value }, false)} />
        </Field>
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" variant="secondary" onClick={onTest} loading={testing}>
          <Terminal className="w-4 h-4" />{testing ? t('testing') : t('testConnection')}
        </Button>
        {!testResult && <span className="text-xs leading-5 text-slate-500 dark:text-slate-400">{t('sshTestRequiredHint')}</span>}
      </div>

      {testResult && (
        <div className="rounded-2xl border border-brand-200/80 dark:border-brand-500/30 bg-brand-50/50 dark:bg-brand-500/5 p-4 space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <CheckCircle2 className="w-5 h-5 text-emerald-500" />
            <span className="font-bold text-sm text-slate-900 dark:text-white">{t('sshTestOk')}</span>
            {testResult.message && (
              <span className="text-xs text-slate-500 dark:text-slate-400 break-words">{testResult.message}</span>
            )}
          </div>
          <dl className="grid grid-cols-2 lg:grid-cols-4 gap-x-4 gap-y-3">
            <div className="min-w-0">
              <dt className="text-xs text-slate-500 dark:text-slate-400">{t('operatingSystem')}</dt>
              <dd className="text-sm font-medium text-slate-800 dark:text-slate-100 break-words">{testResult.os || '—'}</dd>
            </div>
            <div className="min-w-0">
              <dt className="text-xs text-slate-500 dark:text-slate-400">{t('architecture')}</dt>
              <dd className="text-sm font-medium text-slate-800 dark:text-slate-100" dir="ltr" style={{ textAlign: 'start' }}>{testResult.arch || '—'}</dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">{t('docker')}</dt>
              <dd className="mt-0.5">
                <Badge tone={testResult.docker_available ? 'green' : 'amber'}>
                  {testResult.docker_available ? t('dockerAvailable') : t('dockerUnavailable')}
                </Badge>
              </dd>
            </div>
            <div>
              <dt className="text-xs text-slate-500 dark:text-slate-400">{t('rootUser')}</dt>
              <dd className="mt-0.5">
                <Badge tone={testResult.is_root ? 'green' : 'amber'}>{testResult.is_root ? t('yes') : t('no')}</Badge>
              </dd>
            </div>
          </dl>
          <div>
            <div className="text-xs text-slate-500 dark:text-slate-400 mb-1">{t('hostKeyFingerprint')}</div>
            <div dir="ltr" className="rounded-xl border border-slate-200 dark:border-slate-700 bg-white/80 dark:bg-obsidian-bg2/80 text-xs px-3.5 py-2.5 break-all text-start font-mono">
              {testResult.fingerprint || '—'}
            </div>
          </div>
          <label className="flex items-start gap-2.5 cursor-pointer rounded-xl bg-white/70 dark:bg-obsidian-elevated/50 border border-slate-200/80 dark:border-slate-700/70 px-3.5 py-3">
            <input type="checkbox" checked={confirmed} onChange={(e) => onConfirmed(e.target.checked)}
              className="mt-0.5 w-4 h-4 shrink-0 accent-brand-600" />
            <span className="text-[13px] leading-6 text-slate-700 dark:text-slate-200">{t('confirmFingerprint')}</span>
          </label>
        </div>
      )}
    </div>
  );
}

function InstallProgress({ job, nodeName, pollError }: {
  job: InstallJob | null; nodeName: string; pollError: string | null;
}) {
  const { t } = usePrefs();
  const logRef = useRef<HTMLPreElement>(null);
  const log = job?.log ?? '';
  useEffect(() => {
    const el = logRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [log]);

  const status = job?.status ?? 'running';
  const currentIdx = status === 'done' || job?.stage === 'done'
    ? INSTALL_STAGES.length
    : Math.max(0, INSTALL_STAGES.findIndex((s) => s.stage === job?.stage));

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-bold text-slate-900 dark:text-white">{nodeName}</span>
        {status === 'done'
          ? <Badge tone="green">{t('success')}</Badge>
          : status === 'failed'
            ? <Badge tone="red">{t('failed')}</Badge>
            : <Badge tone="blue">{t('installingNode')}</Badge>}
      </div>

      {status === 'running' && (
        <p className="text-sm leading-6 text-slate-500 dark:text-slate-400">{t('installRunningHint')}</p>
      )}
      {status === 'done' && (
        <div role="status" className="flex gap-2.5 rounded-2xl bg-emerald-50 dark:bg-emerald-500/10 border border-emerald-200 dark:border-emerald-500/30 text-emerald-800 dark:text-emerald-200 text-[13px] leading-6 px-4 py-3">
          <CheckCircle2 className="w-4 h-4 shrink-0 mt-1" />
          <span><b>{t('installSuccess')}</b> {t('installSuccessHint')}</span>
        </div>
      )}
      {status === 'failed' && (
        <div role="alert" className="flex gap-2.5 rounded-2xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-[13px] leading-6 px-4 py-3">
          <XCircle className="w-4 h-4 shrink-0 mt-1" />
          <span className="break-words">
            <b>{t('installFailed')}</b>
            {job?.error ? <> — {job.error}</> : null}
            <span className="block mt-1">{t('installRetryHint')}</span>
          </span>
        </div>
      )}
      {pollError && status === 'running' && (
        <div role="alert" className="rounded-xl bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-amber-800 dark:text-amber-200 text-sm px-4 py-3 break-words">
          {t('errorLoading')}: {pollError}
        </div>
      )}

      <div>
        <h3 className="text-[13px] font-bold text-slate-700 dark:text-slate-200 mb-2">{t('installProgress')}</h3>
        <ol className="space-y-1.5">
          {INSTALL_STAGES.map((s, i) => {
            const doneStage = i < currentIdx || status === 'done';
            const current = i === currentIdx && status !== 'done';
            const failedStage = current && status === 'failed';
            return (
              <li key={s.stage}
                className={cx('flex items-center gap-2.5 rounded-xl px-3.5 py-2.5 text-sm transition-colors',
                  current
                    ? failedStage
                      ? 'bg-red-50 dark:bg-red-500/10 text-red-700 dark:text-red-300 font-semibold'
                      : 'bg-brand-50 dark:bg-brand-500/10 text-brand-800 dark:text-brand-200 font-semibold'
                    : doneStage
                      ? 'text-slate-700 dark:text-slate-200'
                      : 'text-slate-500 dark:text-slate-400')}>
                <span className={cx('w-6 h-6 rounded-full flex items-center justify-center shrink-0',
                  doneStage ? 'bg-emerald-500 text-white'
                    : failedStage ? 'bg-red-500 text-white'
                    : current ? 'bg-brand-gradient text-white shadow-glow'
                    : 'bg-slate-200/80 dark:bg-slate-800 text-slate-500 dark:text-slate-400')}>
                  {doneStage ? <Check className="w-3.5 h-3.5" />
                    : failedStage ? <XCircle className="w-3.5 h-3.5" />
                    : current ? <Loader2 className="w-3.5 h-3.5 animate-spin" />
                    : <span className="text-xs font-bold">{i + 1}</span>}
                </span>
                {t(s.labelKey)}
              </li>
            );
          })}
        </ol>
      </div>

      <div>
        <h3 className="text-[13px] font-bold text-slate-700 dark:text-slate-200 mb-1.5">{t('installLog')}</h3>
        {log ? (
          <pre ref={logRef} dir="ltr"
            className="rounded-2xl bg-slate-950 text-emerald-300 text-xs leading-6 px-4 py-3 overflow-auto max-h-64 whitespace-pre-wrap break-words text-start font-mono">
            {log}
          </pre>
        ) : (
          <div className="rounded-2xl bg-slate-950 text-slate-500 dark:text-slate-400 text-xs leading-6 px-4 py-3 font-mono">
            {t('waitingInstallLog')}
          </div>
        )}
      </div>
    </div>
  );
}

/** One-time registration token + install command, shown after create / rotate-token. */
function TokenReveal({ token, installCommand }: { token?: string; installCommand?: string }) {
  const { t } = usePrefs();
  return (
    <div className="space-y-4">
      <div role="alert" className="flex gap-2.5 rounded-2xl bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-amber-800 dark:text-amber-200 text-[13px] leading-6 px-4 py-3">
        <KeyRound className="w-4 h-4 shrink-0 mt-1" /><span>{t('nodeTokenOnce')}</span>
      </div>
      {installCommand && (
        <div>
          <div className="flex flex-wrap items-center justify-between gap-2 mb-1.5">
            <span className="text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('installCommand')}</span>
            <CopyButton text={installCommand} label={t('copyInstallCommand')} />
          </div>
          <pre dir="ltr" className="rounded-2xl bg-slate-950 text-emerald-300 text-xs leading-6 px-4 py-3 overflow-x-auto whitespace-pre-wrap break-all text-start">{installCommand}</pre>
        </div>
      )}
      {token && (
        <div>
          <div className="flex flex-wrap items-center justify-between gap-2 mb-1.5">
            <span className="text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('registrationToken')}</span>
            <CopyButton text={token} label={t('copyToken')} />
          </div>
          <div dir="ltr" className="rounded-2xl border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-800/60 text-xs px-4 py-3 break-all text-start font-mono">{token}</div>
        </div>
      )}
      <p className="text-sm leading-6 text-slate-500 dark:text-slate-400">{t('agentConnectHint')}</p>
    </div>
  );
}

interface ConfirmState {
  message: string; danger?: boolean; confirmLabel?: string;
  run: () => Promise<void>;
}

export default function Nodes({ canManage }: { canManage: boolean }) {
  const { t, lang } = usePrefs();
  const toast = useToast();
  const { data, loading, error, reload } = useAsync(() => api.get<NodesResponse>('/nodes'), []);
  const nodes = useMemo(() => data?.nodes ?? [], [data]);
  const summary = data?.summary;

  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [sortKey, setSortKey] = useState<'name' | 'status' | 'usage'>('status');
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const detailRef = useRef<HTMLDivElement>(null);

  // Add-node wizard (automatic SSH install by default, manual command as second method)
  const [wizardOpen, setWizardOpen] = useState(false);
  const [step, setStep] = useState(1);
  const [method, setMethod] = useState<AddMethod>('ssh');
  const [form, setForm] = useState<NodeForm>(emptyNodeForm);
  const [formError, setFormError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [created, setCreated] = useState<NodeCreateResponse | null>(null);
  const [checking, setChecking] = useState(false);
  // SSH credentials live only in this in-memory state: never persisted, never
  // rendered back, and cleared as soon as the install request is sent.
  const [ssh, setSsh] = useState<SshForm>(emptySshForm);
  const [sshAuth, setSshAuth] = useState<SshAuthMethod>('password');
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<SshTestResponse | null>(null);
  const [fingerprintConfirmed, setFingerprintConfirmed] = useState(false);
  const [installing, setInstalling] = useState(false);
  const [installJobId, setInstallJobId] = useState<number | string | null>(null);
  const [installJob, setInstallJob] = useState<InstallJob | null>(null);
  const [installNodeName, setInstallNodeName] = useState('');
  const [installPollError, setInstallPollError] = useState<string | null>(null);
  const notifiedJobRef = useRef<string | null>(null);
  const sshTestSeq = useRef(0);

  // Edit / token / confirm dialogs
  const [editing, setEditing] = useState<ProxyNode | null>(null);
  const [editForm, setEditForm] = useState<NodeForm>(emptyNodeForm);
  const [editError, setEditError] = useState<string | null>(null);
  const [tokenReveal, setTokenReveal] = useState<{ token?: string; installCommand?: string } | null>(null);
  const [confirm, setConfirm] = useState<ConfirmState | null>(null);
  const [confirmError, setConfirmError] = useState<string | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);
  const [acting, setActing] = useState<string | null>(null);

  // Periodic refresh, same polling pattern as the dashboard fallback.
  useEffect(() => {
    const id = window.setInterval(() => { void reload(true); }, 15000);
    return () => window.clearInterval(id);
  }, [reload]);

  const detail = useAsync<NodeDetail | null>(
    () => (selectedId === null ? Promise.resolve(null) : api.get<NodeDetail>(`/nodes/${selectedId}`)),
    [selectedId]);
  useEffect(() => {
    if (selectedId === null) return;
    const id = window.setInterval(() => { void detail.reload(true); }, 15000);
    return () => window.clearInterval(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedId]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    const rows = nodes.filter((n) =>
      (statusFilter === 'all' || (statusFilter === 'disabled' ? !n.enabled : n.status === statusFilter)) &&
      (!q || [n.name, n.host, n.public_ip ?? '', n.public_domain ?? '', n.location ?? '', n.os ?? '']
        .some((v) => v.toLowerCase().includes(q))));
    const usage = (n: ProxyNode) => n.metrics
      ? Math.max(n.metrics.cpu_pct, n.metrics.ram_pct, n.metrics.disk_pct) : -1;
    return [...rows].sort((a, b) => {
      if (sortKey === 'name') return a.name.localeCompare(b.name);
      if (sortKey === 'usage') return usage(b) - usage(a);
      const d = (STATUS_ORDER[a.status] ?? 9) - (STATUS_ORDER[b.status] ?? 9);
      return d !== 0 ? d : a.name.localeCompare(b.name);
    });
  }, [nodes, query, statusFilter, sortKey]);

  const createdLive = created ? nodes.find((n) => n.id === created.node.id) : undefined;

  const selectNode = (id: number) => {
    setSelectedId(id);
    requestAnimationFrame(() => detailRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' }));
  };

  const refreshAll = async () => {
    await reload(true);
    if (selectedId !== null) await detail.reload(true);
  };

  /* ---------- wizard ---------- */
  const installRunning = installing
    || (installJobId !== null && installJob?.status !== 'done' && installJob?.status !== 'failed');
  const clearSshSecrets = () => setSsh((s) => ({ ...s, password: '', private_key: '' }));
  const resetSshTest = () => {
    sshTestSeq.current += 1; // invalidate any in-flight test result
    setTestResult(null); setFingerprintConfirmed(false);
  };

  const openWizard = () => {
    setStep(1); setMethod('ssh'); setForm(emptyNodeForm); setFormError(null);
    setCreated(null); setSsh(emptySshForm); setSshAuth('password');
    resetSshTest(); setInstallJobId(null); setInstallJob(null);
    setInstallNodeName(''); setInstallPollError(null);
    setWizardOpen(true);
  };
  const closeWizard = () => {
    if (installRunning) { toast('info', t('installCloseBlocked')); return; }
    clearSshSecrets();
    setWizardOpen(false);
  };
  const changeMethod = (m: AddMethod) => {
    if (m === method) return;
    setMethod(m); setFormError(null);
    clearSshSecrets(); resetSshTest();
  };
  const patchForm = (patch: Partial<NodeForm>, invalidateTest: boolean) => {
    setForm((f) => ({ ...f, ...patch }));
    if (invalidateTest) resetSshTest();
  };
  const patchSsh = (patch: Partial<SshForm>, invalidateTest: boolean) => {
    setSsh((s) => ({ ...s, ...patch }));
    if (invalidateTest) resetSshTest();
  };
  const changeSshAuth = (a: SshAuthMethod) => {
    if (a === sshAuth) return;
    setSshAuth(a); clearSshSecrets(); resetSshTest(); setFormError(null);
  };

  const runSshTest = async () => {
    const err = validateSsh(form, ssh, sshAuth, t) ?? validateManagementPort(form, t);
    if (err) { setFormError(err); return; }
    setTesting(true); setFormError(null); resetSshTest();
    const mySeq = sshTestSeq.current;
    try {
      const body: SshTestRequest = {
        host: form.host.trim(),
        ssh_port: parseInt(ssh.ssh_port, 10),
        username: ssh.username.trim(),
        ...(sshAuth === 'password' ? { password: ssh.password } : { private_key: ssh.private_key }),
      };
      const res = await api.post<SshTestResponse>('/nodes/ssh/test', body);
      if (sshTestSeq.current !== mySeq) return; // fields changed meanwhile
      if (res.ok && res.fingerprint) setTestResult(res);
      else setFormError(res.message || t('testFailed'));
    } catch (e) { if (sshTestSeq.current === mySeq) setFormError(errMsg(e)); }
    finally { setTesting(false); }
  };

  const startSshInstall = async () => {
    const err = validateCapacity(form, t) ?? validateSsh(form, ssh, sshAuth, t)
      ?? validateManagementPort(form, t);
    if (err) { setFormError(err); return; }
    if (!testResult?.fingerprint || !fingerprintConfirmed) {
      setFormError(t('sshTestRequiredHint')); setStep(1); return;
    }
    const base = bodyFromForm(form);
    const body: SshInstallRequest = {
      ...base,
      os: testResult.os || base.os,
      ssh_port: parseInt(ssh.ssh_port, 10),
      username: ssh.username.trim(),
      ...(sshAuth === 'password' ? { password: ssh.password } : { private_key: ssh.private_key }),
      host_key_fingerprint: testResult.fingerprint,
      ...(ssh.central_url.trim() ? { central_url: ssh.central_url.trim() } : {}),
    };
    setInstalling(true); setFormError(null);
    // Credentials leave state immediately; a retry must re-enter them.
    clearSshSecrets();
    try {
      const res = await api.post<SshInstallResponse>('/nodes/ssh/install', body);
      if (res.job_id === undefined || res.job_id === null || res.job_id === '') {
        throw new Error(t('installFailed'));
      }
      setInstallNodeName(res.node?.name || form.name.trim());
      setInstallJob(null); setInstallPollError(null);
      notifiedJobRef.current = null;
      setInstallJobId(res.job_id);
      setStep(3);
      void reload(true);
    } catch (e) {
      resetSshTest();
      setFormError(errMsg(e));
      setStep(1);
    } finally { setInstalling(false); }
  };

  // Poll the install job every 2 seconds until it reaches a terminal state.
  useEffect(() => {
    if (installJobId === null) return;
    let cancelled = false;
    let timer: number | undefined;
    const poll = async () => {
      try {
        const res = await api.get<InstallJobResponse>(
          `/nodes/install-jobs/${encodeURIComponent(String(installJobId))}`);
        if (cancelled) return;
        setInstallJob(res.job);
        setInstallPollError(null);
        if (res.job.status === 'done' || res.job.status === 'failed') {
          if (timer !== undefined) window.clearInterval(timer);
          const key = `${installJobId}:${res.job.status}`;
          if (notifiedJobRef.current !== key) {
            notifiedJobRef.current = key;
            if (res.job.status === 'done') toast('success', t('installSuccess'));
            else toast('error', res.job.error || t('installFailed'));
            void reload(true);
          }
        }
      } catch (e) {
        if (!cancelled) setInstallPollError(errMsg(e));
      }
    };
    void poll();
    timer = window.setInterval(() => { void poll(); }, 2000);
    return () => { cancelled = true; if (timer !== undefined) window.clearInterval(timer); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [installJobId]);

  const retrySshInstall = () => {
    clearSshSecrets(); resetSshTest();
    setInstallJobId(null); setInstallJob(null); setInstallPollError(null);
    setFormError(null); setStep(1);
  };

  const wizardNext = async () => {
    if (step === 1) {
      if (method === 'ssh') {
        const err = validateSsh(form, ssh, sshAuth, t) ?? validateManagementPort(form, t);
        if (err) { setFormError(err); return; }
        if (!testResult?.ok || !testResult.fingerprint || !fingerprintConfirmed) {
          setFormError(t('sshTestRequiredHint')); return;
        }
      } else {
        const err = validateDetails(form, t);
        if (err) { setFormError(err); return; }
      }
      setFormError(null); setStep(2); return;
    }
    if (step === 2) {
      if (method === 'ssh') { await startSshInstall(); return; }
      const err = validateCapacity(form, t);
      if (err) { setFormError(err); return; }
      setSaving(true); setFormError(null);
      try {
        const res = await api.post<NodeCreateResponse>('/nodes', bodyFromForm(form));
        setCreated(res); setStep(3);
        toast('success', t('nodeCreated'));
        await reload(true);
      } catch (e) { setFormError(errMsg(e)); }
      finally { setSaving(false); }
    }
  };
  const checkCreatedStatus = async () => {
    setChecking(true);
    try {
      const res = await reload(true);
      const node = res?.nodes.find((n) => n.id === created?.node.id);
      if (node?.status === 'online') toast('success', t('nodeNowOnline'));
      else toast('info', `${t('waitingAgent')} (${node ? t(nodeStatusKey(node.status)) : t('unknown')})`);
    } finally { setChecking(false); }
  };

  /* ---------- edit / actions / delete ---------- */
  const openEdit = (n: ProxyNode) => { setEditing(n); setEditForm(formFromNode(n)); setEditError(null); };
  const submitEdit = async () => {
    if (!editing) return;
    const err = validateDetails(editForm, t) ?? validateCapacity(editForm, t);
    if (err) { setEditError(err); return; }
    setSaving(true); setEditError(null);
    try {
      await api.put(`/nodes/${editing.id}`, bodyFromForm(editForm));
      toast('success', t('nodeUpdated'));
      setEditing(null);
      await refreshAll();
    } catch (e) { setEditError(errMsg(e)); }
    finally { setSaving(false); }
  };

  const runAction = async (node: ProxyNode, action: NodeAction, reportError = true) => {
    setActing(`${node.id}:${action}`);
    try {
      const res = await api.post<NodeActionResponse>(`/nodes/${node.id}/action`, { action });
      if (action === 'rotate-token' && (res.registration_token || res.install_command)) {
        setTokenReveal({ token: res.registration_token, installCommand: res.install_command });
      }
      const fallback: Record<NodeAction, TKey> = {
        enable: 'nodeEnabled', disable: 'nodeDisabled',
        maintenance: 'nodeMaintenanceOn', unmaintenance: 'nodeMaintenanceOff',
        sync: 'nodeSyncRequested', restart: 'nodeRestartRequested',
        'revoke-credential': 'credentialRevoked', 'rotate-token': 'rotateToken',
      };
      toast(res.ok === false ? 'error' : 'success', res.message || t(fallback[action]));
      await refreshAll();
    } catch (e) { if (reportError) toast('error', errMsg(e)); throw e; }
    finally { setActing(null); }
  };

  const askAction = (node: ProxyNode, action: NodeAction, message: string, danger = false) => {
    setConfirmError(null);
    setConfirm({ message, danger, run: () => runAction(node, action, false) });
  };

  const askDelete = (node: ProxyNode) => {
    setConfirmError(null);
    setConfirm({
      message: t('deleteNodeConfirm'), danger: true, confirmLabel: t('deleteNode'),
      run: async () => {
        // Backend refuses with 409 + message when proxies are still assigned;
        // the message is shown inside this dialog (see confirmError).
        await api.del(`/nodes/${node.id}`);
        toast('success', t('nodeDeleted'));
        if (selectedId === node.id) setSelectedId(null);
        await reload(true);
      },
    });
  };

  if (loading && !data) return <><PageHeader title={t('nodes')} sub={t('nodesSub')} /><PageLoading /></>;
  if (error && !data) return <><PageHeader title={t('nodes')} /><ErrorState message={error} onRetry={() => reload()} /></>;

  const problems = (summary?.offline ?? 0) + (summary?.unhealthy ?? 0);
  const deploymentRate = summary
    ? (summary.deployments_total > 0
        ? (summary.deployments_applied / summary.deployments_total) * 100
        : summary.deployment_success_rate <= 1
          ? summary.deployment_success_rate * 100
          : summary.deployment_success_rate)
    : 0;

  return (
    <div>
      <PageHeader title={t('nodes')} sub={t('nodesSub')}
        action={<>
          <Button variant="outline" size="sm" onClick={() => refreshAll()}>
            <RefreshCw className="w-4 h-4" />{t('refresh')}
          </Button>
          {canManage && <Button size="sm" onClick={openWizard}><Plus className="w-4 h-4" />{t('addNode')}</Button>}
        </>} />

      {error && data && (
        <div role="alert" className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-2xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-sm px-4 py-3">
          <span className="break-words">{t('errorLoading')}: {error}</span>
          <Button size="sm" variant="outline" onClick={() => reload()}>{t('retry')}</Button>
        </div>
      )}

      {summary && (
        <>
          <div className="grid grid-cols-2 xl:grid-cols-4 gap-3 sm:gap-4 mb-3">
            <StatCard icon={<Server className="w-5 h-5" />} label={t('totalNodes')} value={summary.total}
              sub={`${t('maintenance')}: ${summary.maintenance} · ${t('degraded')}: ${summary.degraded}`} />
            <StatCard icon={<CheckCircle2 className="w-5 h-5" />} label={t('online')} value={summary.online}
              tone="bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300" />
            <StatCard icon={<XCircle className="w-5 h-5" />} label={t('problemNodes')} value={problems}
              sub={`${t('offline')}: ${summary.offline} · ${t('unhealthy')}: ${summary.unhealthy}`}
              tone="bg-red-50 text-red-700 dark:bg-red-500/10 dark:text-red-300" />
            <StatCard icon={<Gauge className="w-5 h-5" />} label={t('assignedProxies')} value={summary.assigned_proxies}
              sub={`${t('activeServices')}: ${summary.active_services}`} />
            <StatCard icon={<Cpu className="w-5 h-5" />} label={t('avgCpu')} value={fmtPercent(summary.avg_cpu)} percent={summary.avg_cpu} />
            <StatCard icon={<MemoryStick className="w-5 h-5" />} label={t('avgRam')} value={fmtPercent(summary.avg_ram)} percent={summary.avg_ram} />
            <StatCard icon={<HardDrive className="w-5 h-5" />} label={t('avgDisk')} value={fmtPercent(summary.avg_disk)} percent={summary.avg_disk} />
            <StatCard icon={<RotateCw className="w-5 h-5" />} label={t('deploymentSuccessRate')}
              value={fmtPercent(deploymentRate)} percent={deploymentRate}
              sub={`${t('deployments')}: ${summary.deployments_applied}/${summary.deployments_total}`} />
          </div>
          <div className="flex flex-wrap gap-2 mb-4 text-xs text-slate-500 dark:text-slate-400">
            <span className="inline-flex items-center gap-1.5 rounded-full bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 px-3 py-1.5">
              <ArrowDownToLine className="w-3.5 h-3.5 text-emerald-500" />{t('totalNetIn')}: <b dir="ltr">{fmtBytes(summary.total_net_in)}</b>
            </span>
            <span className="inline-flex items-center gap-1.5 rounded-full bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 px-3 py-1.5">
              <ArrowUpFromLine className="w-3.5 h-3.5 text-rose-500" />{t('totalNetOut')}: <b dir="ltr">{fmtBytes(summary.total_net_out)}</b>
            </span>
          </div>
        </>
      )}

      <Card className="mb-4">
        <div className="flex flex-wrap items-center gap-3 px-5 pt-5 pb-4">
          <div className="relative min-w-0 flex-1 basis-52">
            <Search className="w-[18px] h-[18px] absolute start-3.5 top-1/2 -translate-y-1/2 text-slate-500 dark:text-slate-400" />
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('searchNodes')} aria-label={t('searchNodes')} className="ps-10" />
          </div>
          <Select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)} aria-label={t('filterStatus')} className="!w-auto max-w-full">
            <option value="all">{t('filterStatus')}: {t('all')}</option>
            {NODE_STATUSES.map((s) => <option key={s} value={s}>{t(s)}</option>)}
            <option value="disabled">{t('disabled')}</option>
          </Select>
          <Select value={sortKey} onChange={(e) => setSortKey(e.target.value as typeof sortKey)} aria-label={t('sortBy')} className="!w-auto max-w-full">
            <option value="status">{t('sortByStatus')}</option>
            <option value="name">{t('sortByName')}</option>
            <option value="usage">{t('sortByUsage')}</option>
          </Select>
          <span className="text-xs text-slate-500 dark:text-slate-400">{t('showing')} {filtered.length} / {nodes.length} {t('items')}</span>
        </div>

        {nodes.length === 0 ? (
          <EmptyState title={t('noNodes')} hint={t('noNodesHint')}
            action={canManage ? <Button onClick={openWizard}><Plus className="w-4 h-4" />{t('addNode')}</Button> : undefined} />
        ) : filtered.length === 0 ? (
          <EmptyState title={t('noResults')} />
        ) : (
          <div className="grid md:grid-cols-2 xl:grid-cols-3 gap-3 sm:gap-4 px-5 pb-5">
            {filtered.map((n) => (
              <div key={n.id}
                className={cx('rounded-3xl border p-4 transition-all duration-300 hover:-translate-y-0.5 hover:shadow-pop bg-white/60 dark:bg-obsidian-elevated/40 backdrop-blur',
                  selectedId === n.id
                    ? 'border-brand-500 ring-2 ring-brand-500/25 bg-brand-50/40 dark:bg-brand-500/5'
                    : 'border-slate-200/80 dark:border-slate-800 hover:border-slate-300 dark:hover:border-slate-700')}>
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="font-bold text-slate-900 dark:text-white truncate">{n.name}</div>
                    <div className="text-xs text-slate-500 dark:text-slate-400 truncate" dir="ltr" style={{ textAlign: 'start' }}>
                      {n.public_domain || n.public_ip || n.host}
                    </div>
                  </div>
                  <Server className="w-5 h-5 text-brand-600 shrink-0" />
                </div>
                <div className="mt-2.5"><NodeBadges node={n} /></div>
                <div className="mt-3 space-y-2">
                  <UsageBar label={t('cpu')} pct={n.metrics?.cpu_pct} />
                  <UsageBar label={t('ram')} pct={n.metrics?.ram_pct}
                    sub={n.metrics ? <Num>{fmtBytes(n.metrics.ram_used)} / {fmtBytes(n.metrics.ram_total)}</Num> : undefined} />
                  <UsageBar label={t('disk')} pct={n.metrics?.disk_pct}
                    sub={n.metrics ? <Num>{fmtBytes(n.metrics.disk_used)} / {fmtBytes(n.metrics.disk_total)}</Num> : undefined} />
                </div>
                <dl className="mt-3 grid grid-cols-2 gap-x-4 gap-y-2.5 border-t border-slate-100 pt-3 text-xs leading-5 dark:border-slate-800/70">
                  <div className="min-w-0">
                    <dt className="truncate text-slate-500 dark:text-slate-400">{t('assignedProxies')}</dt>
                    <dd className="flex flex-wrap items-baseline gap-x-1.5 font-semibold text-slate-700 dark:text-slate-200">
                      <Num>{n.assigned_proxies}{(n.capacity?.max_configs ?? 0) > 0 ? ` / ${n.capacity.max_configs}` : ''}</Num>
                      {(n.capacity?.max_configs ?? 0) <= 0 && <span className="font-normal text-slate-500 dark:text-slate-400">/ {t('unlimited')}</span>}
                      <span className="font-normal text-slate-500 dark:text-slate-400">· {t('active')}: <Num>{n.active_proxies}</Num></span>
                    </dd>
                  </div>
                  <div className="min-w-0">
                    <dt className="truncate text-slate-500 dark:text-slate-400">{t('lastHeartbeat')}</dt>
                    <dd className="break-words font-medium text-slate-700 dark:text-slate-200">
                      {n.last_heartbeat_at ? fmtRelative(n.last_heartbeat_at, lang) : t('neverHeartbeat')}
                    </dd>
                  </div>
                  <div className="min-w-0">
                    <dt className="inline-flex max-w-full items-center gap-1 text-slate-500 dark:text-slate-400"><MapPin className="h-3 w-3 shrink-0" /><span className="truncate">{t('location')}</span></dt>
                    <dd className="truncate font-medium text-slate-700 dark:text-slate-200" title={n.location || undefined}>{n.location || '—'}</dd>
                  </div>
                  <div className="min-w-0">
                    <dt className="truncate text-slate-500 dark:text-slate-400">{t('endpoint')}</dt>
                    <dd className="truncate text-start font-medium text-slate-700 dark:text-slate-200" title={`${n.host}:${n.management_port}`}>
                      <Num>{n.host}:{n.management_port}</Num>
                    </dd>
                  </div>
                </dl>
                <Button size="sm" variant={selectedId === n.id ? 'primary' : 'secondary'} className="w-full mt-4"
                  onClick={() => selectNode(n.id)}>
                  <ServerCog className="w-4 h-4" />{t('nodeDetails')}
                </Button>
              </div>
            ))}
          </div>
        )}
      </Card>

      <div ref={detailRef} className="min-w-0 scroll-mt-20">
        {selectedId !== null && detail.error && detail.data && (
          <StaleBanner message={detail.error} onRetry={() => detail.reload(true)} />
        )}
        {selectedId !== null && (
          detail.loading && !detail.data ? <PageLoading />
          : detail.error && !detail.data ? <ErrorState message={detail.error} onRetry={() => detail.reload()} />
          : detail.data ? (
            <NodeDetailPanel detail={detail.data} canManage={canManage} acting={acting}
              onAction={runAction} onAskAction={askAction} onEdit={openEdit} onDelete={askDelete}
              onRefresh={() => detail.reload(true)} />
          ) : null
        )}
      </div>

      {/* Add-node wizard */}
      <Dialog open={wizardOpen} onClose={closeWizard} wide title={t('addNode')}
        dismissible={!installRunning && !saving && !testing && !installing}
        footer={step === 3 && method === 'ssh' ? (
          installJob?.status === 'failed' ? <>
            <Button variant="outline" onClick={closeWizard}>{t('close')}</Button>
            <Button onClick={retrySshInstall}>
              <RotateCw className="w-4 h-4" />{t('retryInstall')}
            </Button>
          </> : installJob?.status === 'done' ? <>
            {installJob.node_id ? (
              <Button variant="outline" onClick={() => { closeWizard(); selectNode(installJob.node_id); }}>
                <ServerCog className="w-4 h-4" />{t('viewNodeDetails')}
              </Button>
            ) : null}
            <Button onClick={closeWizard}>{t('close')}</Button>
          </> : (
            <Button loading disabled>{t('installingNode')}</Button>
          )
        ) : step === 3 ? <>
          <Button variant="outline" onClick={checkCreatedStatus} loading={checking}>
            <RefreshCw className="w-4 h-4" />{t('checkStatus')}
          </Button>
          <Button onClick={closeWizard}>{t('close')}</Button>
        </> : <>
          <Button variant="outline" onClick={() => (step === 1 ? closeWizard() : setStep(step - 1))}
            disabled={saving || installing || testing}>
            {step === 1 ? t('cancel') : t('back')}
          </Button>
          <Button onClick={wizardNext} loading={saving || installing}
            disabled={testing
              || (method === 'ssh' && step === 1 && (!testResult?.ok || !testResult.fingerprint || !fingerprintConfirmed))
              || (method === 'ssh' && step === 2 && (!testResult?.ok || !testResult.fingerprint || !fingerprintConfirmed || !sshSecret(ssh, sshAuth).trim()))}>
            {step === 1 ? t('next') : method === 'ssh' ? t('installAutomatically') : t('createNode')}
          </Button>
        </>}>
        <ol className="flex flex-wrap items-center gap-2 mb-5" aria-label={`${t('step')} ${step}`}>
          {[t('stepDetails'), t('stepCapacity'), method === 'ssh' ? t('installProgress') : t('stepInstall')].map((label, i) => (
            <li key={label} className="flex items-center gap-2">
              <span className={cx('inline-flex items-center gap-2 rounded-full px-3 py-1.5 text-[13px] font-medium',
                step === i + 1 ? 'bg-brand-gradient text-white shadow-glow'
                  : step > i + 1 ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300'
                  : 'bg-slate-100 text-slate-500 dark:bg-slate-800 dark:text-slate-400')}>
                <span className="w-5 h-5 rounded-full bg-white/20 flex items-center justify-center text-xs font-bold">{i + 1}</span>
                {label}
              </span>
              {i < 2 && <span className="w-4 h-px bg-slate-200 dark:bg-slate-700" />}
            </li>
          ))}
        </ol>
        {formError && (
          <div role="alert" className="mb-4 rounded-xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-sm px-4 py-3 break-words">{formError}</div>
        )}
        {step === 1 && (
          <>
            <AddMethodSelector method={method} onChange={changeMethod} />
            {method === 'ssh' ? (
              <SshFields form={form} onForm={patchForm} ssh={ssh} onSsh={patchSsh}
                auth={sshAuth} onAuth={changeSshAuth}
                testing={testing} onTest={() => { void runSshTest(); }}
                testResult={testResult} confirmed={fingerprintConfirmed}
                onConfirmed={setFingerprintConfirmed} />
            ) : (
              <NodeDetailsFields form={form} setForm={setForm} />
            )}
          </>
        )}
        {step === 2 && <NodeCapacityFields form={form} setForm={setForm} />}
        {step === 3 && method === 'ssh' && (
          <InstallProgress job={installJob} nodeName={installNodeName || form.name}
            pollError={installPollError} />
        )}
        {step === 3 && method === 'manual' && created && (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-bold text-slate-900 dark:text-white">{created.node.name}</span>
              {createdLive ? <NodeBadges node={createdLive} /> : <Badge tone="amber">{t('pending')}</Badge>}
              {createdLive?.status !== 'online' && (
                <span className="text-xs text-slate-500 dark:text-slate-400">{t('waitingAgent')}</span>
              )}
            </div>
            <TokenReveal token={created.registration_token} installCommand={created.install_command} />
          </div>
        )}
      </Dialog>

      {/* Edit node */}
      <Dialog open={editing !== null} onClose={() => { if (!saving) setEditing(null); }} wide title={t('editNode')}
        dismissible={!saving}
        footer={<>
          <Button variant="outline" onClick={() => setEditing(null)} disabled={saving}>{t('cancel')}</Button>
          <Button onClick={submitEdit} loading={saving}>{t('save')}</Button>
        </>}>
        <div className="space-y-5">
          {editError && (
            <div role="alert" className="rounded-xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-sm px-4 py-3 break-words">{editError}</div>
          )}
          <NodeDetailsFields form={editForm} setForm={setEditForm} />
          <div className="border-t border-slate-100 dark:border-slate-800 pt-4">
            <h3 className="font-bold text-slate-900 dark:text-white text-sm mb-3">{t('capacity')}</h3>
            <NodeCapacityFields form={editForm} setForm={setEditForm} />
          </div>
        </div>
      </Dialog>

      {/* Rotate-token reveal */}
      <Dialog open={tokenReveal !== null} onClose={() => setTokenReveal(null)} wide title={t('installAgent')}
        footer={<Button onClick={() => setTokenReveal(null)}>{t('close')}</Button>}>
        {tokenReveal && <TokenReveal token={tokenReveal.token} installCommand={tokenReveal.installCommand} />}
      </Dialog>

      {/* Confirm (dangerous actions / delete) — backend errors stay visible here */}
      <Dialog open={confirm !== null} onClose={() => { if (!confirmBusy) { setConfirm(null); setConfirmError(null); } }}
        title={t('areYouSure')}
        footer={<>
          <Button variant="outline" disabled={confirmBusy}
            onClick={() => { setConfirm(null); setConfirmError(null); }}>{t('cancel')}</Button>
          <Button variant={confirm?.danger ? 'danger' : 'primary'} loading={confirmBusy}
            onClick={async () => {
              if (!confirm) return;
              setConfirmBusy(true); setConfirmError(null);
              try { await confirm.run(); setConfirm(null); }
              catch (e) { setConfirmError(errMsg(e)); }
              finally { setConfirmBusy(false); }
            }}>
            {confirm?.confirmLabel ?? t('confirm')}
          </Button>
        </>}>
        <div className="space-y-3">
          <div className="flex gap-3">
            <span className={cx('shrink-0 w-10 h-10 rounded-full flex items-center justify-center',
              confirm?.danger ? 'bg-red-50 text-red-600 dark:bg-red-500/10' : 'bg-amber-50 text-amber-600 dark:bg-amber-500/10')}>
              <AlertTriangle className="w-5 h-5" />
            </span>
            <p className="text-sm leading-6 text-slate-600 dark:text-slate-300">{confirm?.message}</p>
          </div>
          {confirmError && (
            <div role="alert" className="rounded-xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-sm px-4 py-3 break-words">
              {confirmError}
            </div>
          )}
        </div>
      </Dialog>
    </div>
  );
}

function NodeDetailPanel({ detail, canManage, acting, onAction, onAskAction, onEdit, onDelete, onRefresh }: {
  detail: NodeDetail;
  canManage: boolean;
  acting: string | null;
  onAction: (node: ProxyNode, action: NodeAction) => Promise<void>;
  onAskAction: (node: ProxyNode, action: NodeAction, message: string, danger?: boolean) => void;
  onEdit: (node: ProxyNode) => void;
  onDelete: (node: ProxyNode) => void;
  onRefresh: () => void;
}) {
  const { t, lang } = usePrefs();
  const node = detail.node;
  const m = node.metrics;
  const busy = (a: NodeAction) => acting === `${node.id}:${a}`;

  const chart = (detail.metrics_history ?? []).map((p) => ({
    time: fmtTime(p.ts, lang), cpu: p.cpu_pct, ram: p.ram_pct, disk: p.disk_pct,
    netIn: p.net_in, netOut: p.net_out,
  }));

  const info: [string, React.ReactNode][] = [
    [t('host'), <span dir="ltr">{node.host}</span>],
    [t('publicIp'), node.public_ip ? <span dir="ltr">{node.public_ip}</span> : '—'],
    [t('publicDomain'), node.public_domain ? <span dir="ltr">{node.public_domain}</span> : '—'],
    [t('managementPort'), <span dir="ltr">{node.management_port}</span>],
    [t('location'), node.location || '—'],
    [t('operatingSystem'), node.os || '—'],
    [t('agentVersion'), node.agent_version || '—'],
    [t('configVersion'), node.config_version ?? '—'],
    [t('registeredAt'), fmtDate(node.registered_at, lang)],
    [t('lastHeartbeat'), node.last_heartbeat_at
      ? `${fmtRelative(node.last_heartbeat_at, lang)} (${fmtDate(node.last_heartbeat_at, lang)})`
      : t('neverHeartbeat')],
    [t('capacity'), (node.capacity?.max_configs ?? 0) > 0
      ? <Num>{node.assigned_proxies} / {node.capacity.max_configs}</Num>
      : <><Num>{node.assigned_proxies}</Num> / {t('unlimited')}</>],
    [t('createdAt'), fmtDate(node.created_at, lang)],
  ];

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader
          title={<span className="inline-flex flex-wrap items-center gap-2">{node.name}<NodeBadges node={node} /></span>}
          sub={`${t('endpoint')}: ${node.host}:${node.management_port}${node.location ? ` · ${node.location}` : ''}`}
          action={<Button size="sm" variant="outline" onClick={onRefresh}><RefreshCw className="w-4 h-4" />{t('refresh')}</Button>} />
        <div className="px-5 pb-5">
          <dl className="grid grid-cols-2 lg:grid-cols-4 gap-x-4 gap-y-3">
            {info.map(([label, value]) => (
              <div key={label} className="min-w-0">
                <dt className="text-xs text-slate-500 dark:text-slate-400">{label}</dt>
                <dd className="break-words text-sm font-medium leading-6 text-slate-800 dark:text-slate-100" style={{ textAlign: 'start' }}>{value}</dd>
              </div>
            ))}
          </dl>

          {canManage && (
            <div className="flex flex-wrap gap-2 mt-5 pt-4 border-t border-slate-100 dark:border-slate-800">
              {node.enabled ? (
                <Button size="sm" variant="outline" loading={busy('disable')}
                  onClick={() => onAskAction(node, 'disable', t('disableNodeConfirm'), true)}>
                  <Power className="w-4 h-4" />{t('disableNode')}
                </Button>
              ) : (
                <Button size="sm" variant="secondary" loading={busy('enable')}
                  onClick={() => { void onAction(node, 'enable').catch(() => {}); }}>
                  <Power className="w-4 h-4" />{t('enableNode')}
                </Button>
              )}
              <Button size="sm" variant="outline" loading={busy('maintenance') || busy('unmaintenance')}
                onClick={() => onAskAction(node, node.maintenance ? 'unmaintenance' : 'maintenance',
                  node.maintenance ? t('exitMaintenanceConfirm') : t('maintenanceConfirm'))}>
                <Wrench className="w-4 h-4" />{node.maintenance ? t('exitMaintenance') : t('maintenanceMode')}
              </Button>
              <Button size="sm" variant="outline" loading={busy('sync')}
                onClick={() => onAskAction(node, 'sync', t('syncNodeConfirm'))}>
                <RefreshCw className="w-4 h-4" />{t('syncNode')}
              </Button>
              <Button size="sm" variant="outline" loading={busy('restart')}
                onClick={() => onAskAction(node, 'restart', t('restartNodeConfirm'))}>
                <RotateCw className="w-4 h-4" />{t('restartNodeService')}
              </Button>
              <Button size="sm" variant="outline" loading={busy('rotate-token')}
                onClick={() => onAskAction(node, 'rotate-token', t('rotateTokenConfirm'))}>
                <KeyRound className="w-4 h-4" />{t('rotateToken')}
              </Button>
              <Button size="sm" variant="outline" loading={busy('revoke-credential')}
                onClick={() => onAskAction(node, 'revoke-credential', t('revokeCredentialConfirm'), true)}>
                <ShieldOff className="w-4 h-4" />{t('revokeCredential')}
              </Button>
              <Button size="sm" variant="secondary" onClick={() => onEdit(node)}>
                <Pencil className="w-4 h-4" />{t('editNode')}
              </Button>
              {node.is_local ? (
                <span className="inline-flex items-center gap-1.5 text-xs text-slate-500 dark:text-slate-400 self-center">
                  <AlertTriangle className="w-3.5 h-3.5" />{t('masterNodeNoDelete')}
                </span>
              ) : (
                <Button size="sm" variant="danger" onClick={() => onDelete(node)}>
                  <Trash2 className="w-4 h-4" />{t('deleteNode')}
                </Button>
              )}
            </div>
          )}
        </div>
      </Card>

      <div className="grid min-w-0 lg:grid-cols-3 gap-4 items-start">
        <Card>
          <CardHeader title={t('nodeMetrics')} />
          <div className="px-5 pb-5 space-y-3">
            <UsageBar label={t('cpu')} pct={m?.cpu_pct} />
            <UsageBar label={t('ram')} pct={m?.ram_pct}
              sub={m ? <Num>{fmtBytes(m.ram_used)} / {fmtBytes(m.ram_total)}</Num> : undefined} />
            <UsageBar label={t('disk')} pct={m?.disk_pct}
              sub={m ? <Num>{fmtBytes(m.disk_used)} / {fmtBytes(m.disk_total)}</Num> : undefined} />
            <dl className="grid grid-cols-2 gap-x-3 gap-y-2 text-xs pt-1">
              <div className="min-w-0"><dt className="text-slate-500 dark:text-slate-400">{t('inbound')}</dt>
                <dd className="font-semibold text-slate-700 dark:text-slate-200"><Num>{fmtBytes(m?.net_in)}</Num></dd></div>
              <div className="min-w-0"><dt className="text-slate-500 dark:text-slate-400">{t('outbound')}</dt>
                <dd className="font-semibold text-slate-700 dark:text-slate-200"><Num>{fmtBytes(m?.net_out)}</Num></dd></div>
              <div><dt className="text-slate-500 dark:text-slate-400">{t('uptime')}</dt>
                <dd className="font-semibold text-slate-700 dark:text-slate-200">{m ? fmtUptime(m.uptime_seconds, lang) : '—'}</dd></div>
              <div className="min-w-0"><dt className="text-slate-500 dark:text-slate-400">{t('loadAverage')}</dt>
                <dd className="font-semibold text-slate-700 dark:text-slate-200"><Num>{m && isFinite(m.load1) ? m.load1.toFixed(2) : '—'}</Num></dd></div>
              <div><dt className="text-slate-500 dark:text-slate-400">{t('docker')}</dt>
                <dd>{m ? <Badge tone={m.docker_available ? 'green' : 'red'}>{m.docker_available ? t('dockerAvailable') : t('dockerUnavailable')}</Badge> : '—'}</dd></div>
              <div><dt className="text-slate-500 dark:text-slate-400">{t('proxyService')}</dt>
                <dd>{m ? <Badge tone={m.proxy_running ? 'green' : 'red'}>{m.proxy_running ? t('running') : t('stopped')}</Badge> : '—'}</dd></div>
            </dl>
            <p className="flex flex-wrap gap-x-2 gap-y-1 text-xs leading-5 text-slate-500 dark:text-slate-400">
              <span>{t('cpuThreshold')}: <Num>{node.capacity?.cpu_pct ?? '—'}%</Num></span>·
              <span>{t('ramThreshold')}: <Num>{node.capacity?.ram_pct ?? '—'}%</Num></span>·
              <span>{t('diskThreshold')}: <Num>{node.capacity?.disk_pct ?? '—'}%</Num></span>
              {(node.capacity?.bandwidth_mbps ?? 0) > 0 && <>· <Num>{node.capacity.bandwidth_mbps} Mbps</Num></>}
            </p>
          </div>
        </Card>

        <Card className="lg:col-span-2">
          <CardHeader title={t('metricsHistory')} sub={`${t('cpu')} / ${t('ram')} / ${t('disk')} (%)`} />
          <div className="min-w-0 overflow-hidden px-2 pb-4 h-64" dir="ltr">
            {chart.length === 0 ? <EmptyState title={t('noMetricsHistory')} /> : (
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={chart} margin={{ top: 8, right: 16, left: 8, bottom: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" stroke="#8193B2" strokeOpacity={0.18} />
                  <XAxis dataKey="time" tickLine={false} axisLine={false} minTickGap={40} />
                  <YAxis tickLine={false} axisLine={false} domain={[0, 100]} tickFormatter={(v: number) => `${v}%`} width={48} />
                  <Tooltip formatter={(v: number, name: string) => [`${v.toFixed(1)}%`, name]}
                    contentStyle={{ borderRadius: 14, border: '1px solid var(--chart-tooltip-border)', background: 'var(--chart-tooltip-bg)', color: 'var(--chart-tooltip-text)', fontSize: 12, boxShadow: '0 18px 40px -16px rgba(2,8,30,.45)' }} />
                  <Legend wrapperStyle={{ fontSize: 12 }} />
                  <Area type="monotone" dataKey="cpu" name={t('cpu')} stroke="#398BFF" strokeWidth={2} fill="#398BFF" fillOpacity={0.16} />
                  <Area type="monotone" dataKey="ram" name={t('ram')} stroke="#6366F1" strokeWidth={2} fill="#6366F1" fillOpacity={0.12} />
                  <Area type="monotone" dataKey="disk" name={t('disk')} stroke="#f59e0b" strokeWidth={2} fill="#f59e0b" fillOpacity={0.12} />
                </AreaChart>
              </ResponsiveContainer>
            )}
          </div>
          {chart.length > 0 && (
            <>
              <CardHeader title={t('trafficChart')} sub={`${t('inbound')} / ${t('outbound')}`} />
              <div className="min-w-0 overflow-hidden px-2 pb-4 h-48" dir="ltr">
                <ResponsiveContainer width="100%" height="100%">
                  <AreaChart data={chart} margin={{ top: 8, right: 16, left: 8, bottom: 0 }}>
                    <CartesianGrid strokeDasharray="3 3" stroke="#8193B2" strokeOpacity={0.18} />
                    <XAxis dataKey="time" tickLine={false} axisLine={false} minTickGap={40} />
                    <YAxis tickLine={false} axisLine={false} tickFormatter={(v: number) => fmtBytes(v)} width={72} />
                    <Tooltip formatter={(v: number, name: string) => [fmtBytes(v), name]}
                      contentStyle={{ borderRadius: 14, border: '1px solid var(--chart-tooltip-border)', background: 'var(--chart-tooltip-bg)', color: 'var(--chart-tooltip-text)', fontSize: 12, boxShadow: '0 18px 40px -16px rgba(2,8,30,.45)' }} />
                    <Legend wrapperStyle={{ fontSize: 12 }} />
                    <Area type="monotone" dataKey="netIn" name={t('inbound')} stroke="#22D3EE" strokeWidth={2} fill="#22D3EE" fillOpacity={0.16} />
                    <Area type="monotone" dataKey="netOut" name={t('outbound')} stroke="#f43f5e" strokeWidth={2} fill="#f43f5e" fillOpacity={0.12} />
                  </AreaChart>
                </ResponsiveContainer>
              </div>
            </>
          )}
        </Card>
      </div>

      <Card>
        <CardHeader title={t('assignedProxiesList')} sub={`${detail.proxies?.length ?? 0} ${t('items')}`} />
        {!detail.proxies?.length ? <EmptyState title={t('noAssignedProxies')} /> : (
          <div className={tableWrapCls}>
            <table className="w-full min-w-[720px]">
              <thead className={theadCls}><tr>
                <Th>{t('title')}</Th><Th>{t('status')}</Th><Th>{t('port')}</Th>
                <Th>{t('deploymentStatus')}</Th><Th>{t('lastSynced')}</Th><Th>{t('connectionLinks')}</Th>
              </tr></thead>
              <tbody>
                {detail.proxies.map((s) => (
                  <tr key={s.id} className={rowCls}>
                    <td className={cx(tdCls, 'font-semibold text-slate-900 dark:text-white')}>{s.name}</td>
                    <td className={tdCls}>
                      <Badge tone={statusTone(s.status)}>
                        {t((['active', 'suspended', 'expired', 'inactive', 'disabled'].includes(s.status) ? s.status : 'unknown') as TKey)}
                      </Badge>
                    </td>
                    <td className={tdCls}><span dir="ltr">{s.port}</span></td>
                    <td className={tdCls}>
                      <Badge tone={statusTone(s.deployment_status ?? 'unknown')}>{t(deploymentKey(s.deployment_status))}</Badge>
                    </td>
                    <td className={tdCls}>{s.last_synced_at ? fmtRelative(s.last_synced_at, lang) : '—'}</td>
                    <td className={tdCls}><LinkPair linkIp={s.link_ip} linkDomain={s.link_domain} linkClassic={s.link_classic} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <div className="grid lg:grid-cols-2 gap-4 items-start">
        <Card>
          <CardHeader title={t('deploymentHistory')} />
          {!detail.deployments?.length ? <EmptyState title={t('noDeployments')} /> : (
            <div className={tableWrapCls}>
              <table className="w-full min-w-[480px]">
                <thead className={theadCls}><tr>
                  <Th>{t('configVersion')}</Th><Th>{t('status')}</Th>
                  <Th>{t('createdAt')}</Th><Th>{t('completedAt')}</Th><Th>{t('detail')}</Th>
                </tr></thead>
                <tbody>
                  {detail.deployments.map((d) => (
                    <tr key={d.id} className={rowCls}>
                      <td className={tdCls}><span dir="ltr">v{d.config_version}</span></td>
                      <td className={tdCls}>
                        <Badge tone={statusTone(d.status)}>{t(deploymentKey(d.status))}</Badge>
                        {d.rollback_status && (
                          <span className="block text-xs text-slate-500 dark:text-slate-400 mt-1">
                            {t('rollbackStatus')}: {d.rollback_status}
                          </span>
                        )}
                      </td>
                      <td className={tdCls}>{fmtDate(d.created_at, lang)}</td>
                      <td className={tdCls}>{fmtDate(d.completed_at, lang)}</td>
                      <td className={cx(tdCls, 'whitespace-normal break-words max-w-[220px]')}>{d.detail || '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>

        <Card>
          <CardHeader title={t('activityLog')} />
          {!detail.activity?.length ? <EmptyState title={t('noActivity')} /> : (
            <ul className="px-5 pb-5 space-y-3">
              {detail.activity.map((a) => (
                <li key={a.id} className="flex gap-3">
                  <span className="shrink-0 w-8 h-8 rounded-xl bg-slate-100 dark:bg-slate-800 flex items-center justify-center">
                    <Activity className="w-4 h-4 text-slate-500" />
                  </span>
                  <div className="min-w-0">
                    <div className="text-sm text-slate-800 dark:text-slate-100 break-words">
                      <b>{a.action}</b>{a.detail ? <span className="text-slate-500 dark:text-slate-400"> — {a.detail}</span> : null}
                    </div>
                    <div className="text-xs text-slate-500 dark:text-slate-400">
                      {a.actor} · {fmtDate(a.ts, lang)} ({fmtRelative(a.ts, lang)})
                    </div>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
    </div>
  );
}
