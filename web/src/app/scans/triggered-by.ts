import { ScanJob } from '../core/scans/scans.model';
import { displayUsername } from '../shared/display-username';

/**
 * Who or what queued a job, for the Scan queue's Triggered by column
 * (story 011 AC 5, AC 6). A schedule job never goes through displayUsername,
 * so it can never show "(deleted user)".
 */
export function triggeredByLabel(
  job: Pick<ScanJob, 'trigger' | 'triggeredBy' | 'scheduleName'>,
): string {
  switch (job.trigger) {
    case 'schedule':
      return job.scheduleName ? `schedule: ${job.scheduleName}` : 'schedule';
    case 'upgrade':
      return `upgrade: ${displayUsername(job.triggeredBy)}`;
    case 'candidate':
      return `candidate: ${displayUsername(job.triggeredBy)}`;
    case 'pull':
      return `pull: ${displayUsername(job.triggeredBy)}`;
    default:
      return displayUsername(job.triggeredBy);
  }
}
