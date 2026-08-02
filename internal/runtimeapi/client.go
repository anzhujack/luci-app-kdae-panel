package runtimeapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"time"
)

const (
	DefaultSocketPath = "/var/run/kdae-runtime.sock"
	requestTimeout    = 2 * time.Second
	maxResponseBytes  = 2 << 20
)

var (
	ErrUnavailable      = errors.New("runtime API unavailable")
	ErrInvalidResponse  = errors.New("invalid runtime API response")
	ErrResponseTooLarge = errors.New("runtime API response exceeds size limit")
)

type Query struct {
	Limit    int
	Offset   int
	Protocol string
	Q        string
}

type Counts struct {
	TCP   int `json:"tcp"`
	UDP   int `json:"udp"`
	Total int `json:"total"`
}

type Connection struct {
	ID          string    `json:"id"`
	Protocol    string    `json:"protocol"`
	Source      string    `json:"source"`
	Destination string    `json:"destination"`
	Domain      string    `json:"domain,omitempty"`
	Target      string    `json:"target"`
	Outbound    string    `json:"outbound,omitempty"`
	Node        string    `json:"node,omitempty"`
	Mark        uint32    `json:"mark"`
	StartedAt   time.Time `json:"startedAt"`
	AgeSeconds  int64     `json:"ageSeconds"`
}

type Page struct {
	GeneratedAt time.Time    `json:"generatedAt"`
	Counts      Counts       `json:"counts"`
	Matched     int          `json:"matched"`
	Offset      int          `json:"offset"`
	Limit       int          `json:"limit"`
	Truncated   bool         `json:"truncated"`
	Items       []Connection `json:"items"`
}

type Client struct {
	httpClient *http.Client
}

func New(socketPath string) (*Client, error) {
	if !filepath.IsAbs(socketPath) {
		return nil, fmt.Errorf("runtime API socket path must be absolute")
	}
	dialer := &net.Dialer{Timeout: 300 * time.Millisecond}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		MaxIdleConns:          2,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       15 * time.Second,
		ResponseHeaderTimeout: time.Second,
	}
	return &Client{httpClient: &http.Client{Transport: transport, Timeout: requestTimeout}}, nil
}

func (c *Client) Connections(ctx context.Context, query Query) (Page, error) {
	values := url.Values{}
	values.Set("limit", strconv.Itoa(query.Limit))
	values.Set("offset", strconv.Itoa(query.Offset))
	if query.Protocol != "" {
		values.Set("protocol", query.Protocol)
	}
	if query.Q != "" {
		values.Set("q", query.Q)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/v1/connections?"+values.Encode(), nil)
	if err != nil {
		return Page{}, err
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return Page{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Page{}, fmt.Errorf("%w: HTTP %d", ErrInvalidResponse, response.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return Page{}, fmt.Errorf("read runtime API response: %w", err)
	}
	if len(content) > maxResponseBytes {
		return Page{}, errors.Join(ErrInvalidResponse, ErrResponseTooLarge)
	}
	var page Page
	if err := json.Unmarshal(content, &page); err != nil {
		return Page{}, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	if err := validatePage(page); err != nil {
		return Page{}, err
	}
	return page, nil
}

func validatePage(page Page) error {
	if page.GeneratedAt.IsZero() || page.Items == nil {
		return fmt.Errorf("%w: required snapshot fields are missing", ErrInvalidResponse)
	}
	if page.Counts.TCP < 0 || page.Counts.UDP < 0 || page.Counts.Total != page.Counts.TCP+page.Counts.UDP {
		return fmt.Errorf("%w: inconsistent connection counts", ErrInvalidResponse)
	}
	if page.Matched < 0 || page.Matched > page.Counts.Total || page.Offset < 0 || page.Limit < 0 || page.Limit > 500 || len(page.Items) > page.Limit {
		return fmt.Errorf("%w: invalid snapshot pagination", ErrInvalidResponse)
	}
	for _, connection := range page.Items {
		if connection.ID == "" || (connection.Protocol != "tcp" && connection.Protocol != "udp") || connection.StartedAt.IsZero() || connection.AgeSeconds < 0 {
			return fmt.Errorf("%w: invalid connection item", ErrInvalidResponse)
		}
	}
	return nil
}
