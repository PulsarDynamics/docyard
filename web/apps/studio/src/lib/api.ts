export interface User {
  id: string;
  email: string;
  full_name: string;
  organization_id: string;
  organization_name?: string;
  organization_slug?: string;
  role: string;
}

export interface Project {
  id: string;
  organization_id: string;
  name: string;
  slug: string;
  docs_root_path: string;
  default_branch: string;
  visibility: 'public' | 'password' | 'authenticated';
  branding_config: {
    primaryColor?: string;
    accentColor?: string;
    logo?: string;
  };
  active_deployment_id?: string | null;
  active_version_slug?: string;
  created_at: string;
  updated_at: string;
}

export interface ProjectVersion {
  id: string;
  project_id: string;
  name: string;
  slug: string;
  git_ref: string;
  is_default: boolean;
  active_deployment_id?: string | null;
  created_at: string;
}

export interface Deployment {
  id: string;
  project_id: string;
  version_id?: string | null;
  trigger_type: string;
  git_branch: string;
  git_commit_sha: string;
  commit_message: string;
  status: 'queued' | 'building' | 'succeeded' | 'failed' | 'cancelled';
  artifact_prefix: string;
  preview_url?: string | null;
  build_logs?: string;
  page_count: number;
  endpoint_count: number;
  duration_ms?: number | null;
  error_summary?: string | null;
  created_at: string;
  completed_at?: string | null;
}

export interface CustomDomain {
  id: string;
  project_id: string;
  hostname: string;
  tls_status: 'pending' | 'provisioning' | 'active' | 'failed';
  verification_token: string;
  verified: boolean;
  created_at: string;
}

export interface AnalyticsOverview {
  range: string;
  page_views: number;
  code_copies: number;
  helpful_votes: number;
  unhelpful_votes: number;
  popular_pages: { page_path: string; views: number }[];
  top_searches: { query_text: string; count: number }[];
  failed_searches: { query_text: string; count: number }[];
}

export interface APIKeyItem {
  id: string;
  name: string;
  key_prefix: string;
  scopes: string[];
  last_used_at?: string | null;
  created_at: string;
  token?: string;
}

export interface PreviewResponse {
  title: string;
  description: string;
  html: string;
  headings: { level: number; id: string; text: string }[];
  warnings: string[];
}

let csrfToken = '';

export function setCsrfToken(tok: string) {
  csrfToken = tok;
}

async function req<T>(path: string, init: RequestInit = {}): Promise<T> {
  const method = (init.method ?? 'GET').toUpperCase();
  const headers: Record<string, string> = {
    ...(init.headers as Record<string, string> | undefined),
  };
  if (init.body && !(init.body instanceof FormData) && !headers['Content-Type']) {
    headers['Content-Type'] = 'application/json';
  }
  if (method !== 'GET' && method !== 'HEAD' && method !== 'OPTIONS' && csrfToken) {
    headers['X-CSRF-Token'] = csrfToken;
  }

  const res = await fetch(path, {
    ...init,
    credentials: 'include',
    headers,
  });

  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error((data as { error?: string }).error || `Request failed (${res.status})`);
  }
  if ((data as { csrf_token?: string }).csrf_token) {
    csrfToken = (data as { csrf_token: string }).csrf_token;
  }
  return data as T;
}

