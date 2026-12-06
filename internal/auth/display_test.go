package auth

import "testing"

func TestDeletedUserLabel(t *testing.T) {
	if DeletedUserLabel != "(deleted user)" {
		t.Fatalf("DeletedUserLabel = %q", DeletedUserLabel)
	}
}
