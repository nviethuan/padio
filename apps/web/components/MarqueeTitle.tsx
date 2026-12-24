'use client';

import { useEffect, useRef, useState } from 'react';
import type { CSSProperties } from 'react';

interface MarqueeStyle {
  marquee: boolean;
  duration: number;
  from: number;
  to: number;
}

// Tên bài 1 dòng; nếu dài quá thì chạy từ phải sang trái liên tục.
export default function MarqueeTitle({ text }: { text: string }) {
  const boxRef = useRef<HTMLDivElement>(null);
  const textRef = useRef<HTMLSpanElement>(null);
  const [style, setStyle] = useState<MarqueeStyle>({ marquee: false, duration: 0, from: 0, to: 0 });

  useEffect(() => {
    const measure = () => {
      const box = boxRef.current;
      const tx = textRef.current;
      if (!box || !tx) return;
      const W = box.clientWidth;
      const S = tx.scrollWidth;
      if (S <= W) {
        setStyle({ marquee: false, duration: 0, from: 0, to: 0 });
        return;
      }
      setStyle({ marquee: true, duration: Math.max(4, (W + S) / 55), from: W, to: -S });
    };
    measure();
    const ro = new ResizeObserver(measure);
    if (boxRef.current) ro.observe(boxRef.current);
    return () => ro.disconnect();
  }, [text]);

  const textStyle: CSSProperties | undefined = style.marquee
    ? ({
        animation: `marq ${style.duration}s linear infinite`,
        '--from': `${style.from}px`,
        '--to': `${style.to}px`,
      } as CSSProperties)
    : undefined;

  return (
    <div id="title" ref={boxRef} className={style.marquee ? 'marquee' : undefined}>
      <span id="ttext" ref={textRef} style={textStyle}>
        {text}
      </span>
    </div>
  );
}
