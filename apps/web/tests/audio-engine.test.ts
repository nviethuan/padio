import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { RadioEngine } from '@/lib/audio-engine';
import type { PlayMode, Status } from '@/lib/types';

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
  loadCalls = 0;
  playImpl: (() => Promise<void>) | null = null;

  constructor() {
    super();
    FakeAudio.instances.push(this);
  }

  play(): Promise<void> {
    this.playCalls++;
    this.paused = false;
    return this.playImpl ? this.playImpl() : Promise.resolve();
  }

  pause(): void {
    this.pauseCalls++;
    this.paused = true;
  }

  load(): void {
    this.loadCalls++;
  }

  removeAttribute(name: string): void {
    if (name === 'src') this.src = '';
  }
}

interface PingResult {
  r: Status;
  rtt: number;
  t1: number;
}

interface FakeMediaSession {
  playbackState: string;
  setPositionState: ReturnType<typeof vi.fn>;
  setActionHandler: ReturnType<typeof vi.fn>;
}

let now = 1000;
let mediaSession: FakeMediaSession;
const engines: RadioEngine[] = [];

function status(over: Partial<Status> = {}): Status {
  return { track: 'a.mp3', position: 1, duration: 10, listeners: 1, running: true, ...over };
}

function makeEngine(opts: { savedMode?: string; savedOffset?: string; ping?: () => Promise<PingResult> } = {}) {
  if (opts.savedMode !== undefined) localStorage.setItem('mode', opts.savedMode);
  if (opts.savedOffset !== undefined) localStorage.setItem('offset', opts.savedOffset);
  const cb = {
    onPlaying: vi.fn<(playing: boolean) => void>(),
    onState: vi.fn<(text: string) => void>(),
    onDrift: vi.fn<(text: string) => void>(),
    onMode: vi.fn<(mode: PlayMode) => void>(),
    onOffset: vi.fn<(offset: number) => void>(),
  };
  const ping = vi.fn(opts.ping ?? (async (): Promise<PingResult> => ({ r: status(), rtt: 20, t1: now })));
  const engine = new RadioEngine(cb, ping);
  engines.push(engine);
  const audio = FakeAudio.instances[FakeAudio.instances.length - 1];
  return { engine, cb, ping, audio };
}

async function advance(ms: number) {
  await vi.advanceTimersByTimeAsync(ms);
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] });
  now = 1000;
  vi.spyOn(performance, 'now').mockImplementation(() => now);
  FakeAudio.instances = [];
  vi.stubGlobal('Audio', FakeAudio);
  localStorage.clear();

  URL.createObjectURL = vi.fn(() => 'blob:silent-url') as unknown as typeof URL.createObjectURL;
  URL.revokeObjectURL = vi.fn() as unknown as typeof URL.revokeObjectURL;

  mediaSession = {
    playbackState: '',
    setPositionState: vi.fn(),
    setActionHandler: vi.fn(),
  };
  Object.defineProperty(navigator, 'mediaSession', { value: mediaSession, configurable: true });
});

afterEach(() => {
  for (const engine of engines.splice(0)) engine.destroy();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  delete (navigator as unknown as Record<string, unknown>).mediaSession;
  vi.restoreAllMocks();
});

describe('RadioEngine khởi tạo', () => {
  it('đọc mode/offset đã lưu và báo lên UI', () => {
    const { cb } = makeEngine({ savedMode: 'live', savedOffset: '120' });
    expect(cb.onMode).toHaveBeenCalledWith('live');
    expect(cb.onOffset).toHaveBeenCalledWith(120);
  });

  it('giá trị lưu không hợp lệ thì dùng sync và offset 0', () => {
    const { cb } = makeEngine({ savedMode: 'khac', savedOffset: 'xyz' });
    expect(cb.onMode).toHaveBeenCalledWith('sync');
    expect(cb.onOffset).toHaveBeenCalledWith(0);
  });
});

