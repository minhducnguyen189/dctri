/** Some browsers read the object URL only after the click that starts the download. */
const REVOKE_AFTER_MS = 60_000;

/** Lets the browser download file under the given name. */
export function saveFile(document: Document, file: Blob, filename: string): void {
  const url = URL.createObjectURL(file);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), REVOKE_AFTER_MS);
}
