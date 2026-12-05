import type { ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { BookOpen, LogOut } from 'lucide-react';
import type { User } from '../lib/api';
import { ThemeToggle } from './ThemeToggle';

interface LayoutProps {
  user: User;
  onLogout: () => void;
  children: ReactNode;
}

export function Layout({ user, onLogout, children }: LayoutProps) {
  return (
    <div className="min-h-screen bg-[var(--st-bg)] text-[var(--st-text)]">
      <header className="sticky top-0 z-20 border-b border-[var(--st-border)] bg-[var(--st-surface)]/90 backdrop-blur">
        <div className="mx-auto flex h-15 max-w-7xl items-center justify-between px-4 sm:px-6">
          <div className="flex items-center gap-4">
            <Link to="/" className="flex items-center gap-2.5 text-[var(--st-text)] no-underline">
              <span className="inline-flex h-8 w-8 items-center justify-center rounded-lg bg-[var(--st-primary)] text-white shadow-sm">
                <BookOpen className="h-4 w-4" />
              </span>
              <span className="text-base font-bold tracking-tight">Docyard</span>
            </Link>
            <span className="hidden rounded-full border border-[var(--st-border)] bg-[var(--st-surface-2)] px-2.5 py-0.5 text-xs font-medium text-[var(--st-muted)] sm:inline-block">
              {user.organization_name || 'Workspace'}
            </span>
          </div>

          <div className="flex items-center gap-2.5">
            <span className="hidden text-xs text-[var(--st-muted)] md:inline">
              {user.email}
            </span>
            <ThemeToggle />
            <button
              type="button"
              onClick={onLogout}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--st-border)] bg-[var(--st-surface)] px-3 py-1.5 text-xs font-medium text-[var(--st-muted)] hover:border-[var(--st-primary)] hover:text-[var(--st-text)]"
            >
              <LogOut className="h-3.5 w-3.5" />
              Sign out
            </button>
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-7xl px-4 py-6 sm:px-6">{children}</main>
    </div>
  );
}
