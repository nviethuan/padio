import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ReconnectingSocket } from '@/lib/socket';

class FakeWebSocket {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSING = 2;
  static readonly CLOSED = 3;
  static instances: FakeWebSocket[] = [];
  static throwOnConstruct = false;
  static throwOnSend = false;

  url: string;
  readyState = FakeWebSocket.CONNECTING;
  sent: string[] = [];
  closed = false;
  onopen: ((event: Event) => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;

  constructor(url: string) {
    if (FakeWebSocket.throwOnConstruct) throw new Error('khong tao duoc');
    this.url = url;
    FakeWebSocket.instances.push(this);
  }

  send(data: string) {
    if (FakeWebSocket.throwOnSend) throw new Error('gui loi');
    this.sent.push(data);
  }

  close() {
    this.closed = true;
    this.readyState = FakeWebSocket.CLOSED;
  }

  // --- helper cho test ---
  open() {
    this.readyState = FakeWebSocket.OPEN;
    this.onopen?.(new Event('open'));
  }

  receive(data: unknown) {
    this.onmessage?.({ data } as MessageEvent);
  }

  serverClose() {
    this.readyState = FakeWebSocket.CLOSED;
    this.onclose?.({} as CloseEvent);
  }

  fail() {
    this.onerror?.(new Event('error'));
  }
}

beforeEach(() => {
  FakeWebSocket.instances = [];
  FakeWebSocket.throwOnConstruct = false;
  FakeWebSocket.throwOnSend = false;
  vi.stubGlobal('WebSocket', FakeWebSocket);
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('ReconnectingSocket', () => {
  it('mở kết nối, báo open và chuyển message dạng chuỗi', () => {
    const messages: string[] = [];
    const opens: boolean[] = [];
    const sock = new ReconnectingSocket(
      'ws://test/status',
      (raw) => messages.push(raw),
      (open) => opens.push(open),
    );
    sock.start();
    expect(FakeWebSocket.instances).toHaveLength(1);
    const ws = FakeWebSocket.instances[0];
    expect(ws.url).toBe('ws://test/status');
    expect(sock.isOpen()).toBe(false);

    ws.open();
    expect(opens).toEqual([true]);
    expect(sock.isOpen()).toBe(true);

    ws.receive('hello');
    ws.receive(42);
    expect(messages).toEqual(['hello', '42']);
  });

  it('send chỉ gửi khi đang mở và trả về false khi lỗi', () => {
    const sock = new ReconnectingSocket('ws://test', () => {});
    sock.start();
    const ws = FakeWebSocket.instances[0];

    expect(sock.send('a')).toBe(false);
    expect(sock.isOpen()).toBe(false);

    ws.open();
    expect(sock.send('a')).toBe(true);
    expect(ws.sent).toEqual(['a']);

    FakeWebSocket.throwOnSend = true;
    expect(sock.send('b')).toBe(false);
  });

  it('stop đóng kết nối, bỏ handler và không tự nối lại', () => {
    vi.useFakeTimers();
    const opens: boolean[] = [];
    const sock = new ReconnectingSocket('ws://test', () => {}, (open) => opens.push(open));
    sock.start();
    const ws = FakeWebSocket.instances[0];
    ws.open();

    sock.stop();
    expect(ws.closed).toBe(true);
    expect(ws.onopen).toBeNull();
    expect(ws.onmessage).toBeNull();
    expect(ws.onclose).toBeNull();
    expect(ws.onerror).toBeNull();
    expect(sock.isOpen()).toBe(false);
    expect(sock.send('a')).toBe(false);

    vi.advanceTimersByTime(5000);
    expect(FakeWebSocket.instances).toHaveLength(1);

    // gọi onclose cũ không còn tác dụng
    vi.advanceTimersByTime(1000);
    expect(opens).toEqual([true]);
  });

  it('tự nối lại sau 1 giây khi bị đóng', () => {
    vi.useFakeTimers();
    const opens: boolean[] = [];
    const sock = new ReconnectingSocket('ws://test', () => {}, (open) => opens.push(open));
    sock.start();
    const ws1 = FakeWebSocket.instances[0];
    ws1.open();

    ws1.serverClose();
    expect(opens).toEqual([true, false]);
    expect(sock.isOpen()).toBe(false);

    vi.advanceTimersByTime(999);
    expect(FakeWebSocket.instances).toHaveLength(1);
    vi.advanceTimersByTime(1);
    expect(FakeWebSocket.instances).toHaveLength(2);

    const ws2 = FakeWebSocket.instances[1];
    expect(ws2.url).toBe('ws://test');
    ws2.open();
    expect(sock.isOpen()).toBe(true);
    expect(opens).toEqual([true, false, true]);
  });

  it('stop khi đang chờ nối lại thì không tạo kết nối mới', () => {
    vi.useFakeTimers();
    const sock = new ReconnectingSocket('ws://test', () => {});
    sock.start();
    FakeWebSocket.instances[0].serverClose();
    sock.stop();
    vi.advanceTimersByTime(5000);
    expect(FakeWebSocket.instances).toHaveLength(1);
  });

  it('lỗi WebSocket sẽ đóng kết nối', () => {
    const sock = new ReconnectingSocket('ws://test', () => {});
    sock.start();
    const ws = FakeWebSocket.instances[0];
    ws.open();
    ws.fail();
    expect(ws.closed).toBe(true);
  });

  it('tạo WebSocket lỗi thì hẹn nối lại sau 1 giây', () => {
    vi.useFakeTimers();
    FakeWebSocket.throwOnConstruct = true;
    const sock = new ReconnectingSocket('ws://test', () => {});
    sock.start();
    expect(FakeWebSocket.instances).toHaveLength(0);

    FakeWebSocket.throwOnConstruct = false;
    vi.advanceTimersByTime(1000);
    expect(FakeWebSocket.instances).toHaveLength(1);
  });

  it('stop khi chưa có kết nối huỷ hẹn nối lại', () => {
    vi.useFakeTimers();
    FakeWebSocket.throwOnConstruct = true;
    const sock = new ReconnectingSocket('ws://test', () => {});
    sock.start();
    sock.stop();
    FakeWebSocket.throwOnConstruct = false;
    vi.advanceTimersByTime(5000);
    expect(FakeWebSocket.instances).toHaveLength(0);
  });

  it('không cần callback onOpenChange', () => {
    const sock = new ReconnectingSocket('ws://test', () => {});
    sock.start();
    const ws = FakeWebSocket.instances[0];
    expect(() => ws.open()).not.toThrow();
    expect(() => ws.serverClose()).not.toThrow();
  });

  it('start lại sau stop tạo kết nối mới', () => {
    const sock = new ReconnectingSocket('ws://test', () => {});
    sock.start();
    sock.stop();
    sock.start();
    expect(FakeWebSocket.instances).toHaveLength(2);
  });
});
