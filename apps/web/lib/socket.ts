// WebSocket tự nối lại sau 1 giây khi bị đóng.

export class ReconnectingSocket {
  private ws: WebSocket | null = null;
  private stopped = false;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private readonly url: string;
  private readonly onMessage: (raw: string) => void;
  private readonly onOpenChange?: (open: boolean) => void;

  constructor(url: string, onMessage: (raw: string) => void, onOpenChange?: (open: boolean) => void) {
    this.url = url;
    this.onMessage = onMessage;
    this.onOpenChange = onOpenChange;
  }

  start(): void {
    this.stopped = false;
    this.open();
  }

  private open(): void {
    if (this.stopped) return;
    let ws: WebSocket;
    try {
      ws = new WebSocket(this.url);
    } catch {
      this.scheduleReconnect();
      return;
    }
    this.ws = ws;
    ws.onopen = () => {
      this.onOpenChange?.(true);
    };
    ws.onmessage = (event) => {
      this.onMessage(String(event.data));
    };
    ws.onclose = () => {
      if (this.ws === ws) this.ws = null;
      this.onOpenChange?.(false);
      this.scheduleReconnect();
    };
    ws.onerror = () => {
      try {
        ws.close();
      } catch {
        // bỏ qua
      }
    };
  }

  private scheduleReconnect(): void {
    if (this.stopped) return;
    if (this.timer) clearTimeout(this.timer);
    this.timer = setTimeout(() => {
      this.timer = null;
      this.open();
    }, 1000);
  }

  isOpen(): boolean {
    return !!this.ws && this.ws.readyState === WebSocket.OPEN;
  }

  send(data: string): boolean {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return false;
    try {
      this.ws.send(data);
      return true;
    } catch {
      return false;
    }
  }

  stop(): void {
    this.stopped = true;
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
    const ws = this.ws;
    this.ws = null;
    if (ws) {
      ws.onopen = null;
      ws.onmessage = null;
      ws.onclose = null;
      ws.onerror = null;
      try {
        ws.close();
      } catch {
        // bỏ qua
      }
    }
  }
}
