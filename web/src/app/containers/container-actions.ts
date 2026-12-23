import {
  ContainerAction,
  ContainerActionResult,
  ContainerRow,
} from '../core/containers/containers.model';

/** What a row's button does: an engine action, or opening the upgrade dialog (story 021). */
export type RowActionKind = ContainerAction | 'upgrade';

/** One button in a row's Actions cell. A disabled one says why in reason. */
export interface RowAction {
  action: RowActionKind;
  label: string;
  enabled: boolean;
  reason?: string;
}

export const STOP_FIRST = 'Stop the container first';
export const RUNNING_ONLY = 'Only running containers can be upgraded';

const LABEL: Record<RowActionKind, string> = {
  start: 'Start',
  stop: 'Stop',
  restart: 'Restart',
  upgrade: 'Upgrade',
  remove: 'Remove',
};
const BUSY: Record<ContainerAction, string> = {
  start: 'Starting…',
  stop: 'Stopping…',
  restart: 'Restarting…',
  remove: 'Removing…',
};
const DONE: Record<ContainerAction, string> = {
  start: 'Started',
  stop: 'Stopped',
  restart: 'Restarted',
  remove: 'Removed',
};

/** A button; with a reason it is disabled. */
const row = (action: RowActionKind, reason?: string): RowAction =>
  reason === undefined
    ? { action, label: LABEL[action], enabled: true }
    : { action, label: LABEL[action], enabled: false, reason };

/**
 * The buttons for a row (designs #19 and #21, UI / UX): what the engine allows in each
 * state. dctri's own container gets none; the page shows a note instead.
 */
export function actionsFor(c: ContainerRow): RowAction[] {
  if (c.self) return [];
  switch (c.state) {
    case 'running':
      return [row('stop'), row('restart'), row('upgrade'), row('remove', STOP_FIRST)];
    case 'restarting':
      return [row('stop'), row('restart'), row('upgrade', RUNNING_ONLY), row('remove', STOP_FIRST)];
    case 'paused':
      return [row('stop'), row('upgrade', RUNNING_ONLY), row('remove', STOP_FIRST)];
    case 'exited':
    case 'created':
      return [row('start'), row('upgrade', RUNNING_ONLY), row('remove')];
    case 'dead':
      return [row('remove')];
    default: // removing
      return [];
  }
}

export const busyLabel = (a: ContainerAction) => BUSY[a];

/** Accessible name: "Stop web", and "Stopping web…" while it runs. */
export function ariaLabel(a: RowActionKind, name: string, busy: boolean): string {
  return busy && a !== 'upgrade' ? `${BUSY[a].replace('…', '')} ${name}…` : `${LABEL[a]} ${name}`;
}

/** The banner above the table after an action. */
export interface ActionNotice {
  tone: 'ok' | 'err';
  title: string;
  /** The engine's own message, shown verbatim after the title. */
  message?: string;
  /** Adds the server-side troubleshooting hint. */
  hint?: 'server' | 'unreachable';
}

/** Banner copy for an action's outcome (design #19, Edge cases). Null for runtime-down: the page shows its own state. */
export function noticeFor(
  action: ContainerAction,
  name: string,
  r: ContainerActionResult,
): ActionNotice | null {
  switch (r.kind) {
    case 'ok':
      return { tone: 'ok', title: `${DONE[action]} “${name}”.` };
    case 'runtime-error':
      return { tone: 'err', title: `${LABEL[action]} “${name}” failed:`, message: r.message };
    case 'not-found':
      return { tone: 'err', title: `“${name}” no longer exists.` };
    case 'running':
      return { tone: 'err', title: `Stop “${name}” before removing it.` };
    case 'upgrading':
      return { tone: 'err', title: `“${name}” is being upgraded. Wait until it finishes.` };
    case 'self':
      return { tone: 'err', title: 'This is the dctri container.' };
    case 'failed':
      return r.reason === 'server'
        ? { tone: 'err', title: 'Something went wrong on the server.', hint: 'server' }
        : { tone: 'err', title: 'Couldn’t reach the server.', hint: 'unreachable' };
    case 'runtime-down':
      return null;
  }
}
