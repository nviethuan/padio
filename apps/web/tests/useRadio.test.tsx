import { act } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useRadio } from '@/hooks/useRadio';
import { renderElement } from './helpers';
import {
  FakeApiError,
  apiMocks,
  engineInstances,
  resetFakes,
  socketInstances,
  type FakeRadioEngine,
  type FakeSocket,
} from './fakes';

vi.mock('@/lib/api', async () => {
  const f = await import('./fakes');
  return {
    api: f.apiMocks,
    ApiError: f.FakeApiError,
    API_BASE: '',
    apiUrl: (path: string) => path,
    wsUrl: (path: string) => 'ws://test' + path,
  };
});

vi.mock('@/lib/socket', async () => {
  const f = await import('./fakes');
  return { ReconnectingSocket: f.FakeSocket };
});

vi.mock('@/lib/audio-engine', async () => {
  const f = await import('./fakes');
  return { RadioEngine: f.FakeRadioEngine };
});

interface FakeMediaSession {
  playbackState: string;
  metadata: unknown;
  setPositionState: ReturnType<typeof vi.fn>;
  setActionHandler: ReturnType<typeof vi.fn>;
}

let mediaSession: FakeMediaSession;

class FakeMediaMetadata {
  title: string;
  artist: string;
  constructor(init: { title?: string; artist?: string }) {
    this.title = init.title ?? '';
    this.artist = init.artist ?? '';
  }
}

function setStatus(raw: Record<string, unknown>) {
  socketInstances[0].receive(JSON.stringify(raw));
}

const defaultStatus = { track: '', position: 0, duration: 0, listeners: 0, running: true };

function setupHook() {
  let latest: ReturnType<typeof useRadio> | null = null;
  function Harness() {
    latest = useRadio();
    return null;
  }
  const view = renderElement(<Harness />);
  return {
    view,
    get current() {
      if (!latest) throw new Error('hook chua render');
      return latest;
    },
    engines(): FakeRadioEngine[] {
      return engineInstances;
    },
    sockets(): FakeSocket[] {
      return socketInstances;
    },
  };
}

async function settle() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

async function runAsync<T>(fn: () => Promise<T>): Promise<T> {
  let result!: T;
  await act(async () => {
    result = await fn();
  });
  await settle();
  return result;
}

beforeEach(() => {
  resetFakes();
  localStorage.clear();
  apiMocks.me.mockResolvedValue({ loggedIn: false });
  apiMocks.login.mockResolvedValue({ ok: true });
  apiMocks.logout.mockResolvedValue({ ok: true });
  apiMocks.library.mockResolvedValue({ tracks: [], disk: { free: 1, total: 2, pct: 50, minfree: 0 } });
  apiMocks.jobs.mockResolvedValue([]);
  apiMocks.uploadTrack.mockResolvedValue({ name: 'a.mp3' });
  apiMocks.renameTrack.mockResolvedValue({ name: 'b.mp3' });
  apiMocks.deleteTrack.mockResolvedValue({ ok: true });
  apiMocks.addDownload.mockResolvedValue({ id: 1, url: 'u', status: 'queued', progress: 0 });
  apiMocks.radioStart.mockResolvedValue({ running: true });
  apiMocks.radioStop.mockResolvedValue({ running: false });
  apiMocks.radioNext.mockResolvedValue({ ok: true });
  apiMocks.radioPrev.mockResolvedValue({ ok: true });
  apiMocks.radioPlay.mockResolvedValue({ ok: true });

  mediaSession = {
    playbackState: '',
    metadata: null,
    setPositionState: vi.fn(),
    setActionHandler: vi.fn(),
  };
  Object.defineProperty(navigator, 'mediaSession', { value: mediaSession, configurable: true });
  vi.stubGlobal('MediaMetadata', FakeMediaMetadata);
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  delete (navigator as unknown as Record<string, unknown>).mediaSession;
});

