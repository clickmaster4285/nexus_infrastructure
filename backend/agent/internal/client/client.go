// Package client talks to the Nexus core: gRPC (AgentService) for enroll and
// the long-lived report stream. The /agent/v1 REST calls below stay only
// until the runner has moved to the stream (Step 3 Task 5).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
	"github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1/agentv1connect"
)

var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrRejected     = errors.New("rejected by server")
)

const enrollTimeout = 30 * time.Second

type Client struct {
	BaseURL string
	Key     string // read at every Open, so the runner can switch to a new key
	HTTP    *http.Client
	rpc     agentv1connect.AgentServiceClient
}

// New makes a client for baseURL. http:// speaks HTTP/2 without TLS (h2c;
// the config only allows it with --insecure-http), https:// HTTP/2 over TLS.
func New(baseURL, key string) *Client {
	baseURL = strings.TrimRight(baseURL, "/")
	return &Client{
		BaseURL: baseURL,
		Key:     key,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
		rpc:     agentv1connect.NewAgentServiceClient(grpcHTTPClient(baseURL), baseURL, connect.WithGRPC()),
	}
}

// grpcHTTPClient has no overall timeout: a stream stays open for hours.
// HTTP/2 pings notice a dead connection instead (no answer within 15 s).
func grpcHTTPClient(baseURL string) *http.Client {
	var p http.Protocols
	if strings.HasPrefix(baseURL, "http://") {
		p.SetUnencryptedHTTP2(true)
	} else {
		p.SetHTTP2(true)
	}
	return &http.Client{Transport: &http.Transport{
		Protocols:           &p,
		HTTP2:               &http.HTTP2Config{SendPingTimeout: 20 * time.Second, PingTimeout: 15 * time.Second},
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	}}
}

// rpcErr turns Unauthenticated into ErrUnauthorized (key or token refused);
// every other error is returned as it is.
func rpcErr(err error) error {
	if err == nil {
		return nil
	}
	var ce *connect.Error
	if errors.As(err, &ce) && ce.Code() == connect.CodeUnauthenticated {
		return fmt.Errorf("%w: %s", ErrUnauthorized, ce.Message())
	}
	return err
}

// Enroll trades an enrollment token for the agent's key (gRPC).
func (c *Client) Enroll(ctx context.Context, r wire.EnrollRequest) (wire.EnrollResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, enrollTimeout)
	defer cancel()
	resp, err := c.rpc.Enroll(ctx, connect.NewRequest(wire.EnrollToProto(r)))
	if err != nil {
		var ce *connect.Error
		if errors.As(err, &ce) && ce.Code() != connect.CodeUnauthenticated {
			return wire.EnrollResponse{}, errors.New(ce.Message()) // the core's text, e.g. "already enrolled at DC-1"
		}
		return wire.EnrollResponse{}, rpcErr(err)
	}
	return wire.EnrollFromProto(resp.Msg), nil
}

// Stream is one open AgentService.Connect stream. Send and Receive may run
// in different goroutines; Close may be called from any goroutine.
type Stream struct {
	s      *connect.BidiStreamForClient[agentv1.AgentMessage, agentv1.ServerMessage]
	cancel context.CancelFunc
}

// Open starts a stream authenticated with the current c.Key. Nothing is sent
// until the first Send; a refused key shows up as ErrUnauthorized there or
// at the first Receive.
func (c *Client) Open(ctx context.Context) *Stream {
	ctx, cancel := context.WithCancel(ctx)
	s := c.rpc.Connect(ctx)
	s.RequestHeader().Set("Authorization", "Bearer "+c.Key)
	return &Stream{s: s, cancel: cancel}
}

// Send sends one message. io.EOF means the server already ended the stream:
// Receive then returns the reason.
func (st *Stream) Send(m *agentv1.AgentMessage) error { return rpcErr(st.s.Send(m)) }

// Receive waits for the next message from the core.
func (st *Stream) Receive() (*agentv1.ServerMessage, error) {
	m, err := st.s.Receive()
	return m, rpcErr(err)
}

// Close ends the stream and unblocks a waiting Receive. After the first
// message has arrived, cancelling the context alone does not do that (found
// 2026-12-11), so CloseResponse is required, e.g. for an ack timeout.
func (st *Stream) Close() error {
	_ = st.s.CloseRequest()
	err := st.s.CloseResponse()
	st.cancel()
	return err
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

func (c *Client) SendMetrics(ctx context.Context, s []wire.Sample) (wire.MetricsResponse, error) {
	var out wire.MetricsResponse
	err := c.do(ctx, http.MethodPost, "/agent/v1/metrics", wire.MetricsRequest{Samples: s}, &out)
	return out, err
}

func (c *Client) PutInventory(ctx context.Context, inv wire.Inventory) error {
	return c.do(ctx, http.MethodPut, "/agent/v1/inventory", inv, nil)
}
