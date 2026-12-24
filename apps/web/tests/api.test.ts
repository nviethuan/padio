import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, API_BASE, api, apiUrl, wsUrl } from '@/lib/api';

function mockFetch(status: number, body: unknown, jsonError = false) {
  const json = jsonError ? vi.fn().mockRejectedValue(new SyntaxError('bad json')) : vi.fn().mockResolvedValue(body);
  const res = { ok: status >= 200 && status < 300, status, json } as unknown as Response;
  const fn = vi.fn().mockResolvedValue(res);
  vi.stubGlobal('fetch', fn);
  return fn;
}

function lastFetchCall(fn: ReturnType<typeof vi.fn>) {
  const call = fn.mock.calls[fn.mock.calls.length - 1] as [string, RequestInit];
  return { url: call[0], init: call[1] };
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  vi.resetModules();
});

describe('API_BASE và URL', () => {
  it('mặc định rỗng và apiUrl giữ nguyên path', () => {
    expect(API_BASE).toBe('');
    expect(apiUrl('/api/v1/tracks')).toBe('/api/v1/tracks');
  });

  it('wsUrl dùng window.location.origin khi API_BASE rỗng', () => {
    expect(wsUrl('/api/v1/ws/status')).toBe('ws://' + window.location.host + '/api/v1/ws/status');
  });

  it('đọc NEXT_PUBLIC_API_BASE, bỏ dấu / cuối, đổi http sang ws', async () => {
    vi.stubEnv('NEXT_PUBLIC_API_BASE', 'http://localhost:8080/');
    vi.resetModules();
    const mod = await import('@/lib/api');
    expect(mod.API_BASE).toBe('http://localhost:8080');
    expect(mod.apiUrl('/api/v1/tracks')).toBe('http://localhost:8080/api/v1/tracks');
    expect(mod.wsUrl('/api/v1/ws/status')).toBe('ws://localhost:8080/api/v1/ws/status');
  });

  it('đổi https sang wss', async () => {
    vi.stubEnv('NEXT_PUBLIC_API_BASE', 'https://radio.example.com');
    vi.resetModules();
    const mod = await import('@/lib/api');
    expect(mod.wsUrl('/api/v1/ws/status')).toBe('wss://radio.example.com/api/v1/ws/status');
  });
});

describe('api client', () => {
  it('me, library, jobs, logout, radioStart/Stop/Next/Prev gọi đúng URL và method', async () => {
    const fetchMock = mockFetch(200, { ok: true });

    await expect(api.me()).resolves.toEqual({ ok: true });
    let call = lastFetchCall(fetchMock);
    expect(call.url).toBe('/api/v1/auth/me');
    expect(call.init.credentials).toBe('include');
    expect(call.init.cache).toBe('no-store');

    await api.library();
    expect(lastFetchCall(fetchMock).url).toBe('/api/v1/library');

    await api.jobs();
    expect(lastFetchCall(fetchMock).url).toBe('/api/v1/downloads');

    const postRoutes: Array<[() => Promise<unknown>, string]> = [
      [() => api.logout(), '/api/v1/auth/logout'],
      [() => api.radioStart(), '/api/v1/radio/start'],
      [() => api.radioStop(), '/api/v1/radio/stop'],
      [() => api.radioNext(), '/api/v1/radio/next'],
      [() => api.radioPrev(), '/api/v1/radio/prev'],
    ];
    for (const [fn, url] of postRoutes) {
      await fn();
      call = lastFetchCall(fetchMock);
      expect(call.url).toBe(url);
      expect(call.init.method).toBe('POST');
      expect(call.init.credentials).toBe('include');
    }
  });

  it('login gửi JSON username/password', async () => {
    const fetchMock = mockFetch(200, { ok: true });
    await api.login('admin', 'secret');
    const { url, init } = lastFetchCall(fetchMock);
    expect(url).toBe('/api/v1/auth/login');
    expect(init.method).toBe('POST');
    expect(init.headers).toEqual({ 'Content-Type': 'application/json' });
    expect(init.body).toBe(JSON.stringify({ username: 'admin', password: 'secret' }));
  });

  it('uploadTrack gửi FormData với field file', async () => {
    const fetchMock = mockFetch(201, { name: 'a.mp3' });
    const file = new File(['x'], 'a.mp3', { type: 'audio/mpeg' });
    await api.uploadTrack(file);
    const { url, init } = lastFetchCall(fetchMock);
    expect(url).toBe('/api/v1/tracks');
    expect(init.method).toBe('POST');
    expect(init.body).toBeInstanceOf(FormData);
    const body = init.body as FormData;
    expect(body.get('file')).toBeInstanceOf(File);
    expect((body.get('file') as File).name).toBe('a.mp3');
    expect(init.headers).toBeUndefined();
  });

  it('renameTrack và deleteTrack mã hoá tên bài trong URL', async () => {
    const fetchMock = mockFetch(200, { ok: true });
    await api.renameTrack('Beat It?.mp3', 'New Name');
    let { url, init } = lastFetchCall(fetchMock);
    expect(url).toBe('/api/v1/tracks/Beat%20It%3F.mp3');
    expect(init.method).toBe('PUT');
    expect(init.body).toBe(JSON.stringify({ name: 'New Name' }));

    await api.deleteTrack('Beat It?.mp3');
    ({ url, init } = lastFetchCall(fetchMock));
    expect(url).toBe('/api/v1/tracks/Beat%20It%3F.mp3');
    expect(init.method).toBe('DELETE');
  });

  it('addDownload và radioPlay gửi JSON', async () => {
    const fetchMock = mockFetch(202, { id: 1 });
    await api.addDownload('https://youtu.be/abc');
    let { url, init } = lastFetchCall(fetchMock);
    expect(url).toBe('/api/v1/downloads');
    expect(init.method).toBe('POST');
    expect(init.body).toBe(JSON.stringify({ url: 'https://youtu.be/abc' }));

    await api.radioPlay('a.mp3');
    ({ url, init } = lastFetchCall(fetchMock));
    expect(url).toBe('/api/v1/radio/play');
    expect(init.method).toBe('POST');
    expect(init.body).toBe(JSON.stringify({ name: 'a.mp3' }));
  });

  it('lỗi HTTP ném ApiError với message từ server', async () => {
    mockFetch(401, { error: 'cần đăng nhập' });
    const err = await api.radioStop().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(401);
    expect((err as ApiError).message).toBe('cần đăng nhập');
    expect((err as ApiError).name).toBe('ApiError');
  });

  it('lỗi HTTP không có JSON hoặc error không phải chuỗi dùng message mặc định', async () => {
    mockFetch(500, null, true);
    await expect(api.me()).rejects.toMatchObject({ status: 500, message: 'Lỗi 500' });

    mockFetch(400, { error: 123 });
    await expect(api.me()).rejects.toMatchObject({ status: 400, message: 'Lỗi 400' });
  });

  it('response ok nhưng không có JSON trả null', async () => {
    mockFetch(204, null, true);
    await expect(api.radioStop()).resolves.toBeNull();
  });

  it('lỗi mạng ném ApiError status 0', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('network')));
    const err = await api.me().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(0);
    expect((err as ApiError).message).toBe('Không kết nối được server');
  });
});
