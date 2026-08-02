package runtimeapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClientConnectionsUsesPrivateUnixSocket(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "runtime.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/v1/connections" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		query := request.URL.Query()
		if query.Get("limit") != "100" || query.Get("offset") != "5" || query.Get("protocol") != "tcp" || query.Get("q") != "Example" {
			t.Errorf("query = %v", query)
		}
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(Page{
			GeneratedAt: time.Unix(123, 0).UTC(),
			Counts:      Counts{TCP: 2, UDP: 1, Total: 3},
			Matched:     1,
			Offset:      5,
			Limit:       100,
			Items: []Connection{{
				ID:          "9007199254740993",
				Protocol:    "tcp",
				Source:      "192.0.2.1:40000",
				Destination: "198.51.100.10:443",
				Domain:      "example.com",
				Target:      "example.com:443",
				Outbound:    "proxy",
				Node:        "node-a",
				Mark:        42,
				StartedAt:   time.Unix(100, 0).UTC(),
				AgeSeconds:  23,
			}},
		})
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})

	client, err := New(socketPath)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	page, err := client.Connections(context.Background(), Query{
		Limit: 100, Offset: 5, Protocol: "tcp", Q: "Example",
	})
	if err != nil {
		t.Fatalf("Connections() error = %v", err)
	}
	if page.Counts != (Counts{TCP: 2, UDP: 1, Total: 3}) || len(page.Items) != 1 {
		t.Fatalf("page = %+v", page)
	}
	if page.Items[0].ID != "9007199254740993" || page.Items[0].Node != "node-a" {
		t.Fatalf("connection = %+v", page.Items[0])
	}
}

func TestClientConnectionsDecodesCoreOutboundAndNodeFields(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "runtime.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"generatedAt":"2026-08-02T06:00:00Z","counts":{"tcp":1,"udp":0,"total":1},"matched":1,"offset":0,"limit":100,"truncated":false,"items":[{"id":"1","protocol":"tcp","source":"192.0.2.1:40000","destination":"198.51.100.10:443","domain":"example.com","target":"example.com:443","outbound":"proxy-home","node":"node-a","mark":42,"startedAt":"2026-08-02T05:59:37Z","ageSeconds":23}]}`))
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})

	client, err := New(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.Connections(context.Background(), Query{Limit: 100})
	if err != nil {
		t.Fatalf("Connections() error = %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Outbound != "proxy-home" || page.Items[0].Node != "node-a" {
		t.Fatalf("decoded core connection = %+v", page.Items)
	}
}

func TestClientConnectionsRejectsOversizedResponse(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "runtime.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"items":[{"id":"1","source":"`))
		_, _ = writer.Write([]byte(strings.Repeat("x", maxResponseBytes)))
		_, _ = writer.Write([]byte(`"}]}`))
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})

	client, err := New(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Connections(context.Background(), Query{Limit: 200})
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("Connections() error = %v, want ErrResponseTooLarge", err)
	}
	if !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("Connections() error = %v, want ErrInvalidResponse classification", err)
	}
}

func TestClientConnectionsRejectsMalformedResponse(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "runtime.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"items":[`))
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})

	client, err := New(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Connections(context.Background(), Query{Limit: 200})
	if !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("Connections() error = %v, want ErrInvalidResponse", err)
	}
}

func TestClientConnectionsClassifiesUnavailableSocket(t *testing.T) {
	client, err := New(filepath.Join(t.TempDir(), "missing.sock"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Connections(context.Background(), Query{Limit: 200})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Connections() error = %v, want ErrUnavailable", err)
	}
}

func TestClientConnectionsRejectsUnexpectedHTTPStatus(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "runtime.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "internal detail must not be proxied", http.StatusBadRequest)
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})

	client, err := New(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Connections(context.Background(), Query{Limit: 200})
	if !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("Connections() error = %v, want ErrInvalidResponse", err)
	}
	if strings.Contains(err.Error(), "internal detail") {
		t.Fatalf("Connections() leaked core response body: %v", err)
	}
}

func TestClientConnectionsRejectsIncompletePage(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "runtime.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{}`))
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})

	client, err := New(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Connections(context.Background(), Query{Limit: 200})
	if !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("Connections() error = %v, want ErrInvalidResponse", err)
	}
}
