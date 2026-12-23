import { ContainerRow } from '../core/containers/containers.model';
import { RuntimeKind } from '../core/runtime/runtime.model';
import {
  SevereCounts,
  Upgrade,
  UpgradeBlock,
  UpgradeProblem,
  UpgradeSource,
  UpgradeStep,
  isUpgradeActive,
} from '../core/upgrades/upgrades.model';
import { ChipTone } from '../shared/status-chip/status-chip';

/** Text with inline code: odd entries are shown as code. */
export type CodeText = readonly string[];

/** What follows "dctri can’t upgrade this container." (design #21, Edge cases). */
export function blockedText(b: UpgradeBlock): CodeText {
  switch (b.code) {
    case 'auto_remove':
      return [
        'It was started with ',
        '--rm',
        ', so stopping it would delete it and it couldn’t be restored.',
      ];
    case 'swarm':
      return ['Docker Swarm manages it and would replace it. Update the service instead.'];
    case 'systemd':
      return [
        'systemd manages it and would recreate it. Change the image in its unit or Quadlet file instead.',
      ];
    case 'pod_network':
      return ['It shares its network with its Podman pod, and a new container can’t join the pod.'];
    case 'shared_network':
      return [`“${b.detail}” uses this container’s network and would lose it.`];
    case 'old_exists':
      return [`“${b.detail}” from an earlier upgrade is still here. Remove it first.`];
    case 'image_missing':
      return [
        'Its current image is no longer on this host, so dctri can’t tell your settings from the image’s.',
      ];
    default:
      return [b.detail || 'The server refused it.'];
  }
}

export interface ProblemText {
  title: string;
  /** Follows the title. */
  text?: string;
  /** The engine's own message, shown verbatim. */
  message?: string;
  /** Adds the server-side troubleshooting hint. */
  hint?: 'server' | 'unreachable';
}

/** Why an upgrade wasn't started. label is the chosen image. */
export function problemText(p: UpgradeProblem, name: string, label: string): ProblemText {
  switch (p.kind) {
    case 'image-changed':
      return {
        title: `${label} changed on this host since you opened this.`,
        text: 'Check the list and try again.',
      };
    case 'not-running':
      return { title: `“${name}” is no longer running.`, text: 'Start it, then upgrade.' };
    case 'busy':
      return { title: `“${name}” is being upgraded.`, text: 'Wait until it finishes.' };
    case 'self':
      return { title: 'This is the dctri container.' };
    case 'runtime-error':
      return { title: 'Upgrade not started:', message: p.message };
    case 'server':
      return { title: 'Something went wrong on the server.', hint: 'server' };
    case 'unreachable':
      return { title: 'Couldn’t reach the server.', hint: 'unreachable' };
  }
}

/** Why the dialog couldn't list images. */
export function loadProblemText(p: UpgradeProblem, name: string): ProblemText {
  const failed = 'Couldn’t load the images for this container.';
  if (p.kind === 'server') return { title: failed, hint: 'server' };
  if (p.kind === 'runtime-error') return { title: failed, message: p.message };
  return problemText(p, name, 'The image');
}

/** "60 seconds", "2 minutes 10 seconds", as the server words its limit. */
export function duration(seconds: number): string {
  const unit = (n: number, u: string) => `${n} ${u}${n === 1 ? '' : 's'}`;
  if (seconds <= 60) return unit(seconds, 'second');
  const rest = seconds % 60;
  const minutes = unit(Math.floor(seconds / 60), 'minute');
  return rest ? `${minutes} ${unit(rest, 'second')}` : minutes;
}

export function consequences(readyWithinSeconds: number): string {
  return (
    'The container is stopped and recreated with your ports, env, volumes, networks, labels and ' +
    'restart policy. It is offline while this runs. If the new one isn’t ready within ' +
    `${duration(readyWithinSeconds)}, the original is restored.`
  );
}

/** Shown when there is nothing to upgrade to. */
export function emptyTitle(s: UpgradeSource): string {
  return s.repository
    ? `No other ${s.repository} build on this host.`
    : 'dctri can’t tell which repository this container’s image came from.';
}

/** Critical and high counts as pills; zero counts are left out. */
export interface SeverePill {
  key: 'critical' | 'high';
  text: string;
  label: string;
}

export function severePills(c: SevereCounts | null): SeverePill[] {
  if (!c) return [];
  const pills: SeverePill[] = [];
  if (c.critical > 0) {
    pills.push({ key: 'critical', text: `C ${c.critical}`, label: `${c.critical} critical` });
  }
  if (c.high > 0) pills.push({ key: 'high', text: `H ${c.high}`, label: `${c.high} high` });
  return pills;
}

const STEP_NUMBER: Record<Exclude<UpgradeStep, 'rolling_back'>, number> = {
  stopping: 1,
  creating: 2,
  starting: 3,
  waiting: 4,
  finishing: 5,
};

export interface UpgradeProgress {
  title: string;
  detail: string;
}