describe('RadioEngine.start (sync)', () => {
  it('mở khoá audio ngay trong start và đồng bộ bài đang phát', async () => {
    const { engine, cb, ping, audio } = makeEngine();

    engine.start();
    // unlock() phải xảy ra đồng bộ, trước khi chờ ping
    expect(audio.src).toBe('blob:silent-url');
    expect(audio.playCalls).toBe(1);
    expect(cb.onPlaying).toHaveBeenCalledWith(true);
    expect(mediaSession.playbackState).toBe('playing');

    await advance(200);
    expect(ping).toHaveBeenCalledTimes(3);
    expect(audio.src).toBe('/api/v1/tracks/a.mp3/audio');

    audio.duration = 10;
    audio.onloadedmetadata?.();
    expect(audio.currentTime).toBeCloseTo(1.16, 5); // pos 1 + rtt/2 + seekCost 0.15
    await advance(0);
    expect(cb.onState).toHaveBeenLastCalledWith('');
    expect(audio.playCalls).toBe(2);
  });

  it('radio đang dừng thì báo và thử lại sau 3 giây', async () => {
    const { engine, cb, ping } = makeEngine({
      ping: async () => ({ r: status({ track: '', position: 0, running: false }), rtt: 20, t1: now }),
    });
    engine.start();
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(3);
    expect(cb.onState).toHaveBeenLastCalledWith('Radio đang dừng');

    await advance(3200);
    expect(ping).toHaveBeenCalledTimes(6);
  });

  it('chưa có bài thì báo chưa có file', async () => {
    const { engine, cb } = makeEngine({
      ping: async () => ({ r: status({ track: '', position: 0, running: true }), rtt: 20, t1: now }),
    });
    engine.start();
    await advance(200);
    expect(cb.onState).toHaveBeenLastCalledWith('Chưa có file .mp3 nào');
  });

  it('ping lỗi thì báo mất kết nối và thử lại sau 1.5 giây', async () => {
    let calls = 0;
    const ping = async (): Promise<PingResult> => {
      calls++;
      if (calls === 1) throw new Error('mất mạng');
      return { r: status(), rtt: 20, t1: now };
    };
    const { engine, cb, audio, ping: pingMock } = makeEngine({ ping });

    engine.start();
    await advance(0);
    expect(cb.onState).toHaveBeenLastCalledWith('Mất kết nối, thử lại...');

    await advance(1700);
    expect(pingMock).toHaveBeenCalledTimes(4);
    expect(audio.src).toBe('/api/v1/tracks/a.mp3/audio');
  });

  	it('bài gần hết thì chờ hết bài rồi đồng bộ lại', async () => {
    let calls = 0;
    const { engine, ping, audio } = makeEngine({
      ping: async () => {
        calls++;
        const r = calls <= 3 ? status({ position: 9.9, duration: 10 }) : status();
        return { r, rtt: 20, t1: now };
      },
    });
    	engine.start();
	await advance(200);
	expect(ping).toHaveBeenCalledTimes(3);
	expect(audio.src).toBe('blob:silent-url');

	await advance(400);
	expect(ping).toHaveBeenCalledTimes(6);
	expect(audio.src).toBe('/api/v1/tracks/a.mp3/audio');
  });

  it('phát bị từ chối thì dừng và báo đồng bộ lại, bỏ qua AbortError', async () => {
    const { engine, cb, audio } = makeEngine();
    engine.start();
    await advance(200);

    audio.duration = 10;
    audio.playImpl = () => Promise.reject(new DOMException('chặn', 'NotAllowedError'));
    audio.onloadedmetadata?.();
    await advance(0);
    expect(cb.onPlaying).toHaveBeenLastCalledWith(false);
    expect(mediaSession.playbackState).toBe('paused');
    expect(cb.onState).toHaveBeenLastCalledWith('Bấm "Đồng bộ lại" để phát');

    const stateCalls = cb.onState.mock.calls.length;
    audio.playImpl = () => Promise.reject(new DOMException('huỷ', 'AbortError'));
    audio.onloadedmetadata?.();
    await advance(0);
    expect(cb.onState.mock.calls.length).toBe(stateCalls);
  });
});

