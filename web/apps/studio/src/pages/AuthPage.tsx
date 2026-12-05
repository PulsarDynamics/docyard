import { useState, type FormEvent } from 'react';
import { BookOpen, Sparkles } from 'lucide-react';
import { api, type User } from '../lib/api';
import { ThemeToggle } from '../components/ThemeToggle';

interface AuthPageProps {
  onSuccess: (user: User) => void;
}

export function AuthPage({ onSuccess }: AuthPageProps) {
  const [mode, setMode] = useState<'login' | 'register'>('login');
  const [email, setEmail] = useState('admin@leyra.pulsarsoftwares.com');
  const [password, setPassword] = useState('docyard-demo');
  const [fullName, setFullName] = useState('');
  const [orgName, setOrgName] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    setLoading(true);
    try {
      const res =
        mode === 'login'
          ? await api.login(email, password)
          : await api.register(email, password, fullName, orgName);
      onSuccess(res.user);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Authentication failed');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="flex min-h-screen flex-col bg-[var(--st-bg)] text-[var(--st-text)]">
      <div className="flex items-center justify-between px-6 py-4">
        <div className="flex items-center gap-2.5">
          <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg bg-[var(--st-primary)] text-white">
            <BookOpen className="h-4 w-4" />
          </span>
          <span className="font-bold tracking-tight">Docyard</span>
        </div>
        <ThemeToggle />
      </div>

      <div className="mx-auto my-auto grid w-full max-w-4xl grid-cols-1 gap-8 px-6 py-8 md:grid-cols-2 md:items-center">
        <div>
          <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--st-border)] bg-[var(--st-surface)] px-3 py-1 text-xs font-semibold text-[var(--st-primary)]">
            <Sparkles className="h-3.5 w-3.5" />
            Git-Native Documentation Platform
          </span>
          <h1
            className="mt-4 text-4xl font-semibold tracking-tight"
            style={{ fontFamily: 'var(--st-font-display)' }}
          >
            Docs that ship at the speed of your API.
          </h1>
          <p className="mt-3 text-sm leading-relaxed text-[var(--st-muted)]">
            Author Markdown &amp; MDX with live sandboxed Rust previews, publish immutable static
            bundles, render OpenAPI 3.1 references, and serve custom domains with zero vendor
            lock-in.
          </p>
          <div className="mt-6 rounded-xl border border-[var(--st-border)] bg-[var(--st-surface)] p-4 text-xs">
            <div className="font-semibold text-[var(--st-text)]">Seeded Demo Workspace</div>
            <div className="mt-1 text-[var(--st-muted)]">
              Email: <code className="text-[var(--st-text)]">admin@leyra.pulsarsoftwares.com</code>
            </div>
            <div className="text-[var(--st-muted)]">
              Password: <code className="text-[var(--st-text)]">docyard-demo</code>
            </div>
            <a
              href="/docs/leyra-docs/"
              target="_blank"
              rel="noreferrer"
              className="mt-2 inline-block font-semibold text-[var(--st-primary)] hover:underline"
            >
              Preview Live Seeded Docs →
            </a>
          </div>
        </div>

        <div className="rounded-2xl border border-[var(--st-border)] bg-[var(--st-surface)] p-6 shadow-sm">
          <div className="mb-5 flex rounded-lg border border-[var(--st-border)] bg-[var(--st-surface-2)] p-1">
            <button
              type="button"
              onClick={() => {
                setMode('login');
                setError('');
              }}
              className={`flex-1 cursor-pointer rounded-md py-1.5 text-sm font-semibold transition ${
                mode === 'login'
                  ? 'bg-[var(--st-surface)] text-[var(--st-text)] shadow-xs'
                  : 'text-[var(--st-muted)]'
              }`}
            >
              Sign In
            </button>
            <button
              type="button"
              onClick={() => {
                setMode('register');
                setEmail('');
                setPassword('');
                setError('');
              }}
              className={`flex-1 cursor-pointer rounded-md py-1.5 text-sm font-semibold transition ${
                mode === 'register'
                  ? 'bg-[var(--st-surface)] text-[var(--st-text)] shadow-xs'
                  : 'text-[var(--st-muted)]'
              }`}
            >
              Create Account
            </button>
          </div>

          <form onSubmit={handleSubmit} className="space-y-4">
            {mode === 'register' && (
              <>
                <div>
                  <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
                    Full Name
                  </label>
                  <input
                    type="text"
                    required
                    value={fullName}
                    onChange={(e) => setFullName(e.target.value)}
                    placeholder="Ada Lovelace"
                    className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm outline-none focus:border-[var(--st-primary)]"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
                    Organization Name
                  </label>
                  <input
                    type="text"
                    required
                    value={orgName}
                    onChange={(e) => setOrgName(e.target.value)}
                    placeholder="Acme Corp"
                    className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm outline-none focus:border-[var(--st-primary)]"
                  />
                </div>
              </>
            )}

            <div>
              <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
                Email
              </label>
              <input
                type="email"
                required
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="you@company.com"
                className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm outline-none focus:border-[var(--st-primary)]"
              />
            </div>

            <div>
              <label className="mb-1 block text-xs font-semibold text-[var(--st-muted)]">
                Password
              </label>
              <input
                type="password"
                required
                minLength={8}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="Minimum 8 characters"
                className="w-full rounded-lg border border-[var(--st-border)] bg-[var(--st-bg)] px-3 py-2 text-sm outline-none focus:border-[var(--st-primary)]"
              />
            </div>

            {error && (
              <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-500">
                {error}
              </div>
            )}

            <button
              type="submit"
              disabled={loading}
              className="w-full cursor-pointer rounded-lg bg-[var(--st-primary)] py-2.5 text-sm font-semibold text-white hover:bg-[var(--st-primary-hover)] disabled:opacity-60"
            >
              {loading
                ? 'Working…'
                : mode === 'login'
                  ? 'Sign In to Studio'
                  : 'Create Organization'}
            </button>
          </form>
        </div>
      </div>
    </div>
  );
}
