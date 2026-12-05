import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { FileCode2, FilePlus2, GitCommitHorizontal, AlertTriangle } from 'lucide-react';
import { api, type PreviewResponse } from '../lib/api';
import { ModalDialog } from '../components/ModalDialog';

interface EditorWorkspaceProps {
  projectId: string;
  defaultBranch: string;
  onCommitted: () => void;
}

const SNIPPETS: { label: string; body: string }[] = [
  {
    label: 'Callout',
    body: `\n<Callout type="tip" title="Pro Tip">\nWrite clear guidance for developers here.\n</Callout>\n`,
  },
  {
    label: 'Tabs',
    body: `\n<Tabs>\n  <Tab title="TypeScript">\n    Use the typed SDK client.\n  </Tab>\n  <Tab title="Go">\n    Use the standard Go client.\n  </Tab>\n</Tabs>\n`,
  },
  {
    label: 'Accordion',
    body: `\n<Accordion title="How does this work?">\nAnswer details revealed smoothly with native disclosure semantics.\n</Accordion>\n`,
  },
  {
    label: 'Steps',
    body: `\n<Steps>\n  <Step title="Install CLI">Run \`pnpm add -g docyard-cli\`</Step>\n  <Step title="Deploy">Commit and push to trigger build.</Step>\n</Steps>\n`,
  },
  {
    label: 'CodeBlock',
    body: `\n\`\`\`typescript title="example.ts"\nexport const version = "1.0.0";\n\`\`\`\n`,
  },
];

