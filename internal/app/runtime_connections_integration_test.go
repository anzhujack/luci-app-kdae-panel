package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/tuoro/kdae-panel/internal/auth"
	"github.com/tuoro/kdae-panel/internal/runtimeapi"
)

func TestRuntimeConnectionsAuthenticatedProxyOverUnixSocket(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "runtime.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	core := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/connections" || request.URL.Query().Get("limit") != "100" {
			t.Errorf("core request = %s?%s", request.URL.Path, request.URL.RawQuery)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"generatedAt":"2026-08-02T06:00:00Z","counts":{"tcp":1,"udp":1,"total":2},"matched":1,"offset":0,"limit":100,"truncated":false,"items":[{"id":"9007199254740993","protocol":"tcp","source":"192.0.2.1:40000","destination":"198.51.100.10:443","domain":"example.com","target":"203.0.113.20:443","outbound":"proxy-home","node":"node-a","mark":42,"startedAt":"2026-08-02T05:59:37Z","ageSeconds":23}]}`))
	})}
	go func() { _ = core.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = core.Shutdown(ctx)
	})

	client, err := runtimeapi.New(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	authentication := &stubAuthenticationService{
		initialized: true,
		session: auth.Session{
			Token:     "session-token",
			CSRFToken: "csrf-token",
			ExpiresAt: time.Now().Add(time.Hour),
			User:      auth.User{ID: 1, Username: "admin"},
		},
	}
	application, err := NewWithDependencies(
		Config{Version: "test-panel"},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		Dependencies{Dae: stubDaeService{}, Authentication: authentication, RuntimeConnections: client},
	)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/v1/runtime/connections?limit=100", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: authentication.session.Token})
	recorder := httptest.NewRecorder()
	application.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var page runtimeapi.Page
	if err := json.NewDecoder(recorder.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if page.Counts.Total != 2 || len(page.Items) != 1 {
		t.Fatalf("proxy page = %+v", page)
	}
	item := page.Items[0]
	if item.ID != "9007199254740993" || item.Outbound != "proxy-home" || item.Node != "node-a" || item.Target != "203.0.113.20:443" {
		t.Fatalf("proxied connection = %+v", item)
	}
}
