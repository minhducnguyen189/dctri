/** Why a backup could not be downloaded. */
export type BackupFailure = 'disk-full' | 'server' | 'unreachable';

export type BackupResult =
  | { kind: 'ok'; filename: string; file: Blob } // 200
  | { kind: 'failed'; reason: BackupFailure };
