import { ScanStatus } from '../core/scans/scans.model';
import { ChipTone } from '../shared/status-chip/status-chip';

/** A scan status's chip tone, shared by the Scan queue and Scan history pages. */
export const STATUS_TONES: Readonly<Record<ScanStatus, ChipTone>> = {
  queued: 'neutral',
  running: 'run',
  succeeded: 'ok',
  failed: 'bad',
};
