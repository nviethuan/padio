import { act } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import RadioApp from '@/components/RadioApp';
import type { DiskStatus, Job, Status } from '@/lib/types';
import { renderElement, setInputValue } from './helpers';

class FakeAudio extends EventTarget {
  static instances: FakeAudio[] = [];

  preload = '';
  src = '';
  currentTime = 0;
  duration = NaN;
  paused = true;
  ended = false;
  seeking = false;
  readyState = 0;
  playbackRate = 1;
  onloadedmetadata: (() => void) | null = null;
  playCalls = 0;
  pauseCalls = 0;

  constructor() {
    super();
    FakeAudio.instances.push(this);
  }

  play(): Promise<void> {
    this.playCalls++;
    this.paused = false;
    return Promise.resolve();
  }

  pause(): void {
    this.pauseCalls++;
    this.paused = true;
  }

  load(): void {}

  removeAttribute(name: string): void {
    if (name === 'src') this.src = '';
  }
}

function reply(status: number, body: unknown): Promise<Response> {
  return Promise.resolve({
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response);
}

interface BackendInit {
  loggedIn?: boolean;
  tracks?: string[];
  disk?: DiskStatus;
  status?: Status;
  jobs?: Job[];
}

const DEFAULT_DISK: DiskStatus = {
  free: 10 * 1024 ** 3,
  total: 20 * 1024 ** 3,
  pct: 50,
  minfree: 1024 ** 3,
};

class FakeBackend {
  loggedIn: boolean;
  tracks: string[];
  disk: DiskStatus;
  status: Status;
  jobs: Job[];
  nextId = 1;
  nextCalls = 0;
  fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => this.handle(String(input), init));

  constructor(init: BackendInit = {}) {
    this.loggedIn = init.loggedIn ?? false;
    this.tracks = [...(init.tracks ?? [])].sort();
    this.disk = init.disk ?? { ...DEFAULT_DISK };
    this.status = init.status ?? {
      track: this.tracks[0] ?? '',
      position: 1,
      duration: 10,
      listeners: 1,
      running: true,
    };
    this.jobs = init.jobs ?? [];
  }

  statusJSON(pong = false): string {
    return JSON.stringify({ ...this.status, ...(pong ? { pong: true } : {}) });
  }

  libraryJSON(): string {
    return JSON.stringify({ tracks: this.tracks, disk: this.disk });
  }

  jobsJSON(): string {
    return JSON.stringify(this.jobs);
  }

  broadcastStatus(): void {
    FakeWS.push('/api/v1/ws/status', this.statusJSON());
  }

  broadcastLibrary(): void {
    FakeWS.push('/api/v1/ws/library', this.libraryJSON());
  }

  broadcastJobs(): void {
    FakeWS.push('/api/v1/ws/jobs', this.jobsJSON());
  }

  onOpen(ws: FakeWS): void {
    if (ws.path === '/api/v1/ws/status') ws.serverReceive(this.statusJSON());
    else if (ws.path === '/api/v1/ws/library') ws.serverReceive(this.libraryJSON());
    else if (ws.path === '/api/v1/ws/jobs') ws.serverReceive(this.jobsJSON());
  }

  onPing(ws: FakeWS): void {
    if (ws.path === '/api/v1/ws/status') ws.serverReceive(this.statusJSON(true));
    else if (ws.path === '/api/v1/ws/library') ws.serverReceive(this.libraryJSON());
    else if (ws.path === '/api/v1/ws/jobs') ws.serverReceive(this.jobsJSON());
  }

  private trackIndex(): number {
    return Math.max(0, this.tracks.indexOf(this.status.track));
  }

  handle(url: string, init?: RequestInit): Promise<Response> {
    const method = (init?.method ?? 'GET').toUpperCase();
    const jsonBody = (): Record<string, unknown> => {
      if (typeof init?.body !== 'string') return {};
      try {
        return JSON.parse(init.body) as Record<string, unknown>;
      } catch {
        return {};
      }
    };

    if (url === '/api/v1/auth/me') return reply(200, { loggedIn: this.loggedIn });

    if (url === '/api/v1/auth/login' && method === 'POST') {
      const { username, password } = jsonBody();
      if (username === 'admin' && password === 'secret') {
        this.loggedIn = true;
        return reply(200, { ok: true });
      }
      return reply(401, { error: 'sai USN hoặc PASS' });
    }

    if (url === '/api/v1/auth/logout' && method === 'POST') {
      this.loggedIn = false;
      return reply(200, { ok: true });
    }

    if (url === '/api/v1/library' && method === 'GET') {
      return reply(200, { tracks: this.tracks, disk: this.disk });
    }

    if (url === '/api/v1/tracks' && method === 'POST') {
      if (!this.loggedIn) return reply(401, { error: 'cần đăng nhập' });
      const form = init?.body as FormData;
      const file = form.get('file') as File;
      if (this.tracks.includes(file.name)) return reply(409, { error: 'bài này đã có trong folder' });
      this.tracks = [...this.tracks, file.name].sort();
      this.broadcastLibrary();
      return reply(201, { name: file.name });
    }

    if (url.startsWith('/api/v1/tracks/') && (method === 'PUT' || method === 'DELETE')) {
      if (!this.loggedIn) return reply(401, { error: 'cần đăng nhập' });
      const name = decodeURIComponent(url.slice('/api/v1/tracks/'.length));
      if (!this.tracks.includes(name)) return reply(404, { error: 'không tìm thấy bài' });
      if (method === 'DELETE') {
        this.tracks = this.tracks.filter((t) => t !== name);
        this.broadcastLibrary();
        return reply(200, { ok: true });
      }
      const raw = String(jsonBody().name ?? '').trim();
      const newName = /\.mp3$/i.test(raw) ? raw : raw + '.mp3';
      if (newName !== name && this.tracks.includes(newName)) {
        return reply(409, { error: 'đã có bài trùng tên' });
      }
      this.tracks = this.tracks.map((t) => (t === name ? newName : t)).sort();
      this.broadcastLibrary();
      return reply(200, { name: newName });
    }

    if (url === '/api/v1/downloads' && method === 'GET') return reply(200, this.jobs);

    if (url === '/api/v1/downloads' && method === 'POST') {
      if (!this.loggedIn) return reply(401, { error: 'cần đăng nhập' });
      const job: Job = {
        id: this.nextId++,
        url: String(jsonBody().url ?? ''),
        status: 'queued',
        progress: 0,
      };
      this.jobs = [job, ...this.jobs];
      this.broadcastJobs();
      return reply(202, job);
    }

    if (url === '/api/v1/radio/stop' && method === 'POST') {
      if (!this.loggedIn) return reply(401, { error: 'cần đăng nhập' });
      this.status = { ...this.status, track: '', running: false, position: 0 };
      this.broadcastStatus();
      return reply(200, { running: false });
    }

    if (url === '/api/v1/radio/start' && method === 'POST') {
      if (!this.loggedIn) return reply(401, { error: 'cần đăng nhập' });
      this.status = {
        ...this.status,
        track: this.status.track || this.tracks[0] || '',
        running: true,
      };
      this.broadcastStatus();
      return reply(200, { running: true });
    }

    if (url === '/api/v1/radio/next' && method === 'POST') {
      if (!this.loggedIn) return reply(401, { error: 'cần đăng nhập' });
      this.nextCalls++;
      if (this.tracks.length) {
        const next = (this.trackIndex() + 1) % this.tracks.length;
        this.status = { ...this.status, track: this.tracks[next], position: 1 };
        this.broadcastStatus();
      }
      return reply(200, { ok: true });
    }

    if (url === '/api/v1/radio/prev' && method === 'POST') {
      if (!this.loggedIn) return reply(401, { error: 'cần đăng nhập' });
      if (this.tracks.length) {
        const prev = (this.trackIndex() - 1 + this.tracks.length) % this.tracks.length;
        this.status = { ...this.status, track: this.tracks[prev], position: 1 };
        this.broadcastStatus();
      }
      return reply(200, { ok: true });
    }

    if (url === '/api/v1/radio/play' && method === 'POST') {
      if (!this.loggedIn) return reply(401, { error: 'cần đăng nhập' });
      const raw = String(jsonBody().name ?? '').trim();
      const name = /\.mp3$/i.test(raw) ? raw : raw + '.mp3';
      if (!this.tracks.includes(name)) return reply(404, { error: 'không tìm thấy bài' });
      this.status = { ...this.status, track: name, position: 1 };
      this.broadcastStatus();
      return reply(200, { ok: true });
    }

    return reply(404, { error: 'không tìm thấy' });
  }
}

