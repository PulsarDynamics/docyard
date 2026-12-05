import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Palette, Save } from 'lucide-react';
import { api, type Project } from '../lib/api';

interface NavigationEditorProps {
  project: Project;
  onSaved: () => void;
}

export function NavigationEditor({ project, onSaved }: NavigationEditorProps) {
  const qc = useQueryClient();
  const [configJson, setConfigJson] = useState('');
  const [primaryColor, setPrimaryColor] = useState(
    project.branding_config?.primaryColor || '#0F766E',
  );
  const [accentColor, setAccentColor] = useState(
    project.branding_config?.accentColor || '#D97706',
  );
  const [logo, setLogo] = useState(project.branding_config?.logo || '');
  const [msg, setMsg] = useState('');

  const cfgQuery = useQuery({
    queryKey: ['file', project.id, 'docyard.json'],
    queryFn: () => api.readFile(project.id, 'docyard.json', project.default_branch),
  });

  useEffect(() => {
    if (cfgQuery.data) {
      setConfigJson(cfgQuery.data.content);
    }
  }, [cfgQuery.data]);

  const saveMut = useMutation({
    mutationFn: async () => {
      JSON.parse(configJson);
      await api.updateProject(project.id, {
        branding_config: {
          primaryColor,
          accentColor,
          logo,
        },
      });
      await api.commitFiles(project.id, {
        branch: project.default_branch,
        commit_message: 'docs: update docyard.json navigation and branding',
        deploy: true,
        files: [{ path: 'docyard.json', content: configJson }],
      });
    },
    onSuccess: () => {
      setMsg('Saved navigation config & branding, and queued deployment.');
      qc.invalidateQueries({ queryKey: ['project', project.id] });
      qc.invalidateQueries({ queryKey: ['file', project.id, 'docyard.json'] });
      onSaved();
    },
    onError: (err) => {
      setMsg(err instanceof Error ? err.message : 'Failed to save configuration');
    },
  });

  return (
    <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
      <div className="space-y-4 rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-5 lg:col-span-5">
        <div className="flex items-center gap-2 text-sm font-bold">
          <Palette className="h-4 w-4 text-[var(--st-primary)]" />
          Branding &amp; Theme Tokens
        </div>

        <div>
          <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
            Display Logo Text
          </label>
          <input
            type="text"
            value={logo}
            onChange={(e) => setLogo(e.target.value)}
            placeholder={project.name}
            className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm outline-none focus:border-[var(--st-primary)]"
          />
        </div>

        <div className="grid grid-cols-2 gap-3">
          <div>
            <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
              Primary Color
            </label>
            <div className="flex items-center gap-2">
              <input
                type="color"
                value={primaryColor}
                onChange={(e) => setPrimaryColor(e.target.value)}
                className="h-9 w-11 cursor-pointer rounded border border-[var(--st-border)] bg-transparent p-0.5"
              />
              <input
                type="text"
                value={primaryColor}
                onChange={(e) => setPrimaryColor(e.target.value)}
                className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-2.5 py-1.5 font-mono text-xs"
              />
            </div>
          </div>

          <div>
            <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
              Accent Color
            </label>
            <div className="flex items-center gap-2">
              <input
                type="color"
                value={accentColor}
                onChange={(e) => setAccentColor(e.target.value)}
                className="h-9 w-11 cursor-pointer rounded border border-[var(--st-border)] bg-transparent p-0.5"
              />
              <input
                type="text"
                value={accentColor}
                onChange={(e) => setAccentColor(e.target.value)}
                className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-2.5 py-1.5 font-mono text-xs"
              />
            </div>
          </div>
        </div>

        {msg && (
          <div className="rounded-lg border border-[var(--st-border)] bg-[var(--st-surface-2)] px-3 py-2 text-xs">
            {msg}
          </div>
        )}

        <button
          type="button"
          onClick={() => saveMut.mutate()}
          disabled={saveMut.isPending}
          className="inline-flex cursor-pointer items-center gap-2 rounded-lg bg-[var(--st-primary)] px-4 py-2 text-xs font-semibold text-white hover:bg-[var(--st-primary-hover)] disabled:opacity-60"
        >
          <Save className="h-3.5 w-3.5" />
          {saveMut.isPending ? 'Saving & Deploying…' : 'Save & Rebuild Site'}
        </button>
      </div>

      <div className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-5 lg:col-span-7">
        <div className="mb-2 text-sm font-bold">docyard.json</div>
        <p className="mb-3 text-xs text-[var(--st-muted)]">
          Configure navigation groups, topbar links, OpenAPI spec paths, and redirects.
        </p>
        <textarea
          value={configJson}
          onChange={(e) => setConfigJson(e.target.value)}
          spellCheck={false}
          className="min-h-[380px] w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] p-3.5 font-mono text-xs leading-relaxed outline-none focus:border-[var(--st-primary)]"
        />
      </div>
    </div>
  );
}
