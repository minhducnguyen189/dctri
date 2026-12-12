// Package ids creates and checks the UUIDv7 ids every dctri table uses.
package ids

import (
	"fmt"

	"github.com/google/uuid"
)

// New returns a new UUIDv7 in canonical form. Every table's id is one: they
// never repeat (unlike SQLite rowids, which are reused after a delete) and
// they sort by creation time.
func New() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("new id: %w", err)
	}
	return id.String(), nil
}

// Valid reports whether s is a canonical UUID, the form every id takes.
// Handlers use it on path ids before touching the database.
func Valid(s string) bool {
	if len(s) != 36 {
		return false
	}
	_, err := uuid.Parse(s)
	return err == nil
}
