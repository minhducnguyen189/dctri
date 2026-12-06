package auth

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Password length limits, counted in Unicode code points (runes). The upper
// bound caps hashing cost.
const (
	MinPasswordLen = 12
	MaxPasswordLen = 256
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{3,32}$`)

// Validation messages. The Angular form shows the same text.
const (
	MsgUsernameRequired = "Enter a username"
	MsgUsernameInvalid  = "Use 3–32 letters, numbers, dots, dashes or underscores"
	MsgPasswordRequired = "Enter a password"
	MsgPasswordTooShort = "Password must be at least 12 characters"
	MsgPasswordTooLong  = "Password must be at most 256 characters"
	MsgConfirmRequired  = "Confirm the password"
	MsgConfirmMismatch  = "Passwords do not match"
)

// SetupInput is the POST /api/setup request body.
type SetupInput struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	PasswordConfirm string `json:"passwordConfirm"`
}

// FieldErrors maps a JSON field name to its message. Empty means valid.
type FieldErrors map[string]string

// NormalizeUsername trims surrounding whitespace. Case is kept as typed;
// uniqueness is case-insensitive in the database.
func NormalizeUsername(s string) string { return strings.TrimSpace(s) }

// ValidateSetup checks the setup form. Passwords are never trimmed.
func ValidateSetup(in SetupInput) FieldErrors {
	errs := FieldErrors{}
	switch u := NormalizeUsername(in.Username); {
	case u == "":
		errs["username"] = MsgUsernameRequired
	case !usernamePattern.MatchString(u):
		errs["username"] = MsgUsernameInvalid
	}
	if msg := validatePassword(in.Password); msg != "" {
		errs["password"] = msg
	}
	switch {
	case in.PasswordConfirm == "":
		errs["passwordConfirm"] = MsgConfirmRequired
	case in.PasswordConfirm != in.Password:
		errs["passwordConfirm"] = MsgConfirmMismatch
	}
	return errs
}

func validatePassword(pw string) string {
	n := utf8.RuneCountInString(pw)
	switch {
	case pw == "":
		return MsgPasswordRequired
	case n < MinPasswordLen:
		return MsgPasswordTooShort
	case n > MaxPasswordLen:
		return MsgPasswordTooLong
	}
	return ""
}
