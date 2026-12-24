import { act } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import LoginModal from '@/components/LoginModal';
import MarqueeTitle from '@/components/MarqueeTitle';
import RadioApp from '@/components/RadioApp';
import TrackList from '@/components/TrackList';
import type { DiskStatus, Job, PlayMode, Status } from '@/lib/types';
import { click, renderElement, setInputValue, submit } from './helpers';

const hookState = vi.hoisted(() => ({ value: null as unknown }));

vi.mock('@/hooks/useRadio', () => ({
  useRadio: () => hookState.value,
}));

interface RadioState {
  status: Status;
  title: string;
  playing: boolean;
  mode: PlayMode;
  offset: number;
  message: string;
  drift: string;
  loggedIn: boolean;
  loginOpen: boolean;
  tracks: string[];
  disk: DiskStatus | null;
  diskLow: boolean;
  job: Job | null;
  togglePlay: ReturnType<typeof vi.fn>;
  resync: ReturnType<typeof vi.fn>;
  changeMode: ReturnType<typeof vi.fn>;
  nudgeOffset: ReturnType<typeof vi.fn>;
  toggleRadio: ReturnType<typeof vi.fn>;
  radioNext: ReturnType<typeof vi.fn>;
  radioPrev: ReturnType<typeof vi.fn>;
  playTrack: ReturnType<typeof vi.fn>;
  addYouTube: ReturnType<typeof vi.fn>;
  uploadFile: ReturnType<typeof vi.fn>;
  renameTrack: ReturnType<typeof vi.fn>;
  deleteTrack: ReturnType<typeof vi.fn>;
  login: ReturnType<typeof vi.fn>;
  toggleLogin: ReturnType<typeof vi.fn>;
  closeLogin: ReturnType<typeof vi.fn>;
}

function makeState(over: Partial<RadioState> = {}): RadioState {
  return {
    status: { track: '', position: 0, duration: 0, listeners: 0, running: true },
    title: 'MP3 Radio',
    playing: false,
    mode: 'sync',
    offset: 0,
    message: '',
    drift: '',
    loggedIn: false,
    loginOpen: false,
    tracks: [],
    disk: null,
    diskLow: false,
    job: null,
    togglePlay: vi.fn(),
    resync: vi.fn(),
    changeMode: vi.fn(),
    nudgeOffset: vi.fn(),
    toggleRadio: vi.fn(),
    radioNext: vi.fn(),
    radioPrev: vi.fn(),
    playTrack: vi.fn(),
    addYouTube: vi.fn().mockResolvedValue(true),
    uploadFile: vi.fn().mockResolvedValue(true),
    renameTrack: vi.fn(),
    deleteTrack: vi.fn(),
    login: vi.fn().mockResolvedValue(null),
    toggleLogin: vi.fn(),
    closeLogin: vi.fn(),
    ...over,
  };
}

function renderApp(state: RadioState) {
  hookState.value = state;
  return renderElement(<RadioApp />);
}

