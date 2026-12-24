import type { Job, LibrarySnapshot } from './types';

// Khi build production, API_BASE rỗng: frontend và API cùng origin.
// Khi dev, NEXT_PUBLIC_API_BASE trỏ sang Go (vd http://localhost:8080).
export const API_BASE = (process.env.NEXT_PUBLIC_API_BASE ?? '').replace(/\/+$/, '');

export function apiUrl(path: string): string {
  return API_BASE + path;
}

export function wsUrl(path: string): string {
  const base = API_BASE || (typeof window !== 'undefined' ? window.location.origin : 'http://localhost');
  const url = new URL(base + path);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';
  return url.toString();
}

export class ApiError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response;
  try {
    res = await fetch(apiUrl(path), { credentials: 'include', cache: 'no-store', ...init });
  } catch {
    throw new ApiError(0, 'Không kết nối được server');
  }
  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    // body rỗng hoặc không phải JSON
  }
  if (!res.ok) {
    const msg =
      data && typeof data === 'object' && 'error' in data && typeof (data as { error: unknown }).error === 'string'
        ? (data as { error: string }).error
        : `Lỗi ${res.status}`;
    throw new ApiError(res.status, msg);
  }
  return data as T;
}

function jsonBody(value: unknown): RequestInit {
  return {
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(value),
  };
}

export const api = {
  me: () => request<{ loggedIn: boolean }>('/api/v1/auth/me'),
  login: (username: string, password: string) =>
    request<{ ok: boolean }>('/api/v1/auth/login', { method: 'POST', ...jsonBody({ username, password }) }),
  logout: () => request<{ ok: boolean }>('/api/v1/auth/logout', { method: 'POST' }),

  library: () => request<LibrarySnapshot>('/api/v1/library'),

  uploadTrack: (file: File) => {
    const form = new FormData();
    form.append('file', file);
    return request<{ name: string }>('/api/v1/tracks', { method: 'POST', body: form });
  },
  renameTrack: (name: string, newName: string) =>
    request<{ name: string }>(`/api/v1/tracks/${encodeURIComponent(name)}`, {
      method: 'PUT',
      ...jsonBody({ name: newName }),
    }),
  deleteTrack: (name: string) =>
    request<{ ok: boolean }>(`/api/v1/tracks/${encodeURIComponent(name)}`, { method: 'DELETE' }),

  addDownload: (url: string) =>
    request<Job>('/api/v1/downloads', { method: 'POST', ...jsonBody({ url }) }),
  jobs: () => request<Job[]>('/api/v1/downloads'),

  radioStart: () => request<{ running: boolean }>('/api/v1/radio/start', { method: 'POST' }),
  radioStop: () => request<{ running: boolean }>('/api/v1/radio/stop', { method: 'POST' }),
  radioNext: () => request<{ ok: boolean }>('/api/v1/radio/next', { method: 'POST' }),
  radioPrev: () => request<{ ok: boolean }>('/api/v1/radio/prev', { method: 'POST' }),
  radioPlay: (name: string) =>
    request<{ ok: boolean }>('/api/v1/radio/play', { method: 'POST', ...jsonBody({ name }) }),
};