describe('useRadio khởi tạo', () => {
  it('tạo engine, 3 WebSocket và gọi /auth/me khi mount, dọn dẹp khi unmount', async () => {
    apiMocks.me.mockResolvedValue({ loggedIn: true });
    const h = setupHook();
    await settle();

    expect(h.engines()).toHaveLength(1);
    expect(h.sockets().map((s) => s.url)).toEqual([
      'ws://test/api/v1/ws/status',
      'ws://test/api/v1/ws/library',
      'ws://test/api/v1/ws/jobs',
    ]);
    expect(h.sockets().every((s) => s.started)).toBe(true);
    expect(apiMocks.me).toHaveBeenCalledTimes(1);
    expect(h.current.loggedIn).toBe(true);
    expect(h.current.title).toBe('MP3 Radio');
    expect(h.current.playing).toBe(false);
    expect(h.current.mode).toBe('sync');

    h.view.unmount();
    expect(h.engines()[0].calls).toContain('destroy');
    expect(h.sockets().every((s) => s.stopped)).toBe(true);
  });

  it('title và status cập nhật từ WS /status', async () => {
    const h = setupHook();
    await settle();
    const engine = h.engines()[0];

    act(() => setStatus({ ...defaultStatus, track: 'one.mp3', position: 1, duration: 10, listeners: 2 }));
    expect(h.current.title).toBe('one');
    expect(h.current.status.listeners).toBe(2);
    expect(h.current.status.track).toBe('one.mp3');
    expect(engine.handleStatusCalls.at(-1)?.[3]).toBe(false);

    act(() => setStatus({ ...defaultStatus, track: '', running: false }));
    expect(h.current.title).toBe('Radio đang dừng');

    act(() => setStatus({ ...defaultStatus, track: '', running: true }));
    expect(h.current.title).toBe('(chưa có bài)');
  });

  it('bỏ qua bản tin WS /status không phải JSON', async () => {
    const h = setupHook();
    await settle();
    act(() => socketInstances[0].receive('khong phai json'));
    expect(h.current.title).toBe('MP3 Radio');
    expect(h.current.status.listeners).toBe(0);
  });
});

describe('useRadio ping/pong và đồng bộ', () => {
  	it('gửi ping và nhận pong: cập nhật status, tính RTT, báo engine mẫu mới', async () => {
    let now = 100;
    vi.spyOn(performance, 'now').mockImplementation(() => now);

    const h = setupHook();
    await settle();
    const statusSock = socketInstances[0];
    expect(statusSock.sent).toContain('ping');

    now = 130;
    act(() => setStatus({ ...defaultStatus, track: 'one.mp3', position: 2, duration: 10, pong: true }));
    await settle();

    expect(h.current.status.track).toBe('one.mp3');
    const engine = h.engines()[0];
    const call = engine.handleStatusCalls.at(-1);
    expect(call?.[0]).toMatchObject({ track: 'one.mp3', position: 2 });
    expect(call?.[1]).toBe(30);
    expect(call?.[2]).toBe(130);
    expect(call?.[3]).toBe(true);
  });

  it('không gửi ping khi WebSocket đang đóng', async () => {
    const h = setupHook();
    await settle();
    const statusSock = socketInstances[0];
    statusSock.setOpen(false);
    statusSock.sent.length = 0;

    // visibilitychange gọi pollOnce
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
      await Promise.resolve();
    });
    expect(statusSock.sent).toHaveLength(0);
  });

  	it('ping quá 4 giây thì bỏ chờ, pong đến sau không cập nhật', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const h = setupHook();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    const engine = h.engines()[0];
    engine.handleStatusCalls.length = 0;

    await act(async () => {
      await vi.advanceTimersByTimeAsync(4000);
    });
    act(() => setStatus({ ...defaultStatus, track: 'late.mp3', pong: true }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(engine.handleStatusCalls).toHaveLength(0);
    expect(h.current.status.track).toBe('');
    h.view.unmount();
  });

  it('visibilitychange khi tab hiện lại: đồng bộ engine và hỏi trạng thái', async () => {
    const h = setupHook();
    await settle();
    const statusSock = socketInstances[0];
    statusSock.sent.length = 0;

    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
      await Promise.resolve();
    });
    expect(h.engines()[0].calls).toContain('handleVisibilityChange:false');
    expect(statusSock.sent).toContain('ping');
  });
});

