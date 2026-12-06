/** How history shows a user who has since been deleted (Go: auth.DeletedUserLabel). */
export const DELETED_USER_LABEL = '(deleted user)';

/**
 * The name to show for whoever triggered a history record. History tables
 * keep a deleted user's rows with a NULL user, which the API sends as null.
 */
export function displayUsername(name: string | null | undefined): string {
  return name ?? DELETED_USER_LABEL;
}