export function EditorWorkspace({ projectId, defaultBranch, onCommitted }: EditorWorkspaceProps) {
  const qc = useQueryClient();
  const [selectedPath, setSelectedPath] = useState('index.mdx');
  const [content, setContent] = useState('');
  const [dirty, setDirty] = useState(false);
  const [commitMessage, setCommitMessage] = useState('');
  const [preview, setPreview] = useState<PreviewResponse | null>(null);
  const [statusMsg, setStatusMsg] = useState('');
  const [newPageOpen, setNewPageOpen] = useState(false);
  const [newPagePath, setNewPagePath] = useState('guides/new-guide.mdx');

  const treeQuery = useQuery({
    queryKey: ['tree', projectId],
    queryFn: () => api.getTree(projectId, defaultBranch),
  });

  const fileQuery = useQuery({
    queryKey: ['file', projectId, selectedPath],
    queryFn: () => api.readFile(projectId, selectedPath, defaultBranch),
    enabled: Boolean(selectedPath),
  });

  useEffect(() => {
    if (fileQuery.data && !dirty) {
      setContent(fileQuery.data.content);
    }
  }, [fileQuery.data, dirty]);

  // Debounced live Rust compiler preview
  useEffect(() => {
    if (!selectedPath.endsWith('.md') && !selectedPath.endsWith('.mdx')) {
      setPreview(null);
      return;
    }
    const timer = setTimeout(async () => {
      try {
        const res = await api.previewMDX(projectId, content, selectedPath);
        setPreview(res);
      } catch {
        // Ignore transient preview errors while typing
      }
    }, 240);
    return () => clearTimeout(timer);
  }, [projectId, selectedPath, content]);

  const commitMut = useMutation({
    mutationFn: () =>
      api.commitFiles(projectId, {
        branch: defaultBranch,
        commit_message: commitMessage.trim() || `docs: update ${selectedPath}`,
        deploy: true,
        files: [{ path: selectedPath, content }],
      }),
    onSuccess: (res) => {
      setDirty(false);
      setCommitMessage('');
      setStatusMsg(`Committed ${res.commit_sha.slice(0, 7)} and queued build.`);
      qc.invalidateQueries({ queryKey: ['tree', projectId] });
      qc.invalidateQueries({ queryKey: ['file', projectId, selectedPath] });
      onCommitted();
    },
    onError: (err) => {
      setStatusMsg(err instanceof Error ? err.message : 'Commit failed');
    },
  });

  const createPageMut = useMutation({
    mutationFn: (path: string) => {
      const clean = path.trim().replace(/^\/+/, '');
      const title = clean
        .replace(/\.(md|mdx)$/, '')
        .split('/')
        .pop()
        ?.replace(/[-_]/g, ' ') || 'New Page';
      const initial = `---\ntitle: ${title}\ndescription: Documentation page\n---\n\nWrite your documentation here.\n`;
      return api.commitFiles(projectId, {
        branch: defaultBranch,
        commit_message: `docs: add ${clean}`,
        deploy: false,
        files: [{ path: clean, content: initial }],
      });
    },
    onSuccess: (_res, path) => {
      const clean = path.trim().replace(/^\/+/, '');
      setNewPageOpen(false);
      setDirty(false);
      setSelectedPath(clean);
      qc.invalidateQueries({ queryKey: ['tree', projectId] });
    },
  });

  const files = treeQuery.data?.files ?? [];

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
      {/* File Tree */}
      <div className="rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-3 lg:col-span-3">
        <div className="mb-2.5 flex items-center justify-between px-1">
          <span className="text-xs font-bold tracking-wider text-[var(--st-muted)] uppercase">
            Repository Files
          </span>
          <button
            type="button"
            onClick={() => setNewPageOpen(true)}
            title="Create new MDX page"
            className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-[var(--st-border)] bg-[var(--st-surface-2)] px-2 py-1 text-[11px] font-semibold hover:border-[var(--st-primary)]"
          >
            <FilePlus2 className="h-3.5 w-3.5" />
            New
          </button>
        </div>

        <ul className="m-0 list-none space-y-1 p-0">
          {files.map((f) => {
            const active = f === selectedPath;
            return (
              <li key={f}>
                <button
                  type="button"
                  onClick={() => {
                    setDirty(false);
                    setSelectedPath(f);
                    setStatusMsg('');
                  }}
                  className={`flex w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 py-1.5 text-left font-mono text-xs ${
                    active
                      ? 'bg-[var(--st-primary)]/12 font-semibold text-[var(--st-primary)]'
                      : 'text-[var(--st-muted)] hover:bg-[var(--st-surface-2)] hover:text-[var(--st-text)]'
                  }`}
                >
                  <FileCode2 className="h-3.5 w-3.5 shrink-0" />
                  <span className="truncate">{f}</span>
                </button>
              </li>
            );
          })}
        </ul>
      </div>

      {/* Editor + Live Preview */}
      <div className="space-y-3 lg:col-span-9">
        {/* Toolbar */}
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] px-3.5 py-2.5">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="mr-2 font-mono text-xs font-semibold">{selectedPath}</span>
            {(selectedPath.endsWith('.md') || selectedPath.endsWith('.mdx')) &&
              SNIPPETS.map((s) => (
                <button
                  key={s.label}
                  type="button"
                  onClick={() => {
                    setContent((c) => c + s.body);
                    setDirty(true);
                  }}
                  className="cursor-pointer rounded-md border border-[var(--st-border)] bg-[var(--st-surface-2)] px-2 py-1 text-[11px] font-medium hover:border-[var(--st-primary)]"
                >
                  + {s.label}
                </button>
              ))}
          </div>

          <div className="flex items-center gap-2">
            <input
              type="text"
              value={commitMessage}
              onChange={(e) => setCommitMessage(e.target.value)}
              placeholder={`docs: update ${selectedPath}`}
              className="w-48 rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-2.5 py-1.5 text-xs outline-none focus:border-[var(--st-primary)]"
            />
            <button
              type="button"
              onClick={() => commitMut.mutate()}
              disabled={commitMut.isPending}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--st-primary)] px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-[var(--st-primary-hover)] disabled:opacity-60"
            >
              <GitCommitHorizontal className="h-3.5 w-3.5" />
              {commitMut.isPending ? 'Committing…' : 'Commit & Deploy'}
            </button>
          </div>
        </div>

        {statusMsg && (
          <div className="rounded-lg border border-[var(--st-primary)]/30 bg-[var(--st-primary)]/10 px-3 py-2 text-xs font-medium text-[var(--st-primary)]">
            {statusMsg}
          </div>
        )}

        <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
          <div className="flex flex-col rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)]">
            <div className="border-b border-[var(--st-border)] px-3.5 py-2 text-[11px] font-semibold text-[var(--st-muted)] uppercase">
              Source ({dirty ? 'Modified' : 'Synced with Git'})
            </div>
            <textarea
              value={content}
              onChange={(e) => {
                setContent(e.target.value);
                setDirty(true);
              }}
              spellCheck={false}
              className="min-h-[520px] w-full flex-1 resize-y bg-transparent p-4 font-mono text-xs leading-relaxed outline-none"
            />
          </div>

          <div className="flex flex-col rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)]">
            <div className="flex items-center justify-between border-b border-[var(--st-border)] px-3.5 py-2 text-[11px] font-semibold text-[var(--st-muted)] uppercase">
              <span>Live Rust AST Preview</span>
              {preview && (
                <span className="font-mono text-[10px] text-[var(--st-primary)]">
                  Sanitized via Ammonia
                </span>
              )}
            </div>
            <div className="max-h-[520px] overflow-y-auto p-5">
              {preview ? (
                <>
                  {preview.warnings.length > 0 && (
                    <div className="mb-4 rounded-lg border border-amber-500/30 bg-amber-500/10 p-2.5 text-xs text-amber-600 dark:text-amber-400">
                      <div className="flex items-center gap-1.5 font-semibold">
                        <AlertTriangle className="h-3.5 w-3.5" />
                        Sandbox Warnings
                      </div>
                      <ul className="mt-1 list-disc pl-4">
                        {preview.warnings.map((w, i) => (
                          <li key={i}>{w}</li>
                        ))}
                      </ul>
                    </div>
                  )}
                  <h1 className="mb-1 text-2xl font-bold tracking-tight">{preview.title}</h1>
                  {preview.description && (
                    <p className="mb-4 text-sm text-[var(--st-muted)]">{preview.description}</p>
                  )}
                  <div
                    className="pd-preview-prose"
                    dangerouslySetInnerHTML={{ __html: preview.html }}
                  />
                </>
              ) : (
                <p className="text-xs text-[var(--st-muted)]">
                  Select a <code>.md</code> or <code>.mdx</code> file to inspect its live Rust
                  compiler output.
                </p>
              )}
            </div>
          </div>
        </div>
      </div>

      <ModalDialog open={newPageOpen} onClose={() => setNewPageOpen(false)} title="Create New MDX Page">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            createPageMut.mutate(newPagePath);
          }}
          className="space-y-4"
        >
          <div>
            <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
              File Path (relative to docs root)
            </label>
            <input
              type="text"
              required
              autoFocus
              value={newPagePath}
              onChange={(e) => setNewPagePath(e.target.value)}
              placeholder="guides/authentication.mdx"
              className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 font-mono text-sm outline-none focus:border-[var(--st-primary)]"
            />
          </div>
          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setNewPageOpen(false)}
              className="cursor-pointer rounded-lg border border-[var(--st-border)] px-4 py-2 text-xs font-semibold"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={createPageMut.isPending}
              className="cursor-pointer rounded-lg bg-[var(--st-primary)] px-4 py-2 text-xs font-semibold text-white"
            >
              {createPageMut.isPending ? 'Creating…' : 'Create Page'}
            </button>
          </div>
        </form>
      </ModalDialog>
    </div>
  );
}