describe('useRadio library, jobs và disk', () => {
  it('cập nhật tracks/disk từ WS /library và tính diskLow', async () => {
    const h = setupHook();
    await settle();
    const libSock = socketInstances[1];

    act(() => libSock.receive(JSON.stringify({ tracks: ['a.mp3', 'b.mp3'], disk: { free: 100, total: 200, pct: 50, minfree: 150 } })));
    expect(h.current.tracks).toEqual(['a.mp3', 'b.mp3']);
    expect(h.current.disk).toEqual({ free: 100, total: 200, pct: 50, minfree: 150 });
    expect(h.current.diskLow).toBe(true);

    act(() => libSock.receive(JSON.stringify({ tracks: ['a.mp3'], disk: { free: 100, total: 200, pct: 50, minfree: 0 } })));
    expect(h.current.diskLow).toBe(false);

    act(() => libSock.receive(JSON.stringify({ tracks: 'khong phai mang', disk: null })));
    expect(h.current.tracks).toEqual([]);
    expect(h.current.disk).toBeNull();
    expect(h.current.diskLow).toBe(false);

    act(() => libSock.receive('{'));
    expect(h.current.tracks).toEqual([]);
  });

  it('cập nhật job mới nhất từ WS /jobs', async () => {
    const h = setupHook();
    await settle();
    const jobsSock = socketInstances[2];

    act(() =>
      jobsSock.receive(
        JSON.stringify([
          { id: 2, url: 'u2', status: 'downloading', progress: 50 },
          { id: 1, url: 'u1', status: 'queued', progress: 0 },
        ]),
      ),
    );
    expect(h.current.job).toMatchObject({ id: 2, status: 'downloading' });

    act(() => jobsSock.receive(JSON.stringify([])));
    expect(h.current.job).toBeNull();

    act(() => jobsSock.receive('{}'));
    expect(h.current.job).toBeNull();

    act(() => jobsSock.receive('khong phai json'));
    expect(h.current.job).toBeNull();
  });
});

describe('useRadio đăng nhập / đăng xuất', () => {
  it('toggleLogin mở modal rồi login thành công: đóng modal, kiểm tra me, làm mới library/jobs', async () => {
    apiMocks.me.mockResolvedValueOnce({ loggedIn: false }).mockResolvedValue({ loggedIn: true });
    const h = setupHook();
    await settle();

    act(() => h.current.toggleLogin());
    expect(h.current.loginOpen).toBe(true);

    const result = await runAsync(() => h.current.login('  admin ', 'secret'));
    expect(result).toBeNull();
    expect(apiMocks.login).toHaveBeenCalledWith('  admin ', 'secret');
    expect(h.current.loginOpen).toBe(false);
    expect(h.current.loggedIn).toBe(true);

    const [, libSock, jobsSock] = h.sockets();
    expect(libSock.sent).toContain('ping');
    expect(jobsSock.sent).toContain('ping');
  });

  it('login lỗi trả message và giữ modal mở', async () => {
    apiMocks.login.mockRejectedValue(new Error('sai USN hoặc PASS'));
    const h = setupHook();
    await settle();
    act(() => h.current.toggleLogin());

    expect(await runAsync(() => h.current.login('u', 'bad'))).toBe('sai USN hoặc PASS');
    expect(h.current.loginOpen).toBe(true);

    apiMocks.login.mockRejectedValue(new Error(''));
    expect(await runAsync(() => h.current.login('u', 'bad'))).toBe('Không đăng nhập được');
  });

  it('closeLogin đóng modal', async () => {
    const h = setupHook();
    await settle();
    act(() => h.current.toggleLogin());
    expect(h.current.loginOpen).toBe(true);
    act(() => h.current.closeLogin());
    expect(h.current.loginOpen).toBe(false);
  });

  it('toggleLogin khi đã đăng nhập thì logout và kiểm tra lại me', async () => {
    apiMocks.me.mockResolvedValueOnce({ loggedIn: true }).mockResolvedValue({ loggedIn: false });
    const h = setupHook();
    await settle();
    expect(h.current.loggedIn).toBe(true);

    await act(async () => {
      h.current.toggleLogin();
      await Promise.resolve();
      await Promise.resolve();
    });
    await settle();
    expect(apiMocks.logout).toHaveBeenCalledTimes(1);
    expect(h.current.loggedIn).toBe(false);
    expect(h.current.loginOpen).toBe(false);
  });

  it('logout lỗi vẫn đăng xuất phía client', async () => {
    apiMocks.me.mockResolvedValueOnce({ loggedIn: true }).mockResolvedValue({ loggedIn: false });
    apiMocks.logout.mockRejectedValue(new Error('mất mạng'));
    const h = setupHook();
    await settle();

    await act(async () => {
      h.current.toggleLogin();
      await Promise.resolve();
      await Promise.resolve();
    });
    await settle();
    expect(h.current.loggedIn).toBe(false);
  });

  it('khi WS đóng thì làm mới library/jobs bằng HTTP', async () => {
    apiMocks.me.mockResolvedValue({ loggedIn: false });
    apiMocks.library.mockResolvedValue({ tracks: ['L.mp3'], disk: { free: 1, total: 2, pct: 50, minfree: 0 } });
    apiMocks.jobs.mockResolvedValue([{ id: 9, url: 'u', status: 'queued', progress: 0 }]);
    const h = setupHook();
    await settle();
    const [, libSock, jobsSock] = h.sockets();
    libSock.setOpen(false);
    jobsSock.setOpen(false);

    await runAsync(() => h.current.login('u', 'p'));
    await settle();
    expect(apiMocks.library).toHaveBeenCalledTimes(1);
    expect(apiMocks.jobs).toHaveBeenCalledTimes(1);
    expect(h.current.tracks).toEqual(['L.mp3']);
    expect(h.current.job).toMatchObject({ id: 9 });
  });
});