describe('RadioEngine chế độ live', () => {
  it('đã lưu mode live thì start phát luôn /api/v1/stream', async () => {
    	const { engine, audio, ping, cb } = makeEngine({ savedMode: 'live' });
	engine.start();
	expect(ping).not.toHaveBeenCalled();
	expect(audio.src).toMatch(/^\/api\/v1\/stream\?_=\d+$/);
	expect(cb.onState).toHaveBeenLastCalledWith('Đang kết nối...');
	await advance(0);
	expect(cb.onState).toHaveBeenLastCalledWith('');
  });

  it('setMode chuyển sang live khi đang phát, lưu localStorage, gọi lại cùng mode thì bỏ qua', async () => {
    const { engine, cb, audio, ping } = makeEngine();
    engine.start();
    await advance(200);
    ping.mockClear();

    	const playCalls = audio.playCalls;
	engine.setMode('live');
	expect(cb.onMode).toHaveBeenLastCalledWith('live');
	expect(localStorage.getItem('mode')).toBe('live');
	expect(audio.src).toMatch(/^\/api\/v1\/stream\?_=\d+$/);
	expect(audio.playCalls).toBe(playCalls + 2); // unlock + startLive
	await advance(0);
	expect(cb.onState).toHaveBeenLastCalledWith('');
	expect(ping).not.toHaveBeenCalled();

    const modeCalls = cb.onMode.mock.calls.length;
    engine.setMode('live');
    expect(cb.onMode.mock.calls.length).toBe(modeCalls);
  });

  it('setMode khi chưa phát chỉ lưu lựa chọn', () => {
    const { engine, cb, audio } = makeEngine();
    engine.setMode('live');
    expect(cb.onMode).toHaveBeenLastCalledWith('live');
    expect(localStorage.getItem('mode')).toBe('live');
    expect(audio.playCalls).toBe(0);
    expect(audio.src).toBe('');
  });

  it('chuyển từ live về sync thì đồng bộ lại bài', async () => {
    const { engine, audio, ping } = makeEngine();
    engine.start();
    await advance(200);
    engine.setMode('live');
    await advance(0);
    ping.mockClear();

    engine.setMode('sync');
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(3);
    expect(audio.src).toBe('/api/v1/tracks/a.mp3/audio');
  });

  it('live play bị từ chối thì báo bấm lại để phát', async () => {
    const { engine, cb, audio } = makeEngine();
    engine.start();
    await advance(200);

    audio.playImpl = () => Promise.reject(new DOMException('chặn', 'NotAllowedError'));
    engine.setMode('live');
    await advance(0);
    expect(cb.onPlaying).toHaveBeenLastCalledWith(false);
    expect(cb.onState).toHaveBeenLastCalledWith('Bấm lại để phát');
  });
});

describe('RadioEngine.stop và nudge', () => {
  it('stop dừng phát, xoá src và báo UI', async () => {
    const { engine, cb, audio } = makeEngine();
    engine.start();
    await advance(200);
    cb.onPlaying.mockClear();

    engine.stop();
    expect(cb.onPlaying).toHaveBeenLastCalledWith(false);
    expect(audio.paused).toBe(true);
    expect(audio.src).toBe('');
    expect(cb.onState).toHaveBeenLastCalledWith('');
    expect(cb.onDrift).toHaveBeenLastCalledWith('');
    expect(mediaSession.playbackState).toBe('paused');
    expect(audio.loadCalls).toBeGreaterThan(0);
  });

  it('stop huỷ lần đồng bộ đang chờ ping', async () => {
    let resolvePing!: (v: PingResult) => void;
    const ping = vi.fn(() => new Promise<PingResult>((resolve) => {
      resolvePing = resolve;
    }));
    const { engine, ping: pingMock, audio } = makeEngine({ ping });
    engine.start();
    await advance(0);
    engine.stop();

    resolvePing({ r: status(), rtt: 20, t1: now });
    await advance(200);
    expect(pingMock).toHaveBeenCalledTimes(1);
    expect(audio.src).toBe('');
  });

  it('stop huỷ hẹn thử lại', async () => {
    const ping = vi.fn(async () => {
      throw new Error('mất mạng');
    });
    const { engine, cb, ping: pingMock } = makeEngine({ ping });
    engine.start();
    await advance(0);
    expect(cb.onState).toHaveBeenLastCalledWith('Mất kết nối, thử lại...');
    const calls = pingMock.mock.calls.length;

    engine.stop();
    await advance(5000);
    expect(pingMock.mock.calls.length).toBe(calls);
  });

  it('nudge cộng offset, giới hạn -2000..2000 và lưu localStorage', () => {
    const { engine, cb } = makeEngine();
    engine.nudge(20);
    expect(cb.onOffset).toHaveBeenLastCalledWith(20);
    expect(localStorage.getItem('offset')).toBe('20');

    engine.nudge(5000);
    expect(cb.onOffset).toHaveBeenLastCalledWith(2000);

    engine.nudge(-5000);
    expect(cb.onOffset).toHaveBeenLastCalledWith(-2000);
  });
});

