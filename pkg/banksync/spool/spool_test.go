package spool

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/mayswind/ezbookkeeping/pkg/core"
)

// fakeSpool imitates nginx autoindex_format json with DELETE enabled
type fakeSpool struct {
	mu    sync.Mutex
	files map[string]string
}

func (f *fakeSpool) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := strings.TrimPrefix(r.URL.Path, "/pending/")
	switch {
	case r.Method == http.MethodGet && name == "":
		list := []map[string]string{{"name": ".tmp", "type": "file"}, {"name": "sub", "type": "directory"}}
		for n := range f.files {
			list = append(list, map[string]string{"name": n, "type": "file"})
		}
		_ = json.NewEncoder(w).Encode(list)
	case r.Method == http.MethodGet:
		body, ok := f.files[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	case r.Method == http.MethodDelete:
		if _, ok := f.files[name]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(f.files, name)
		w.WriteHeader(http.StatusNoContent)
	}
}

func TestDrain(t *testing.T) {
	spool := &fakeSpool{files: map[string]string{
		"1.json": `{"method":"POST","uri":"/mono-webhook/t1","headers":[["X-Sign","a"],["X-Key-Id","k"]],"body":"ok"}`,
		"2.json": `{"method":"POST","uri":"/mono-webhook/t1","headers":[],"body":"forged"}`,
		"3.json": `{"method":"POST","uri":"/mono-webhook/t1","headers":[],"body":"retry"}`,
		"4.json": `broken`,
	}}
	server := httptest.NewServer(spool)
	defer server.Close()

	var seen []string
	err := Drain(core.NewNullContext(), NewClient(server.URL+"/pending"), func(c core.Context, req Request) error {
		seen = append(seen, req.Body)
		switch req.Body {
		case "ok":
			if req.Header().Get("X-Key-Id") != "k" {
				t.Errorf("headers lost: %v", req.Header())
			}
			return nil
		case "forged":
			return errors.Join(ErrDiscard, errors.New("bad sign"))
		default:
			return errors.New("bank key fetch failed")
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	if strings.Join(seen, ",") != "ok,forged,retry" {
		t.Fatalf("processed in wrong order: %v", seen)
	}
	if len(spool.files) != 1 || spool.files["3.json"] == "" {
		t.Fatalf("only the retryable file must stay, left %v", spool.files)
	}
}