describe('useRadio điều khiển radio và phát', () => {
  it('toggleRadio gọi stop/start, cập nhật status, dừng engine khi radio dừng', async () => {
    const h = setupHook();
    await settle();
    const engine = h.engines()[0];

    await runAsync(() => h.current.toggleRadio());
    expect(apiMocks.radioStop).toHaveBeenCalledTimes(1);
    expect(h.current.status.running).toBe(false);
    expect(h.current.message).toBe('Radio đã dừng');
    expect(engine.calls).toContain('stop');

    apiMocks.radioStart.mockResolvedValue({ running: true });
    await runAsync(() => h.current.toggleRadio());
    expect(apiMocks.radioStart).toHaveBeenCalledTimes(1);
    expect(h.current.status.running).toBe(true);
  });

  it('toggleRadio 401 mở modal đăng nhập, lỗi khác hiện ở message', async () => {
    const h = setupHook();
    await settle();

    	apiMocks.radioStop.mockRejectedValueOnce(new FakeApiError(401, 'cần đăng nhập'));
    await runAsync(() => h.current.toggleRadio());
    expect(h.current.loginOpen).toBe(true);

    act(() => h.current.closeLogin());
    apiMocks.radioStop.mockRejectedValueOnce(new Error('server lỗi'));
    await runAsync(() => h.current.toggleRadio());
    expect(h.current.message).toBe('server lỗi');
  });

  it('radioNext/radioPrev/playTrack gọi API, báo engine afterJump và hỏi lại trạng thái', async () => {
    const h = setupHook();
    await settle();
    const engine = h.engines()[0];
    const statusSock = h.sockets()[0];
    statusSock.sent.length = 0;

    await act(async () => {
      h.current.radioNext();
      await Promise.resolve();
      await Promise.resolve();
    });
    await settle();
    expect(apiMocks.radioNext).toHaveBeenCalledTimes(1);
    expect(engine.calls).toContain('afterJump');
    expect(statusSock.sent).toContain('ping');
    expect(h.current.status.running).toBe(true);

    await act(async () => {
      h.current.radioPrev();
      await Promise.resolve();
      await Promise.resolve();
    });
    await settle();
    expect(apiMocks.radioPrev).toHaveBeenCalledTimes(1);

    await act(async () => {
      h.current.playTrack('song.mp3');
      await Promise.resolve();
      await Promise.resolve();
    });
    await settle();
    expect(apiMocks.radioPlay).toHaveBeenCalledWith('song.mp3');
  });

  it('radioControl 401 mở modal, lỗi khác hiện message', async () => {
    const h = setupHook();
    await settle();

    apiMocks.radioNext.mockRejectedValueOnce(new FakeApiError(401, 'cần đăng nhập'));
    await act(async () => {
      h.current.radioNext();
      await Promise.resolve();
      await Promise.resolve();
    });
    await settle();
    expect(h.current.loginOpen).toBe(true);

    act(() => h.current.closeLogin());
    apiMocks.radioNext.mockRejectedValueOnce(new Error('không đổi được bài'));
    await act(async () => {
      h.current.radioNext();
      await Promise.resolve();
      await Promise.resolve();
    });
    await settle();
    expect(h.current.message).toBe('không đổi được bài');
  });

  it('togglePlay, resync, changeMode, nudgeOffset gọi engine; callback engine cập nhật state', async () => {
    const h = setupHook();
    await settle();
    const engine = h.engines()[0];

    act(() => h.current.togglePlay());
    expect(engine.calls).toContain('start');

    act(() => engine.cb.onPlaying(true));
    expect(h.current.playing).toBe(true);
    act(() => h.current.togglePlay());
    expect(engine.calls).toContain('stop');

    act(() => h.current.resync());
    expect(engine.calls.filter((c) => c === 'start')).toHaveLength(2);

    act(() => h.current.changeMode('live'));
    expect(engine.setModeCalls).toEqual(['live']);
    act(() => engine.cb.onMode('live'));
    expect(h.current.mode).toBe('live');

    act(() => h.current.nudgeOffset(20));
    expect(engine.nudgeCalls).toEqual([20]);
    act(() => engine.cb.onOffset(20));
    expect(h.current.offset).toBe(20);

    act(() => engine.cb.onState('đang tải'));
    expect(h.current.message).toBe('đang tải');
    act(() => engine.cb.onDrift('lệch 10 ms'));
    expect(h.current.drift).toBe('lệch 10 ms');
  });
});