describe('RadioEngine đồng bộ khi đổi trạng thái', () => {
  it('khi trang ẩn lúc sync thì chuyển sang stream liên tục trước khi bài kết thúc', async () => {
    const { engine, audio, ping } = makeEngine();
    engine.start();
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(3);

    engine.handleVisibilityChange(true);
    await advance(0);
    expect(audio.src).toMatch(/^\/api\/v1\/stream\?_=/);
    expect(audio.playCalls).toBeGreaterThanOrEqual(2); // unlock + stream

    engine.handleVisibilityChange(false);
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(6);
  });

  it('khi trang hiện, chỉ đồng bộ lại nếu audio sync đang dừng', async () => {
    const { engine, audio, ping } = makeEngine();
    engine.start();
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(3);

    audio.paused = true;
    engine.handleVisibilityChange(false);
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(6);

    audio.paused = false;
    engine.handleVisibilityChange(false);
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(6);
  });

  it('afterJump chờ 350ms rồi đồng bộ lại ở chế độ sync, không chạy ở live', async () => {
    const { engine, ping } = makeEngine();
    engine.start();
    await advance(200);

    void engine.afterJump();
    await advance(550);
    expect(ping).toHaveBeenCalledTimes(6);

    engine.setMode('live');
    await advance(0);
    ping.mockClear();
    await engine.afterJump();
    await advance(500);
    expect(ping).not.toHaveBeenCalled();
  });

  it('handleStatus tự đồng bộ khi đổi bài nhưng không đổi khi vị trí <= 0.6s', async () => {
    const { engine, ping } = makeEngine();
    engine.start();
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(3);

    engine.handleStatus(status({ track: 'b.mp3', position: 0.5 }), 10, now, false);
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(3);

    engine.handleStatus(status({ track: 'a.mp3' }), 5, now, true);
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(3);

    engine.handleStatus(status({ track: 'b.mp3', position: 1 }), 10, now, false);
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(6);
    expect(engine).toBeDefined();
  });

  it('handleStatus khi chưa phát không gọi ping', () => {
    const { engine, ping, audio } = makeEngine();
    engine.handleStatus(status(), 10, now, false);
    expect(ping).not.toHaveBeenCalled();
    expect(audio.src).toBe('');
  });
});

describe('RadioEngine tick và đồng bộ vị trí', () => {
  async function loadedEngine() {
    const ctx = makeEngine();
    ctx.engine.start();
    await advance(200);
    ctx.audio.duration = 10;
    ctx.audio.onloadedmetadata?.();
    await advance(0);
    ctx.audio.paused = false;
    ctx.audio.readyState = 3;
    ctx.cb.onDrift.mockClear();
    return ctx;
  }

  it('tinh chỉnh playbackRate theo độ lệch nhỏ, seek khi lệch lớn', async () => {
    const { audio, cb } = await loadedEngine();
    // want = base 1 + 20/2000 = 1.01

    audio.currentTime = 1.11; // lệch +100ms
    await advance(1000);
    expect(audio.playbackRate).toBe(0.97);
    expect(cb.onDrift).toHaveBeenLastCalledWith('lệch +100 ms · RTT 20 ms');

    audio.currentTime = 0.91; // lệch -100ms
    await advance(1000);
    expect(audio.playbackRate).toBe(1.03);
    expect(cb.onDrift).toHaveBeenLastCalledWith('lệch -100 ms · RTT 20 ms');

    audio.currentTime = 1.51; // lệch +500ms -> seek tới want + seekCost
    await advance(1000);
    expect(audio.playbackRate).toBe(1);
    expect(audio.currentTime).toBeCloseTo(1.16, 5);
    expect(cb.onDrift).toHaveBeenLastCalledWith('lệch +500 ms · RTT 20 ms');

    audio.currentTime = 1.02; // lệch +10ms -> giữ tốc độ 1
    await advance(1000);
    expect(audio.playbackRate).toBe(1);
  });

  it('bỏ qua tick khi audio tạm dừng, đang seek hoặc chưa đủ dữ liệu', async () => {
    const { audio, cb } = await loadedEngine();

    audio.paused = true;
    await advance(1000);
    expect(cb.onDrift).not.toHaveBeenCalled();

    audio.paused = false;
    audio.readyState = 2;
    await advance(1000);
    expect(cb.onDrift).not.toHaveBeenCalled();

    audio.readyState = 3;
    audio.seeking = true;
    await advance(1000);
    expect(cb.onDrift).not.toHaveBeenCalled();
  });

  it('onSeeking/onSeeked cập nhật seekCost dùng cho lần seek sau', async () => {
    const { audio } = await loadedEngine();
    now = 2000;
    audio.dispatchEvent(new Event('seeking'));
    now = 2100;
    audio.dispatchEvent(new Event('seeked')); // cost 0.1s -> seekCost = 0.125

    now = 2100;
    audio.currentTime = 3.61; // want = 1.01 + 1.1 = 2.11, lệch 1.5s
    await advance(1000);
    expect(audio.currentTime).toBeCloseTo(2.235, 5);
  });

  	it('dùng mẫu có RTT nhỏ nhất và chỉ giữ 6 mẫu gần nhất', async () => {
    const { engine, audio, cb } = await loadedEngine();
    // mẫu RTT 1 (tốt nhất) vào hàng đợi, rồi thêm 7 mẫu khác để nó bị đẩy ra
    engine.handleStatus(status(), 1, now, true);
    for (let rtt = 10; rtt <= 16; rtt++) {
      engine.handleStatus(status(), rtt, now, true);
    }
    // còn lại 6 mẫu RTT 11..16; mẫu 11 có base = 1 + 11/2000 = 1.0055
    audio.currentTime = 1.1055;
    await advance(1000);
    expect(cb.onDrift).toHaveBeenLastCalledWith('lệch +100 ms · RTT 11 ms');
  });
});

