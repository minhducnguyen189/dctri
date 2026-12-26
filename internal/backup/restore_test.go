package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/minhducnguyen189/dctri/internal/db"
)

const adminID = "01900000-0000-7000-8000-000000000001"

// migrations returns the app's migrations up to version max.
func migrations(t *testing.T, max string) fs.FS {
	t.Helper()
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{}
	for _, name := range names {
		if name[:4] <= max {
			data, err := fs.ReadFile(db.Migrations, name)
			if err != nil {
				t.Fatal(err)
			}
			out[name] = &fstest.MapFile{Data: data}
		}
	}
	return out
}

// database returns the bytes and schema version of a database with an admin,
// changed by the given statements.
func database(t *testing.T, src fs.FS, stmts ...string) ([]byte, int) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "src.db")
	conn, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, conn, src); err != nil {
		t.Fatal(err)
	}
	stmts = append([]string{`INSERT INTO users (id, username, password_hash, is_admin, created_at)
		VALUES ('` + adminID + `', 'admin', 'the-hash', 1, '2026-12-01T10:00:00.000Z')`}, stmts...)
	for _, q := range stmts {
		if _, err := conn.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	version, err := db.CurrentVersion(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data, version
}

func manifest(t *testing.T, schema int) []byte {
	t.Helper()
	data, err := json.Marshal(Manifest{Format: Format, AppVersion: "1.3.0", SchemaVersion: schema, CreatedAt: "2026-12-08T10:15:00.000Z"})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type file struct {
	name string
	body []byte
}

func archive(t *testing.T, files ...file) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o600, Size: int64(len(f.body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func backupOf(t *testing.T, src fs.FS, stmts ...string) []byte {
	t.Helper()
	data, version := database(t, src, stmts...)
	return archive(t, file{ManifestName, manifest(t, version)}, file{DatabaseName, data})
}

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(dir, restoreDirPattern))
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

func openStaged(t *testing.T, s *Staged) *sql.DB {
	t.Helper()
	conn, err := db.Open(context.Background(), s.DatabasePath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func TestStage_RoundTripFromCreate(t *testing.T) {
	e := newEnv(t)
	e.exec(t, `INSERT INTO users (id, username, password_hash, is_admin, created_at) VALUES (?, 'admin', 'the-hash', 1, '2026-12-01T10:00:00.000Z')`, adminID)
	b, err := e.svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := errors.Join(b.Write(&buf), b.Close()); err != nil {
		t.Fatal(err)
	}
	prepared := false
	r := NewRestorer(t.TempDir(), func(context.Context, *sql.DB) error { prepared = true; return nil })
	s, err := r.Stage(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	if s.Manifest != b.Manifest || !prepared {
		t.Errorf("manifest = %+v, prepared = %v", s.Manifest, prepared)
	}
	if err := db.CheckClosed(s.DatabasePath()); err != nil {
		t.Error(err)
	}
	var hash string
	if err := openStaged(t, s).QueryRow(`SELECT password_hash FROM users`).Scan(&hash); err != nil || hash != "the-hash" {
		t.Errorf("password hash = %q (%v)", hash, err)
	}
}

// AC 2
func TestStage_OlderSchemaIsMigrated(t *testing.T) {
	r := NewRestorer(t.TempDir())
	s, err := r.Stage(context.Background(), bytes.NewReader(backupOf(t, migrations(t, "0006"))))
	if err != nil {
		t.Fatal(err)
	}
	if s.Manifest.SchemaVersion != 6 {
		t.Fatalf("backup schema = %d", s.Manifest.SchemaVersion)
	}
	latest, _ := db.LatestVersion(db.Migrations)
	if got, err := db.CurrentVersion(context.Background(), openStaged(t, s)); err != nil || got != latest {
		t.Errorf("schema = %d (%v), want %d", got, err, latest)
	}
}

// AC 3
func TestStage_Rejects(t *testing.T) {
	data, version := database(t, db.Migrations)
	good := archive(t, file{ManifestName, manifest(t, version)}, file{DatabaseName, data})
	var plainGzip bytes.Buffer
	gz := gzip.NewWriter(&plainGzip)
	_, _ = gz.Write([]byte("hello"))
	_ = gz.Close()
	badChecksum := bytes.Clone(good)
	badChecksum[len(badChecksum)-8] ^= 0xff
	damaged := bytes.Clone(data)
	for i := 4096; i < 3*4096; i++ {
		damaged[i] = 0xff
	}
	for name, tc := range map[string]struct {
		body []byte
		want error
	}{
		"empty":                 {nil, ErrNotABackup},
		"plain text":            {[]byte("hello, world"), ErrNotABackup},
		"gzip without tar":      {plainGzip.Bytes(), ErrNotABackup},
		"wrong first entry":     {archive(t, file{DatabaseName, data}), ErrNotABackup},
		"manifest is not JSON":  {archive(t, file{ManifestName, []byte("x")}, file{DatabaseName, data}), ErrNotABackup},
		"manifest of other app": {archive(t, file{ManifestName, []byte("{}")}, file{DatabaseName, data}), ErrNotABackup},
		"huge manifest":         {archive(t, file{ManifestName, bytes.Repeat([]byte(" "), maxManifest+1)}), ErrNotABackup},
		"path as second entry":  {archive(t, file{ManifestName, manifest(t, version)}, file{"../dctri.db", data}), ErrNotABackup},
		"extra entry":           {archive(t, file{ManifestName, manifest(t, version)}, file{DatabaseName, data}, file{"x", nil}), ErrNotABackup},
		"no database":           {archive(t, file{ManifestName, manifest(t, version)}), ErrCorrupted},
		"truncated":             {good[:len(good)/2], ErrCorrupted},
		"wrong checksum":        {badChecksum, ErrCorrupted},
		"not a database":        {archive(t, file{ManifestName, manifest(t, version)}, file{DatabaseName, bytes.Repeat([]byte("x"), 9000)}), ErrCorrupted},
		"empty database":        {archive(t, file{ManifestName, manifest(t, version)}, file{DatabaseName, nil}), ErrCorrupted},
		"damaged database":      {archive(t, file{ManifestName, manifest(t, version)}, file{DatabaseName, damaged}), ErrCorrupted},
		"versions differ":       {archive(t, file{ManifestName, manifest(t, version-1)}, file{DatabaseName, data}), ErrCorrupted},
		"trigger":               {backupOf(t, db.Migrations, `CREATE TRIGGER evil AFTER DELETE ON sessions BEGIN DELETE FROM users; END`), ErrCorrupted},
		"view":                  {backupOf(t, db.Migrations, `CREATE VIEW v AS SELECT 1`), ErrCorrupted},
		"broken reference":      {backupOf(t, db.Migrations, `PRAGMA foreign_keys = 0`, `INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at) VALUES (x'00', 'nobody', '', '', '')`), ErrCorrupted},
		"no admin":              {backupOf(t, db.Migrations, `UPDATE users SET is_admin = 0`), ErrCorrupted},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			_, err := NewRestorer(dir).Stage(context.Background(), bytes.NewReader(tc.body))
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if left := leftovers(t, dir); len(left) != 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}

// AC 3
func TestStage_Newer(t *testing.T) {
	latest, _ := db.LatestVersion(db.Migrations)
	for name, m := range map[string][]byte{
		"schema": manifest(t, latest+1),
		"format": []byte(`{"format":2,"appVersion":"1.3.0","files":[]}`),
	} {
		_, err := NewRestorer(t.TempDir()).Stage(context.Background(), bytes.NewReader(archive(t, file{ManifestName, m})))
		var newer *NewerError
		if !errors.As(err, &newer) || newer.AppVersion != "1.3.0" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestStage_EmptiesSignInTables(t *testing.T) {
	r := NewRestorer(t.TempDir())
	s, err := r.Stage(context.Background(), bytes.NewReader(backupOf(t, db.Migrations,
		`INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at) VALUES (x'00', '`+adminID+`', '', '', '')`,
		`INSERT INTO login_lockouts (username_key, locked_until) VALUES ('admin', '')`)))
	if err != nil {
		t.Fatal(err)
	}
	conn := openStaged(t, s)
	for _, table := range omitted {
		if n := count(t, conn, table); n != 0 {
			t.Errorf("%s rows = %d", table, n)
		}
	}
}

func TestStage_UploadBreaksOff(t *testing.T) {
	dir := t.TempDir()
	good := backupOf(t, db.Migrations)
	gone := errors.New("connection reset")
	_, err := NewRestorer(dir).Stage(context.Background(),
		io.MultiReader(bytes.NewReader(good[:len(good)/2]), &failingReader{gone}))
	if !errors.Is(err, gone) || errors.Is(err, ErrCorrupted) {
		t.Errorf("err = %v", err)
	}
	if left := leftovers(t, dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

type failingReader struct{ err error }

func (r *failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestStage_DiskFull(t *testing.T) {
	dir := t.TempDir()
	full := func(context.Context, *sql.DB) error { return &os.PathError{Op: "write", Err: syscall.ENOSPC} }
	_, err := NewRestorer(dir, full).Stage(context.Background(), bytes.NewReader(backupOf(t, db.Migrations)))
	if !errors.Is(err, ErrDiskFull) || errors.Is(err, ErrCorrupted) {
		t.Errorf("err = %v", err)
	}
	if left := leftovers(t, dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestStage_NewUploadReplacesOld(t *testing.T) {
	dir := t.TempDir()
	r := NewRestorer(dir)
	good := backupOf(t, db.Migrations)
	first, err := r.Stage(context.Background(), bytes.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.Stage(context.Background(), bytes.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Take(first.ID); !errors.Is(err, ErrNoStaged) {
		t.Errorf("Take(first) = %v", err)
	}
	if left := leftovers(t, dir); len(left) != 1 {
		t.Errorf("directories = %v", left)
	}
	// A failed upload leaves the staged one alone.
	if _, err := r.Stage(context.Background(), strings.NewReader("x")); err == nil {
		t.Fatal("staged a text file")
	}
	got, err := r.Take(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Take(second.ID); !errors.Is(err, ErrNoStaged) {
		t.Errorf("second Take = %v", err)
	}
	r.Return(got)
	if _, err := r.Take(second.ID); err != nil {
		t.Errorf("Take after Return = %v", err)
	}
}

func TestStage_Expires(t *testing.T) {
	dir := t.TempDir()
	r := NewRestorer(dir)
	r.ttl = 10 * time.Millisecond
	s, err := r.Stage(context.Background(), bytes.NewReader(backupOf(t, db.Migrations)))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); len(leftovers(t, dir)) > 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the upload was not deleted")
		}
	}
	if _, err := r.Take(s.ID); !errors.Is(err, ErrNoStaged) {
		t.Errorf("Take = %v", err)
	}
}

func TestRestorer_RemoveLeftovers(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "tmp-restore-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := NewRestorer(dir).RemoveLeftovers(); err != nil {
		t.Fatal(err)
	}
	if left := leftovers(t, dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
