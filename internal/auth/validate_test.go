package auth

import (
	"reflect"
	"strings"
	"testing"
)

func TestValidateSetup(t *testing.T) {
	const good = "twelve chars"
	tests := []struct {
		name string
		in   SetupInput
		want FieldErrors
	}{
		{"valid", SetupInput{"admin", good, good}, FieldErrors{}},
		{"username trimmed", SetupInput{"  admin  ", good, good}, FieldErrors{}},
		{"username empty", SetupInput{"   ", good, good}, FieldErrors{"username": MsgUsernameRequired}},
		{"username too short", SetupInput{"ab", good, good}, FieldErrors{"username": MsgUsernameInvalid}},
		{"username too long", SetupInput{strings.Repeat("a", 33), good, good}, FieldErrors{"username": MsgUsernameInvalid}},
		{"username bad char", SetupInput{"ad min", good, good}, FieldErrors{"username": MsgUsernameInvalid}},
		{"username allowed punctuation", SetupInput{"a.b_c-d", good, good}, FieldErrors{}},
		{"password empty", SetupInput{"admin", "", ""}, FieldErrors{"password": MsgPasswordRequired, "passwordConfirm": MsgConfirmRequired}},
		{"password 11", SetupInput{"admin", "elevenchars", "elevenchars"}, FieldErrors{"password": MsgPasswordTooShort}},
		{"password 257", SetupInput{"admin", strings.Repeat("x", 257), strings.Repeat("x", 257)}, FieldErrors{"password": MsgPasswordTooLong}},
		{"password 256", SetupInput{"admin", strings.Repeat("x", 256), strings.Repeat("x", 256)}, FieldErrors{}},
		{"confirm empty", SetupInput{"admin", good, ""}, FieldErrors{"passwordConfirm": MsgConfirmRequired}},
		{"confirm mismatch", SetupInput{"admin", good, good + "!"}, FieldErrors{"passwordConfirm": MsgConfirmMismatch}},
		// 12 emoji = 12 runes but 48 bytes / 24 UTF-16 units: counted as 12.
		{"emoji counted in runes", SetupInput{"admin", strings.Repeat("🔒", 12), strings.Repeat("🔒", 12)}, FieldErrors{}},
		{"emoji 11 too short", SetupInput{"admin", strings.Repeat("🔒", 11), strings.Repeat("🔒", 11)}, FieldErrors{"password": MsgPasswordTooShort}},
		// Leading/trailing spaces are part of the password.
		{"spaces kept", SetupInput{"admin", "  ten chars ", "  ten chars"}, FieldErrors{"passwordConfirm": MsgConfirmMismatch}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidateSetup(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
