package web

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestSlowRequestIsLogged(t *testing.T) {
	var buf syncBuffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	prevDump := lastSlowRequestDump.Load()
	lastSlowRequestDump.Store(time.Now().UnixNano())
	defer lastSlowRequestDump.Store(prevDump)

	release := make(chan struct{})
	h := watchSlowRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.WriteHeader(http.StatusOK)
	}), 20*time.Millisecond)
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/dashboard?secret=not-logged", nil))
	}()
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(buf.String(), "still waiting") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	<-done
	out := buf.String()
	if !strings.Contains(out, "/api/dashboard still waiting") || !strings.Contains(out, "slow request /api/dashboard finished") {
		t.Fatalf("missing slow request logs: %s", out)
	}
	if strings.Contains(out, "not-logged") {
		t.Fatalf("query string was logged: %s", out)
	}
}

func TestDashboardLoadFrontend(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "dashboard_load_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