/** The two lines that replace a row's buttons while it is upgraded. */
export function progressText(u: Upgrade): UpgradeProgress {
  if (u.step === 'rolling_back') {
    return { title: 'Rolling back…', detail: `Restoring ${u.oldImage}` };
  }
  return { title: `Upgrading… step ${STEP_NUMBER[u.step]} of 5`, detail: stepText(u) };
}

function stepText(u: Upgrade): string {
  switch (u.step) {
    case 'stopping':
      return 'Stopping the old container';
    case 'creating':
      return 'Creating the new container';
    case 'starting':
      return 'Starting it';
    case 'waiting':
      return u.hasHealth ? 'Waiting until it is healthy' : 'Checking that it stays up';
    default:
      return 'Finishing';
  }
}

/** On the old container's row while the new one has its own. */
export function oldRowText(u: Upgrade): string {
  return u.step === 'rolling_back'
    ? `Being restored as “${u.containerName}”`
    : `Kept until “${u.containerName}” is ready`;
}

/** For the page's one live region: every running upgrade in one sentence each. */
export function upgradeAnnouncement(upgrades: readonly Upgrade[]): string {
  return upgrades
    .filter(isUpgradeActive)
    .map((u) =>
      u.step === 'rolling_back'
        ? `Rolling back ${u.containerName}: restoring ${u.oldImage}.`
        : `Upgrading ${u.containerName}, step ${STEP_NUMBER[u.step]} of 5: ${stepText(u)}.`,
    )
    .join(' ');
}

/** Status chip in Recent upgrades. */
export function upgradeChip(u: Upgrade): { tone: ChipTone; label: string } {
  switch (u.status) {
    case 'running':
      return { tone: 'neutral', label: u.step === 'rolling_back' ? 'rolling back' : 'upgrading' };
    case 'succeeded':
      return { tone: 'ok', label: 'upgraded' };
    case 'rolled_back':
      return { tone: 'warn', label: 'rolled back' };
    case 'rollback_failed':
      return { tone: 'bad', label: 'not restored' };
  }
}

/** Ends s with a period, unless it already ends a sentence. */
function sentence(s: string): string {
  return /[.!?]$/.test(s) ? s : `${s}.`;
}

/** Under "Why it failed" in Recent upgrades. */
export function failureText(u: Upgrade): string {
  return u.status === 'rollback_failed'
    ? `${sentence(u.error)} ${u.containerName} couldn’t be restored.`
    : u.error;
}

/** The banner once an upgrade has ended (design #21, mockups). */
export interface UpgradeNotice {
  tone: 'ok' | 'warn' | 'err';
  title: string;
  text?: string;
  /** "The original container is still on the host as" + this name, as code. */
  before?: string;
  oldName?: string;
  /** The engine's own message. */
  message?: string;
  after?: string;
  /** What happened to the scan of the new image. */
  scan?: string;
  scanId?: string;
  log?: string;
  commands?: string;
}

/**
 * The banner for u. containers is the reloaded list, or null while there is
 * none: it tells which rollback commands are still needed.
 */
export function upgradeNotice(
  u: Upgrade,
  logTail: string,
  containers: readonly ContainerRow[] | null,
  runtime: RuntimeKind,
): UpgradeNotice | null {
  const name = u.containerName;
  const old = containers?.find((c) => c.id === u.oldContainerId);
  const suffixed = `${name}-dctri-old`;
  switch (u.status) {
    case 'running':
      return null;
    case 'succeeded': {
      const scan = u.scanId
        ? { scan: 'Scan of the new image queued.', scanId: u.scanId }
        : { scan: 'The scan of the new image couldn’t be queued.' };
      if (!u.oldKept) return { tone: 'ok', title: `${name} upgraded to ${u.newImage}.`, ...scan };
      return {
        tone: 'warn',
        title: `${name} upgraded to ${u.newImage}, but the old container couldn’t be removed.`,
        before: 'It is still here as',
        oldName: old?.name ?? suffixed,
        message: u.error,
        after: `Remove it before the next upgrade of ${name}.`,
        ...scan,
      };
    }
    case 'rolled_back':
      return {
        tone: 'err',
        title: 'Upgrade failed — rolled back.',
        text:
          `${name} is running on ${u.oldImage} again. ${sentence(u.error)}` +
          (logTail ? ' Its last log lines:' : ''),
        log: logTail || undefined,
      };
    case 'rollback_failed': {
      const title = `Upgrade failed, and ${name} couldn’t be restored.`;
      // Gone from the host: there is nothing left to rename or start.
      if (containers && !old) return { tone: 'err', title, message: u.rollbackError };
      const oldName = old?.name ?? suffixed;
      const commands = [
        ...(u.newContainerLeft ? [`${runtime} rm -f ${name}`] : []),
        ...(oldName !== name ? [`${runtime} rename ${oldName} ${name}`] : []),
        ...(old?.state !== 'running' ? [`${runtime} start ${name}`] : []),
      ];
      return {
        tone: 'err',
        title,
        before: 'The original container is still on the host as',
        oldName,
        message: u.rollbackError,
        after: commands.length ? 'Fix the cause, then run on the host:' : undefined,
        commands: commands.join('\n') || undefined,
      };
    }
  }
}
