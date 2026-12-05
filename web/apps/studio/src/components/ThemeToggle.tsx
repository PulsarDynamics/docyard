import { useEffect } from 'react';
import { Moon, Sun } from 'lucide-react';

export function ThemeToggle() {
  useEffect(() => {
    const onStorage = (e: StorageEvent) => {
      if (e.key === 'color-scheme') {
        const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]');
        if (meta) {
          meta.content = e.newValue ?? 'light dark';
        }
      }
    };
    window.addEventListener('storage', onStorage);
    return () => window.removeEventListener('storage', onStorage);
  }, []);

  const handleToggle = () => {
    const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]');
    const osDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
    const current =
      meta?.content === 'dark' || meta?.content === 'light'
        ? meta.content
        : osDark
          ? 'dark'
          : 'light';
    const target = current === 'dark' ? 'light' : 'dark';
    const sys = osDark ? 'dark' : 'light';
    try {
      if (target === sys) {
        localStorage.removeItem('color-scheme');
        if (meta) meta.content = 'light dark';
      } else {
        localStorage.setItem('color-scheme', target);
        if (meta) meta.content = target;
      }
    } catch {
      if (meta) meta.content = target;
    }
  };

  return (
    <button
      type="button"
      onClick={handleToggle}
      aria-label="Toggle color theme"
      title="Toggle color theme"
      className="inline-flex h-9 w-9 cursor-pointer items-center justify-center rounded-lg border border-[var(--st-border)] bg-[var(--st-surface)] text-[var(--st-text)] hover:border-[var(--st-primary)]"
    >
      <span className="st-theme-icon-dark items-center">
        <Moon className="h-4 w-4" />
      </span>
      <span className="st-theme-icon-light items-center">
        <Sun className="h-4 w-4" />
      </span>
    </button>
  );
}
