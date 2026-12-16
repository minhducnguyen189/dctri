/** Only http(s) links are followed; anything else shows as plain text. */
export function safeUrl(url: string): boolean {
  return /^https?:\/\//i.test(url);
}
