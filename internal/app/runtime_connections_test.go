package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tuoro/kdae-panel/internal/auth"
	"github.com/tuoro/kdae-panel/internal/runtimeapi"
)

type stubRuntimeConnectionService struct {
	query  runtimeapi.Query
	page   runtimeapi.Page
	err    error
	called int
}

func (s *stubRuntimeConnectionService) Connections(_ context.Context, query runtimeapi.Query) (runtimeapi.Page, error) {
	s.called++
	s.query = query
	return s.page, s.err
}

func TestRuntimeConnectionsRouteProxiesTypedSnapshot(t *testing.T) {
	service := &stubRuntimeConnectionService{page: runtimeapi.Page{
		GeneratedAt: time.Unix(123, 0).UTC(),
		Counts:      runtimeapi.Counts{TCP: 2, UDP: 1, Total: 3},
		Matched:     1,
		Offset:      5,
		Limit:       100,
		Items: []runtimeapi.Connection{{
			ID:          "9007199254740993",
			Protocol:    "tcp",
			Source:      "192.0.2.1:40000",
			Destination: "198.51.100.10:443",
			Target:      "example.com:443",
			StartedAt:   time.Unix(100, 0).UTC(),
			AgeSeconds:  23,
		}},
	}}
	application, err := NewWithDependencies(
		Config{Version: "test-panel"},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		Dependencies{Dae: stubDaeService{}, RuntimeConnections: service},
	)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/v1/runtime/connections?limit=100&offset=5&protocol=TCP&q=Example", nil)
	recorder := httptest.NewRecorder()
	application.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if service.query != (runtimeapi.Query{Limit: 100, Offset: 5, Protocol: "tcp", Q: "Example"}) {
		t.Fatalf("runtime query = %+v", service.query)
	}
	var page runtimeapi.Page
	if err := json.NewDecoder(recorder.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if page.Counts.Total != 3 || len(page.Items) != 1 || page.Items[0].ID != "9007199254740993" {
		t.Fatalf("runtime page = %+v", page)
	}
}

func TestRuntimeConnectionsRouteRejectsInvalidLimit(t *testing.T) {
	service := &stubRuntimeConnectionService{}
	application, err := NewWithDependencies(
		Config{Version: "test-panel"},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		Dependencies{Dae: stubDaeService{}, RuntimeConnections: service},
	)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	application.Handler().ServeHTTP(recorder,
		httptest.NewRequest(http.MethodGet, "/api/v1/runtime/connections?limit=nope", nil))
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if service.called != 0 {
		t.Fatalf("runtime service called %d times", service.called)
	}
}

func TestRuntimeConnectionsRouteRejectsNonWhitelistedQuery(t *testing.T) {
	cases := []string{
		"offset=-1",
		"offset=nope",
		"protocol=icmp",
		"q=" + strings.Repeat("界", 129),
		"secret=1",
		"protocol=tcp&protocol=udp",
	}
	for _, rawQuery := range cases {
		t.Run(rawQuery, func(t *testing.T) {
			service := &stubRuntimeConnectionService{}
			application, err := NewWithDependencies(
				Config{Version: "test-panel"},
				slog.New(slog.NewTextHandler(io.Discard, nil)),
				Dependencies{Dae: stubDaeService{}, RuntimeConnections: service},
			)
			if err != nil {
				t.Fatal(err)
			}
			recorder := httptest.NewRecorder()
			application.Handler().ServeHTTP(recorder,
				httptest.NewRequest(http.MethodGet, "/api/v1/runtime/connections?"+rawQuery, nil))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
			}
			if service.called != 0 {
				t.Fatalf("runtime service called %d times", service.called)
			}
		})
	}
}

func TestRuntimeConnectionsRouteMapsServiceErrorsWithoutLeakingDetails(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{name: "unavailable", err: fmt.Errorf("%w: /secret/runtime.sock", runtimeapi.ErrUnavailable), wantStatus: http.StatusServiceUnavailable, wantCode: "runtime_connections_unavailable"},
		{name: "invalid response", err: fmt.Errorf("%w: private core body", runtimeapi.ErrInvalidResponse), wantStatus: http.StatusBadGateway, wantCode: "runtime_connections_invalid_response"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &stubRuntimeConnectionService{err: testCase.err}
			application, err := NewWithDependencies(
				Config{Version: "test-panel"},
				slog.New(slog.NewTextHandler(io.Discard, nil)),
				Dependencies{Dae: stubDaeService{}, RuntimeConnections: service},
			)
			if err != nil {
				t.Fatal(err)
			}
			recorder := httptest.NewRecorder()
			application.Handler().ServeHTTP(recorder,
				httptest.NewRequest(http.MethodGet, "/api/v1/runtime/connections", nil))
			if recorder.Code != testCase.wantStatus {
				t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
			}
			var payload struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.NewDecoder(recorder.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload.Error.Code != testCase.wantCode {
				t.Fatalf("error code = %q, want %q", payload.Error.Code, testCase.wantCode)
			}
			if strings.Contains(payload.Error.Message, "secret") || strings.Contains(payload.Error.Message, "private") {
				t.Fatalf("response leaked internal detail: %q", payload.Error.Message)
			}
		})
	}
}

func TestRuntimeConnectionsRouteRequiresAuthenticatedSession(t *testing.T) {
	service := &stubRuntimeConnectionService{}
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
		Dependencies{Dae: stubDaeService{}, Authentication: authentication, RuntimeConnections: service},
	)
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	application.Handler().ServeHTTP(recorder,
		httptest.NewRequest(http.MethodGet, "/api/v1/runtime/connections", nil))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if service.called != 0 {
		t.Fatalf("runtime service called %d times before authentication", service.called)
	}
}
