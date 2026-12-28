// Engine phát một stream MP3 liên tục. Giữ nguyên source từ lúc người dùng bấm
// phát giúp Safari iOS tiếp tục output audio khi màn hình bị khóa.

import { apiUrl } from './api';

export interface EngineCallbacks {
  onPlaying: (playing: boolean) => void;
  onState: (text: string) => void;
}

type MediaPlaybackState = 'none' | 'paused' | 'playing';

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
  private playing = false;
  private gen = 0;
  private retry: ReturnType<typeof setTimeout> | null = null;
  private buffering: ReturnType<typeof setTimeout> | null = null;
  private silent: string | null = null;
  private destroyed = false;

  constructor(cb: EngineCallbacks) {
    this.cb = cb;
    this.a = new Audio();
    this.a.preload = 'auto';
    this.a.addEventListener('ended', this.onEnded);
    this.a.addEventListener('error', this.onError);
    this.a.addEventListener('stalled', this.onStalled);
    this.a.addEventListener('waiting', this.onStalled);
    this.a.addEventListener('playing', this.onPlayingEvent);
  }

  start(): void {
    this.setPlaying(true);
    this.setPlayback('playing');
    // Phải chạy đồng bộ trong click để iOS cấp quyền audio trước khi mở stream.
    this.unlock();
    void this.startStream();
  }

  stop(): void {
    this.setPlaying(false);
    this.gen++;
    this.clearRetry();
    this.setPlayback('paused');
    this.a.pause();
    this.a.removeAttribute('src');
    this.a.load();
    this.emitState('');
  }

  destroy(): void {
    this.destroyed = true;
    this.gen++;
    this.clearRetry();
    this.a.removeEventListener('ended', this.onEnded);
    this.a.removeEventListener('error', this.onError);
    this.a.removeEventListener('stalled', this.onStalled);
    this.a.removeEventListener('waiting', this.onStalled);
    this.a.removeEventListener('playing', this.onPlayingEvent);
    this.a.pause();
    this.a.removeAttribute('src');
    this.a.load();
    if (this.silent) URL.revokeObjectURL(this.silent);
  }

  private clearBuffering(): void {
    if (this.buffering !== null) clearTimeout(this.buffering);
    this.buffering = null;
  }

  private clearRetry(): void {
    this.clearBuffering();
    if (this.retry) {
      clearTimeout(this.retry);
      this.retry = null;
    }
  }

  private setPlaying(value: boolean): void {
    this.playing = value;
    if (!this.destroyed) this.cb.onPlaying(value);
  }

  private emitState(text: string): void {
    if (!this.destroyed) this.cb.onState(text);
  }

  private unlock(): void {
    if (!this.silent) this.silent = silentWav();
    this.a.src = this.silent;
    const p = this.a.play();
    if (p) p.catch(() => {});
  }

  private async startStream(): Promise<void> {
    const g = ++this.gen;
    this.clearRetry();
    this.emitState('Đang kết nối...');
    this.a.src = apiUrl('/api/v1/stream') + '?_=' + Date.now();
    try {
      await this.a.play();
      if (g === this.gen) this.emitState('');
    } catch (e) {
      if (g !== this.gen || (e instanceof DOMException && e.name === 'AbortError')) return;
      this.clearRetry();
      this.setPlaying(false);
      this.setPlayback('paused');
      this.emitState('Bấm lại để phát');
    }
  }

  private reconnect(): void {
    if (!this.playing || this.a.src === this.silent) return;
    this.emitState('Mất kết nối, đang nối lại...');
    this.clearRetry();
    this.retry = setTimeout(() => void this.startStream(), 400);
  }

  private onEnded = (): void => this.reconnect();
  private onError = (): void => this.reconnect();

  private onStalled = (): void => {
    if (!this.playing || this.retry !== null || this.buffering !== null) return;
    this.emitState('Đang đệm...');
    // Safari có thể kẹt ở waiting mà không phát ended/error. Chỉ nối lại
    // nếu đồng hồ audio thực sự đứng yên trong 8 giây.
    const position = this.a.currentTime;
    this.buffering = setTimeout(() => {
      this.buffering = null;
      if (this.a.currentTime === position) this.reconnect();
      else this.emitState('');
    }, 8000);
  };

  private onPlayingEvent = (): void => {
    this.clearBuffering();
    if (this.playing) {
      this.emitState('');
      this.setPlayback('playing');
    }
  };

  private setPlayback(state: MediaPlaybackState): void {
    if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return;
    try {
      navigator.mediaSession.playbackState = state;
    } catch {
      // Bỏ qua browser chưa hỗ trợ đầy đủ Media Session.
    }
  }
}