describe('RadioApp', () => {
  it('ẩn phần quản trị khi chưa đăng nhập', () => {
    const state = makeState({
      tracks: ['a.mp3'],
      title: 'one',
      status: { track: 'a.mp3', position: 1, duration: 10, listeners: 3, running: true },
      message: 'xin chào',
    });
    const view = renderApp(state);
    const el = view.container;

    expect(el.querySelector('#title')?.textContent).toBe('one');
    expect(el.querySelector('#meta')?.textContent).toBe('3 người đang nghe');
    expect(el.querySelector('#state')?.textContent).toBe('xin chào');
    expect(el.querySelector('#radb')).toBeNull();
    expect(el.querySelector('#skip')).toBeNull();
    expect(el.querySelector('#add')).toBeNull();
    expect(el.querySelector('#up')).toBeNull();
    expect(el.querySelector('#logb')?.textContent).toBe('Đăng nhập');
    expect(el.querySelector('#tracks .tr.cur .nm')?.textContent).toBe('a');
    expect(el.querySelector('#tracks .act')).toBeNull();

    click(el.querySelector('#logb')!);
    expect(state.toggleLogin).toHaveBeenCalledTimes(1);
    view.unmount();
  });

  it('hiện điều khiển khi đã đăng nhập và gọi action', () => {
    const state = makeState({
      loggedIn: true,
      tracks: ['a.mp3', 'b.mp3'],
      status: { track: 'b.mp3', position: 1, duration: 10, listeners: 1, running: true },
    });
    const view = renderApp(state);
    const el = view.container;

    expect(el.querySelector('#logb')?.textContent).toBe('Đăng xuất');
    expect(el.querySelector('#radb')?.textContent).toBe('■ Dừng radio');
    click(el.querySelector('#radb')!);
    expect(state.toggleRadio).toHaveBeenCalledTimes(1);

    const skipButtons = el.querySelectorAll('#skip button');
    click(skipButtons[0]);
    click(skipButtons[1]);
    expect(state.radioPrev).toHaveBeenCalledTimes(1);
    expect(state.radioNext).toHaveBeenCalledTimes(1);

    click(el.querySelector('#btn')!);
    expect(state.togglePlay).toHaveBeenCalledTimes(1);

    const resyncButton = Array.from(el.querySelectorAll('.row .pill')).find((b) => b.textContent?.includes('Đồng bộ lại'));
    click(resyncButton!);
    expect(state.resync).toHaveBeenCalledTimes(1);

    const syncBtn = Array.from(el.querySelectorAll('.seg button')).find((b) => b.textContent?.includes('Đồng bộ chính xác'));
    click(syncBtn!);
    expect(state.changeMode).toHaveBeenCalledWith('sync');
    const liveBtn = Array.from(el.querySelectorAll('.seg button')).find((b) => b.textContent === 'Live');
    click(liveBtn!);
    expect(state.changeMode).toHaveBeenCalledWith('live');

    // nudge
    const trimButtons = el.querySelectorAll('.trim button');
    click(trimButtons[0]);
    click(trimButtons[1]);
    expect(state.nudgeOffset.mock.calls).toEqual([[-20], [20]]);

    // đổi tên / xoá / chọn bài trong TrackList
    const rows = el.querySelectorAll('#tracks .tr');
    click(rows[0]);
    expect(state.playTrack).toHaveBeenCalledWith('a.mp3');
    const actButtons = rows[0].querySelectorAll('.act button');
    click(actButtons[0]);
    expect(state.renameTrack).toHaveBeenCalledWith('a.mp3');
    expect(state.playTrack).toHaveBeenCalledTimes(1);
    click(actButtons[1]);
    expect(state.deleteTrack).toHaveBeenCalledWith('a.mp3');
    view.unmount();
  });

  it('form YouTube và upload gửi dữ liệu, xoá input khi thành công', async () => {
    const state = makeState({ loggedIn: true });
    const view = renderApp(state);
    const el = view.container;

    const urlInput = el.querySelector('#add input') as HTMLInputElement;
    setInputValue(urlInput, 'https://youtu.be/abc');
    submit(el.querySelector('#add') as HTMLFormElement);
    await view.flush();
    expect(state.addYouTube).toHaveBeenCalledWith('https://youtu.be/abc');
    expect(urlInput.value).toBe('');

    const file = new File(['x'], 'a.mp3', { type: 'audio/mpeg' });
    const fileInput = el.querySelector('#up input[type="file"]') as HTMLInputElement;
    Object.defineProperty(fileInput, 'files', { value: [file], configurable: true });
    act(() => {
      fileInput.dispatchEvent(new Event('change', { bubbles: true }));
    });
    submit(el.querySelector('#up') as HTMLFormElement);
    await view.flush();
    expect(state.uploadFile).toHaveBeenCalledWith(file);
    view.unmount();
  });

  it('hiển thị ổ đĩa, khoá form khi sắp đầy', () => {
    const disk: DiskStatus = { free: 5 * 1024 ** 3, total: 20 * 1024 ** 3, pct: 75, minfree: 10 * 1024 ** 3 };
    const state = makeState({ loggedIn: true, disk, diskLow: true });
    const view = renderApp(state);
    const el = view.container;

    expect(el.querySelector('#disk')?.className).toBe('low');
    expect(el.querySelector('#disk')?.textContent).toBe(
      'Ổ đĩa: trống 5.00 GB / 20.0 GB (75% đã dùng) — sắp hết chỗ, tạm ngừng nhận bài mới',
    );
    const buttons = Array.from(el.querySelectorAll('#add button, #up button')) as HTMLButtonElement[];
    expect(buttons).toHaveLength(2);
    for (const b of buttons) {
      expect(b.disabled).toBe(true);
      expect(b.title).toBe('Ổ đĩa sắp đầy');
    }
    view.unmount();
  });

  it('không hiện dòng ổ đĩa khi không có disk hoặc total = 0', () => {
    	const view = renderApp(makeState({ disk: null }));
    expect(view.container.querySelector('#disk')?.textContent).toBe('');
    hookState.value = makeState({ disk: { free: 0, total: 0, pct: 0, minfree: 0 } });
    view.rerender(<RadioApp />);
    expect(view.container.querySelector('#disk')?.textContent).toBe('');
    view.unmount();
  });

  it('hiển thị trạng thái job và mode live/sync', () => {
    const job: Job = { id: 1, url: 'https://youtu.be/a', status: 'downloading', progress: 42.4, title: 'My Song' };
    const view = renderApp(makeState({ job, mode: 'live', offset: 20, drift: 'lệch +10 ms' }));
    const el = view.container;
    expect(el.querySelector('#jobs')?.textContent).toBe('My Song — đang tải 42%');
    expect((el.querySelector('.trim') as HTMLElement).style.display).toBe('none');
    expect((el.querySelector('#drift') as HTMLElement).style.display).toBe('none');

    // trạng thái job khác
    const cases: Array<[Job, string]> = [
      [{ id: 2, url: 'u', status: 'queued', progress: 0 }, 'u — đang chờ'],
      [{ id: 3, url: 'u', status: 'done', progress: 100, title: 'T' }, 'T — đã xong'],
      [{ id: 4, url: 'u', status: 'error', progress: 0, title: 'T', error: 'bị chặn' }, 'T — lỗi (bị chặn)'],
    ];
    for (const [j, text] of cases) {
      hookState.value = makeState({ job: j });
      view.rerender(<RadioApp />);
      expect(el.querySelector('#jobs')?.textContent).toBe(text);
    }

    // job null
    hookState.value = makeState({ job: null, mode: 'sync', offset: -20, drift: 'lệch -10 ms' });
    view.rerender(<RadioApp />);
    expect(el.querySelector('#jobs')?.textContent).toBe('');
    expect((el.querySelector('.trim') as HTMLElement).style.display).toBe('flex');
    expect((el.querySelector('#drift') as HTMLElement).style.display).toBe('block');
    expect(el.querySelector('#off')?.textContent).toBe('-20 ms');
    expect(el.querySelector('#drift')?.textContent).toBe('lệch -10 ms');
    expect(el.querySelector('.seg .sel')?.textContent).toBe('Đồng bộ chính xác');

    // radio dừng + đang phát
    hookState.value = makeState({ loggedIn: true, status: { track: '', position: 0, duration: 0, listeners: 0, running: false }, playing: true });
    view.rerender(<RadioApp />);
    expect(el.querySelector('#radb')?.textContent).toBe('▶ Bật radio');
    expect(el.querySelector('#live')?.className).toBe('live on');
    view.unmount();
  });

  it('mở LoginModal khi loginOpen = true', () => {
    const state = makeState({ loginOpen: true });
    const view = renderApp(state);
    expect(view.container.querySelector('#login')).not.toBeNull();
    view.unmount();
  });
});

