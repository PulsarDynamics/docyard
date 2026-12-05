import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { BarChart3, Copy, Eye, SearchX, ThumbsUp } from 'lucide-react';
import { api } from '../lib/api';

export function AnalyticsTab({ projectId }: { projectId: string }) {
  const [range, setRange] = useState<'7d' | '30d' | '90d'>('30d');

  const query = useQuery({
    queryKey: ['analytics', projectId, range],
    queryFn: () => api.analyticsOverview(projectId, range),
  });

  const data = query.data;

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="m-0 text-base font-bold">Documentation &amp; Search Analytics</h2>
          <p className="mt-0.5 text-xs text-[var(--st-muted)]">
            Privacy-respecting page views, code snippet copies, feedback votes, and zero-result
            failed searches.
          </p>
        </div>
        <select
          value={range}
          onChange={(e) => setRange(e.target.value as '7d' | '30d' | '90d')}
          className="rounded-lg border border-[var(--st-border)] bg-[var(--st-surface)] px-3 py-1.5 text-xs font-semibold"
        >
          <option value="7d">Last 7 days</option>
          <option value="30d">Last 30 days</option>
          <option value="90d">Last 90 days</option>
        </select>
      </div>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <div className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-4">
          <div className="flex items-center gap-2 text-xs font-semibold text-[var(--st-muted)]">
            <Eye className="h-4 w-4 text-[var(--st-primary)]" />
            Page Views
          </div>
          <div className="mt-2 text-2xl font-bold">{data?.page_views ?? 0}</div>
        </div>
        <div className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-4">
          <div className="flex items-center gap-2 text-xs font-semibold text-[var(--st-muted)]">
            <Copy className="h-4 w-4 text-[var(--st-accent)]" />
            Code Snippet Copies
          </div>
          <div className="mt-2 text-2xl font-bold">{data?.code_copies ?? 0}</div>
        </div>
        <div className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-4">
          <div className="flex items-center gap-2 text-xs font-semibold text-[var(--st-muted)]">
            <ThumbsUp className="h-4 w-4 text-emerald-500" />
            Helpful Votes
          </div>
          <div className="mt-2 text-2xl font-bold">
            {data?.helpful_votes ?? 0}{' '}
            <span className="text-xs font-normal text-[var(--st-muted)]">
              / {data?.unhelpful_votes ?? 0} unhelpful
            </span>
          </div>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <div className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-4">
          <div className="mb-3 flex items-center gap-2 text-sm font-bold">
            <BarChart3 className="h-4 w-4 text-[var(--st-primary)]" />
            Popular Pages
          </div>
          {!data?.popular_pages.length ? (
            <p className="text-xs text-[var(--st-muted)]">No page views recorded yet.</p>
          ) : (
            <ul className="m-0 list-none space-y-2 p-0 text-xs">
              {data.popular_pages.map((p) => (
                <li
                  key={p.page_path}
                  className="flex items-center justify-between rounded-lg bg-[var(--st-surface-2)] px-3 py-2"
                >
                  <code className="font-mono">{p.page_path}</code>
                  <span className="font-bold">{p.views}</span>
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-4">
          <div className="mb-3 flex items-center gap-2 text-sm font-bold">
            <SearchX className="h-4 w-4 text-amber-500" />
            Failed (Zero-Result) Searches
          </div>
          {!data?.failed_searches.length ? (
            <p className="text-xs text-[var(--st-muted)]">
              No zero-result search queries recorded yet.
            </p>
          ) : (
            <ul className="m-0 list-none space-y-2 p-0 text-xs">
              {data.failed_searches.map((q) => (
                <li
                  key={q.query_text}
                  className="flex items-center justify-between rounded-lg bg-amber-500/10 px-3 py-2"
                >
                  <span className="font-medium">"{q.query_text}"</span>
                  <span className="font-mono font-bold">{q.count}</span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </div>
  );
}
