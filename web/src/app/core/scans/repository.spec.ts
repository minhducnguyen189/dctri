import { repositoryOf, tagOf } from './repository';

describe('repositoryOf / tagOf', () => {
  const cases: [ref: string, repo: string, tag: string][] = [
    ['nginx:1.27', 'nginx', '1.27'],
    ['library/nginx:1', 'library/nginx', '1'],
    ['localhost:5000/app:1.0', 'localhost:5000/app', '1.0'],
    ['localhost:5000/app', 'localhost:5000/app', ''],
    ['nginx', 'nginx', ''],
    ['', '', ''],
  ];

  for (const [ref, repo, tag] of cases) {
    it(`splits "${ref}"`, () => {
      expect(repositoryOf(ref)).toBe(repo);
      expect(tagOf(ref)).toBe(tag);
    });
  }
});
