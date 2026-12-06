package auth

// DeletedUserLabel is how history shows a user who has since been deleted.
// History tables reference users with ON DELETE SET NULL, so a row that a
// user triggered keeps existing with a NULL user id; the web app renders
// that as this label (see displayUsername in the Angular app).
const DeletedUserLabel = "(deleted user)"
