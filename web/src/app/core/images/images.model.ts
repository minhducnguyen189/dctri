import { ContainerState } from '../containers/containers.model';

/** GET /api/images (internal/httpapi/images.go). */
export const IMAGES_URL = '/api/images';

/** One repository:tag reference of an image. */
export interface ImageTag {
  repository: string;
  tag: string;
}

/** A top-level image on the host, as GET /api/images returns it. */
export interface ImageSummary {
  id: string; // full "sha256:…"
  tags: ImageTag[]; // [] = untagged (dangling)
  size: number; // bytes
  created: string | null; // RFC 3339; null when the engine didn't say
  containers: number; // containers in any state using this image
}

export type ListImagesResult =
  | { kind: 'ok'; images: ImageSummary[] }
  /** 503 runtime_unavailable; runtimeInterceptor has already marked the runtime down. */
  | { kind: 'runtime-down' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

/** A container using an image, on the image detail page. */
export interface ImageContainerRef {
  id: string;
  name: string;
  state: ContainerState;
}

/** GET /api/images/{id} 200 body's image. */
export interface ImageDetail {
  id: string; // full "sha256:…"
  tags: ImageTag[]; // [] = untagged
  size: number; // bytes
  created: string | null; // RFC 3339; null when the engine didn't say
  containers: ImageContainerRef[]; // any state
}

export type GetImageResult =
  | { kind: 'ok'; image: ImageDetail }
  /** 404 not_found, or 400 invalid_id for a malformed ID in the URL. */
  | { kind: 'not-found' }
  /** 503 runtime_unavailable; runtimeInterceptor has already marked the runtime down. */
  | { kind: 'runtime-down' }
  | { kind: 'failed'; reason: 'server' | 'unreachable' };

/** "sha256:a875…" → "a875…": the ID form the detail route and GET /api/images/{id} use. */
export function imageRouteId(id: string): string {
  return id.replace(/^sha256:/, '');
}
