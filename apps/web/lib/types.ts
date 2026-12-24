export type PlayMode = 'sync' | 'live';

export interface Status {
  track: string;
  position: number;
  duration: number;
  listeners: number;
  running: boolean;
  pong?: boolean;
}

export interface DiskStatus {
  free: number;
  total: number;
  pct: number;
  minfree: number;
}

export interface LibrarySnapshot {
  tracks: string[];
  disk: DiskStatus;
}

export type JobStatus = 'queued' | 'downloading' | 'done' | 'error';

export interface Job {
  id: number;
  url: string;
  status: JobStatus;
  progress: number;
  title?: string;
  error?: string;
}
