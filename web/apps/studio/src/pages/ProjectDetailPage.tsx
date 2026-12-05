import { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ArrowLeft,
  ArrowUpRight,
  BarChart3,
  FileEdit,
  Globe,
  Layers,
  LayoutDashboard,
  RefreshCw,
  Rocket,
  Settings,
} from 'lucide-react';
import { api } from '../lib/api';
import { EditorWorkspace } from './EditorWorkspace';
import { NavigationEditor } from './NavigationEditor';
import { DeploymentsTab } from './DeploymentsTab';
import { DomainsTab } from './DomainsTab';
import { AnalyticsTab } from './AnalyticsTab';
import { SettingsTab } from './SettingsTab';

type TabId =
  | 'overview'
  | 'editor'
  | 'navigation'
  | 'deployments'
  | 'domains'
  | 'analytics'
  | 'settings';

export function ProjectDetailPage() {
  const { projectId = '' } = useParams();
  const qc = useQueryClient();
  const [tab, setTab] = useState<TabId>('overview');

  const projQuery = useQuery({
    queryKey: ['project', projectId],
    queryFn: () => api.getProject(projectId),
    enabled: Boolean(projectId),
  });

  const versionsQuery = useQuery({
    queryKey: ['versions', projectId],
    queryFn: () => api.listVersions(projectId),
    enabled: Boolean(projectId),
  });

  const depsQuery = useQuery({
    queryKey: ['deployments', projectId],
    queryFn: () => api.listDeployments(projectId),
    enabled: Boolean(projectId),
  });

  const analyticsQuery = useQuery({
    queryKey: ['analytics', projectId, '30d'],
    queryFn: () => api.analyticsOverview(projectId, '30d'),
    enabled: Boolean(projectId),
  });

  const rebuildMut = useMutation({
    mutationFn: () => api.createDeployment(projectId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['deployments', projectId] });
      setTab('deployments');
    },
  });

  if (projQuery.isLoading) {
    return <div className="p-8 text-sm text-[var(--st-muted)]">Loading project…</div>;
  }
  const project = projQuery.data?.project;
  if (!project) {
    return <div className="p-8 text-sm text-red-500">Project not found.</div>;
  }

  const defaultVersion =
    versionsQuery.data?.items.find((v) => v.is_default) ?? versionsQuery.data?.items[0];
  const latestDep = depsQuery.data?.items[0];

  const tabs: { id: TabId; label: string; icon: typeof LayoutDashboard }[] = [
    { id: 'overview', label: 'Overview', icon: LayoutDashboard },
    { id: 'editor', label: 'MDX Editor', icon: FileEdit },
    { id: 'navigation', label: 'Navigation & Theme', icon: Layers },
    { id: 'deployments', label: 'Deployments', icon: Rocket },
    { id: 'domains', label: 'Custom Domains', icon: Globe },
    { id: 'analytics', label: 'Analytics', icon: BarChart3 },
    { id: 'settings', label: 'Settings', icon: Settings },
  ];

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <Link
            to="/"
            className="mb-1 inline-flex items-center gap-1 text-xs font-medium text-[var(--st-muted)] no-underline hover:text-[var(--st-text)]"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            All Projects
          </Link>
          <h1 className="m-0 text-2xl font-bold tracking-tight">{project.name}</h1>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => rebuildMut.mutate()}
            disabled={rebuildMut.isPending}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--st-border)] bg-[var(--st-surface)] px-3 py-2 text-xs font-semibold hover:border-[var(--st-primary)]"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            Rebuild Now
          </button>
          <a
            href={`/docs/${project.slug}/`}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1.5 rounded-lg bg-[var(--st-primary)] px-3.5 py-2 text-xs font-semibold text-white no-underline hover:bg-[var(--st-primary-hover)]"
          >
            Open Live Docs
            <ArrowUpRight className="h-3.5 w-3.5" />
          </a>
        </div>
      </div>

      {/* Tab Strip */}
      <nav
        aria-label="Project sections"
        className="flex flex-wrap gap-1 border-b border-[var(--st-border)] pb-2"
      >
        {tabs.map((t) => {
          const Icon = t.icon;
          const active = tab === t.id;
          return (
            <button
              key={t.id}
              type="button"
              onClick={() => setTab(t.id)}
              className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-semibold transition ${
                active
                  ? 'bg-[var(--st-primary)]/12 text-[var(--st-primary)]'
                  : 'text-[var(--st-muted)] hover:bg-[var(--st-surface-2)] hover:text-[var(--st-text)]'
              }`}
            >
              <Icon className="h-3.5 w-3.5" />
              {t.label}
            </button>
          );
        })}
      </nav>

      {tab === 'overview' && (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
          <div className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-5 md:col-span-2">
            <h2 className="m-0 text-sm font-bold">Published Endpoints &amp; Agent Outputs</h2>
            <div className="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-2">
              <a
                href={`/docs/${project.slug}/`}
                target="_blank"
                rel="noreferrer"
                className="rounded-lg border border-[var(--st-border)] bg-[var(--st-surface-2)] p-3 text-xs no-underline hover:border-[var(--st-primary)]"
              >
                <div className="font-bold text-[var(--st-text)]">Documentation Portal</div>
                <code className="mt-1 block text-[var(--st-primary)]">/docs/{project.slug}/</code>
              </a>
              <a
                href={`/docs/${project.slug}/llms.txt`}
                target="_blank"
                rel="noreferrer"
                className="rounded-lg border border-[var(--st-border)] bg-[var(--st-surface-2)] p-3 text-xs no-underline hover:border-[var(--st-primary)]"
              >
                <div className="font-bold text-[var(--st-text)]">AI Agent Manifest</div>
                <code className="mt-1 block text-[var(--st-primary)]">
                  /docs/{project.slug}/llms.txt
                </code>
              </a>
              <a
                href={`/docs/${project.slug}/sitemap.xml`}
                target="_blank"
                rel="noreferrer"
                className="rounded-lg border border-[var(--st-border)] bg-[var(--st-surface-2)] p-3 text-xs no-underline hover:border-[var(--st-primary)]"
              >
                <div className="font-bold text-[var(--st-text)]">SEO Sitemap</div>
                <code className="mt-1 block text-[var(--st-primary)]">
                  /docs/{project.slug}/sitemap.xml
                </code>
              </a>
              <a
                href={`/docs/${project.slug}/api-reference/get-v1-workspaces/`}
                target="_blank"
                rel="noreferrer"
                className="rounded-lg border border-[var(--st-border)] bg-[var(--st-surface-2)] p-3 text-xs no-underline hover:border-[var(--st-primary)]"
              >
                <div className="font-bold text-[var(--st-text)]">OpenAPI Reference</div>
                <code className="mt-1 block text-[var(--st-primary)]">
                  /docs/{project.slug}/api-reference/...
                </code>
              </a>
            </div>
          </div>

          <div className="space-y-3 rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-5">
            <h2 className="m-0 text-sm font-bold">Latest Build &amp; Traffic</h2>
            {latestDep ? (
              <div className="text-xs">
                <div className="font-semibold capitalize">Status: {latestDep.status}</div>
                <div className="mt-1 text-[var(--st-muted)]">
                  {latestDep.page_count} pages · {latestDep.endpoint_count} endpoints
                </div>
                <div className="mt-1 font-mono text-[11px] text-[var(--st-muted)]">
                  {latestDep.git_commit_sha.slice(0, 7)} ({latestDep.trigger_type})
                </div>
              </div>
            ) : (
              <p className="text-xs text-[var(--st-muted)]">No builds yet.</p>
            )}
            <div className="border-t border-[var(--st-border)] pt-3 text-xs">
              <div className="text-[var(--st-muted)]">30-day Page Views</div>
              <div className="text-xl font-bold">{analyticsQuery.data?.page_views ?? 0}</div>
            </div>
          </div>
        </div>
      )}

      {tab === 'editor' && (
        <EditorWorkspace
          projectId={project.id}
          defaultBranch={project.default_branch}
          onCommitted={() => {
            qc.invalidateQueries({ queryKey: ['deployments', projectId] });
            setTab('deployments');
          }}
        />
      )}

      {tab === 'navigation' && (
        <NavigationEditor
          project={project}
          onSaved={() => {
            qc.invalidateQueries({ queryKey: ['deployments', projectId] });
            setTab('deployments');
          }}
        />
      )}

      {tab === 'deployments' && (
        <DeploymentsTab
          projectId={project.id}
          activeDeploymentId={defaultVersion?.active_deployment_id}
          defaultVersionId={defaultVersion?.id}
        />
      )}

      {tab === 'domains' && <DomainsTab projectId={project.id} />}
      {tab === 'analytics' && <AnalyticsTab projectId={project.id} />}
      {tab === 'settings' && <SettingsTab project={project} />}
    </div>
  );
}
