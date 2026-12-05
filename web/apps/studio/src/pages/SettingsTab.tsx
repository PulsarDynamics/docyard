import { useState, type FormEvent } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { KeyRound, Plus, Trash2 } from 'lucide-react';
import { api, type Project } from '../lib/api';

export function SettingsTab({ project }: { project: Project }) {
  const qc = useQueryClient();
  const nav = useNavigate();

  const [name, setName] = useState(project.name);
  const [visibility, setVisibility] = useState(project.visibility);
  const [portalPassword, setPortalPassword] = useState('');
  const [savedMsg, setSavedMsg] = useState('');

  const [keyName, setKeyName] = useState('');
  const [createdToken, setCreatedToken] = useState('');

  const keysQuery = useQuery({
    queryKey: ['api-keys'],
    queryFn: api.listAPIKeys,
  });

  const updateMut = useMutation({
    mutationFn: () =>
      api.updateProject(project.id, {
        name,
        visibility,
        ...(visibility === 'password' && portalPassword ? { password: portalPassword } : {}),
      }),
    onSuccess: () => {
      setSavedMsg('Project settings updated.');
      setPortalPassword('');
      qc.invalidateQueries({ queryKey: ['project', project.id] });
    },
  });

  const deleteMut = useMutation({
    mutationFn: () => api.deleteProject(project.id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['projects'] });
      nav('/');
    },
  });

  const createKeyMut = useMutation({
    mutationFn: () => api.createAPIKey(keyName),
    onSuccess: (res) => {
      setKeyName('');
      setCreatedToken(res.token || '');
      qc.invalidateQueries({ queryKey: ['api-keys'] });
    },
  });

  const revokeKeyMut = useMutation({
    mutationFn: (id: string) => api.deleteAPIKey(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['api-keys'] }),
  });

  const handleSave = (e: FormEvent) => {
    e.preventDefault();
    setSavedMsg('');
    updateMut.mutate();
  };

  return (
    <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
      <div className="space-y-4 rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-5">
        <h2 className="m-0 text-base font-bold">Project Access &amp; Settings</h2>
        <form onSubmit={handleSave} className="space-y-4">
          <div>
            <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
              Project Name
            </label>
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
              Portal Visibility
            </label>
            <select
              value={visibility}
              onChange={(e) => setVisibility(e.target.value as Project['visibility'])}
              className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm"
            >
              <option value="public">Public</option>
              <option value="authenticated">Authenticated (Workspace Members)</option>
              <option value="password">Password Protected</option>
            </select>
          </div>
          {visibility === 'password' && (
            <div>
              <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
                Set Portal Password
              </label>
              <input
                type="password"
                value={portalPassword}
                onChange={(e) => setPortalPassword(e.target.value)}
                placeholder="Enter new portal password"
                className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm"
              />
            </div>
          )}
          {savedMsg && <div className="text-xs font-medium text-emerald-500">{savedMsg}</div>}
          <button
            type="submit"
            disabled={updateMut.isPending}
            className="cursor-pointer rounded-lg bg-[var(--st-primary)] px-4 py-2 text-xs font-semibold text-white"
          >
            Save Settings
          </button>
        </form>

        <div className="border-t border-[var(--st-border)] pt-4">
          <button
            type="button"
            onClick={() => {
              if (window.confirm(`Delete ${project.name}? This cannot be undone.`)) {
                deleteMut.mutate();
              }
            }}
            className="cursor-pointer rounded-lg border border-red-500/40 bg-red-500/10 px-3.5 py-2 text-xs font-semibold text-red-500"
          >
            Delete Project
          </button>
        </div>
      </div>

      <div className="space-y-4 rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-5">
        <div className="flex items-center gap-2 text-base font-bold">
          <KeyRound className="h-4 w-4 text-[var(--st-primary)]" />
          Organization API Keys
        </div>
        <p className="text-xs text-[var(--st-muted)]">
          Use scoped <code>dy_live_...</code> bearer tokens in CI/CD pipelines to trigger builds
          via <code>POST /v1/projects/{'{id}'}/deployments</code>.
        </p>

        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (keyName.trim()) createKeyMut.mutate();
          }}
          className="flex gap-2"
        >
          <input
            type="text"
            value={keyName}
            onChange={(e) => setKeyName(e.target.value)}
            placeholder="CI/CD Deploy Key"
            className="flex-1 rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-xs"
          />
          <button
            type="submit"
            disabled={createKeyMut.isPending}
            className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-[var(--st-primary)] px-3 py-2 text-xs font-semibold text-white"
          >
            <Plus className="h-3.5 w-3.5" />
            Create Key
          </button>
        </form>

        {createdToken && (
          <div className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 p-3 text-xs">
            <div className="font-semibold text-emerald-600 dark:text-emerald-400">
              Copy your new API key now (shown once):
            </div>
            <code className="mt-1 block break-all font-mono">{createdToken}</code>
          </div>
        )}

        <ul className="m-0 list-none space-y-2 p-0 text-xs">
          {(keysQuery.data?.items ?? []).map((k) => (
            <li
              key={k.id}
              className="flex items-center justify-between rounded-lg border border-[var(--st-border)] bg-[var(--st-surface-2)] px-3 py-2"
            >
              <div>
                <div className="font-semibold">{k.name}</div>
                <div className="font-mono text-[11px] text-[var(--st-muted)]">{k.key_prefix}…</div>
              </div>
              <button
                type="button"
                onClick={() => revokeKeyMut.mutate(k.id)}
                className="cursor-pointer rounded p-1 text-[var(--st-muted)] hover:text-red-500"
                aria-label="Revoke API key"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}