class FakeWS {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSING = 2;
  static readonly CLOSED = 3;
  static instances: FakeWS[] = [];
  static backend: FakeBackend;

  path: string;
  readyState = FakeWS.CONNECTING;
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;

  constructor(url: string) {
    this.path = new URL(url).pathname;
    FakeWS.instances.push(this);
    queueMicrotask(() => {
      if (this.readyState !== FakeWS.CONNECTING) return;
      this.readyState = FakeWS.OPEN;
      this.onopen?.(new Event('open'));
      FakeWS.backend.onOpen(this);
    });
  }

  send(data: string): void {
    if (this.readyState !== FakeWS.OPEN) throw new Error('websocket chưa mở');
    if (data === 'ping') FakeWS.backend.onPing(this);
  }

  close(): void {
    this.readyState = FakeWS.CLOSED;
  }

  serverReceive(msg: string): void {
    this.onmessage?.({ data: msg } as MessageEvent);
  }

  serverClose(): void {
    this.readyState = FakeWS.CLOSED;
    this.onclose?.({} as CloseEvent);
  }

  static push(path: string, msg: string): void {
    for (const ws of FakeWS.instances) {
      if (ws.readyState === FakeWS.OPEN && ws.path === path) ws.serverReceive(msg);
    }
  }
}

