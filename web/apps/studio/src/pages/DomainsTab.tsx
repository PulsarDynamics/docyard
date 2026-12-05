import { useState, type FormEvent } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, Globe, Plus, ShieldCheck, Trash2 } from 'lucide-react';
import { api } from '../lib/api';
import { ModalDialog } from '../components/ModalDialog';

export function DomainsTab({ projectId }: { projectId: string }) {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [hostname, setHostname] = useState('');
  const [errMsg, setErrMsg] = useState('');

  const domainsQuery = useQuery({
    queryKey: ['domains', projectId],
    queryFn: () => api.listDomains(projectId),
  });

  const addMut = useMutation({
    mutationFn: () => api.addDomain(projectId, hostname),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['domains', projectId] });
      setOpen(false);
      setHostname('');
      setErrMsg('');
    },
    onError: (err) => setErrMsg(err instanceof Error ? err.message : 'Failed to add domain'),
  });

  const verifyMut = useMutation({
    mutationFn: (domainId: string) => api.verifyDomain(projectId, domainId, true),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['domains', projectId] }),
    onError: (err) => setErrMsg(err instanceof Error ? err.message : 'Verification failed'),
  });

  const delMut = useMutation({
    mutationFn: (domainId: string) => api.deleteDomain(projectId, domainId),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['domains', projectId] }),
  });

  const items = domainsQuery.data?.items ?? [];

  const handleAdd = (e: FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    addMut.mutate();
  };

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="m-0 text-base font-bold">Custom Domains &amp; Automated SSL</h2>
          <p className="mt-0.5 text-xs text-[var(--st-muted)]">
            Serve your static docs bundle at your own domain via Host routing and{' '}
            <code>/_docyard/tls/check</code> on-demand TLS verification.
          </p>
        </div>
        <button
          type="button"
          onClick={() => setOpen(true)}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--st-primary)] px-3.5 py-2 text-xs font-semibold text-white"
        >
          <Plus className="h-3.5 w-3.5" />
          Add Custom Domain
        </button>
      </div>

      {errMsg && (
        <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-500">
          {errMsg}
        </div>
      )}

      <div className="space-y-3">
        {items.length === 0 ? (
          <div className="rounded-xl border border-dashed border-[var(--st-border)] bg-[var(--st-surface)] p-8 text-center text-xs text-[var(--st-muted)]">
            No custom domains connected yet.
          </div>
        ) : (
          items.map((d) => (
            <div
              key={d.id}
              className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-4"
            >
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-2.5">
                  <Globe className="h-4 w-4 text-[var(--st-primary)]" />
                  <span className="font-mono text-sm font-bold">{d.hostname}</span>
                  {d.verified ? (
                    <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-600 dark:text-emerald-400">
                      <CheckCircle2 className="h-3 w-3" />
                      Verified · TLS {d.tls_status}
                    </span>
                  ) : (
                    <span className="rounded-full bg-amber-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-amber-600 dark:text-amber-400">
                      Pending DNS Verification
                    </span>
                  )}
                </div>

                <div className="flex items-center gap-2">
                  {!d.verified && (
                    <button
                      type="button"
                      onClick={() => verifyMut.mutate(d.id)}
                      disabled={verifyMut.isPending}
                      className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--st-primary)] px-3 py-1.5 text-xs font-semibold text-white"
                    >
                      <ShieldCheck className="h-3.5 w-3.5" />
                      Verify &amp; Provision TLS
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => delMut.mutate(d.id)}
                    aria-label="Delete domain"
                    className="cursor-pointer rounded-lg border border-[var(--st-border)] p-1.5 text-[var(--st-muted)] hover:text-red-500"
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>

              {!d.verified && (
                <div className="mt-3 rounded-lg border border-[var(--st-border)] bg-[var(--st-surface-2)] p-3 font-mono text-[11px]">
                  <div className="text-[var(--st-muted)]">Add these DNS records:</div>
                  <div className="mt-1">
                    <strong>CNAME</strong> {d.hostname} → <code>edge.docyard.dev</code>
                  </div>
                  <div>
                    <strong>TXT</strong> _docyard-verify.{d.hostname} →{' '}
                    <code>{d.verification_token}</code>
                  </div>
                </div>
              )}
            </div>
          ))
        )}
      </div>

      <ModalDialog open={open} onClose={() => setOpen(false)} title="Connect Custom Domain">
        <form onSubmit={handleAdd} className="space-y-4">
          <div>
            <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
              Hostname
            </label>
            <input
              type="text"
              required
              autoFocus
              value={hostname}
              onChange={(e) => setHostname(e.target.value)}
              placeholder="docs.acme.com"
              className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 font-mono text-sm outline-none focus:border-[var(--st-primary)]"
            />
          </div>
          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setOpen(false)}
              className="cursor-pointer rounded-lg border border-[var(--st-border)] px-4 py-2 text-xs font-semibold"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={addMut.isPending}
              className="cursor-pointer rounded-lg bg-[var(--st-primary)] px-4 py-2 text-xs font-semibold text-white"
            >
              {addMut.isPending ? 'Adding…' : 'Add Domain'}
            </button>
          </div>
        </form>
      </ModalDialog>
    </div>
  );
}
