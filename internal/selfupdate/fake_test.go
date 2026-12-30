package selfupdate

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/minhducnguyen189/dctri/internal/db"
	"github.com/minhducnguyen189/dctri/internal/engine"
)

var (
	oldID    = strings.Repeat("a", 64)
	newID    = strings.Repeat("b", 64)
	helperID = strings.Repeat("c", 64)
	oldImg   = "sha256:" + strings.Repeat("1", 64)
	newImg   = "sha256:" + strings.Repeat("2", 64)
)

// fakeEngine keeps containers in memory. before runs ahead of every call that
// changes something and can make it fail.
type fakeEngine struct {
	mu         sync.Mutex
	containers map[string]*engine.ContainerProbe
	helpers    []string
	tag        string // the image that :latest names
	version    string // of the new image
	src        engine.UpgradeSource
	srcErr     error
	calls      []string
	before     func(call string) error
	started    func(p *engine.ContainerProbe) // what starting the new container does
	onHelper   func()
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{
		containers: map[string]*engine.ContainerProbe{oldID: {ID: oldID, Name: "dctri", ImageID: oldImg, State: "running"}},
		tag:        oldImg, version: "1.2.0",
		src: engine.UpgradeSource{
			Container: engine.ContainerRef{ID: oldID, Name: "dctri", State: "running"},
			ConfigRef: ImageRef, Repository: Repository, ImageID: oldImg,
		},
		started: func(p *engine.ContainerProbe) { p.State, p.Health = "running", "healthy" },
	}
}

func (f *fakeEngine) call(name string) error {
	f.calls = append(f.calls, name)
	if f.before != nil {
		return f.before(name)
	}
	return nil
}

func (f *fakeEngine) find(idOrName string) *engine.ContainerProbe {
	for _, c := range f.containers {
		if c.ID == idOrName || c.Name == idOrName {
			return c
		}
	}
	return nil
}

func (f *fakeEngine) UpgradeSource(context.Context, string) (engine.UpgradeSource, error) {
	return f.src, f.srcErr
}

func (f *fakeEngine) PlanUpgrade(_ context.Context, id, ref, imageID string) (*engine.UpgradePlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &engine.UpgradePlan{
		Source: f.src, OldName: "dctri" + engine.OldSuffix,
		Target: engine.UpgradeOption{Ref: ref, ImageID: imageID, HasHealth: true},
	}, f.call("plan")
}

func (f *fakeEngine) CreateFromPlan(_ context.Context, p *engine.UpgradePlan) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("create"); err != nil {
		return "", err
	}
	if f.find("dctri") != nil {
		return "", &engine.ActionError{Message: "name in use"}
	}
	f.containers[newID] = &engine.ContainerProbe{ID: newID, Name: "dctri", ImageID: p.Target.ImageID, State: "created"}
	return newID, nil
}

func (f *fakeEngine) RenameContainer(_ context.Context, id, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("rename " + name); err != nil {
		return err
	}
	if f.find(name) != nil {
		return &engine.ActionError{Message: "name in use"}
	}
	f.containers[id].Name = name
	return nil
}

func (f *fakeEngine) ProbeContainer(_ context.Context, idOrName string) (engine.ContainerProbe, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c := f.find(idOrName); c != nil {
		return *c, nil
	}
	return engine.ContainerProbe{}, engine.ErrContainerNotFound
}

func (f *fakeEngine) ContainerLogTail(context.Context, string, int) (string, error) {
	return "last words\n", nil
}

func (f *fakeEngine) ForceRemoveContainer(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id == helperID {
		f.helpers = nil
		return nil
	}
	if err := f.call("force remove"); err != nil {
		return err
	}
	delete(f.containers, id)
	return nil
}

func (f *fakeEngine) StartContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("start " + id[:1]); err != nil {
		return engine.ContainerRef{}, err
	}
	c := f.containers[id]
	if c.State = "running"; id == newID {
		f.started(c)
	}
	return engine.ContainerRef{ID: id}, nil
}

func (f *fakeEngine) StopContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("stop"); err != nil {
		return engine.ContainerRef{}, err
	}
	f.containers[id].State = "exited"
	return engine.ContainerRef{ID: id}, nil
}

func (f *fakeEngine) RemoveContainer(_ context.Context, id string) (engine.ContainerRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("remove old"); err != nil {
		return engine.ContainerRef{}, err
	}
	if f.containers[id] == nil {
		return engine.ContainerRef{}, engine.ErrContainerNotFound
	}
	delete(f.containers, id)
	return engine.ContainerRef{ID: id}, nil
}

func (f *fakeEngine) PullImage(_ context.Context, _ string, progress func(engine.PullProgress)) (engine.PullResult, error) {
	progress(engine.PullProgress{Current: 5, Total: 10})
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("pull"); err != nil {
		return engine.PullResult{}, err
	}
	f.tag = newImg
	return engine.PullResult{ImageID: newImg}, nil
}

func (f *fakeEngine) ImageVersion(context.Context, string) (string, error) { return f.version, nil }

func (f *fakeEngine) TagImage(_ context.Context, imageID, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tag = imageID
	return nil
}

func (f *fakeEngine) StartHelper(context.Context, string, string, []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("start helper"); err != nil {
		return "", err
	}
	f.helpers = []string{helperID}
	if f.onHelper != nil {
		f.onHelper()
	}
	return helperID, nil
}

func (f *fakeEngine) Helpers(context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.helpers, nil
}

// newDatabase creates a closed dctri database that says who = "old".
func newDatabase(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dctri.db")
	conn, err := db.Open(context.Background(), path)
	if err == nil {
		err = db.Migrate(context.Background(), conn, db.Migrations)
	}
	if err != nil {
		t.Fatal(err)
	}
	exec(t, conn, `INSERT INTO app_meta (key, value) VALUES ('who', 'old')`)
	return path
}

func exec(t *testing.T, conn *sql.DB, query string) {
	t.Helper()
	if _, err := conn.Exec(query); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
}

func changeDatabase(t *testing.T, path string) {
	t.Helper()
	conn, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, conn, `UPDATE app_meta SET value = 'new' WHERE key = 'who'`)
}

func whoIn(t *testing.T, path string) string {
	t.Helper()
	conn, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var who string
	if err := conn.QueryRow(`SELECT value FROM app_meta WHERE key = 'who'`).Scan(&who); err != nil {
		t.Fatal(err)
	}
	return who
}