class FakeMediaMetadata {
  title: string;
  artist: string;
  constructor(init: { title?: string; artist?: string }) {
    this.title = init.title ?? '';
    this.artist = init.artist ?? '';
  }
}

interface RenderedApp {
  container: HTMLDivElement;
  unmount(): void;
}

const views: RenderedApp[] = [];

function renderApp(): RenderedApp {
  const view = renderElement(<RadioApp />);
  views.push(view);
  return view;
}

async function clickAsync(el: Element) {
  await act(async () => {
    el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
    await Promise.resolve();
    await Promise.resolve();
  });
}

async function submitAsync(form: HTMLFormElement) {
  await act(async () => {
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await Promise.resolve();
    await Promise.resolve();
  });
}

async function waitFor(cond: () => boolean, timeout = 4000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    let ok = false;
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 15));
      ok = cond();
    });
    if (ok) return;
  }
  throw new Error('Hết thời gian chờ điều kiện');
}

function setupBackend(init: BackendInit): FakeBackend {
  const backend = new FakeBackend(init);
  FakeWS.backend = backend;
  vi.stubGlobal('WebSocket', FakeWS);
  vi.stubGlobal('fetch', backend.fetchMock);
  return backend;
}

function trackNames(root: ParentNode): string[] {
  return Array.from(root.querySelectorAll('#tracks .nm')).map((n) => n.textContent ?? '');
}

function trackRow(root: ParentNode, nameNoExt: string): HTMLElement {
  const row = Array.from(root.querySelectorAll('#tracks .tr')).find(
    (r) => r.querySelector('.nm')?.textContent === nameNoExt,
  );
  if (!row) throw new Error('Không thấy bài ' + nameNoExt);
  return row as HTMLElement;
}

