import { useEffect, useState } from 'react';
import { BrowserRouter, Navigate, Route, Routes } from 'react-router-dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { api, setCsrfToken, type User } from './lib/api';
import { Layout } from './components/Layout';
import { AuthPage } from './pages/AuthPage';
import { ProjectsPage } from './pages/ProjectsPage';
import { ProjectDetailPage } from './pages/ProjectDetailPage';

const queryClient = new QueryClient();

function StudioApp() {
  const [user, setUser] = useState<User | null>(null);
  const [checking, setChecking] = useState(true);

  useEffect(() => {
    api
      .me()
      .then((res) => {
        setCsrfToken(res.csrf_token);
        setUser(res.user);
      })
      .catch(() => {
        setUser(null);
      })
      .finally(() => setChecking(false));
  }, []);

  const handleLogout = async () => {
    await api.logout().catch(() => {});
    setCsrfToken('');
    setUser(null);
    queryClient.clear();
  };

  if (checking) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-[var(--st-bg)] text-sm text-[var(--st-muted)]">
        Loading Docyard Studio…
      </div>
    );
  }

  if (!user) {
    return <AuthPage onSuccess={(u) => setUser(u)} />;
  }

  return (
    <Layout user={user} onLogout={handleLogout}>
      <Routes>
        <Route path="/" element={<ProjectsPage />} />
        <Route path="/projects/:projectId" element={<ProjectDetailPage />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Layout>
  );
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <StudioApp />
      </BrowserRouter>
    </QueryClientProvider>
  );
}

export default App;
