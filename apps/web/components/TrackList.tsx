'use client';

import { useEffect, useRef } from 'react';

interface Props {
  tracks: string[];
  activeTrack: string;
  loggedIn: boolean;
  onPlay: (name: string) => void;
  onRename: (name: string) => void;
  onDelete: (name: string) => void;
}

export default function TrackList({ tracks, activeTrack, loggedIn, onPlay, onRename, onDelete }: Props) {
  const listRef = useRef<HTMLDivElement>(null);

  // Tô đậm bài đang phát; nếu bài đó ngoài vùng nhìn thấy thì cuộn tới.
  useEffect(() => {
    const list = listRef.current;
    if (!list || !activeTrack) return;
    const hit = list.querySelector<HTMLElement>(`[data-name="${CSS.escape(activeTrack)}"]`);
    if (!hit) return;
    const top = hit.offsetTop;
    const bottom = top + hit.offsetHeight;
    if (top < list.scrollTop || bottom > list.scrollTop + list.clientHeight) {
      list.scrollTo({ top: top - (list.clientHeight - hit.offsetHeight) / 2, behavior: 'smooth' });
    }
  }, [activeTrack, tracks]);

  return (
    <div id="tracks">
      <div id="thead">Bài đang có ({tracks.length})</div>
      <div id="tlist" ref={listRef}>
        {tracks.length === 0 ? (
          <div className="empty">Chưa có bài nào</div>
        ) : (
          tracks.map((name, i) => {
            const isCurrent = activeTrack !== '' && name === activeTrack;
            return (
              <div
                key={name}
                className={'tr' + (loggedIn ? ' playable' : '') + (isCurrent ? ' cur' : '')}
                data-name={name}
                title={loggedIn ? 'Phát bài này' : undefined}
                onClick={
                  loggedIn
                    ? (e) => {
                        if ((e.target as HTMLElement).closest('.act')) return;
                        onPlay(name);
                      }
                    : undefined
                }
              >
                <span className="ix">{i + 1}</span>
                <span className="nm">{name.replace(/\.mp3$/i, '')}</span>
                {loggedIn && (
                  <span className="act">
                    <button
                      type="button"
                      title="Đổi tên"
                      onClick={() => {
                        onRename(name);
                      }}
                    >
                      ✎
                    </button>
                    <button
                      type="button"
                      title="Xoá"
                      onClick={() => {
                        onDelete(name);
                      }}
                    >
                      ✕
                    </button>
                  </span>
                )}
              </div>
            );
          })
        )}
      </div>
    </div>
  );
}