describe('LoginModal', () => {
  it('gửi username đã trim và password, hiển thị lỗi trả về', async () => {
    const onLogin = vi.fn().mockResolvedValue('sai USN hoặc PASS');
    const onClose = vi.fn();
    const view = renderElement(<LoginModal onLogin={onLogin} onClose={onClose} />);
    const inputs = view.container.querySelectorAll('input');
    setInputValue(inputs[0], '  admin  ');
    setInputValue(inputs[1], 'secret');
    submit(view.container.querySelector('form')!);
    await view.flush();

    expect(onLogin).toHaveBeenCalledWith('admin', 'secret');
    expect(view.container.querySelector('.err')?.textContent).toBe('sai USN hoặc PASS');

    onLogin.mockResolvedValueOnce(null);
    submit(view.container.querySelector('form')!);
    await view.flush();
    expect(view.container.querySelector('.err')?.textContent).toBe('');

    click(view.container.querySelector('.cancel')!);
    expect(onClose).toHaveBeenCalledTimes(1);
    view.unmount();
  });
});

describe('TrackList', () => {
  function baseProps(over: Partial<Parameters<typeof TrackList>[0]> = {}) {
    return {
      tracks: ['a.mp3', 'b.mp3'],
      activeTrack: '',
      loggedIn: false,
      onPlay: vi.fn(),
      onRename: vi.fn(),
      onDelete: vi.fn(),
      ...over,
    };
  }

  it('hiển thị rỗng và danh sách tên bỏ .mp3', () => {
    const empty = renderElement(<TrackList {...baseProps({ tracks: [] })} />);
    expect(empty.container.querySelector('#thead')?.textContent).toBe('Bài đang có (0)');
    expect(empty.container.querySelector('.empty')?.textContent).toBe('Chưa có bài nào');
    empty.unmount();

    const view = renderElement(<TrackList {...baseProps()} />);
    expect(view.container.querySelector('#thead')?.textContent).toBe('Bài đang có (2)');
    const names = Array.from(view.container.querySelectorAll('.nm')).map((n) => n.textContent);
    expect(names).toEqual(['a', 'b']);
    view.unmount();
  });

  it('chưa đăng nhập thì không click được và không có nút sửa/xoá', () => {
    const props = baseProps();
    const view = renderElement(<TrackList {...props} />);
    const row = view.container.querySelector('.tr') as HTMLElement;
    expect(row.className).toBe('tr');
    expect(row.getAttribute('title')).toBeNull();
    expect(row.querySelector('.act')).toBeNull();
    click(row);
    expect(props.onPlay).not.toHaveBeenCalled();
    view.unmount();
  });

  it('đã đăng nhập: chọn bài, đổi tên, xoá và tô bài đang phát', () => {
    const props = baseProps({ loggedIn: true, activeTrack: 'b.mp3' });
    const view = renderElement(<TrackList {...props} />);
    const rows = view.container.querySelectorAll('.tr');
    expect((rows[0] as HTMLElement).className).toBe('tr playable');
    expect((rows[1] as HTMLElement).className).toBe('tr playable cur');
    expect((rows[0] as HTMLElement).title).toBe('Phát bài này');

    click(rows[0]);
    expect(props.onPlay).toHaveBeenCalledWith('a.mp3');

    const actButtons = rows[1].querySelectorAll('.act button');
    click(actButtons[0]);
    expect(props.onRename).toHaveBeenCalledWith('b.mp3');
    expect(props.onPlay).toHaveBeenCalledTimes(1);
    click(actButtons[1]);
    expect(props.onDelete).toHaveBeenCalledWith('b.mp3');
    expect(props.onPlay).toHaveBeenCalledTimes(1);
    view.unmount();
  });

  it('cuộn tới bài đang phát khi nằm ngoài vùng nhìn thấy', () => {
    const scrollTo = vi.fn();
    const props = baseProps();
    const view = renderElement(<TrackList {...props} />);
    const list = view.container.querySelector('#tlist') as HTMLElement;
    const hit = view.container.querySelector('[data-name="b.mp3"]') as HTMLElement;
    list.scrollTo = scrollTo;
    Object.defineProperty(list, 'scrollTop', { value: 0, configurable: true });
    Object.defineProperty(list, 'clientHeight', { value: 100, configurable: true });
    Object.defineProperty(hit, 'offsetTop', { value: 300, configurable: true });
    Object.defineProperty(hit, 'offsetHeight', { value: 20, configurable: true });

    view.rerender(<TrackList {...props} activeTrack="b.mp3" />);
    expect(scrollTo).toHaveBeenCalledWith({ top: 260, behavior: 'smooth' });

    scrollTo.mockClear();
    Object.defineProperty(hit, 'offsetTop', { value: 10, configurable: true });
    view.rerender(<TrackList {...props} activeTrack="b.mp3" loggedIn />);
    expect(scrollTo).not.toHaveBeenCalled();
    view.unmount();
  });
});

