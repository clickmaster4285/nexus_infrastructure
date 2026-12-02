// Package client talks to the Nexus core's /agent/v1 API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
)

var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrRejected     = errors.New("rejected by server")
)

type Client struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
}

func New(baseURL, key string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), Key: key, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// do sends a JSON request. Error bodies from the core are plain text.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	text := strings.TrimSpace(string(body))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%w: %s", ErrUnauthorized, text)
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		return fmt.Errorf("%w: %d %s", ErrRejected, resp.StatusCode, text)
	case resp.StatusCode >= 500:
		return fmt.Errorf("server error %d: %s", resp.StatusCode, text)
	}
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}

func (c *Client) Enroll(ctx context.Context, r wire.EnrollRequest) (wire.EnrollResponse, error) {
	var out wire.EnrollResponse
	err := c.do(ctx, http.MethodPost, "/agent/v1/enroll", r, &out)
	return out, err
}

func (c *Client) SendMetrics(ctx context.Context, s []wire.Sample) (wire.MetricsResponse, error) {
	var out wire.MetricsResponse
	err := c.do(ctx, http.MethodPost, "/agent/v1/metrics", wire.MetricsRequest{Samples: s}, &out)
	return out, err
}

func (c *Client) PutInventory(ctx context.Context, inv wire.Inventory) error {
	return c.do(ctx, http.MethodPut, "/agent/v1/inventory", inv, nil)
}
