import { ContainerRow, ContainerState } from '../core/containers/containers.model';
import { ChipTone } from '../shared/status-chip/status-chip';

/**
 * Shown while "Show stopped" is off: what `docker ps` (without -a) lists.
 * A paused container still holds its image and memory, so it isn't stopped.
 */
export function isLive(state: ContainerState): boolean {
  return state === 'running' || state === 'paused' || state === 'restarting';
}

const collator = new Intl.Collator('en', { numeric: true, sensitivity: 'base' });

/** Live containers first, then the rest; each group by name, case-insensitively. */
export function sortContainers(rows: readonly ContainerRow[]): ContainerRow[] {
  return [...rows].sort(
    (a, b) =>
      Number(isLive(b.state)) - Number(isLive(a.state)) ||
      collator.compare(a.name, b.name) ||
      a.id.localeCompare(b.id),
  );
}

/** The rows to show for the "Show stopped" setting, in display order. */
export function visibleContainers(
  rows: readonly ContainerRow[],
  showStopped: boolean,
): ContainerRow[] {
  return sortContainers(showStopped ? rows : rows.filter((r) => isLive(r.state)));
}

const TONES: Record<ContainerState, ChipTone> = {
  running: 'ok',
  paused: 'warn',
  restarting: 'warn',
  exited: 'bad',
  dead: 'bad',
  created: 'neutral',
  removing: 'neutral',
};

/** StatusChip tone for a state. The chip's icon and label carry it too, never color alone. */
export function stateTone(state: ContainerState): ChipTone {
  return TONES[state] ?? 'neutral';
}

/** An image reference split for display: the registry/namespace path, then the name with its tag or digest. */
export interface ImageRefParts {
  prefix: string; // "ghcr.io/ggml-org/", or '' for a Docker Hub official image or a short ID
  name: string; // "llama.cpp:server", "postgres@sha256:3a4264520e12"
}

/**
 * "ghcr.io/ggml-org/llama.cpp:server" → { prefix: "ghcr.io/ggml-org/", name: "llama.cpp:server" }.
 * The split is at the last '/' of the repository path, so a registry port
 * ("localhost:5000/app:1") and a digest ("repo@sha256:…") stay intact.
 */
export function splitImageRef(ref: string): ImageRefParts {
  const at = ref.indexOf('@');
  const repoPath = at >= 0 ? ref.slice(0, at) : ref;
  const slash = repoPath.lastIndexOf('/');
  return slash < 0
    ? { prefix: '', name: ref }
    : { prefix: ref.slice(0, slash + 1), name: ref.slice(slash + 1) };
}
