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

	MsgUsernameTaken           = "Username already taken"
	MsgCurrentPasswordRequired = "Enter your current password"
	MsgCurrentPasswordWrong    = "Current password is incorrect"
	MsgPasswordSameAsCurrent   = "Choose a password different from the current one"
)

// SetupInput is the POST /api/setup request body.
type SetupInput struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	PasswordConfirm string `json:"passwordConfirm"`
}

// CreateUserInput is the POST /api/users request body.
type CreateUserInput struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	PasswordConfirm string `json:"passwordConfirm"`
}

// ChangePasswordInput is the POST /api/me/password request body.
type ChangePasswordInput struct {
	CurrentPassword    string `json:"currentPassword"`
	NewPassword        string `json:"newPassword"`
	NewPasswordConfirm string `json:"newPasswordConfirm"`
}

// FieldErrors maps a JSON field name to its message. Empty means valid.
type FieldErrors map[string]string

// NormalizeUsername trims surrounding whitespace. Case is kept as typed;
// uniqueness is case-insensitive in the database.
func NormalizeUsername(s string) string { return strings.TrimSpace(s) }

// ValidateSetup checks the setup form. Passwords are never trimmed.
func ValidateSetup(in SetupInput) FieldErrors {
	return validateNewAccount(in.Username, in.Password, in.PasswordConfirm)
}

// ValidateCreateUser checks the admin's Create user form: the same rules and
// messages as setup. Uniqueness is checked by the database.
func ValidateCreateUser(in CreateUserInput) FieldErrors {
	return validateNewAccount(in.Username, in.Password, in.PasswordConfirm)
}

// ValidatePasswordChange checks the change-password form. Whether the current
// password is right is checked by the handler against the stored hash.
func ValidatePasswordChange(in ChangePasswordInput) FieldErrors {
	errs := FieldErrors{}
	if in.CurrentPassword == "" {
		errs["currentPassword"] = MsgCurrentPasswordRequired
	}
	switch msg := validatePassword(in.NewPassword); {
	case msg != "":
		errs["newPassword"] = msg
	case in.CurrentPassword != "" && in.NewPassword == in.CurrentPassword:
		errs["newPassword"] = MsgPasswordSameAsCurrent
	}
	if msg := validateConfirm(in.NewPassword, in.NewPasswordConfirm); msg != "" {
		errs["newPasswordConfirm"] = msg
	}
	return errs
}

func validateNewAccount(username, password, confirm string) FieldErrors {
	errs := FieldErrors{}
	if msg := validateUsername(username); msg != "" {
		errs["username"] = msg
	}
	if msg := validatePassword(password); msg != "" {
		errs["password"] = msg
	}
	if msg := validateConfirm(password, confirm); msg != "" {
		errs["passwordConfirm"] = msg
	}
	return errs
}

func validateUsername(s string) string {
	switch u := NormalizeUsername(s); {
	case u == "":
		return MsgUsernameRequired
	case !usernamePattern.MatchString(u):
		return MsgUsernameInvalid
	}
	return ""
}

func validateConfirm(password, confirm string) string {
	switch {
	case confirm == "":
		return MsgConfirmRequired
	case confirm != password:
		return MsgConfirmMismatch
	}
	return ""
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
