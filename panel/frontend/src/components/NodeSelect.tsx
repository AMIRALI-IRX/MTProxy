import { AlertTriangle, RefreshCw, Server } from 'lucide-react';
import { usePrefs, type TKey } from '../lib/i18n';
import type { ProxyNode } from '../lib/types';
import { Badge, Button, Field, Select, Spinner, statusTone } from './ui';

/** Selection value: '' = nothing chosen yet, 'auto' = explicit auto-select, otherwise node id. */
export type NodeSelection = '' | 'auto' | string;

export function nodeStatusKey(status: string): TKey {
  return (['online', 'offline', 'degraded', 'unhealthy', 'maintenance', 'pending'].includes(status)
    ? status : 'unknown') as TKey;
}

export function deploymentStatusKey(s?: string | null): TKey {
  if (s === 'applied') return 'applied';
  if (s === 'failed') return 'failed';
  if (s === 'rolled_back') return 'rolledBack';
  if (s === 'pending') return 'pending';
  return 'unknown';
}

export function isNodeFull(node: ProxyNode): boolean {
  const max = node.capacity?.max_configs ?? 0;
  return max > 0 && node.assigned_proxies >= max;
}

/** A node can receive new proxies only when enabled, out of maintenance,
 *  healthy enough (online/degraded) and below its config capacity. */
export function isNodeAssignable(node: ProxyNode): boolean {
  return node.enabled && !node.maintenance
    && (node.status === 'online' || node.status === 'degraded')
    && !isNodeFull(node);
}

/** The master node is hidden from the picker while it is disabled or in
 *  maintenance (backend disables it when master_as_proxy_node is off). */
export function visibleInPicker(node: ProxyNode): boolean {
  if (node.is_local && (!node.enabled || node.maintenance)) return false;
  return true;
}

export function nodeSelectionBody(sel: NodeSelection): { node_id: number } | { auto_select: true } | null {
  if (sel === 'auto') return { auto_select: true };
  if (sel === '') return null;
  const id = parseInt(sel, 10);
  return Number.isFinite(id) ? { node_id: id } : null;
}

/**
 * Mandatory, explicit node picker shared by proxy creation and move.
 * No pre-selection: the placeholder stays until the admin chooses a node
 * or explicitly picks auto-select. Unassignable nodes are shown disabled
 * with their status/capacity so the admin sees why they cannot be used.
 */
export function NodeSelect({ nodes, loading, error, onRetry, value, onChange, label, excludeNodeId }: {
  nodes: ProxyNode[] | null;
  loading: boolean;
  error: string | null;
  onRetry: () => void;
  value: NodeSelection;
  onChange: (v: NodeSelection) => void;
  label?: string;
  excludeNodeId?: number | null;
}) {
  const { t } = usePrefs();
  const visible = (nodes ?? []).filter(visibleInPicker);
  const anyAssignable = visible.some((n) => isNodeAssignable(n) && n.id !== excludeNodeId);
  const selectedNode = value !== '' && value !== 'auto'
    ? visible.find((n) => String(n.id) === value) : undefined;
  const selectionInvalid = !!selectedNode && (!isNodeAssignable(selectedNode) || selectedNode.id === excludeNodeId);

  const optionLabel = (n: ProxyNode): string => {
    const parts = [n.name];
    if (n.is_local) parts.push(t('masterNode'));
    if (n.location) parts.push(n.location);
    parts.push(!n.enabled ? t('disabled') : n.maintenance ? t('maintenance') : t(nodeStatusKey(n.status)));
    parts.push((n.capacity?.max_configs ?? 0) > 0
      ? `${n.assigned_proxies}/${n.capacity.max_configs}`
      : `${n.assigned_proxies} ${t('assignedProxies')}`);
    if (isNodeFull(n)) parts.push(t('nodeFull'));
    if (excludeNodeId != null && n.id === excludeNodeId) parts.push(t('currentNode'));
    return parts.join(' — ');
  };

  return (
    <div className="min-w-0">
    <Field label={label ?? t('proxyNode')}
      hint={value === 'auto' ? t('autoSelectNodeHint') : value === '' ? t('nodeRequired') : undefined}
      error={selectionInvalid ? t('noAssignableNodes') : undefined}>
      {loading && !nodes ? (
        <div className="flex items-center gap-2 rounded-xl border border-slate-300 dark:border-slate-700 px-3.5 py-2.5 text-sm text-slate-500 dark:text-slate-400">
          <Spinner className="w-4 h-4" />{t('loadingNodes')}
        </div>
      ) : error && !nodes ? (
        <div role="alert" className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-red-700 dark:text-red-300 text-sm px-3.5 py-2.5">
          <span className="break-words">{t('nodesLoadFailed')}: {error}</span>
          <Button size="sm" variant="outline" onClick={onRetry}><RefreshCw className="w-3.5 h-3.5" />{t('retry')}</Button>
        </div>
      ) : (
          <Select value={value} required aria-required="true"
            onChange={(e) => onChange(e.target.value as NodeSelection)}>
            <option value="" disabled>{t('selectNodePlaceholder')}</option>
            <option value="auto" disabled={!anyAssignable}>{t('autoSelectNode')}</option>
            {visible.map((n) => (
              <option key={n.id} value={String(n.id)}
                disabled={!isNodeAssignable(n) || n.id === excludeNodeId}>
                {optionLabel(n)}
              </option>
            ))}
          </Select>
      )}
    </Field>
          {!loading && !error && !anyAssignable && nodes && (
            <span className="mt-2 flex gap-2 rounded-xl bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-amber-800 dark:text-amber-200 text-[13px] px-3.5 py-2.5">
              <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
              <span><b>{t('noAssignableNodes')}</b> {t('noAssignableNodesHint')}</span>
            </span>
          )}
          {selectedNode && (
            <span className="mt-2 flex min-w-0 flex-wrap items-center gap-2 text-xs text-slate-500 dark:text-slate-400">
              <Server className="w-3.5 h-3.5 shrink-0" />
              <span className="min-w-0 break-words font-medium text-slate-700 dark:text-slate-200">{selectedNode.name}</span>
              {selectedNode.is_local && <Badge tone="violet">{t('masterNode')}</Badge>}
              <Badge tone={statusTone(selectedNode.status)}>{t(nodeStatusKey(selectedNode.status))}</Badge>
              {selectedNode.location && <span>{selectedNode.location}</span>}
              <span dir="ltr" className="num break-all">{selectedNode.public_domain || selectedNode.public_ip || selectedNode.host}</span>
            </span>
          )}
    </div>
  );
}

/** True when the current selection may be submitted. */
export function isValidNodeSelection(
  sel: NodeSelection, nodes: ProxyNode[] | null, excludeNodeId?: number | null,
): boolean {
  if (!nodes || sel === '') return false;
  const visible = nodes.filter(visibleInPicker);
  if (sel === 'auto') return visible.some((n) => isNodeAssignable(n) && n.id !== excludeNodeId);
  const node = visible.find((n) => String(n.id) === sel);
  return !!node && isNodeAssignable(node) && node.id !== excludeNodeId;
}
