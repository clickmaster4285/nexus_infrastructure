// Package runner is the agent's collect/send loop. Three goroutines:
//
//   - the sampler takes a sample every interval and writes it to the disk
//     buffer, in every state (connected, backing off, unauthorized);
//   - the sender keeps one gRPC stream to the core and drains the buffer:
//     batch → wait for its Ack → commit → next batch at once;
//   - the live sampler (Task 4) runs only while the core sends SetLive,
//     and never touches the disk buffer.
//
// A batch leaves the buffer only after its Ack (resends are harmless: the
// core skips duplicates). Batches go in buffer order, one in flight.
package runner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/buffer"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/client"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/collect"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/config"
	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
	agentv1 "github.com/clickmaster4285/nexus_infrastructure/backend/proto/gen/nexus/agent/v1"
	"google.golang.org/protobuf/proto"
)

const (
	maxBatchValues      = 5000
	maxUnbuffered       = 40 // samples kept in memory while the disk buffer can't take them
	bufferWarnEvery     = time.Minute
	inventoryEvery      = time.Hour
	inventoryCheckEvery = 5 * time.Minute
	maxBackoff          = 60 * time.Second
	defaultIntervalS    = 15
	unauthorizedDelay   = 60 * time.Second
	ackTimeoutDefault   = 30 * time.Second
	// closeWait: how long shutdown waits for the core to end the stream
	// after the half-close (under client.ShutdownGrace, so no reset first).
	closeWait = 2 * time.Second
)

// Test hooks.
var (
	intervalOverride time.Duration
	backoffFn        = nextBackoff
	readKey          = config.ReadKey
	unauthorizedWait = unauthorizedDelay
	bufferDir        = func() string { return config.Path(config.StateDir + "/buffer") }
	ackTimeout       = ackTimeoutDefault
	pushSample       = func(q *buffer.Buffer, s wire.Sample) error { return q.Push(s) }
	bufferRetryEvery = 60 * time.Second
	maxBatchBytes    = 900_000 // encoded AgentMessage; the core reads at most 1 MiB
)

var errAckTimeout = errors.New("no ack from the core")

// nextBackoff doubles cur (starting at 1 s), capped at 60 s, with +-20 % jitter.
func nextBackoff(cur time.Duration) time.Duration {
	next := cur * 2
	if cur <= 0 {
		next = time.Second
	}
	if next > maxBackoff {
		next = maxBackoff
	}
	return time.Duration(float64(next) * (0.8 + 0.4*rand.Float64()))
}

type sampler interface {
	Sample(ctx context.Context, now time.Time) wire.Sample
}

// Run collects and sends until ctx is cancelled. It never returns an error
// for transient or auth failures; it keeps retrying.
func Run(ctx context.Context, cfg config.Config, c *client.Client, col *collect.Collector, version string) error {
	inv := func(ctx context.Context) wire.Inventory { return collect.Inventory(ctx, version) }
	peak := collect.NewCPUPeak()
	go peak.Run(ctx) // always-on 2 s probes → cpu.max on each 15 s sample (Step 4b)
	// Separate collector for live sampling so 15 s stored rates never shift.
	return newAgent(cfg, c, col, collect.NewCollector(), collect.NewCollector(), inv, version, peak).run(ctx)
}

type agent struct {
	c        *client.Client
	col      sampler
	liveCol  sampler // own counters for 2 s live samples (Task 4)
	detailCol sampler // own counters for 2 s store-detail samples
	detailCtl chan *agentv1.SetStoreDetail
	inv      func(context.Context) wire.Inventory
	version  string
	interval time.Duration

	q    atomic.Pointer[buffer.Buffer] // nil while the disk buffer is unavailable
	wake chan struct{}                 // sampler → sender: "something new to send"

	liveCtl chan *agentv1.SetLive // cap 1, newest wins; session → liveSampler
	liveOut chan wire.Sample      // cap 4; liveSampler → session (drop newest if full)
	peak    *collect.CPUPeak      // always-on 2 s CPU peak → cpu.max on 15 s samples

	mu         sync.Mutex
	unbuffered []wire.Sample // samples the disk buffer refused, oldest first
	unbufBase  uint64        // id of unbuffered[0]; ids only grow
	lastWarn   time.Time

	// sender goroutine only
	invHash [32]byte
	invSent time.Time
}

func newAgent(cfg config.Config, c *client.Client, col, liveCol, detailCol sampler, inv func(context.Context) wire.Inventory, version string, peak *collect.CPUPeak) *agent {	interval := time.Duration(cfg.IntervalSeconds) * time.Second
	if interval <= 0 {
		interval = defaultIntervalS * time.Second
	}
	if intervalOverride > 0 {
		interval = intervalOverride
	}
	return &agent{
		c: c, 
		col: col,
		 liveCol: liveCol,
		 detailCol: detailCol,
		 detailCtl: make(chan *agentv1.SetStoreDetail, 1), 
		 inv: inv, 
		 version: version,
		  interval: interval,
		   peak: peak,
		wake:    make(chan struct{}, 1),
		liveCtl: make(chan *agentv1.SetLive, 1),
		liveOut: make(chan wire.Sample, 4),
	}
}

