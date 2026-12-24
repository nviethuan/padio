'use client';

import { useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { useRadio } from '@/hooks/useRadio';
import type { Job, JobStatus } from '@/lib/types';
import LoginModal from './LoginModal';
import MarqueeTitle from './MarqueeTitle';
import TrackList from './TrackList';

const PLAY_ICON = (
  <svg viewBox="0 0 24 24" fill="currentColor">
    <path d="M8 5v14l11-7z" />
  </svg>
);
const STOP_ICON = (
  <svg viewBox="0 0 24 24" fill="currentColor">
    <rect x="6" y="6" width="12" height="12" rx="2" />
  </svg>
);

const JOB_LABEL: Record<JobStatus, string> = {
  queued: 'đang chờ',
  downloading: 'đang tải',
  done: 'đã xong',
  error: 'lỗi',
};

function jobText(job: Job | null): string {
  if (!job) return '';
  let st = JOB_LABEL[job.status] ?? job.status;
  if (job.status === 'downloading') st += ' ' + Math.round(job.progress || 0) + '%';
  return (job.title || job.url) + ' — ' + st + (job.error ? ' (' + job.error + ')' : '');
}

function fmtSize(bytes: number): string {
  const g = bytes / 1073741824;
  return (g >= 10 ? g.toFixed(1) : g.toFixed(2)) + ' GB';
}

export default function RadioApp() {
  const r = useRadio();
  const [url, setUrl] = useState('');
  const [file, setFile] = useState<File | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  const submitAdd = async (e: FormEvent) => {
    e.preventDefault();
    const ok = await r.addYouTube(url);
    if (ok) setUrl('');
  };

  const submitUpload = async (e: FormEvent) => {
    e.preventDefault();
    if (!file) return;
    const ok = await r.uploadFile(file);
    if (ok) {
      setFile(null);
      if (fileRef.current) fileRef.current.value = '';
    }
  };

  const disk = r.disk;
  const diskText =
    disk && disk.total
      ? 'Ổ đĩa: trống ' +
        fmtSize(disk.free) +
        ' / ' +
        fmtSize(disk.total) +
        ' (' +
        Math.round(disk.pct) +
        '% đã dùng)' +
        (r.diskLow ? ' — sắp hết chỗ, tạm ngừng nhận bài mới' : '')
      : '';

  return (
    <>
      <div id="app">
        <div className="top">
          <div className={'live' + (r.playing ? ' on' : '')} id="live">
            <span className="dot" />
            <span>TRỰC TIẾP</span>
          </div>
          <div id="meta">{r.status.listeners} người đang nghe</div>
          {r.loggedIn && (
            <button id="radb" className="minb" onClick={() => void r.toggleRadio()}>
              {r.status.running ? '■ Dừng radio' : '▶ Bật radio'}
            </button>
          )}
          <button id="logb" className="minb" onClick={r.toggleLogin}>
            {r.loggedIn ? 'Đăng xuất' : 'Đăng nhập'}
          </button>
        </div>

        <MarqueeTitle text={r.title} />

        <button id="btn" aria-label="Phát / dừng" onClick={r.togglePlay}>
          {r.playing ? STOP_ICON : PLAY_ICON}
        </button>

        <div id="state">{r.message}</div>

        {r.loggedIn && (
          <div className="row" id="skip">
            <button className="pill" title="Bài trước" onClick={r.radioPrev}>
              ⏮
            </button>
            <button className="pill" title="Bài sau" onClick={r.radioNext}>
              ⏭
            </button>
          </div>
        )}

        <div className="row">
          <button className="pill" onClick={r.resync}>
            ⟳ Đồng bộ lại
          </button>
          <div className="seg">
            <button className={r.mode === 'sync' ? 'sel' : ''} onClick={() => r.changeMode('sync')}>
              Đồng bộ chính xác
            </button>
            <button className={r.mode === 'live' ? 'sel' : ''} onClick={() => r.changeMode('live')}>
              Live
            </button>
          </div>
        </div>

        <div className="trim" style={{ display: r.mode === 'sync' ? 'flex' : 'none' }}>
          <span>Bù trễ thiết bị</span>
          <button onClick={() => r.nudgeOffset(-20)}>−</button>
          <b id="off">{(r.offset > 0 ? '+' : '') + r.offset} ms</b>
          <button onClick={() => r.nudgeOffset(20)}>+</button>
        </div>

        <div id="drift" style={{ display: r.mode === 'sync' ? 'block' : 'none' }}>
          {r.drift}
        </div>

        {r.loggedIn && (
          <>
            <form id="add" onSubmit={(e) => void submitAdd(e)}>
              <input
                type="url"
                placeholder="Dán link YouTube..."
                autoComplete="off"
                value={url}
                onChange={(e) => setUrl(e.target.value)}
              />
              <button type="submit" disabled={r.diskLow} title={r.diskLow ? 'Ổ đĩa sắp đầy' : undefined}>
                Thêm vào radio
              </button>
            </form>
            <form id="up" onSubmit={(e) => void submitUpload(e)}>
              <input
                ref={fileRef}
                type="file"
                accept=".mp3,audio/mpeg"
                onChange={(e) => setFile(e.target.files?.[0] ?? null)}
              />
              <button type="submit" disabled={r.diskLow} title={r.diskLow ? 'Ổ đĩa sắp đầy' : undefined}>
                Tải MP3 lên
              </button>
            </form>
          </>
        )}

        <div id="jobs">{jobText(r.job)}</div>

        <TrackList
          tracks={r.tracks}
          activeTrack={r.status.track}
          loggedIn={r.loggedIn}
          onPlay={r.playTrack}
          onRename={(name) => void r.renameTrack(name)}
          onDelete={(name) => void r.deleteTrack(name)}
        />

        <div id="disk" className={r.diskLow ? 'low' : undefined}>
          {diskText}
        </div>
      </div>

      {r.loginOpen && <LoginModal onLogin={r.login} onClose={r.closeLogin} />}
    </>
  );
}
