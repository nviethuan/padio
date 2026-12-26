'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError, wsUrl } from '@/lib/api';
import { RadioEngine } from '@/lib/audio-engine';
import { ReconnectingSocket } from '@/lib/socket';
import type { DiskStatus, Job, LibrarySnapshot, PlayMode, Status } from '@/lib/types';

interface PingWaiter {
  t0: number;
  resolve: (v: { r: Status; rtt: number; t1: number }) => void;
  reject: (e: Error) => void;
  timer: ReturnType<typeof setTimeout>;
}

const INITIAL_STATUS: Status = {
  track: '',
  position: 0,
  duration: 0,
  listeners: 0,
  running: true,
};

function errorText(err: unknown, fallback: string): string {
  if (err instanceof Error && err.message) return err.message;
  return fallback;
}

export function useRadio() {
  const [status, setStatus] = useState<Status>(INITIAL_STATUS);
  const [statusReady, setStatusReady] = useState(false);
  const [playing, setPlaying] = useState(false);
  const [mode, setMode] = useState<PlayMode>('sync');
  const [offset, setOffset] = useState(0);
  const [message, setMessage] = useState('');
  const [drift, setDrift] = useState('');
  const [loggedIn, setLoggedIn] = useState(false);
  const [loginOpen, setLoginOpen] = useState(false);
  const [tracks, setTracks] = useState<string[]>([]);
  const [disk, setDisk] = useState<DiskStatus | null>(null);
  const [job, setJob] = useState<Job | null>(null);

  const engineRef = useRef<RadioEngine | null>(null);
  const statusSockRef = useRef<ReconnectingSocket | null>(null);
  const librarySockRef = useRef<ReconnectingSocket | null>(null);
  const jobsSockRef = useRef<ReconnectingSocket | null>(null);
  const waitersRef = useRef<PingWaiter[]>([]);

  const failWaiters = useCallback(() => {
    const list = waitersRef.current;
    waitersRef.current = [];
    for (const w of list) {
      clearTimeout(w.timer);
      w.reject(new Error('ws closed'));
    }
  }, []);

  // Đo độ trễ mạng (kiểu NTP đơn giản): gửi 'ping', chờ bản tin trả lời.
  const ping = useCallback((): Promise<{ r: Status; rtt: number; t1: number }> => {
    return new Promise((resolve, reject) => {
      const sock = statusSockRef.current;
      if (!sock || !sock.isOpen()) {
        reject(new Error('ws chưa nối'));
        return;
      }
      const w: PingWaiter = {
        t0: performance.now(),
        resolve,
        reject,
        timer: setTimeout(() => {
          const i = waitersRef.current.indexOf(w);
          if (i >= 0) {
            waitersRef.current.splice(i, 1);
            reject(new Error('timeout'));
          }
        }, 4000),
      };
      waitersRef.current.push(w);
      if (!sock.send('ping')) failWaiters();
    });
  }, [failWaiters]);

  const pollOnce = useCallback(() => {
    ping()
      .then(({ r, rtt, t1 }) => {
        setStatus(r);
        engineRef.current?.handleStatus(r, rtt, t1, true);
      })
      .catch(() => {});
  }, [ping]);

  // Tạo engine audio (chỉ ở client).
  useEffect(() => {
    const engine = new RadioEngine(
      {
        onPlaying: setPlaying,
        onState: setMessage,
        onDrift: setDrift,
        onMode: setMode,
        onOffset: setOffset,
      },
      ping,
    );
    engineRef.current = engine;
    return () => {
      engine.destroy();
      engineRef.current = null;
    };
  }, [ping]);

  // Kết nối WebSocket: status, library, jobs.
  useEffect(() => {
    const statusSock = new ReconnectingSocket(
      wsUrl('/api/v1/ws/status'),
      (raw) => {
        let r: Status;
        try {
          r = JSON.parse(raw) as Status;
        } catch {
          return;
        }
        const t1 = performance.now();
        if (r.pong) {
          const w = waitersRef.current.shift();
          if (w) {
            clearTimeout(w.timer);
            w.resolve({ r, rtt: t1 - w.t0, t1 });
          }
          return;
        }
        setStatusReady(true);
        setStatus(r);
        engineRef.current?.handleStatus(r, 0, t1, false);
      },
      (open) => {
        if (!open) failWaiters();
      },
    );
    statusSockRef.current = statusSock;
    statusSock.start();

    const librarySock = new ReconnectingSocket(wsUrl('/api/v1/ws/library'), (raw) => {
      try {
        const snap = JSON.parse(raw) as LibrarySnapshot;
        setTracks(Array.isArray(snap.tracks) ? snap.tracks : []);
        setDisk(snap.disk ?? null);
      } catch {
        // bỏ qua bản tin lỗi
      }
    });
    librarySockRef.current = librarySock;
    librarySock.start();

    const jobsSock = new ReconnectingSocket(wsUrl('/api/v1/ws/jobs'), (raw) => {
      try {
        const list = JSON.parse(raw) as Job[];
        setJob(Array.isArray(list) && list.length ? list[0] : null);
      } catch {
        // bỏ qua bản tin lỗi
      }
    });
    jobsSockRef.current = jobsSock;
    jobsSock.start();

    return () => {
      statusSock.stop();
      librarySock.stop();
      jobsSock.stop();
      statusSockRef.current = null;
      librarySockRef.current = null;
      jobsSockRef.current = null;
      failWaiters();
    };
  }, [failWaiters]);

  // Đo trạng thái định kỳ.
  useEffect(() => {
    void pollOnce();
    const id = setInterval(pollOnce, 1500);
    return () => clearInterval(id);
  }, [pollOnce]);

  // Trước khi iOS đóng băng trang khi khóa màn hình, engine chuyển sync sang
  // stream liên tục để không phải thay source đúng lúc bài kết thúc.
  useEffect(() => {
    const onVisibilityChange = () => {
      engineRef.current?.handleVisibilityChange(document.hidden);
      if (!document.hidden) pollOnce();
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => document.removeEventListener('visibilitychange', onVisibilityChange);
  }, [pollOnce]);

  const checkMe = useCallback(async () => {
    try {
      const r = await api.me();
      setLoggedIn(!!r.loggedIn);
    } catch {
      setLoggedIn(false);
    }
  }, []);

  useEffect(() => {
    void checkMe();
  }, [checkMe]);

  const applyLibrary = useCallback((snap: LibrarySnapshot) => {
    setTracks(Array.isArray(snap.tracks) ? snap.tracks : []);
    setDisk(snap.disk ?? null);
  }, []);

  const refreshLibrary = useCallback(() => {
    if (librarySockRef.current?.send('ping')) return;
    api.library().then(applyLibrary).catch(() => {});
  }, [applyLibrary]);

  const refreshJobs = useCallback(() => {
    if (jobsSockRef.current?.send('ping')) return;
    api
      .jobs()
      .then((list) => setJob(Array.isArray(list) && list.length ? list[0] : null))
      .catch(() => {});
  }, []);

  const closeLogin = useCallback(() => setLoginOpen(false), []);

  const login = useCallback(
    async (username: string, password: string): Promise<string | null> => {
      try {
        await api.login(username, password);
        setLoginOpen(false);
        await checkMe();
        refreshLibrary();
        refreshJobs();
        return null;
      } catch (err) {
        return errorText(err, 'Không đăng nhập được');
      }
    },
    [checkMe, refreshLibrary, refreshJobs],
  );

  const logout = useCallback(async () => {
    try {
      await api.logout();
    } catch {
      // vẫn đăng xuất ở client
    }
    await checkMe();
  }, [checkMe]);

  const toggleLogin = useCallback(() => {
    if (loggedIn) void logout();
    else setLoginOpen(true);
  }, [loggedIn, logout]);

  // Điều khiển phát: bài trước / bài sau / chọn bài (cần đăng nhập).
  const radioControl = useCallback(
    async (action: 'next' | 'prev' | 'play', name?: string) => {
      try {
        if (action === 'next') await api.radioNext();
        else if (action === 'prev') await api.radioPrev();
        else await api.radioPlay(name ?? '');
        setMessage('');
        setStatus((s) => ({ ...s, running: true }));
        void engineRef.current?.afterJump();
        pollOnce();
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          setLoginOpen(true);
          return;
        }
        setMessage(errorText(err, 'Không đổi được bài'));
      }
    },
    [pollOnce],
  );

  // Màn hình khoá: play/pause cho mọi người; next/prev chỉ khi đã đăng nhập.
  useEffect(() => {
    if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return;
    const ms = navigator.mediaSession;
    const start = () => engineRef.current?.start();
    const stop = () => engineRef.current?.stop();
    try {
      ms.setActionHandler('play', start);
      ms.setActionHandler('pause', stop);
      ms.setActionHandler('stop', stop);
      ms.setActionHandler(
        'nexttrack',
        loggedIn
          ? () => {
              void radioControl('next');
            }
          : null,
      );
      ms.setActionHandler(
        'previoustrack',
        loggedIn
          ? () => {
              void radioControl('prev');
            }
          : null,
      );
    } catch {
      // trình duyệt không hỗ trợ đủ action
    }
    return () => {
      try {
        ms.setActionHandler('play', null);
        ms.setActionHandler('pause', null);
        ms.setActionHandler('stop', null);
        ms.setActionHandler('nexttrack', null);
        ms.setActionHandler('previoustrack', null);
      } catch {
        // bỏ qua
      }
    };
  }, [loggedIn, radioControl]);

  const title = statusReady
    ? status.track
      ? status.track.replace(/\.mp3$/i, '')
      : status.running === false
        ? 'Radio đang dừng'
        : '(chưa có bài)'
    : 'MP3 Radio';

  useEffect(() => {
    if (typeof navigator === 'undefined' || !('mediaSession' in navigator)) return;
    if (typeof MediaMetadata === 'undefined') return;
    try {
      navigator.mediaSession.metadata = new MediaMetadata({ title, artist: 'MP3 Radio' });
    } catch {
      // bỏ qua
    }
  }, [title]);

  const togglePlay = useCallback(() => {
    const engine = engineRef.current;
    if (!engine) return;
    if (playing) engine.stop();
    else engine.start();
  }, [playing]);

  const resync = useCallback(() => {
    engineRef.current?.start();
  }, []);

  const changeMode = useCallback((m: PlayMode) => {
    engineRef.current?.setMode(m);
  }, []);

  const nudgeOffset = useCallback((delta: number) => {
    engineRef.current?.nudge(delta);
  }, []);

  const toggleRadio = useCallback(async () => {
    const stopping = status.running;
    try {
      const res = stopping ? await api.radioStop() : await api.radioStart();
      setStatus((s) => ({ ...s, running: res.running }));
      if (!res.running) {
        engineRef.current?.stop();
        setMessage('Radio đã dừng');
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        setLoginOpen(true);
        return;
      }
      setMessage(errorText(err, 'Không đổi được trạng thái radio'));
    }
  }, [status.running]);

  const addYouTube = useCallback(
    async (rawUrl: string): Promise<boolean> => {
      const link = rawUrl.trim();
      if (!link) return false;
      setMessage('Đang gửi link...');
      try {
        await api.addDownload(link);
        setMessage('Đã nhận link, đang tải...');
        refreshJobs();
        return true;
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          setMessage('Cần đăng nhập');
          setLoginOpen(true);
          return false;
        }
        setMessage(errorText(err, 'Không thêm được link'));
        return false;
      }
    },
    [refreshJobs],
  );

  const uploadFile = useCallback(
    async (file: File): Promise<boolean> => {
      setMessage('Đang tải file lên...');
      try {
        const res = await api.uploadTrack(file);
        setMessage('Đã tải lên: ' + res.name);
        refreshLibrary();
        return true;
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          setMessage('Cần đăng nhập');
          setLoginOpen(true);
          return false;
        }
        setMessage(errorText(err, 'Không tải lên được'));
        return false;
      }
    },
    [refreshLibrary],
  );

  const renameTrack = useCallback(
    async (name: string) => {
      const value = window.prompt('Tên bài mới', name.replace(/\.mp3$/i, ''));
      if (value === null) return;
      const newName = value.trim();
      if (!newName) return;
      try {
        await api.renameTrack(name, newName);
        refreshLibrary();
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          setLoginOpen(true);
          return;
        }
        window.alert(errorText(err, 'Không đổi tên được'));
      }
    },
    [refreshLibrary],
  );

  const deleteTrack = useCallback(
    async (name: string) => {
      if (!window.confirm('Xoá bài "' + name.replace(/\.mp3$/i, '') + '" ?')) return;
      try {
        await api.deleteTrack(name);
        refreshLibrary();
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          setLoginOpen(true);
          return;
        }
        window.alert(errorText(err, 'Không xoá được'));
      }
    },
    [refreshLibrary],
  );

  const playTrack = useCallback(
    (name: string) => {
      void radioControl('play', name);
    },
    [radioControl],
  );

  const radioNext = useCallback(() => {
    void radioControl('next');
  }, [radioControl]);

  const radioPrev = useCallback(() => {
    void radioControl('prev');
  }, [radioControl]);

  const diskLow = !!disk && disk.minfree > 0 && disk.free < disk.minfree;

  return {
    status,
    title,
    playing,
    mode,
    offset,
    message,
    drift,
    loggedIn,
    loginOpen,
    tracks,
    disk,
    diskLow,
    job,
    togglePlay,
    resync,
    changeMode,
    nudgeOffset,
    toggleRadio,
    radioNext,
    radioPrev,
    playTrack,
    addYouTube,
    uploadFile,
    renameTrack,
    deleteTrack,
    login,
    toggleLogin,
    closeLogin,
  };
}
