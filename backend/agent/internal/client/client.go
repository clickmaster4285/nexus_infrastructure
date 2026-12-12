// Package client talks to the Nexus core over gRPC (AgentService): enroll and
// the long-lived report stream.
package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
	"github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1/agentv1connect"
)

// ErrUnauthorized: the core refused the agent key or the enrollment token.
var ErrUnauthorized = errors.New("unauthorized")

const enrollTimeout = 30 * time.Second

type Client struct {
	BaseURL string
	Key     string // read at every Open, so the runner can switch to a new key
	rpc     agentv1connect.AgentServiceClient
}

// New makes a client for baseURL. http:// speaks HTTP/2 without TLS (h2c;
// the config only allows it with --insecure-http), https:// HTTP/2 over TLS.
func New(baseURL, key string) *Client {
	baseURL = strings.TrimRight(baseURL, "/")
	return &Client{
		BaseURL: baseURL,
		Key:     key,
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

// ShutdownGrace is how long a stream outlives the cancel of Open's ctx, so
// the caller can end it politely with CloseSend first. A var for tests.
var ShutdownGrace = 3 * time.Second

// Stream is one open AgentService.Connect stream. Send and Receive may run
// in different goroutines; Close may be called from any goroutine.
type Stream struct {
	s      *connect.BidiStreamForClient[agentv1.AgentMessage, agentv1.ServerMessage]
	cancel context.CancelFunc
	stop   func() bool
}

// Open starts a stream authenticated with the current c.Key. Nothing is sent
// until the first Send; a refused key shows up as ErrUnauthorized there or
// at the first Receive.
//
// Cancelling ctx (agent shutdown) does not reset the stream at once: that
// would show up on the core as "canceled". The stream is reset only
// ShutdownGrace later, as a safety net; meanwhile the caller calls CloseSend.
func (c *Client) Open(ctx context.Context) *Stream {
	sctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	grace := ShutdownGrace
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(grace, cancel) })
	s := c.rpc.Connect(sctx)
	s.RequestHeader().Set("Authorization", "Bearer "+c.Key)
	return &Stream{s: s, cancel: cancel, stop: stop}
}

// CloseSend tells the core that nothing more will be sent (half-close).
// The core then ends the stream cleanly, and Receive returns io.EOF.
func (st *Stream) CloseSend() error { return st.s.CloseRequest() }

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
	// Cancel first: CloseResponse waits for the core's response headers,
	// which a core stuck on the stream's first batch never sends; only the
	// stream's context ends that wait. After a polite close the stream is
	// already finished, so the cancel changes nothing on the wire.
	_ = st.s.CloseRequest()
	st.stop()
	st.cancel()
	return st.s.CloseResponse()
}
