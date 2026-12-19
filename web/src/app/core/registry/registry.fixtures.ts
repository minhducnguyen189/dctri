import { TagList } from './registry.model';

/** nginx:1.25.3 on Docker Hub, for specs. */
export const NGINX_TAGS: TagList = {
  ref: 'nginx:1.25.3',
  repository: 'docker.io/library/nginx',
  registry: 'Docker Hub',
  current: '1.25.3',
  versioned: true,
  fetchedAt: '2026-12-19T10:03:12Z',
  cached: true,
  truncated: false,
  sameMinor: ['1.25.5', '1.25.4'],
  sameMajor: ['1.27.3', '1.26.0'],
  newerMajor: [],
  versions: [],
  other: ['latest', 'mainline'],
};