describe('MarqueeTitle', () => {
  class FakeResizeObserver {
    static instances: FakeResizeObserver[] = [];
    observed: Element[] = [];
    disconnected = false;
    constructor(public callback: ResizeObserverCallback) {
      FakeResizeObserver.instances.push(this);
    }
    observe(el: Element) {
      this.observed.push(el);
    }
    unobserve() {}
    disconnect() {
      this.disconnected = true;
    }
  }

  beforeEach(() => {
    FakeResizeObserver.instances = [];
    vi.stubGlobal('ResizeObserver', FakeResizeObserver);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('chữ ngắn thì không chạy marquee, chữ dài thì chạy và tính thời lượng', () => {
    const view = renderElement(<MarqueeTitle text="ngắn" />);
    const box = view.container.querySelector('#title') as HTMLElement;
    const tx = view.container.querySelector('#ttext') as HTMLElement;
    expect(box.className).toBe('');
    expect(tx.style.animation).toBe('');

    Object.defineProperty(box, 'clientWidth', { value: 200, configurable: true });
    Object.defineProperty(tx, 'scrollWidth', { value: 500, configurable: true });
    view.rerender(<MarqueeTitle text="một cái tên rất dài" />);
    expect(box.className).toBe('marquee');
    		expect(tx.style.animation).toContain('marq');
    expect(tx.style.animation).toContain('linear infinite');
    const duration = parseFloat(tx.style.animation.match(/([\d.]+)s/)?.[1] ?? '');
    expect(duration).toBeCloseTo(12.7273, 3);
    expect(tx.style.getPropertyValue('--from')).toBe('200px');
    expect(tx.style.getPropertyValue('--to')).toBe('-500px');

    // ResizeObserver đo lại khi kích thước đổi
    Object.defineProperty(tx, 'scrollWidth', { value: 210, configurable: true });
    act(() => {
      FakeResizeObserver.instances[0].callback([], FakeResizeObserver.instances[0] as unknown as ResizeObserver);
    });
    expect(box.className).toBe('marquee');

    // đổi lại chữ ngắn -> tắt marquee
    Object.defineProperty(tx, 'scrollWidth', { value: 100, configurable: true });
    view.rerender(<MarqueeTitle text="ngắn" />);
    expect(box.className).toBe('');
    expect(tx.style.animation).toBe('');

    const observer = FakeResizeObserver.instances.at(-1)!;
    expect(observer.observed).toContain(box);
    view.unmount();
    expect(observer.disconnected).toBe(true);
  });

  it('thời lượng tối thiểu 4 giây khi chênh lệch nhỏ', () => {
    const view = renderElement(<MarqueeTitle text="A" />);
    const box = view.container.querySelector('#title') as HTMLElement;
    const tx = view.container.querySelector('#ttext') as HTMLElement;
    Object.defineProperty(box, 'clientWidth', { value: 50, configurable: true });
    Object.defineProperty(tx, 'scrollWidth', { value: 60, configurable: true });
    view.rerender(<MarqueeTitle text="AB" />);
    		expect(tx.style.animation).toContain('marq');
    expect(tx.style.animation).toContain('linear infinite');
    const duration = parseFloat(tx.style.animation.match(/([\d.]+)s/)?.[1] ?? '');
    expect(duration).toBe(4);
    expect(tx.style.getPropertyValue('--from')).toBe('50px');
    expect(tx.style.getPropertyValue('--to')).toBe('-60px');
    view.unmount();
  });
});
