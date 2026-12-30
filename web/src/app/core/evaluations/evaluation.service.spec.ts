import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { firstValueFrom } from 'rxjs';

import { CURRENT_IMAGE, EVAL_ID, evaluation, succeeded } from './evaluations.fixtures';
import {
  EVALUATIONS_URL,
  evaluationUrl,
  evaluationsForImageUrl,
  isEvaluation,
} from './evaluations.model';
import { EvaluationService } from './evaluation.service';

function respond(r: ReturnType<HttpTestingController['expectOne']>, status: number, body: unknown) {
  if (status === 0) r.error(new ProgressEvent('error'));
  else r.flush(body as object, { status, statusText: 'x' });
}

describe('EvaluationService', () => {
  let service: EvaluationService;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(EvaluationService);
    http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => http.verify());

  describe('start', () => {
    async function start(status: number, body: unknown) {
      const p = firstValueFrom(service.start(CURRENT_IMAGE, 'nginx:1.25.3', '1.27.3'));
      const r = http.expectOne(EVALUATIONS_URL);
      expect(r.request.method).toBe('POST');
      expect(r.request.body).toEqual({
        imageId: CURRENT_IMAGE,
        ref: 'nginx:1.25.3',
        tag: '1.27.3',
      });
      respond(r, status, body);
      return p;
    }

    it('returns the evaluation and created on 202 and 200', async () => {
      expect(await start(202, { ...evaluation(), created: true })).toEqual({
        kind: 'ok',
        evaluation: { ...evaluation(), created: true },
        created: true,
      });
      expect((await start(200, { ...evaluation(), created: false })).kind).toBe('ok');
    });

    it('maps 400, 404, 503 and failures', async () => {
      expect(await start(400, { error: 'invalid_request', field: 'tag' })).toEqual({
        kind: 'invalid',
      });
      expect(await start(404, { error: 'image_not_found' })).toEqual({ kind: 'image-gone' });
      expect(await start(503, { error: 'runtime_unavailable', reason: 'x' })).toEqual({
        kind: 'runtime-down',
      });
      expect(await start(500, { error: 'internal' })).toEqual({ kind: 'failed', reason: 'server' });
      expect(await start(0, null)).toEqual({ kind: 'failed', reason: 'unreachable' });
      expect(await start(202, { id: 1 })).toEqual({ kind: 'failed', reason: 'unreachable' });
    });
  });

  it('gets one evaluation, or not-found', async () => {
    let p = firstValueFrom(service.get(EVAL_ID));
    respond(http.expectOne(evaluationUrl(EVAL_ID)), 200, succeeded());
    expect(await p).toEqual({ kind: 'ok', evaluation: succeeded() });
    p = firstValueFrom(service.get(EVAL_ID));
    respond(http.expectOne(evaluationUrl(EVAL_ID)), 404, { error: 'not_found' });
    expect(await p).toEqual({ kind: 'not-found' });
  });

  it('gets one evaluation with every row of each group', async () => {
    const p = firstValueFrom(service.getAll(EVAL_ID));
    respond(http.expectOne(`${evaluationUrl(EVAL_ID)}?rows=all`), 200, succeeded());
    expect(await p).toEqual({ kind: 'ok', evaluation: succeeded() });
  });

  it('lists the evaluations of an image', async () => {
    const p = firstValueFrom(service.listForImage(CURRENT_IMAGE));
    respond(http.expectOne(evaluationsForImageUrl(CURRENT_IMAGE)), 200, {
      evaluations: [succeeded(), evaluation({ candidateTag: '1.25.5' })],
    });
    const r = await p;
    expect(r.kind === 'ok' && r.evaluations.map((e) => e.candidateTag)).toEqual([
      '1.27.3',
      '1.25.5',
    ]);
  });

  it('isEvaluation rejects malformed bodies', () => {
    expect(isEvaluation(succeeded())).toBe(true);
    expect(
      isEvaluation(
        evaluation({ step: 'pull', progress: { current: 1, total: 0, layers: 1, layersDone: 0 } }),
      ),
    ).toBe(true);
    expect(isEvaluation({ ...evaluation(), status: 'paused' })).toBe(false);
    expect(isEvaluation({ ...evaluation(), step: 'download' })).toBe(false);
    expect(isEvaluation({ ...evaluation(), error: { code: 'weird', message: '' } })).toBe(false);
    expect(isEvaluation({ ...evaluation(), wouldFix: { total: 1, counts: {}, rows: [] } })).toBe(
      false,
    );
    expect(isEvaluation(null)).toBe(false);
  });
});
