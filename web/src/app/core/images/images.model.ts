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