describe('useRadio thêm link, upload, đổi tên, xoá', () => {
  it('addYouTube bỏ qua link rỗng, thêm link thành công và làm mới jobs', async () => {
    const h = setupHook();
    await settle();
    const jobsSock = h.sockets()[2];

    expect(await runAsync(() => h.current.addYouTube('   '))).toBe(false);
    expect(apiMocks.addDownload).not.toHaveBeenCalled();

    expect(await runAsync(() => h.current.addYouTube(' https://youtu.be/abc '))).toBe(true);
    expect(apiMocks.addDownload).toHaveBeenCalledWith('https://youtu.be/abc');
    expect(h.current.message).toBe('Đã nhận link, đang tải...');
    expect(jobsSock.sent).toContain('ping');
  });

  it('addYouTube 401 mở modal, lỗi khác hiện message', async () => {
    const h = setupHook();
    await settle();

    apiMocks.addDownload.mockRejectedValueOnce(new FakeApiError(401, 'cần đăng nhập'));
    expect(await runAsync(() => h.current.addYouTube('https://youtu.be/a'))).toBe(false);
    expect(h.current.loginOpen).toBe(true);
    expect(h.current.message).toBe('Cần đăng nhập');

    act(() => h.current.closeLogin());
    apiMocks.addDownload.mockRejectedValueOnce(new Error('link sai'));
    expect(await runAsync(() => h.current.addYouTube('https://youtu.be/a'))).toBe(false);
    expect(h.current.message).toBe('link sai');
  });

  it('uploadFile thành công, 401 và lỗi khác', async () => {
    const h = setupHook();
    await settle();
    const libSock = h.sockets()[1];
    const file = new File(['x'], 'a.mp3', { type: 'audio/mpeg' });

    expect(await runAsync(() => h.current.uploadFile(file))).toBe(true);
    expect(apiMocks.uploadTrack).toHaveBeenCalledWith(file);
    expect(h.current.message).toBe('Đã tải lên: a.mp3');
    expect(libSock.sent).toContain('ping');

    apiMocks.uploadTrack.mockRejectedValueOnce(new FakeApiError(401, 'cần đăng nhập'));
    expect(await runAsync(() => h.current.uploadFile(file))).toBe(false);
    expect(h.current.loginOpen).toBe(true);
    expect(h.current.message).toBe('Cần đăng nhập');

    act(() => h.current.closeLogin());
    apiMocks.uploadTrack.mockRejectedValueOnce(new Error('file quá lớn'));
    expect(await runAsync(() => h.current.uploadFile(file))).toBe(false);
    expect(h.current.message).toBe('file quá lớn');
  });

  it('renameTrack dùng prompt, bỏ qua khi huỷ/rỗng, báo lỗi bằng alert', async () => {
    const h = setupHook();
    await settle();
    const promptSpy = vi.spyOn(window, 'prompt').mockReturnValue('New Name');
    const alertSpy = vi.spyOn(window, 'alert').mockImplementation(() => {});

    await runAsync(() => h.current.renameTrack('a.mp3'));
    expect(apiMocks.renameTrack).toHaveBeenCalledWith('a.mp3', 'New Name');

    apiMocks.renameTrack.mockClear();
    promptSpy.mockReturnValue(null);
    await runAsync(() => h.current.renameTrack('a.mp3'));
    promptSpy.mockReturnValue('   ');
    await runAsync(() => h.current.renameTrack('a.mp3'));
    expect(apiMocks.renameTrack).not.toHaveBeenCalled();

    promptSpy.mockReturnValue('B');
    apiMocks.renameTrack.mockRejectedValueOnce(new FakeApiError(401, 'cần đăng nhập'));
    await runAsync(() => h.current.renameTrack('a.mp3'));
    expect(h.current.loginOpen).toBe(true);
    act(() => h.current.closeLogin());

    apiMocks.renameTrack.mockRejectedValueOnce(new Error('đã có bài trùng tên'));
    await runAsync(() => h.current.renameTrack('a.mp3'));
    expect(alertSpy).toHaveBeenCalledWith('đã có bài trùng tên');
  });

  it('deleteTrack hỏi confirm, báo lỗi bằng alert', async () => {
    const h = setupHook();
    await settle();
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const alertSpy = vi.spyOn(window, 'alert').mockImplementation(() => {});

    await runAsync(() => h.current.deleteTrack('a.mp3'));
    expect(confirmSpy).toHaveBeenCalledWith('Xoá bài "a" ?');
    expect(apiMocks.deleteTrack).not.toHaveBeenCalled();

    confirmSpy.mockReturnValue(true);
    await runAsync(() => h.current.deleteTrack('a.mp3'));
    expect(apiMocks.deleteTrack).toHaveBeenCalledWith('a.mp3');

    apiMocks.deleteTrack.mockClear();
    apiMocks.deleteTrack.mockRejectedValueOnce(new FakeApiError(401, 'cần đăng nhập'));
    await runAsync(() => h.current.deleteTrack('a.mp3'));
    expect(h.current.loginOpen).toBe(true);
    act(() => h.current.closeLogin());

    apiMocks.deleteTrack.mockRejectedValueOnce(new Error('không tìm thấy bài'));
    await runAsync(() => h.current.deleteTrack('a.mp3'));
    expect(alertSpy).toHaveBeenCalledWith('không tìm thấy bài');
  });
});

