import { Observable, map } from 'rxjs';

import { RemoveImageResult } from '../core/images/images.model';
import { ImagesService } from '../core/images/images.service';
import { DeleteOutcome } from '../shared/bulk-delete/bulk-delete';
import { UnusedImage } from './unused-images';

/** Deletes one image for a BulkDelete. */
export function removeImage(service: ImagesService, id: string): Observable<DeleteOutcome> {
  return service.remove(id).pipe(map(outcome));
}

/** An image's names, or its short id when it has none. */
export function imageLabel(i: UnusedImage): string {
  return i.names.length > 0 ? i.names.join(', ') : `Untagged ${i.shortId}`;
}

function outcome(r: RemoveImageResult): DeleteOutcome {
  switch (r.kind) {
    case 'ok':
    case 'not-found': // went together with an image built on it
      return { kind: 'deleted' };
    case 'in-use':
      return { kind: 'skipped', why: 'a container uses it now' };
    case 'busy':
      return { kind: 'skipped', why: 'dctri is scanning, pulling or upgrading it' };
    case 'runtime-error':
      return { kind: 'skipped', why: r.message };
    case 'runtime-down':
      return { kind: 'lost', reason: 'runtime-down' };
    case 'failed':
      return { kind: 'lost', reason: r.reason };
  }
}