describe('RadioEngine media session và sự kiện audio', () => {
  async function loadedEngine() {
    const ctx = makeEngine();
    ctx.engine.start();
    await advance(200);
    ctx.audio.duration = 10;
    ctx.audio.onloadedmetadata?.();
    await advance(0);
    ctx.audio.paused = false;
    ctx.audio.readyState = 3;
    return ctx;
  }

  it('cập nhật Media Session khi phát và khi audio playing', async () => {
    const { cb, audio } = await loadedEngine();
    const calls = mediaSession.setPositionState.mock.calls;
    const last = calls[calls.length - 1]?.[0] as { duration: number; playbackRate: number; position: number };
    expect(last.duration).toBe(10);
    expect(last.playbackRate).toBe(1);
    expect(last.position).toBeCloseTo(1.16, 5);

    cb.onState.mockClear();
    audio.dispatchEvent(new Event('playing'));
    expect(cb.onState).toHaveBeenLastCalledWith('');
    expect(mediaSession.playbackState).toBe('playing');
  });

  it('stalled báo đang đệm', async () => {
    const { cb, audio } = await loadedEngine();
    audio.dispatchEvent(new Event('stalled'));
    expect(cb.onState).toHaveBeenLastCalledWith('Đang đệm...');
  });

  it('ended tự phát lại khi đang bật', async () => {
    const { audio, ping } = await loadedEngine();
    expect(ping).toHaveBeenCalledTimes(3);
    audio.dispatchEvent(new Event('ended'));
    await advance(200);
    expect(ping).toHaveBeenCalledTimes(6);
  });

  it('ended khi đang phát file im lặng thì bỏ qua', async () => {
    const ping = vi.fn(() => new Promise<PingResult>(() => {}));
    const { engine, audio, ping: pingMock } = makeEngine({ ping });
    engine.start();
    expect(audio.src).toBe('blob:silent-url');
    expect(pingMock).toHaveBeenCalledTimes(1);
    audio.dispatchEvent(new Event('ended'));
    expect(pingMock).toHaveBeenCalledTimes(1);
  });

  it('error báo mất kết nối và tự thử lại (sync 1.5s, live 400ms)', async () => {
    const { cb, audio, ping } = await loadedEngine();
    audio.dispatchEvent(new Event('error'));
    expect(cb.onState).toHaveBeenLastCalledWith('Mất kết nối, đang nối lại...');
    await advance(1700);
    expect(ping).toHaveBeenCalledTimes(6);

    const live = await loadedEngine();
    live.engine.setMode('live');
    await advance(0);
    const plays = live.audio.playCalls;
    live.audio.playImpl = null;
    live.audio.dispatchEvent(new Event('error'));
    await advance(400);
    expect(live.audio.playCalls).toBeGreaterThan(plays);
  });

  it('destroy gỡ listener, dừng tick, thu hồi silent WAV và không báo callback nữa', async () => {
    const { engine, cb, audio } = await loadedEngine();
    audio.dispatchEvent(new Event('stalled'));
    cb.onState.mockClear();

    engine.destroy();
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:silent-url');
    expect(audio.paused).toBe(true);

    audio.dispatchEvent(new Event('stalled'));
    audio.dispatchEvent(new Event('error'));
    expect(cb.onState).not.toHaveBeenCalled();

    cb.onDrift.mockClear();
    audio.readyState = 3;
    audio.paused = false;
    await advance(2000);
    expect(cb.onDrift).not.toHaveBeenCalled();
  });
});
