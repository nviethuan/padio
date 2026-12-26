import { vi } from 'vitest';
export interface EngineCallbacksLike {
  onPlaying: (playing: boolean) => void;
  onState: (text: string) => void;
}

export class FakeRadioEngine {
  calls: string[] = [];
  constructor(public cb: EngineCallbacksLike) {
    engineInstances.push(this);
  }

  start() {
    this.calls.push('start');
  }
  stop() {
    this.calls.push('stop');
    // Giống engine thật: stop() xoá thông báo trạng thái hiện tại.
    this.cb.onState('');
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
