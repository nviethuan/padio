import { vi } from 'vitest';
import type { PlayMode } from '@/lib/types';

export interface EngineCallbacksLike {
  onPlaying: (playing: boolean) => void;
  onState: (text: string) => void;
  onDrift: (text: string) => void;
  onMode: (mode: PlayMode) => void;
  onOffset: (offset: number) => void;
}

export class FakeRadioEngine {
  calls: string[] = [];
  handleStatusCalls: unknown[][] = [];
  nudgeCalls: number[] = [];
  setModeCalls: PlayMode[] = [];
  pingFn: unknown;

  constructor(
    public cb: EngineCallbacksLike,
    pingFn: unknown,
  ) {
    this.pingFn = pingFn;
    engineInstances.push(this);
  }

  start() {
    this.calls.push('start');
  }
  stop() {
    this.calls.push('stop');
    // Giống engine thật: stop() xoá thông báo trạng thái hiện tại.
    this.cb.onState('');
    this.cb.onDrift('');
  }
  setMode(mode: PlayMode) {
    this.setModeCalls.push(mode);
    this.calls.push('setMode');
  }
  nudge(delta: number) {
    this.nudgeCalls.push(delta);
    this.calls.push('nudge');
  }
  handleStatus(...args: unknown[]) {
    this.handleStatusCalls.push(args);
  }
  afterJump() {
    this.calls.push('afterJump');
    return Promise.resolve();
  }
  handleVisibilityChange(hidden: boolean) {
    this.calls.push('handleVisibilityChange:' + hidden);
  }
  destroy() {
    this.calls.push('destroy');
  }
}

export const engineInstances: FakeRadioEngine[] = [];

export class FakeSocket {
  started = false;
  stopped = false;
  open = true;
  sent: string[] = [];

  constructor(
    public url: string,
    public onMessage: (raw: string) => void,
    public onOpenChange?: (open: boolean) => void,
  ) {
    socketInstances.push(this);
  }

  start() {
    this.started = true;
  }
  stop() {
    this.stopped = true;
  }
  isOpen() {
    return this.open;
  }
  send(data: string) {
    this.sent.push(data);
    return this.open;
  }
  receive(raw: string) {
    this.onMessage(raw);
  }
  setOpen(open: boolean) {
    this.open = open;
    this.onOpenChange?.(open);
  }
}

export const socketInstances: FakeSocket[] = [];

export class FakeApiError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export const apiMocks = {
  me: vi.fn(),
  login: vi.fn(),
  logout: vi.fn(),
  library: vi.fn(),
  uploadTrack: vi.fn(),
  renameTrack: vi.fn(),
  deleteTrack: vi.fn(),
  addDownload: vi.fn(),
  jobs: vi.fn(),
  radioStart: vi.fn(),
  radioStop: vi.fn(),
  radioNext: vi.fn(),
  radioPrev: vi.fn(),
  radioPlay: vi.fn(),
};

export function resetFakes() {
  engineInstances.length = 0;
  socketInstances.length = 0;
  for (const fn of Object.values(apiMocks)) fn.mockReset();
}