describe('useRadio Media Session', () => {
  it('đặt action handler theo trạng thái đăng nhập, cập nhật metadata và gỡ khi unmount', async () => {
    apiMocks.me.mockResolvedValueOnce({ loggedIn: false }).mockResolvedValue({ loggedIn: true });
    const h = setupHook();
    await settle();

    const callsFor = (action: string) => mediaSession.setActionHandler.mock.calls.filter((c) => c[0] === action);
    expect(callsFor('play').at(-1)?.[1]).toBeTypeOf('function');
    expect(callsFor('pause').at(-1)?.[1]).toBeTypeOf('function');
    expect(callsFor('stop').at(-1)?.[1]).toBeTypeOf('function');
    expect(callsFor('nexttrack').at(-1)?.[1]).toBeNull();
    expect(callsFor('previoustrack').at(-1)?.[1]).toBeNull();
    expect((mediaSession.metadata as FakeMediaMetadata).title).toBe('MP3 Radio');

    // đăng nhập -> có next/prev
    await runAsync(() => h.current.login('u', 'p'));
    expect(callsFor('nexttrack').at(-1)?.[1]).toBeTypeOf('function');
    expect(callsFor('previoustrack').at(-1)?.[1]).toBeTypeOf('function');

    const next = callsFor('nexttrack').at(-1)?.[1] as () => void;
    await act(async () => {
      next();
      await Promise.resolve();
      await Promise.resolve();
    });
    await settle();
    expect(apiMocks.radioNext).toHaveBeenCalledTimes(1);

    // đổi bài -> metadata đổi theo
    act(() => setStatus({ ...defaultStatus, track: 'Song.mp3' }));
    expect((mediaSession.metadata as FakeMediaMetadata).title).toBe('Song');

    h.view.unmount();
    expect(callsFor('nexttrack').at(-1)?.[1]).toBeNull();
    expect(callsFor('previoustrack').at(-1)?.[1]).toBeNull();
  });
});
