import { useState, type FormEvent } from 'react';
import { Link } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowUpRight, FolderGit2, GitBranch, Lock, Plus, Globe } from 'lucide-react';
import { api } from '../lib/api';
import { ModalDialog } from '../components/ModalDialog';

export function ProjectsPage() {
  const qc = useQueryClient();
  const [modalOpen, setModalOpen] = useState(false);
  const [name, setName] = useState('');
  const [slug, setSlug] = useState('');
  const [visibility, setVisibility] = useState<'public' | 'authenticated' | 'password'>('public');
  const [errMsg, setErrMsg] = useState('');

  const { data, isLoading } = useQuery({
    queryKey: ['projects'],
    queryFn: api.listProjects,
  });

  const createMut = useMutation({
    mutationFn: () => api.createProject({ name, slug, visibility }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['projects'] });
      setModalOpen(false);
      setName('');
      setSlug('');
      setErrMsg('');
    },
    onError: (err) => {
      setErrMsg(err instanceof Error ? err.message : 'Failed to create project');
    },
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setErrMsg('');
    createMut.mutate();
  };

  const projects = data?.items ?? [];

  return (
    <div>
      <div className="mb-6 flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="m-0 text-2xl font-bold tracking-tight">Documentation Projects</h1>
          <p className="mt-1 text-sm text-[var(--st-muted)]">
            Git-backed documentation portals compiled into immutable static bundles.
          </p>
        </div>
        <button
          type="button"
          onClick={() => setModalOpen(true)}
          className="inline-flex cursor-pointer items-center gap-2 rounded-lg bg-[var(--st-primary)] px-4 py-2 text-sm font-semibold text-white hover:bg-[var(--st-primary-hover)]"
        >
          <Plus className="h-4 w-4" />
          New Project
        </button>
      </div>

      {isLoading ? (
        <div className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-8 text-center text-sm text-[var(--st-muted)]">
          Loading projects…
        </div>
      ) : projects.length === 0 ? (
        <div className="rounded-xl border border-dashed border-[var(--st-border)] bg-[var(--st-surface)] p-10 text-center">
          <p className="text-sm text-[var(--st-muted)]">No documentation projects yet.</p>
          <button
            type="button"
            onClick={() => setModalOpen(true)}
            className="mt-3 cursor-pointer rounded-lg bg-[var(--st-primary)] px-4 py-2 text-sm font-semibold text-white"
          >
            Create your first docs site
          </button>
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
          {projects.map((p) => (
            <div
              key={p.id}
              className="flex flex-col justify-between rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-5 transition hover:border-[var(--st-primary)]"
            >
              <div>
                <div className="flex items-start justify-between gap-3">
                  <Link
                    to={`/projects/${p.id}`}
                    className="text-base font-bold text-[var(--st-text)] no-underline hover:text-[var(--st-primary)]"
                  >
                    {p.name}
                  </Link>
                  <span className="inline-flex items-center gap-1 rounded-full border border-[var(--st-border)] bg-[var(--st-surface-2)] px-2 py-0.5 text-[11px] font-semibold text-[var(--st-muted)]">
                    {p.visibility === 'public' ? (
                      <Globe className="h-3 w-3 text-emerald-500" />
                    ) : (
                      <Lock className="h-3 w-3 text-amber-500" />
                    )}
                    {p.visibility}
                  </span>
                </div>

                <div className="mt-2 flex items-center gap-3 text-xs text-[var(--st-muted)]">
                  <span className="inline-flex items-center gap-1">
                    <FolderGit2 className="h-3.5 w-3.5" />/{p.slug}
                  </span>
                  <span className="inline-flex items-center gap-1">
                    <GitBranch className="h-3.5 w-3.5" />
                    {p.default_branch}
                  </span>
                </div>
              </div>

              <div className="mt-5 flex items-center justify-between border-t border-[var(--st-border)] pt-3">
                <Link
                  to={`/projects/${p.id}`}
                  className="text-xs font-semibold text-[var(--st-primary)] no-underline hover:underline"
                >
                  Open Studio →
                </Link>
                <a
                  href={`/docs/${p.slug}/`}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1 text-xs font-medium text-[var(--st-muted)] no-underline hover:text-[var(--st-text)]"
                >
                  Live Site
                  <ArrowUpRight className="h-3.5 w-3.5" />
                </a>
              </div>
            </div>
          ))}
        </div>
      )}

      <ModalDialog open={modalOpen} onClose={() => setModalOpen(false)} title="Create Documentation Project">
        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
              Project Name
            </label>
            <input
              type="text"
              required
              autoFocus
              value={name}
              onChange={(e) => {
                setName(e.target.value);
                if (!slug) {
                  setSlug(
                    e.target.value
                      .toLowerCase()
                      .replace(/[^a-z0-9]+/g, '-')
                      .replace(/^-|-$/g, ''),
                  );
                }
              }}
              placeholder="Acme API Docs"
              className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm outline-none focus:border-[var(--st-primary)]"
            />
          </div>

          <div>
            <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
              URL Slug
            </label>
            <input
              type="text"
              required
              value={slug}
              onChange={(e) => setSlug(e.target.value)}
              placeholder="acme-api"
              className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 font-mono text-sm outline-none focus:border-[var(--st-primary)]"
            />
            <p className="mt-1 text-[11px] text-[var(--st-muted)]">
              Published at <code>/docs/{slug || 'your-slug'}/</code>
            </p>
          </div>

          <div>
            <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
              Visibility
            </label>
            <select
              value={visibility}
              onChange={(e) => setVisibility(e.target.value as 'public' | 'authenticated' | 'password')}
              className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm outline-none focus:border-[var(--st-primary)]"
            >
              <option value="public">Public (anyone can read & search)</option>
              <option value="authenticated">Authenticated (workspace members only)</option>
              <option value="password">Password Protected</option>
            </select>
          </div>

          {errMsg && (
            <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-500">
              {errMsg}
            </div>
          )}

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={() => setModalOpen(false)}
              className="cursor-pointer rounded-lg border border-[var(--st-border)] px-4 py-2 text-xs font-semibold"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={createMut.isPending}
              className="cursor-pointer rounded-lg bg-[var(--st-primary)] px-4 py-2 text-xs font-semibold text-white hover:bg-[var(--st-primary-hover)] disabled:opacity-60"
            >
              {createMut.isPending ? 'Creating…' : 'Create & Build'}
            </button>
          </div>
        </form>
      </ModalDialog>
    </div>
  );
}
