/** Where the dialog was opened: it picks the API routes and the confirm text. */
export type RestoreSource = 'settings' | 'setup';

/** A backup the server has checked and keeps for the confirmation. */
export interface StagedBackup {
  id: string;
  appVersion: string;
  /** ISO time, or '' when the backup has no usable one. */
  createdAt: string;
}

export type RejectedBackup =
  | { kind: 'rejected'; reason: 'not-a-backup' | 'corrupted' } // 422
  | { kind: 'rejected'; reason: 'newer'; appVersion: string; currentVersion: string }; // 422

export type UploadEvent =
  | { kind: 'progress'; percent: number }
  | ({ kind: 'ready' } & StagedBackup) // 200
  | RejectedBackup
  | { kind: 'already-set-up' } // 409, setup only
  | { kind: 'failed'; reason: 'disk-full' | 'busy' | 'server' | 'unreachable' };

export type ApplyResult =
  | { kind: 'restored' } // 204
  | { kind: 'already-set-up' } // 409, setup only
  | { kind: 'failed'; reason: 'upgrade-running' | 'expired' | 'busy' | 'not-restored' }
  | { kind: 'lost' }; // no answer: the restore may have finished