function buttonByText(root: ParentNode, selector: string, text: string): HTMLButtonElement {
  const btn = Array.from(root.querySelectorAll(selector)).find((b) => b.textContent?.includes(text));
  if (!btn) throw new Error('Không thấy nút ' + text);
  return btn as HTMLButtonElement;
}

beforeEach(() => {
  FakeWS.instances = [];
  FakeAudio.instances = [];
  localStorage.clear();

  URL.createObjectURL = vi.fn(() => 'blob:silent-url') as unknown as typeof URL.createObjectURL;
  URL.revokeObjectURL = vi.fn() as unknown as typeof URL.revokeObjectURL;
  vi.stubGlobal('Audio', FakeAudio);
  vi.stubGlobal('MediaMetadata', FakeMediaMetadata);
  Object.defineProperty(navigator, 'mediaSession', {
    value: { playbackState: '', setPositionState: vi.fn(), setActionHandler: vi.fn() },
    configurable: true,
  });
});

afterEach(() => {
  while (views.length) {
    const v = views.pop();
    try {
      v?.unmount();
    } catch {
      // bỏ qua
    }
  }
  vi.unstubAllGlobals();
  delete (navigator as unknown as Record<string, unknown>).mediaSession;
});

describe('integration: RadioApp với backend giả', () => {
  it(
    'khách xem trạng thái/thư viện, phát audio sync, chuyển live và dừng',
    async () => {
      setupBackend({
        loggedIn: false,
        tracks: ['one.mp3'],
        status: { track: 'one.mp3', position: 1, duration: 10, listeners: 2, running: true },
      });
      const view = renderApp();
      const el = view.container;

      await waitFor(() => el.querySelector('#title')?.textContent === 'one');
      await waitFor(() => trackNames(el).includes('one'));
      expect(el.querySelector('#meta')?.textContent).toBe('2 người đang nghe');
      expect(el.querySelector('#disk')?.textContent).toContain('10.0 GB');
      expect(el.querySelector('#disk')?.textContent).toContain('20.0 GB');
      expect(el.querySelector('#radb')).toBeNull();
      expect(el.querySelector('#add')).toBeNull();
      expect(el.querySelector('#logb')?.textContent).toBe('Đăng nhập');

      // phát: engine mở khoá rồi đồng bộ file gốc qua WS ping/pong thật
      await clickAsync(el.querySelector('#btn')!);
      await waitFor(() => el.querySelector('#live')?.className === 'live on');
      const audio = FakeAudio.instances[0];
      expect(audio).toBeDefined();
      await waitFor(() => audio.src === '/api/v1/tracks/one.mp3/audio');
      expect(audio.playCalls).toBeGreaterThanOrEqual(1);

      audio.duration = 10;
      act(() => audio.onloadedmetadata?.());
      await waitFor(() => audio.playCalls >= 2);
      expect(audio.currentTime).toBeGreaterThan(1);
      expect(audio.currentTime).toBeLessThan(2);

      // chuyển sang live: audio lấy /api/v1/stream
      await clickAsync(buttonByText(el, '.seg button', 'Live'));
      await waitFor(() => audio.src.startsWith('/api/v1/stream?_='));
      expect((el.querySelector('.trim') as HTMLElement).style.display).toBe('none');

      // về lại sync: đồng bộ file gốc lần nữa
      await clickAsync(buttonByText(el, '.seg button', 'Đồng bộ chính xác'));
      await waitFor(() => audio.src === '/api/v1/tracks/one.mp3/audio');
      expect((el.querySelector('.trim') as HTMLElement).style.display).toBe('flex');

      // dừng phát
      await clickAsync(el.querySelector('#btn')!);
      await waitFor(() => el.querySelector('#live')?.className === 'live');
      expect(audio.paused).toBe(true);
      expect(el.querySelector('#state')?.textContent).toBe('');
    },
    10000,
  );

  it(
    'đăng nhập qua modal, upload/đổi tên/xoá bài và điều khiển radio',
    async () => {
      const backend = setupBackend({
        loggedIn: false,
        tracks: ['one.mp3', 'old.mp3'],
        status: { track: 'one.mp3', position: 1, duration: 10, listeners: 1, running: true },
      });
      const view = renderApp();
      const el = view.container;

      await waitFor(() => el.querySelector('#title')?.textContent === 'one');
      await waitFor(() => trackNames(el).length === 2);

      // mở modal và đăng nhập
      await clickAsync(el.querySelector('#logb')!);
      expect(el.querySelector('#login')).not.toBeNull();
      const inputs = el.querySelectorAll('#login input');
      setInputValue(inputs[0] as HTMLInputElement, 'admin');
      setInputValue(inputs[1] as HTMLInputElement, 'secret');
      await submitAsync(el.querySelector('#login form') as HTMLFormElement);
      await waitFor(() => el.querySelector('#add') !== null && el.querySelector('#add') !== undefined);

      expect(backend.loggedIn).toBe(true);
      expect(el.querySelector('#login')).toBeNull();
      expect(el.querySelector('#radb')).not.toBeNull();
      expect(el.querySelector('#logb')?.textContent).toBe('Đăng xuất');
      expect(el.querySelectorAll('#tracks .act')).toHaveLength(2);

      // upload file mới
      const file = new File(['x'], 'two.mp3', { type: 'audio/mpeg' });
      const fileInput = el.querySelector('#up input[type="file"]') as HTMLInputElement;
      Object.defineProperty(fileInput, 'files', { value: [file], configurable: true });
      act(() => {
        fileInput.dispatchEvent(new Event('change', { bubbles: true }));
      });
      await submitAsync(el.querySelector('#up') as HTMLFormElement);
      await waitFor(() => trackNames(el).includes('two'));
      expect(backend.tracks).toContain('two.mp3');
      await waitFor(() => el.querySelector('#state')?.textContent === 'Đã tải lên: two.mp3');

      // đổi tên bài
      const promptSpy = vi.spyOn(window, 'prompt').mockReturnValue('Beat It');
      await clickAsync(trackRow(el, 'two').querySelectorAll('.act button')[0]);
      await waitFor(() => trackNames(el).includes('Beat It') && !trackNames(el).includes('two'));
      expect(promptSpy).toHaveBeenCalledWith('Tên bài mới', 'two');
      expect(backend.tracks).toContain('Beat It.mp3');

      // xoá bài
      const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(true);
      await clickAsync(trackRow(el, 'Beat It').querySelectorAll('.act button')[1]);
      await waitFor(() => !trackNames(el).includes('Beat It'));
      expect(confirmSpy).toHaveBeenCalled();
      expect(backend.tracks).not.toContain('Beat It.mp3');

      // dừng radio -> WS báo running false, thông báo và tiêu đề đổi
      await clickAsync(el.querySelector('#radb')!);
      expect(backend.status.running).toBe(false);
      await waitFor(() => el.querySelector('#radb')?.textContent === '▶ Bật radio');
      await waitFor(() => el.querySelector('#state')?.textContent === 'Radio đã dừng');
      await waitFor(() => el.querySelector('#title')?.textContent === 'Radio đang dừng');

      // bật lại radio rồi bấm bài sau
      await clickAsync(el.querySelector('#radb')!);
      await waitFor(() => el.querySelector('#radb')?.textContent === '■ Dừng radio');
      await waitFor(() => el.querySelector('#title')?.textContent === 'old');

      const skipButtons = el.querySelectorAll('#skip button');
      await clickAsync(skipButtons[1]); // next
      await waitFor(() => el.querySelector('#title')?.textContent === 'one');
      expect(backend.nextCalls).toBe(1);

      // đăng xuất: ẩn lại phần quản trị
      await clickAsync(el.querySelector('#logb')!);
      await waitFor(() => el.querySelector('#add') === null);
      expect(backend.loggedIn).toBe(false);
      expect(el.querySelector('#logb')?.textContent).toBe('Đăng nhập');
      expect(el.querySelectorAll('#tracks .act')).toHaveLength(0);
    },
    10000,
  );

  it(
    'thêm link YouTube, cập nhật job, khoá form khi đĩa đầy và 401 mở lại modal',
    async () => {
      const backend = setupBackend({
        loggedIn: true,
        tracks: ['one.mp3'],
        status: { track: 'one.mp3', position: 1, duration: 10, listeners: 1, running: true },
      });
      const view = renderApp();
      const el = view.container;
      await waitFor(() => el.querySelector('#add') !== null);
      await waitFor(() => el.querySelector('#title')?.textContent === 'one');

      // gửi link YouTube
      const urlInput = el.querySelector('#add input') as HTMLInputElement;
      setInputValue(urlInput, 'https://youtu.be/abc');
      await submitAsync(el.querySelector('#add') as HTMLFormElement);
      await waitFor(() => backend.jobs.length === 1);
      await waitFor(() => urlInput.value === '');
      await waitFor(() => el.querySelector('#state')?.textContent === 'Đã nhận link, đang tải...');

      // backend đẩy tiến độ job qua WS
      backend.jobs = [{ ...backend.jobs[0], status: 'downloading', progress: 50 }];
      backend.broadcastJobs();
      await waitFor(() => el.querySelector('#jobs')?.textContent === 'https://youtu.be/abc — đang tải 50%');

      backend.jobs = [{ ...backend.jobs[0], status: 'done', progress: 100, title: 'Bài mới' }];
      backend.broadcastJobs();
      await waitFor(() => el.querySelector('#jobs')?.textContent === 'Bài mới — đã xong');

      // ổ đĩa sắp đầy: khoá form và tô đỏ dòng ổ đĩa
      backend.disk = { free: 1 * 1024 ** 3, total: 20 * 1024 ** 3, pct: 95, minfree: 2 * 1024 ** 3 };
      backend.broadcastLibrary();
      await waitFor(() => el.querySelector('#disk')?.className === 'low');
      const addButton = el.querySelector('#add button') as HTMLButtonElement;
      const uploadButton = el.querySelector('#up button') as HTMLButtonElement;
      expect(addButton.disabled).toBe(true);
      expect(uploadButton.disabled).toBe(true);
      expect(el.querySelector('#disk')?.textContent).toContain('sắp hết chỗ, tạm ngừng nhận bài mới');

      backend.disk = { ...DEFAULT_DISK };
      backend.broadcastLibrary();
      await waitFor(() => addButton.disabled === false && uploadButton.disabled === false);
      expect(el.querySelector('#disk')?.className).toBe('');

      // phiên hết hạn: bấm dừng radio nhận 401 -> mở modal đăng nhập
      backend.loggedIn = false;
      await clickAsync(el.querySelector('#radb')!);
      await waitFor(() => el.querySelector('#login') !== null);
      expect(backend.status.running).toBe(true);
    },
    10000,
  );

  it(
    'WebSocket bị đóng thì tự nối lại và nhận trạng thái mới',
    async () => {
      const backend = setupBackend({
        loggedIn: false,
        tracks: ['one.mp3'],
        status: { track: 'one.mp3', position: 1, duration: 10, listeners: 1, running: true },
      });
      const view = renderApp();
      const el = view.container;
      await waitFor(() => el.querySelector('#title')?.textContent === 'one');
      expect(FakeWS.instances).toHaveLength(3);

      backend.status = { ...backend.status, track: 'old.mp3' };
      for (const ws of FakeWS.instances.slice()) ws.serverClose();

      await waitFor(() => FakeWS.instances.length >= 6, 3000);
      await waitFor(() => el.querySelector('#title')?.textContent === 'old', 3000);
    },
    10000,
  );
});