func (a *agent) run(ctx context.Context) error {
	// Samples wait on disk until the core acks them (24 h / 50 MB).
	if q, err := buffer.Open(bufferDir(), buffer.DefaultOptions()); err != nil {
		a.warn(time.Now(), fmt.Errorf("buffer unavailable: %w — keeping at most %d samples in memory", err, maxUnbuffered))
	} else {
		a.q.Store(q)
	}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		a.sender(ctx)
	}()
	go func() {
		defer wg.Done()
		a.detailSampler(ctx)
	}()
	go func() {
		defer wg.Done()
		a.liveSampler(ctx)
	}()
	a.sampler(ctx)
	wg.Wait()
	if q := a.q.Load(); q != nil {
		q.Close()
	}
	return nil
}

// warn logs buffer problems at most once per bufferWarnEvery.
func (a *agent) warn(now time.Time, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if now.Sub(a.lastWarn) >= bufferWarnEvery {
		a.lastWarn = now
		log.Print(err)
	}
}

// signal wakes the sender without ever blocking the sampler.
func (a *agent) signal() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// pending is the number of samples not yet acked.
func (a *agent) pending() int {
	n := 0
	if q := a.q.Load(); q != nil {
		n = q.Len()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return n + len(a.unbuffered)
}

// --- sampler ---

func (a *agent) sampler(ctx context.Context) {
	t := time.NewTicker(a.interval)
	defer t.Stop()
	lastOpen := time.Now() // run tried once already
	for {
		now := time.Now()
		if a.q.Load() == nil && now.Sub(lastOpen) >= bufferRetryEvery {
			// A full disk or wrong permissions may have been fixed meanwhile.
			lastOpen = now
			if q, err := buffer.Open(bufferDir(), buffer.DefaultOptions()); err == nil {
				log.Printf("buffer available again: new samples are kept on disk")
				a.q.Store(q)
			} else {
				a.warn(now, fmt.Errorf("buffer still unavailable: %w", err))
			}
		}
		a.sampleOnce(ctx, now)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// sampleOnce: Prune → Sample → Push. A sample the disk can't take is kept in
// memory (at most maxUnbuffered, oldest dropped) and still sent.
func (a *agent) sampleOnce(ctx context.Context, now time.Time) {
	q := a.q.Load()
	if q != nil {
		n, err := q.Prune(now)
		if n > 0 {
			log.Printf("buffer: dropped %d samples (older than 24h or over 50MB)", n)
		}
		if err != nil {
			a.warn(now, fmt.Errorf("buffer: prune: %w", err))
		}
	}
	s := a.col.Sample(ctx, now)
	// Step 4b: attach peak of internal 2 s CPU probes since the last 15 s sample.
	if a.peak != nil {
		hasCPU := false
		for _, v := range s.Values {
			if v.Name == "cpu.usage_pct" {
				hasCPU = true
				break
			}
		}
		if hasCPU {
			if max, ok := a.peak.TakeMax(); ok {
				s.Values = append(s.Values, wire.Value{Name: "cpu.max", Value: max})
			}
		}
	}
	if q != nil {
		err := pushSample(q, s)
		if err == nil {
			a.signal()
			return
		}
		a.warn(now, fmt.Errorf("buffer: could not store sample: %w — keeping it in memory", err))
	}
	a.mu.Lock()
	a.unbuffered = append(a.unbuffered, s)
	if over := len(a.unbuffered) - maxUnbuffered; over > 0 {
		a.unbuffered = a.unbuffered[over:]
		a.unbufBase += uint64(over)
	}
	a.mu.Unlock()
	a.signal()
}

// --- sender ---

func (a *agent) sender(ctx context.Context) {
	var backoff time.Duration
	for {
		err := a.session(ctx, &backoff)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, client.ErrUnauthorized) {
			log.Printf("agent key rejected (revoked or server deleted) — re-enroll with a new token")
			a.waitForKey(ctx)
			continue
		}
		backoff = backoffFn(backoff)
		log.Printf("stream ended (%d samples waiting), reconnecting in %s: %v", a.pending(), backoff.Round(time.Millisecond), err)
		sleep(ctx, backoff)
	}
}

// waitForKey waits unauthorizedWait before trying the same key again, but
// rereads the key file every interval: a re-enroll (`nexus-agent enroll`
// while the service runs) writes a new key, and it is used at once.
func (a *agent) waitForKey(ctx context.Context) {
	until := time.NewTimer(unauthorizedWait)
	defer until.Stop()
	tick := time.NewTicker(a.interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-until.C:
			return
		case <-tick.C:
			if k, err := readKey(); err == nil && k != "" && k != a.c.Key {
				log.Printf("agent key file changed; reconnecting with the new key")
				a.c.Key = k
				return
			}
		}
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// batch is what one Batch message carries and how to commit it after its ack.
type batch struct {
	samples   []wire.Sample
	q         *buffer.Buffer // the buffer the cursor belongs to (nil: none)
	cur       buffer.Cursor
	unbufUpTo uint64 // unbuffered samples with id < unbufUpTo are in this batch
}

// nextBatch: the oldest buffered samples, then in-memory ones, up to
// maxValues values (always at least one sample when any is waiting).
func (a *agent) nextBatch(maxValues int) batch {
	var b batch
	values := 0
	if q := a.q.Load(); q != nil {
		s, cur, err := q.Batch(maxValues)
		if err != nil {
			a.warn(time.Now(), fmt.Errorf("buffer: read: %w", err))
		} else {
			b.samples, b.q, b.cur = s, q, cur
			for _, x := range s {
				values += len(x.Values)
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	b.unbufUpTo = a.unbufBase
	for _, s := range a.unbuffered {
		if len(b.samples) > 0 && values+len(s.Values) > maxValues {
			break
		}
		b.samples = append(b.samples, s)
		values += len(s.Values)
		b.unbufUpTo++
	}
	return b
}

// nextFit is nextBatch made small enough: the value limit is halved until
// the encoded message is at most maxBatchBytes (the core refuses over 1 MiB,
// and a refused batch would be resent forever). A single sample that can
// never fit is discarded and logged. msg is nil when nothing is waiting.
func (a *agent) nextFit(seq uint64) (batch, *agentv1.AgentMessage) {
	for limit := maxBatchValues; ; limit = max(limit/2, 1) {
		b := a.nextBatch(limit)
		if len(b.samples) == 0 {
			return b, nil
		}
		msg := batchMsg(seq, b.samples)
		size := proto.Size(msg)
		if size <= maxBatchBytes {
			return b, msg
		}
		if len(b.samples) == 1 {
			log.Printf("sample with %d values is %d bytes, over the %d byte limit: discarded",
				len(b.samples[0].Values), size, maxBatchBytes)
			a.commit(b)
			return batch{}, nil // the next sample tick wakes the sender again
		}
	}
}

// commit removes an acked batch: the buffer cursor, then the in-memory part.
func (a *agent) commit(b batch) {
	if b.q != nil {
		if err := b.q.Commit(b.cur); err != nil {
			// The batch stays on disk and goes again; the core skips duplicates.
			log.Printf("buffer: could not mark batch as sent: %v", err)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if b.unbufUpTo > a.unbufBase {
		n := min(b.unbufUpTo-a.unbufBase, uint64(len(a.unbuffered)))
		a.unbuffered = a.unbuffered[n:]
		a.unbufBase += n
	}
}

func batchMsg(seq uint64, samples []wire.Sample) *agentv1.AgentMessage {
	ps := make([]*agentv1.Sample, len(samples))
	for i, s := range samples {
		ps[i] = wire.SampleToProto(s)
	}
	return &agentv1.AgentMessage{Msg: &agentv1.AgentMessage_Batch{Batch: &agentv1.Batch{Seq: seq, Samples: ps}}}
}

// session is one stream: Hello, Inventory, then batches back to back until
// the buffer is empty, then wait for new samples. It returns when the stream
// ends; whatever wasn't acked stays buffered for the next session.
// SetLive from the core is routed to the live sampler; LiveSamples are sent
// from liveOut while idle or waiting for an ack (never buffered).
func (a *agent) session(ctx context.Context, backoff *time.Duration) error {
	st := a.c.Open(ctx)
	msgs := make(chan *agentv1.ServerMessage)
	recvErr := make(chan error, 1)
	done := make(chan struct{})
	// LIFO: stop accepting SetLive → close stream → turn live off.
	// So a late SetLive after Unwatch cannot re-arm sampling until TTL.
	defer a.offerLive(&agentv1.SetLive{})
	defer a.offerDetail(&agentv1.SetStoreDetail{})
	defer st.Close()
	defer close(done)
	go func() {
		for {
			m, err := st.Receive()
			if err != nil {
				recvErr <- err
				return
			}
			// SetLive must not sit on msgs (waitAck would swallow it).
			if sl := m.GetSetLive(); sl != nil {
				select {
				case <-done:
					return
				default:
					a.offerLive(&agentv1.SetLive{
						IntervalSeconds: sl.GetIntervalSeconds(),
						TtlSeconds:      sl.GetTtlSeconds(),
					})
				}
				continue
			}
			if sd := m.GetSetStoreDetail(); sd != nil {
				select {
				case <-done:
					return
				default:
					a.offerDetail(&agentv1.SetStoreDetail{
						IntervalSeconds: sd.GetIntervalSeconds(),
						TtlSeconds:      sd.GetTtlSeconds(),
					})
				}
				continue
			}
			select {
			case msgs <- m:
			case <-done:
				return
			}
		}
	}()
	// Shutdown: half-close so the core ends the stream cleanly ("closed by
	// the agent"), and wait briefly for that before the deferred Close.
	politeClose := func() error {
		_ = st.CloseSend()
		deadline := time.After(closeWait)
		for {
			select {
			case <-recvErr:
				return ctx.Err()
			case <-msgs: // a late ack; drained so the receiver reaches the end
			case <-deadline:
				return ctx.Err()
			}
		}
	}
	// A failed Send usually means the core ended the stream; Receive has the reason.
	sendErr := func(err error) error {
		select {
		case rerr := <-recvErr:
			return rerr
		case <-time.After(5 * time.Second):
			return err
		}
	}
	sendLive := func(s wire.Sample) error {
		return st.Send(wire.LiveToProto([]wire.Sample{s}))
	}

	hello := &agentv1.AgentMessage{Msg: &agentv1.AgentMessage_Hello{Hello: &agentv1.Hello{Version: a.version}}}
	if err := st.Send(hello); err != nil {
		return sendErr(err)
	}
	if err := a.sendInventory(ctx, st, true); err != nil {
		return sendErr(err)
	}

	invCheck := time.NewTicker(inventoryCheckEvery)
	defer invCheck.Stop()
	var seq uint64
	for {
		b, msg := a.nextFit(seq + 1)
		if msg == nil {
			select {
			case <-ctx.Done():
				return politeClose()
			case err := <-recvErr:
				return err
			case <-msgs: // nothing expected while idle (SetLive already diverted)
			case s := <-a.liveOut:
				if err := sendLive(s); err != nil {
					return sendErr(err)
				}
			case <-a.wake:
			case <-invCheck.C:
				if err := a.sendInventory(ctx, st, false); err != nil {
					return sendErr(err)
				}
			}
			continue
		}
		seq++
		if err := st.Send(msg); err != nil {
			return sendErr(err)
		}
		ack, err := a.waitAck(ctx, st, seq, msgs, recvErr)
		if err != nil {
			if ctx.Err() != nil {
				// Not committed: the batch is resent after the restart, and
				// the core skips it as duplicates if it was stored.
				return politeClose()
			}
			return err
		}
		a.commit(b)
		*backoff = 0
		switch {
		case ack.GetRejected():
			log.Printf("batch of %d samples rejected and discarded: %s", len(b.samples), ack.GetReason())
		case ack.GetDropped() > 0:
			log.Printf("core dropped %d points outside its time window — check this host's clock", ack.GetDropped())
		}
	}
}

// waitAck waits for the Ack of seq. Live samples are still forwarded while
// waiting so a slow ack cannot block 2 s updates. No ack within ackTimeout
// ends the stream (the deferred Close unblocks the receiver); the batch is resent later.
func (a *agent) waitAck(ctx context.Context, st *client.Stream, seq uint64, msgs <-chan *agentv1.ServerMessage, recvErr <-chan error) (*agentv1.Ack, error) {
	t := time.NewTimer(ackTimeout)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case err := <-recvErr:
			return nil, err
		case <-t.C:
			return nil, fmt.Errorf("%w for batch %d within %s", errAckTimeout, seq, ackTimeout)
		case s := <-a.liveOut:
			if err := st.Send(wire.LiveToProto([]wire.Sample{s})); err != nil {
				return nil, err
			}
		case m := <-msgs:
			if ack := m.GetAck(); ack != nil && ack.GetSeq() == seq {
				return ack, nil
			}
		}
	}
}

// sendInventory sends the full inventory: always on a new stream (force),
// otherwise when it changed or an hour has passed. No ack: a lost one is
// simply sent again on the next stream.
func (a *agent) sendInventory(ctx context.Context, st *client.Stream, force bool) error {
	v := a.inv(ctx)
	j, _ := json.Marshal(v)
	h := sha256.Sum256(j)
	now := time.Now()
	if !force && h == a.invHash && now.Sub(a.invSent) < inventoryEvery {
		return nil
	}
	msg := &agentv1.AgentMessage{Msg: &agentv1.AgentMessage_Inventory{Inventory: wire.InventoryToProto(v)}}
	if err := st.Send(msg); err != nil {
		return err
	}
	a.invHash, a.invSent = h, now
	return nil
}
