import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { RadioEngine } from '@/lib/audio-engine';

class FakeAudio extends EventTarget {
  static instance: FakeAudio;
  preload = '';
  src = '';
  currentTime = 0;
  paused = true;
  playCalls = 0;
  pauseCalls = 0;
  loadCalls = 0;
  playImpl: (() => Promise<void>) | null = null;
  constructor() { super(); FakeAudio.instance = this; }
  play() { this.playCalls++; this.paused = false; return this.playImpl?.() ?? Promise.resolve(); }
  pause() { this.pauseCalls++; this.paused = true; }
  load() { this.loadCalls++; }
  removeAttribute(name: string) { if (name === 'src') this.src = ''; }
}

let mediaSession: { playbackState: string };
const engines: RadioEngine[] = [];

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal('Audio', FakeAudio);
  URL.createObjectURL = vi.fn(() => 'blob:silent-url') as unknown as typeof URL.createObjectURL;
  URL.revokeObjectURL = vi.fn() as unknown as typeof URL.revokeObjectURL;
  mediaSession = { playbackState: '' };
  Object.defineProperty(navigator, 'mediaSession', { value: mediaSession, configurable: true });
});
afterEach(() => {
  for (const engine of engines.splice(0)) engine.destroy();
  vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks();
  delete (navigator as unknown as Record<string, unknown>).mediaSession;
});

function makeEngine() {
  const cb = { onPlaying: vi.fn(), onState: vi.fn() };
  const engine = new RadioEngine(cb);
  engines.push(engine);
  return { engine, cb, audio: FakeAudio.instance };
}

describe('RadioEngine stream liên tục', () => {
  it('mở khóa iOS rồi mở stream ngay trong lần phát đầu tiên', async () => {
    const { engine, cb, audio } = makeEngine();
    engine.start();
    expect(URL.createObjectURL).toHaveBeenCalledOnce();
    expect(audio.src).toMatch(/^\/api\/v1\/stream\?_=/);
    expect(audio.playCalls).toBe(2);
    await vi.runAllTimersAsync();
    expect(cb.onPlaying).toHaveBeenCalledWith(true);
    expect(mediaSession.playbackState).toBe('playing');
  });

  it('nối lại stream khi kết thúc hoặc lỗi, và bỏ qua silent WAV', async () => {
    const { engine, audio } = makeEngine();
    engine.start();
    const plays = audio.playCalls;
    audio.dispatchEvent(new Event('ended'));
    await vi.advanceTimersByTimeAsync(400);
    expect(audio.playCalls).toBe(plays + 1);

    audio.dispatchEvent(new Event('error'));
    await vi.advanceTimersByTimeAsync(400);
    expect(audio.playCalls).toBe(plays + 2);
  });

  it('tự nối lại nếu Safari kẹt khi chuyển bài, kể cả lần thứ hai', async () => {
    const { engine, audio } = makeEngine();
    engine.start();
    for (const event of ['waiting', 'stalled']) {
      const plays = audio.playCalls;
      audio.dispatchEvent(new Event(event));
      await vi.advanceTimersByTimeAsync(8400);
      expect(audio.playCalls).toBe(plays + 1);
      audio.dispatchEvent(new Event('playing'));
    }
  });

  it('giữ stream khi vẫn phát, đệm xong hoặc đã bấm dừng', async () => {
    const { engine, audio } = makeEngine();
    engine.start();
    const plays = audio.playCalls;
    audio.dispatchEvent(new Event('stalled'));
    audio.currentTime++;
    await vi.advanceTimersByTimeAsync(9000);
    audio.dispatchEvent(new Event('waiting'));
    audio.dispatchEvent(new Event('playing'));
    await vi.advanceTimersByTimeAsync(9000);
    audio.dispatchEvent(new Event('waiting'));
    engine.stop();
    await vi.advanceTimersByTimeAsync(9000);
    expect(audio.playCalls).toBe(plays);
  });

  it('dừng và huỷ retry khi người dùng stop', async () => {
    const { engine, cb, audio } = makeEngine();
    engine.start();
    audio.dispatchEvent(new Event('error'));
    engine.stop();
    const plays = audio.playCalls;
    await vi.advanceTimersByTimeAsync(1000);
    expect(audio.playCalls).toBe(plays);
    expect(cb.onPlaying).toHaveBeenLastCalledWith(false);
    expect(audio.src).toBe('');
  });

  it('báo lỗi nếu stream không được phép phát', async () => {
    const { engine, cb, audio } = makeEngine();
    let call = 0;
    audio.playImpl = () => (++call === 2 ? Promise.reject(new DOMException('blocked', 'NotAllowedError')) : Promise.resolve());
    engine.start();
    await vi.runAllTimersAsync();
    expect(cb.onPlaying).toHaveBeenLastCalledWith(false);
    expect(cb.onState).toHaveBeenLastCalledWith('Bấm lại để phát');
  });
});
