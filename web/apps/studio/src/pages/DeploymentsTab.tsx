import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Archive, CheckCircle2, Clock, RotateCcw, Terminal, XCircle, RefreshCw } from 'lucide-react';
import { api, type Deployment } from '../lib/api';

interface DeploymentsTabProps {
  projectId: string;
  activeDeploymentId?: string | null;
  defaultVersionId?: string;
}

export function DeploymentsTab({
  projectId,
  activeDeploymentId,
  defaultVersionId,
}: DeploymentsTabProps) {
  const qc = useQueryClient();
  const [selectedLogId, setSelectedLogId] = useState<string | null>(null);

  const depsQuery = useQuery({
    queryKey: ['deployments', projectId],
    queryFn: () => api.listDeployments(projectId),
    refetchInterval: (q) => {
      const hasPending = q.state.data?.items.some(
        (d) => d.status === 'queued' || d.status === 'building',
      );
      return hasPending ? 1500 : false;
    },
  });

  const logsQuery = useQuery({
    queryKey: ['deployment-logs', selectedLogId],
    queryFn: () => api.getDeploymentLogs(selectedLogId!),
    enabled: Boolean(selectedLogId),
  });

  const rebuildMut = useMutation({
    mutationFn: () => api.createDeployment(projectId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['deployments', projectId] });
    },
  });

  const rollbackMut = useMutation({
    mutationFn: (deploymentId: string) => {
      if (!defaultVersionId) throw new Error('No default version found');
      return api.rollbackVersion(projectId, defaultVersionId, deploymentId);
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['project', projectId] });
      qc.invalidateQueries({ queryKey: ['versions', projectId] });
      qc.invalidateQueries({ queryKey: ['deployments', projectId] });
    },
  });

  const items: Deployment[] = depsQuery.data?.items ?? [];
  const latestSucceededId = items.find((d) => d.status === 'succeeded')?.id ?? '';
  const prevSucceededRef = useRef<string>('');

  useEffect(() => {
    if (latestSucceededId && prevSucceededRef.current && latestSucceededId !== prevSucceededRef.current) {
      qc.invalidateQueries({ queryKey: ['versions', projectId] });
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    }
    if (latestSucceededId) {
      prevSucceededRef.current = latestSucceededId;
    }
  }, [latestSucceededId, projectId, qc]);

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="m-0 text-base font-bold">Immutable Deployments</h2>
          <p className="mt-0.5 text-xs text-[var(--st-muted)]">
            Every build produces an isolated static bundle with instant atomic rollback and offline
            ZIP export.
          </p>
        </div>
        <button
          type="button"
          onClick={() => rebuildMut.mutate()}
          disabled={rebuildMut.isPending}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--st-primary)] px-3.5 py-2 text-xs font-semibold text-white hover:bg-[var(--st-primary-hover)]"
        >
          <RefreshCw className="h-3.5 w-3.5" />
          Trigger Build
        </button>
      </div>

      <div className="overflow-hidden rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)]">
        <table className="w-full border-collapse text-left text-xs">
          <thead>
            <tr className="border-b border-[var(--st-border)] bg-[var(--st-surface-2)] text-[var(--st-muted)]">
              <th className="px-4 py-3 font-semibold">Status</th>
              <th className="px-4 py-3 font-semibold">Commit / Message</th>
              <th className="px-4 py-3 font-semibold">Output</th>
              <th className="px-4 py-3 font-semibold">Duration</th>
              <th className="px-4 py-3 text-right font-semibold">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-[var(--st-border)]">
            {items.map((d) => {
              const isLive = d.id === activeDeploymentId;
              return (
                <tr key={d.id} className="hover:bg-[var(--st-surface-2)]/50">
                  <td className="px-4 py-3">
                    <div className="flex items-center gap-2">
                      {d.status === 'succeeded' ? (
                        <CheckCircle2 className="h-4 w-4 text-emerald-500" />
                      ) : d.status === 'failed' ? (
                        <XCircle className="h-4 w-4 text-red-500" />
                      ) : (
                        <Clock className="h-4 w-4 text-amber-500" />
                      )}
                      <span className="font-semibold capitalize">{d.status}</span>
                      {isLive && (
                        <span className="rounded-full bg-emerald-500/15 px-2 py-0.5 text-[10px] font-bold text-emerald-600 dark:text-emerald-400">
                          LIVE
                        </span>
                      )}
                    </div>
                  </td>
                  <td className="px-4 py-3">
                    <div className="font-medium">{d.commit_message || 'Build'}</div>
                    <div className="mt-0.5 font-mono text-[11px] text-[var(--st-muted)]">
                      {d.git_branch} · {d.git_commit_sha.slice(0, 7)} · {d.trigger_type}
                    </div>
                  </td>
                  <td className="px-4 py-3 text-[var(--st-muted)]">
                    {d.page_count} pages · {d.endpoint_count} endpoints
                  </td>
                  <td className="px-4 py-3 font-mono text-[var(--st-muted)]">
                    {d.duration_ms != null ? `${d.duration_ms}ms` : '—'}
                  </td>
                  <td className="px-4 py-3 text-right">
                    <div className="inline-flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() =>
                          setSelectedLogId(selectedLogId === d.id ? null : d.id)
                        }
                        className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-[var(--st-border)] bg-[var(--st-surface)] px-2.5 py-1 font-medium hover:border-[var(--st-primary)]"
                      >
                        <Terminal className="h-3 w-3" />
                        Logs
                      </button>
                      {d.status === 'succeeded' && (
                        <a
                          href={`/v1/deployments/${d.id}/offline-bundle`}
                          className="inline-flex items-center gap-1 rounded-md border border-[var(--st-border)] bg-[var(--st-surface)] px-2.5 py-1 font-medium text-[var(--st-text)] no-underline hover:border-[var(--st-primary)]"
                        >
                          <Archive className="h-3 w-3" />
                          ZIP
                        </a>
                      )}
                      {d.status === 'succeeded' && !isLive && defaultVersionId && (
                        <button
                          type="button"
                          onClick={() => rollbackMut.mutate(d.id)}
                          disabled={rollbackMut.isPending}
                          className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-amber-500/40 bg-amber-500/10 px-2.5 py-1 font-semibold text-amber-600 dark:text-amber-400"
                        >
                          <RotateCcw className="h-3 w-3" />
                          Rollback
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>

      {selectedLogId && (
        <div className="rounded-xl border border-[var(--st-border)] bg-[#0D1117] p-4 text-[#E6EDF3]">
          <div className="mb-2 flex items-center justify-between text-xs font-semibold text-[#9AA6B2]">
            <span>Build Logs · {selectedLogId.slice(0, 8)}</span>
            <button
              type="button"
              onClick={() => setSelectedLogId(null)}
              className="cursor-pointer text-xs text-[#9AA6B2] hover:text-white"
            >
              Close
            </button>
          </div>
          <pre className="m-0 overflow-x-auto font-mono text-xs leading-relaxed whitespace-pre-wrap">
            {logsQuery.isLoading
              ? 'Loading logs…'
              : logsQuery.data?.build_logs || logsQuery.data?.error_summary || 'No log output.'}
          </pre>
        </div>
      )}
    </div>
  );
}
