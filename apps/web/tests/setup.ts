const g = globalThis as unknown as {
  IS_REACT_ACT_ENVIRONMENT: boolean;
  CSS?: { escape?: (value: string) => string };
  ResizeObserver?: typeof ResizeObserver;
};

// Cho phép gọi act() của React trong test.
g.IS_REACT_ACT_ENVIRONMENT = true;

// jsdom không luôn có CSS.escape; TrackList dùng nó cho data-name.
if (!g.CSS || typeof g.CSS.escape !== 'function') {
  g.CSS = { ...(g.CSS ?? {}), escape: (value: string) => value.replace(/["\\]/g, '\\$&') };
}

// jsdom không có ResizeObserver; MarqueeTitle dùng nó.
if (typeof g.ResizeObserver === 'undefined') {
  g.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
}
