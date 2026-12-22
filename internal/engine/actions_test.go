package engine

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

const webHex = "1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"

// actionEngine fakes inspect plus one action route and records the action
// requests it saw.
type actionEngine struct {
	mu       sync.Mutex
	requests []*http.Request
}

func (a *actionEngine) seen() []*http.Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]*http.Request(nil), a.requests...)
}

func (a *actionEngine) routes(state string, action http.HandlerFunc) map[string]http.HandlerFunc {
	record := func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.requests = append(a.requests, r.Clone(context.Background()))
		a.mu.Unlock()
		action(w, r)
	}
	inspect := jsonRoute(`{"Id":"` + webHex + `","Name":"/web","State":{"Status":"` + state + `"}}`)
	return map[string]http.HandlerFunc{
		webHex + "/json":    inspect,
		webHex + "/start":   record,
		webHex + "/stop":    record,
		webHex + "/restart": record,
		webHex: func(w http.ResponseWriter, r *http.Request) { // DELETE /containers/{id}
			if r.Method != http.MethodDelete {
				inspect(w, r)
				return
			}
			record(w, r)
		},
	}
}

func noContent(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }

func daemonError(status int, msg string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"message":"` + msg + `"}`))
	}
}

func actionClient(t *testing.T, routes map[string]http.HandlerFunc) *Client {
	t.Helper()
	path := filepath.Join(shortTempDir(t), "docker.sock")
	startFakeEngineRoutes(t, path, dockerVersionJSON, "1.47", 0, routes)
	c := newTestClient(path)
	t.Cleanup(func() { c.Close() })
	return c
}

func TestStartContainer_ReturnsInspectedRef(t *testing.T) {
	var a actionEngine
	c := actionClient(t, a.routes("exited", noContent))
	ref, err := c.StartContainer(context.Background(), webHex)
	if err != nil {
		t.Fatal(err)
	}
	if ref != (ContainerRef{ID: webHex, Name: "web", State: "exited"}) {
		t.Errorf("ref = %+v", ref)
	}
	if r := a.seen(); len(r) != 1 || r[0].Method != http.MethodPost || filepath.Base(r[0].URL.Path) != "start" {
		t.Fatalf("requests = %v, want one POST …/start", r)
	}
}

func TestStartContainer_AlreadyRunning304(t *testing.T) {
	var a actionEngine
	c := actionClient(t, a.routes("running", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotModified) }))
	if _, err := c.StartContainer(context.Background(), webHex); err != nil {
		t.Fatalf("err = %v, want nil for 304", err)
	}
}

// AC 2: no t= parameter, so the engine applies the container's timeout or its default.
func TestStopContainer_UsesEngineDefaultTimeout(t *testing.T) {
	for name, act := range map[string]func(*Client) (ContainerRef, error){
		"stop":    func(c *Client) (ContainerRef, error) { return c.StopContainer(context.Background(), webHex) },
		"restart": func(c *Client) (ContainerRef, error) { return c.RestartContainer(context.Background(), webHex) },
	} {
		t.Run(name, func(t *testing.T) {
			var a actionEngine
			c := actionClient(t, a.routes("running", noContent))
			if _, err := act(c); err != nil {
				t.Fatal(err)
			}
			r := a.seen()
			if len(r) != 1 || filepath.Base(r[0].URL.Path) != name {
				t.Fatalf("requests = %v", r)
			}
			if q := r[0].URL.Query(); q.Has("t") || q.Has("timeout") {
				t.Errorf("query = %v, want no timeout", q)
			}
		})
	}
}

// AC 3: live containers are refused before any DELETE is sent.
func TestRemoveContainer_RefusesRunning(t *testing.T) {
	for _, state := range []string{"running", "paused", "restarting"} {
		t.Run(state, func(t *testing.T) {
			var a actionEngine
			c := actionClient(t, a.routes(state, noContent))
			ref, err := c.RemoveContainer(context.Background(), webHex)
			if !errors.Is(err, ErrContainerRunning) {
				t.Fatalf("err = %v, want ErrContainerRunning", err)
			}
			if ref.Name != "web" {
				t.Errorf("ref = %+v, want the inspected name", ref)
			}
			if r := a.seen(); len(r) != 0 {
				t.Fatalf("requests = %v, want none", r)
			}
		})
	}
}

func TestRemoveContainer_KeepsVolumes(t *testing.T) {
	var a actionEngine
	c := actionClient(t, a.routes("exited", noContent))
	if _, err := c.RemoveContainer(context.Background(), webHex); err != nil {
		t.Fatal(err)
	}
	r := a.seen()
	if len(r) != 1 || r[0].Method != http.MethodDelete {
		t.Fatalf("requests = %v, want one DELETE", r)
	}
	q := r[0].URL.Query()
	for _, k := range []string{"v", "force"} {
		if v := q.Get(k); v != "" && v != "0" && v != "false" {
			t.Errorf("%s = %q, want off", k, v)
		}
	}
}

func TestAction_NotFound(t *testing.T) {
	c := actionClient(t, map[string]http.HandlerFunc{webHex + "/json": daemonError(404, "No such container: "+webHex)})
	ref, err := c.StopContainer(context.Background(), webHex)
	if !errors.Is(err, ErrContainerNotFound) {
		t.Fatalf("err = %v, want ErrContainerNotFound", err)
	}
	if ref.Name != "" {
		t.Errorf("ref = %+v, want empty", ref)
	}
}

// AC 4: the engine's own message, without the SDK's prefix.
func TestAction_EngineError(t *testing.T) {
	msg := "driver failed programming external connectivity on endpoint web: Bind for 0.0.0.0:8123 failed: port is already allocated"
	var a actionEngine
	c := actionClient(t, a.routes("exited", daemonError(500, msg)))
	ref, err := c.StartContainer(context.Background(), webHex)
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Message != msg {
		t.Fatalf("err = %#v, want *ActionError %q", err, msg)
	}
	if ref.Name != "web" {
		t.Errorf("ref = %+v, want the name even on failure", ref)
	}
}

func TestAction_Timeout(t *testing.T) {
	var a actionEngine
	c := actionClient(t, a.routes("running", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	}))
	c.actionTimeout = 200 * time.Millisecond
	_, err := c.StopContainer(context.Background(), webHex)
	var ae *ActionError
	if !errors.As(err, &ae) || ae.Message != "timed out after 200ms" {
		t.Fatalf("err = %#v, want the timeout ActionError", err)
	}
}

func TestAction_Unavailable(t *testing.T) {
	c := newTestClient(filepath.Join(shortTempDir(t), "missing.sock"))
	defer c.Close()
	if _, err := c.StartContainer(context.Background(), webHex); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}
