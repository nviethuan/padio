// Engine phát audio: chế độ đồng bộ theo vị trí server và chế độ live (/stream).
// Tách khỏi React để giữ nguyên thuật toán đo trễ / chống trôi của bản HTML cũ.

import { apiUrl } from './api';
import type { PlayMode, Status } from './types';

export interface EngineCallbacks {
  onPlaying: (playing: boolean) => void;
  onState: (text: string) => void;
  onDrift: (text: string) => void;
  onMode: (mode: PlayMode) => void;
  onOffset: (offset: number) => void;
}

type PingResult = { r: Status; rtt: number; t1: number };
type PingFn = () => Promise<PingResult>;
type MediaPlaybackState = 'none' | 'paused' | 'playing';

interface Sample {
  r: Status;
  rtt: number;
  t1: number;
  base: number;
}

const LS_MODE = 'mode';
const LS_OFFSET = 'offset';

function getLS(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function setLS(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    // bỏ qua
  }
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// silentWav tạo file WAV im lặng để mở khoá audio trên iOS (phải gọi trong sự kiện click).
function silentWav(): string {
  const n = 800;
  const b = new Uint8Array(44 + n);
  const v = new DataView(b.buffer);
  const w = (offset: number, s: string) => {
    for (let i = 0; i < s.length; i++) b[offset + i] = s.charCodeAt(i);
  };
  w(0, 'RIFF');
  v.setUint32(4, 36 + n, true);
  w(8, 'WAVE');
  w(12, 'fmt ');
  v.setUint32(16, 16, true);
  v.setUint16(20, 1, true);
  v.setUint16(22, 1, true);
  v.setUint32(24, 8000, true);
  v.setUint32(28, 8000, true);
  v.setUint16(32, 1, true);
  v.setUint16(34, 8, true);
  w(36, 'data');
  v.setUint32(40, n, true);
  b.fill(128, 44);
  return URL.createObjectURL(new Blob([b], { type: 'audio/wav' }));
}

export class RadioEngine {
  private readonly a: HTMLAudioElement;
  private readonly cb: EngineCallbacks;
  private readonly pingFn: PingFn;
  private mode: PlayMode;
  private offset: number;
  private playing = false;
  private gen = 0;
  private retry: ReturnType<typeof setTimeout> | null = null;
  private silent: string | null = null;
  private cur: { name: string; dur: number } | null = null;
  private liveBase: { pos: number; t1: number; dur: number } | null = null;
  private samples: Sample[] = [];
  private seekCost = 0.15; // giây, ước lượng thời gian một lần seek tốn
  private seekT = 0;
  private driftTimer: ReturnType<typeof setInterval> | null = null;
  private destroyed = false;
  // iOS có thể không cho thay source sau khi bài sync đã kết thúc trong nền.
  // Khi trang bị ẩn, đổi sang stream liên tục trước khi điều đó xảy ra; khi quay
  // lại thì trả về chế độ sync mà người dùng đã chọn.
  private backgroundLive = false;

  constructor(cb: EngineCallbacks, pingFn: PingFn) {
    this.cb = cb;
    this.pingFn = pingFn;
    this.a = new Audio();
    this.a.preload = 'auto';

    const savedMode = getLS(LS_MODE);
    this.mode = savedMode === 'live' ? 'live' : 'sync';
    this.offset = parseInt(getLS(LS_OFFSET) || '0', 10) || 0;

    this.a.addEventListener('ended', this.onEnded);
    this.a.addEventListener('error', this.onError);
    this.a.addEventListener('stalled', this.onStalled);
    this.a.addEventListener('playing', this.onPlayingEvent);
    this.a.addEventListener('seeking', this.onSeeking);
    this.a.addEventListener('seeked', this.onSeeked);
    this.driftTimer = setInterval(this.tick, 1000);

    // Đồng bộ giá trị đã lưu lên UI.
    cb.onMode(this.mode);
    cb.onOffset(this.offset);
  }

  start(): void {
    this.setPlaying(true);
    this.setPlayback('playing');
    this.unlock();
    void this.resume();
  }

  stop(): void {
    this.setPlaying(false);
    this.gen++;
    if (this.retry) {
      clearTimeout(this.retry);
      this.retry = null;
    }
    this.cur = null;
    this.liveBase = null;
    this.setPlayback('paused');
    this.a.onloadedmetadata = null;
    this.a.pause();
    this.a.removeAttribute('src');
    this.a.load();
    this.cb.onState('');
    this.cb.onDrift('');
  }

  setMode(mode: PlayMode): void {
    if (mode === this.mode) return;
    this.mode = mode;
    setLS(LS_MODE, mode);
    this.cb.onMode(mode);
    if (this.playing) {
      this.unlock();
      void this.resume();
    }
  }

  nudge(delta: number): void {
    this.offset = Math.max(-2000, Math.min(2000, this.offset + delta));
    setLS(LS_OFFSET, String(this.offset));
    this.cb.onOffset(this.offset);
  }

  // handleStatus xử lý trạng thái /now: cập nhật mốc live, mẫu đo và tự đồng bộ khi đổi bài.
  handleStatus(r: Status, rtt: number, t1: number, sample: boolean): void {
    if (r.track && r.duration > 0) {
      this.liveBase = { pos: r.position + rtt / 2000, t1, dur: r.duration };
    } else {
      this.liveBase = null;
    }
    if (this.playing && this.mode === 'sync' && this.cur) {
      if (sample) {
        if (r.track === this.cur.name) {
          this.samples.push({ r, rtt, t1, base: r.position + rtt / 2000 });
          if (this.samples.length > 6) this.samples.shift();
        } else if (r.position > 0.6) {
          void this.load();
        }
      } else if (r.track !== this.cur.name && r.position > 0.6) {
        void this.load();
      }
    }
    if (this.playing) this.updatePosState();
  }

  handleVisibilityChange(hidden: boolean): void {
    if (hidden) {
      if (this.playing && this.mode === 'sync' && !this.backgroundLive) {
        this.backgroundLive = true;
        void this.startLive();
      }
      return;
    }
    if (this.backgroundLive) {
      this.backgroundLive = false;
      if (this.playing && this.mode === 'sync') void this.load();
      return;
    }
    if (this.playing && this.mode === 'sync' && (this.a.paused || this.a.ended)) {
      void this.load();
    }
  }

  async afterJump(): Promise<void> {
    if (this.playing && this.mode === 'sync') {
      await sleep(350);
      if (this.playing && this.mode === 'sync') void this.load();
    }
  }

  destroy(): void {
    this.destroyed = true;
    if (this.retry) clearTimeout(this.retry);
    if (this.driftTimer) clearInterval(this.driftTimer);
    this.a.removeEventListener('ended', this.onEnded);
    this.a.removeEventListener('error', this.onError);
    this.a.removeEventListener('stalled', this.onStalled);
    this.a.removeEventListener('playing', this.onPlayingEvent);
    this.a.removeEventListener('seeking', this.onSeeking);
    this.a.removeEventListener('seeked', this.onSeeked);
    this.a.onloadedmetadata = null;
    this.a.pause();
    this.a.removeAttribute('src');
    this.a.load();
    if (this.silent) URL.revokeObjectURL(this.silent);
  }

  // ---------- nội bộ ----------

  private setPlaying(value: boolean): void {
    this.playing = value;
    if (!this.destroyed) this.cb.onPlaying(value);
  }

  private emitState(text: string): void {
    if (!this.destroyed) this.cb.onState(text);
  }

  private unlock(): void {
    if (!this.silent) this.silent = silentWav();
    this.a.onloadedmetadata = null;
    this.a.src = this.silent;
    const p = this.a.play();
    if (p) p.catch(() => {});
  }

  private resume(): void {
    if (this.mode === 'sync') void this.load();
    else void this.startLive();
  }

  // Chế độ đồng bộ: phát file gốc tại đúng vị trí server đang phát.
  private async load(): Promise<void> {
    const g = ++this.gen;
    if (this.retry) {
      clearTimeout(this.retry);
      this.retry = null;
    }
    this.emitState('Đang đồng bộ...');
    let ps: Sample[] = [];
    try {
      for (let i = 0; i < 3; i++) {
        const p = await this.pingFn();
        if (g !== this.gen) return;
        ps.push({ ...p, base: p.r.position + p.rtt / 2000 });
        if (i < 2) await sleep(80);
      }
    } catch {
      this.emitState('Mất kết nối, thử lại...');
      this.retry = setTimeout(() => void this.load(), 1500);
      return;
    }
    const last = ps[ps.length - 1].r;
    if (!last.track) {
      this.emitState(last.running === false ? 'Radio đang dừng' : 'Chưa có file .mp3 nào');
      this.retry = setTimeout(() => void this.load(), 3000);
      return;
    }
    ps = ps.filter((p) => p.r.track === last.track);
    this.cur = { name: last.track, dur: last.duration };
    this.samples = ps;

    const remain = this.cur.dur - this.livePos(performance.now());
    if (remain < 0.4) {
      await sleep(Math.max(0, remain) * 1000 + 150);
      if (g !== this.gen) return;
      void this.load();
      return;
    }

    const cur = this.cur;
    this.a.onloadedmetadata = () => {
      if (g !== this.gen) return;
      const dur = this.a.duration && isFinite(this.a.duration) ? this.a.duration : cur.dur;
      const t = Math.min(this.livePos(performance.now()) + this.seekCost, dur - 0.2);
      try {
        this.a.currentTime = Math.max(0, t);
      } catch {
        // bỏ qua
      }
      this.updatePosState();
      this.a
        .play()
        .then(() => {
          if (g === this.gen) this.emitState('');
        })
        .catch((e: unknown) => {
          if (g !== this.gen || (e instanceof DOMException && e.name === 'AbortError')) return;
          this.setPlaying(false);
          this.setPlayback('paused');
          this.emitState('Bấm "Đồng bộ lại" để phát');
        });
    };
    this.a.src = apiUrl('/api/v1/tracks/' + encodeURIComponent(cur.name) + '/audio');
  }

  // Chế độ live: luồng /api/v1/stream.
  private async startLive(): Promise<void> {
    const g = ++this.gen;
    if (this.retry) {
      clearTimeout(this.retry);
      this.retry = null;
    }
    this.cur = null;
    this.liveBase = null;
    this.a.onloadedmetadata = null;
    this.a.playbackRate = 1;
    this.emitState('Đang kết nối...');
    this.a.src = apiUrl('/api/v1/stream') + '?_=' + Date.now();
    try {
      await this.a.play();
      if (g === this.gen) this.emitState('');
    } catch (e) {
      if (g !== this.gen || (e instanceof DOMException && e.name === 'AbortError')) return;
      this.setPlaying(false);
      this.setPlayback('paused');
      this.emitState('Bấm lại để phát');
    }
  }

  private best(): Sample {
    return this.samples.reduce((m, s) => (s.rtt < m.rtt ? s : m), this.samples[0]);
  }

  private livePos(now: number): number {
    const s = this.best();
    return s.base + (now - s.t1) / 1000 + this.offset / 1000;
  }

  private tick = (): void => {
    if (
      !this.playing ||
      this.mode !== 'sync' ||
      !this.cur ||
      this.a.paused ||
      this.a.seeking ||
      this.a.readyState < 3 ||
      !this.samples.length
    ) {
      return;
    }
    const want = this.livePos(performance.now());
    const d = this.a.currentTime - want;
    if (Math.abs(d) > 0.2) {
      this.a.currentTime = Math.max(0, want + this.seekCost);
      this.a.playbackRate = 1;
    } else if (Math.abs(d) > 0.025) {
      this.a.playbackRate = d > 0 ? 0.97 : 1.03;
    } else {
      this.a.playbackRate = 1;
    }
    if (!this.destroyed) {
      this.cb.onDrift(
        'lệch ' + (d >= 0 ? '+' : '') + Math.round(d * 1000) + ' ms · RTT ' + Math.round(this.best().rtt) + ' ms',
      );
    }
    this.updatePosState();
  };

  private onEnded = (): void => {
    if (this.playing && this.a.src !== this.silent) void this.resume();
  };

  private onError = (): void => {
    if (this.playing && this.a.src !== this.silent) {
      this.emitState('Mất kết nối, đang nối lại...');
      this.retry = setTimeout(() => void this.resume(), this.mode === 'live' ? 400 : 1500);
    }
  };

  private onStalled = (): void => {
    if (this.playing) this.emitState('Đang đệm...');
  };

  private onPlayingEvent = (): void => {
    if (this.playing) {
      this.emitState('');
      this.setPlayback('playing');
      this.updatePosState();
    }
  };

  private onSeeking = (): void => {
    this.seekT = performance.now();
  };

  private onSeeked = (): void => {
    const cost = (performance.now() - this.seekT) / 1000;
    if (cost > 0 && cost < 2) this.seekCost = this.seekCost * 0.5 + cost * 0.5;
  };

  private setPlayback(state: MediaPlaybackState): void {
    if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return;
    try {
      navigator.mediaSession.playbackState = state;
    } catch {
      // bỏ qua
    }
  }

  private mediaPos(): { pos: number; dur: number } | null {
    if (this.mode === 'sync' && this.cur) {
      const dur = this.a.duration && isFinite(this.a.duration) ? this.a.duration : this.cur.dur;
      if (dur > 0) return { dur, pos: Math.min(Math.max(0, this.a.currentTime), dur) };
    }
    if (this.liveBase && this.liveBase.dur > 0) {
      const t = this.liveBase.pos + (performance.now() - this.liveBase.t1) / 1000;
      return { dur: this.liveBase.dur, pos: Math.min(Math.max(0, t), this.liveBase.dur) };
    }
    return null;
  }

  private updatePosState(): void {
    if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return;
    if (!('setPositionState' in navigator.mediaSession)) return;
    const p = this.mediaPos();
    if (!p || !(p.dur > 0)) return;
    try {
      navigator.mediaSession.setPositionState({
        duration: p.dur,
        playbackRate: this.a.playbackRate > 0 ? this.a.playbackRate : 1,
        position: p.pos,
      });
    } catch {
      // bỏ qua
    }
  }
}