export const api = {
  me: () => req<{ user: User; csrf_token: string }>('/v1/auth/me'),
  login: (email: string, password: string) =>
    req<{ user: User; csrf_token: string }>('/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ email, password }),
    }),
  register: (email: string, password: string, full_name: string, org_name: string) =>
    req<{ user: User; csrf_token: string }>('/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify({ email, password, full_name, org_name }),
    }),
  logout: () => req<{ ok: boolean }>('/v1/auth/logout', { method: 'POST' }),

  listProjects: () => req<{ items: Project[] }>('/v1/projects'),
  createProject: (body: {
    name: string;
    slug: string;
    default_branch?: string;
    visibility?: string;
  }) =>
    req<{ project: Project; deployment: Deployment }>('/v1/projects', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  getProject: (id: string) => req<{ project: Project }>(`/v1/projects/${id}`),
  updateProject: (
    id: string,
    body: {
      name?: string;
      default_branch?: string;
      visibility?: string;
      password?: string;
      branding_config?: Record<string, string>;
    },
  ) =>
    req<{ project: Project }>(`/v1/projects/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(body),
    }),
  deleteProject: (id: string) =>
    req<{ ok: boolean }>(`/v1/projects/${id}`, { method: 'DELETE' }),

  listVersions: (projectId: string) =>
    req<{ items: ProjectVersion[] }>(`/v1/projects/${projectId}/versions`),
  rollbackVersion: (projectId: string, versionId: string, deploymentId: string) =>
    req<{ version: ProjectVersion }>(
      `/v1/projects/${projectId}/versions/${versionId}/rollback`,
      {
        method: 'POST',
        body: JSON.stringify({ deployment_id: deploymentId }),
      },
    ),

  getTree: (projectId: string, ref?: string) =>
    req<{ ref: string; files: string[] }>(
      `/v1/projects/${projectId}/tree${ref ? `?ref=${encodeURIComponent(ref)}` : ''}`,
    ),
  readFile: (projectId: string, path: string, ref?: string) =>
    req<{ path: string; ref: string; content: string }>(
      `/v1/projects/${projectId}/files?path=${encodeURIComponent(path)}${ref ? `&ref=${encodeURIComponent(ref)}` : ''}`,
    ),
  previewMDX: (projectId: string, markdown: string, path: string) =>
    req<PreviewResponse>(`/v1/projects/${projectId}/preview`, {
      method: 'POST',
      body: JSON.stringify({ markdown, path }),
    }),
  commitFiles: (
    projectId: string,
    body: {
      branch?: string;
      commit_message: string;
      deploy?: boolean;
      files: { path: string; content: string }[];
    },
  ) =>
    req<{ commit_sha: string; branch: string; deployment?: Deployment }>(
      `/v1/projects/${projectId}/editor/commit`,
      {
        method: 'POST',
        body: JSON.stringify(body),
      },
    ),

  listDeployments: (projectId: string) =>
    req<{ items: Deployment[] }>(`/v1/projects/${projectId}/deployments`),
  createDeployment: (projectId: string) =>
    req<{ deployment: Deployment }>(`/v1/projects/${projectId}/deployments`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  getDeploymentLogs: (deploymentId: string) =>
    req<{ deployment_id: string; status: string; build_logs: string; error_summary?: string }>(
      `/v1/deployments/${deploymentId}/logs`,
    ),

  listDomains: (projectId: string) =>
    req<{ items: CustomDomain[] }>(`/v1/projects/${projectId}/domains`),
  addDomain: (projectId: string, hostname: string) =>
    req<{ domain: CustomDomain }>(`/v1/projects/${projectId}/domains`, {
      method: 'POST',
      body: JSON.stringify({ hostname }),
    }),
  verifyDomain: (projectId: string, domainId: string, simulate_dns = true) =>
    req<{ domain: CustomDomain }>(
      `/v1/projects/${projectId}/domains/${domainId}/verify`,
      {
        method: 'POST',
        body: JSON.stringify({ simulate_dns }),
      },
    ),
  deleteDomain: (projectId: string, domainId: string) =>
    req<{ ok: boolean }>(`/v1/projects/${projectId}/domains/${domainId}`, {
      method: 'DELETE',
    }),

  analyticsOverview: (projectId: string, range = '30d') =>
    req<AnalyticsOverview>(`/v1/projects/${projectId}/analytics/overview?range=${range}`),

  listAPIKeys: () => req<{ items: APIKeyItem[] }>('/v1/api-keys'),
  createAPIKey: (name: string) =>
    req<APIKeyItem>('/v1/api-keys', {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),
  deleteAPIKey: (id: string) => req<{ ok: boolean }>(`/v1/api-keys/${id}`, { method: 'DELETE' }),
};
