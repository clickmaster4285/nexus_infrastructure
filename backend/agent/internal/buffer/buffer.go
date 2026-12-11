// Package buffer keeps samples on disk until the core confirms them, so an
// agent restart or a host reboot while the API is down loses nothing.
//
// Layout (dir is /var/lib/nexus-agent/buffer):
//
//	lock                            flock, held while an agent runs
//	seg-00000000000000000001.jsonl  one JSON line per sample (exactly what the API receives)
//	acked                           "seg-…0001.jsonl 42" = the first 42 lines of that segment are sent
//
// Segments are numbered, not named by time (clocks jump). A new one starts
// at SegmentBytes or when its first sample is SegmentAge old. Fully sent
// segments are deleted. Limits: MaxAge and MaxBytes, oldest dropped first.
// Only the index lives in memory; samples are read back from disk per batch.
package buffer

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
)

type Options struct {
	MaxAge       time.Duration // samples older than this are dropped
	MaxBytes     int64         // total size of all segments
	SegmentBytes int64         // start a new segment at this size
	SegmentAge   time.Duration // ... or when its first sample is this old
}

// DefaultOptions: 24 h / 50 MB (spec), 256 KiB or 1 h per segment.
func DefaultOptions() Options {
	return Options{MaxAge: 24 * time.Hour, MaxBytes: 50 << 20, SegmentBytes: 256 << 10, SegmentAge: time.Hour}
}

// Test hooks.
var (
	syncFile = func(f *os.File) error { return f.Sync() }
	nowFn    = time.Now
)

// Cursor marks "sent up to here": the first lines of segment seq (valid of
// them are samples). Get one from Batch, hand it to Commit.
type Cursor struct {
	seq   uint64
	lines int
	valid int
}

type Buffer struct {
	mu       sync.Mutex
	dir      string
	opt      Options
	lock     *os.File
	segs     []*segment // oldest first; the last one is appended to
	ackLines int        // lines of segs[0] already sent
	ackValid int        // samples among them
	lastSeq  uint64     // highest segment number ever used (also from acked)
	active   *os.File   // append handle of the last segment, opened lazily
}

// Open loads (or creates) the buffer in dir. It fails if another agent holds it.
func Open(dir string, opt Options) (*Buffer, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	lock, err := lockDir(dir)
	if err != nil {
		return nil, err
	}
	b := &Buffer{dir: dir, opt: opt, lock: lock}
	if err := b.load(); err != nil {
		b.Close()
		return nil, err
	}
	if n := b.Len(); n > 0 {
		log.Printf("buffer: %d samples pending from previous run", n)
	}
	return b, nil
}

func (b *Buffer) load() error {
	ackName, ackLines := readAcked(b.dir)
	ackSeq, _ := parseSeq(ackName)
	b.lastSeq = ackSeq

	paths, err := filepath.Glob(filepath.Join(b.dir, segPrefix+"*"+segSuffix))
	if err != nil {
		return err
	}
	type file struct {
		seq  uint64
		path string
	}
	var files []file
	for _, p := range paths {
		if seq, ok := parseSeq(filepath.Base(p)); ok {
			files = append(files, file{seq, p})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].seq < files[j].seq })

	corrupt := 0
	for _, f := range files {
		if f.seq > b.lastSeq {
			b.lastSeq = f.seq
		}
		if f.seq < ackSeq {
			// Fully sent; the agent stopped between writing acked and deleting it.
			if err := os.Remove(f.path); err != nil {
				return err
			}
			continue
		}
		limit := -1
		if f.seq == ackSeq {
			limit = ackLines
		}
		seg, validInAck, err := scanSegment(f.path, f.seq, limit, &corrupt)
		if err != nil {
			return fmt.Errorf("buffer: read %s: %w", filepath.Base(f.path), err)
		}
		if f.seq == ackSeq {
			b.ackLines, b.ackValid = min(ackLines, seg.lines), validInAck
		}
		b.segs = append(b.segs, seg)
	}
	if corrupt > maxCorruptLog {
		log.Printf("buffer: skipped %d corrupt lines in total", corrupt)
	}
	if len(b.segs) > 0 && b.segs[0].seq != ackSeq {
		b.ackLines, b.ackValid = 0, 0
	}
	return b.dropSent()
}

func (b *Buffer) path(seq uint64) string { return filepath.Join(b.dir, segName(seq)) }

// Push appends one sample and fsyncs it.
func (b *Buffer) Push(s wire.Sample) error {
	line, err := jsonLine(s)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	var last *segment
	if len(b.segs) > 0 {
		last = b.segs[len(b.segs)-1]
	}
	switch {
	case last == nil || b.full(last, s.Time, len(line)):
		if last, err = b.newSegment(); err != nil {
			return err
		}
	case b.active == nil:
		if b.active, err = os.OpenFile(b.path(last.seq), os.O_WRONLY|os.O_APPEND, 0); err != nil {
			return err
		}
	}
	if _, err := b.active.Write(line); err != nil {
		_ = b.active.Truncate(last.size) // don't leave half a line behind
		return err
	}
	last.add(s.Time, len(line))
	return syncFile(b.active)
}

func (b *Buffer) full(seg *segment, t time.Time, lineLen int) bool {
	if seg.size == 0 {
		return false
	}
	if seg.size+int64(lineLen) > b.opt.SegmentBytes {
		return true
	}
	return !seg.first.IsZero() && t.Sub(seg.first) >= b.opt.SegmentAge
}

func (b *Buffer) newSegment() (*segment, error) {
	if b.active != nil {
		b.active.Close()
		b.active = nil
	}
	seq := b.lastSeq + 1
	f, err := os.OpenFile(b.path(seq), os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return nil, err
	}
	syncDir(b.dir)
	b.lastSeq, b.active = seq, f
	seg := &segment{seq: seq}
	b.segs = append(b.segs, seg)
	if len(b.segs) == 1 {
		b.ackLines, b.ackValid = 0, 0
	}
	return seg, nil
}

// Batch returns the oldest unsent samples, up to maxValues values in total
// (a sample is never split; at least one is returned when any is pending),
// and the cursor to Commit once the API confirmed them. Corrupt lines and
// samples older than MaxAge are skipped and covered by the cursor.
//
// A segment that was deleted or cut short behind the buffer's back (by hand,
// a full disk, a filesystem repair) is re-scanned and its lost samples are
// logged, instead of failing every Batch from then on.
func (b *Buffer) Batch(maxValues int) ([]wire.Sample, Cursor, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cutoff := nowFn().Add(-b.opt.MaxAge)
	// Each repair removes or fixes one segment, so this ends.
	for repairs := 0; ; repairs++ {
		out, cur, tooOld, bad, err := b.collect(maxValues, cutoff)
		if err == nil {
			if tooOld > 0 {
				log.Printf("buffer: skipped %d samples older than %s", tooOld, b.opt.MaxAge)
			}
			return out, cur, nil
		}
		changed := errors.Is(err, os.ErrNotExist) || errors.Is(err, io.ErrUnexpectedEOF)
		if !changed || bad < 0 || repairs > len(b.segs) {
			return nil, Cursor{}, err
		}
		if rerr := b.repair(bad); rerr != nil {
			return nil, Cursor{}, rerr
		}
	}
}

// repair re-reads segs[i] after it changed on disk. A missing file leaves
// the index (for segs[0], acked moves on as in dropFirst); a shorter one gets
// a fresh index entry. The lost unsent samples are logged once.
func (b *Buffer) repair(i int) error {
	seg := b.segs[i]
	name := segName(seg.seq)
	limit := -1
	if i == 0 {
		limit = b.ackLines
	}
	corrupt := 0
	fresh, validInAck, err := scanSegment(b.path(seg.seq), seg.seq, limit, &corrupt)
	if errors.Is(err, os.ErrNotExist) {
		log.Printf("buffer: segment %s missing, %d samples lost", name, b.unsent(i))
		if i == len(b.segs)-1 && b.active != nil {
			b.active.Close() // still points at the deleted file
			b.active = nil
		}
		if i == 0 {
			return b.dropFirst()
		}
		b.segs = append(b.segs[:i], b.segs[i+1:]...)
		return nil
	}
	if err != nil {
		return err
	}
	before := b.unsent(i)
	b.segs[i] = fresh
	if i == 0 {
		b.ackLines, b.ackValid = min(b.ackLines, fresh.lines), validInAck
	}
	log.Printf("buffer: segment %s shorter than expected, %d samples lost", name, max(0, before-b.unsent(i)))
	if i == 0 {
		return b.dropSent()
	}
	return nil
}

// collect reads the oldest unsent samples for Batch. On a read error, bad is
// the index of the segment that failed (else -1).
func (b *Buffer) collect(maxValues int, cutoff time.Time) (out []wire.Sample, cur Cursor, tooOld, bad int, err error) {
	var (
		total   int
		stopped bool
	)
	for i, seg := range b.segs {
		start, valid := 0, 0
		if i == 0 {
			start, valid = b.ackLines, b.ackValid
		}
		if start >= seg.lines {
			cur = Cursor{seg.seq, seg.lines, seg.valid}
			continue
		}
		err := readLines(b.path(seg.seq), start, seg.lines, func(n int, line []byte) bool {
			s, ok := parseLine(line)
			if ok && !s.Time.Before(cutoff) && len(out) > 0 && total+len(s.Values) > maxValues {
				stopped = true
				return false
			}
			if ok {
				valid++
				if s.Time.Before(cutoff) {
					tooOld++
				} else {
					out = append(out, s)
					total += len(s.Values)
				}
			}
			cur = Cursor{seg.seq, n, valid}
			return true
		})
		if err != nil {
			return nil, Cursor{}, 0, i, err
		}
		if stopped {
			break
		}
	}
	return out, cur, tooOld, -1, nil
}

// readLines calls fn for lines [from, to) of path; n is the 1-based number
// of the line just read. fn returns false to stop.
func readLines(path string, from, to int, fn func(n int, line []byte) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := newLineReader(f)
	for n := 1; n <= to; n++ {
		line, err := r.next()
		if err != nil {
			return err
		}
		if n <= from {
			continue
		}
		if !fn(n, line) {
			return nil
		}
	}
	return nil
}

// Commit records that everything up to c was sent. acked is written first,
// then fully sent segments are deleted, so a crash in between is harmless.
func (b *Buffer) Commit(c Cursor) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c.seq == 0 || len(b.segs) == 0 {
		return nil
	}
	k := -1
	for i, s := range b.segs {
		if s.seq == c.seq {
			k = i
			break
		}
	}
	if k < 0 || (k == 0 && c.lines <= b.ackLines) {
		return nil // already committed or pruned meanwhile
	}
	if err := writeAcked(b.dir, segName(c.seq), c.lines); err != nil {
		return err
	}
	for _, s := range b.segs[:k] {
		if err := os.Remove(b.path(s.seq)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	b.segs = b.segs[k:]
	b.ackLines, b.ackValid = c.lines, c.valid
	return b.dropSent()
}

// dropSent deletes fully sent segments, except the newest (still appended to).
func (b *Buffer) dropSent() error {
	for len(b.segs) > 1 && b.ackLines >= b.segs[0].lines {
		if err := b.dropFirst(); err != nil {
			return err
		}
	}
	return nil
}

// dropFirst removes the oldest segment and moves acked past it.
func (b *Buffer) dropFirst() error {
	gone := b.segs[0]
	if len(b.segs) > 1 {
		if err := writeAcked(b.dir, segName(b.segs[1].seq), 0); err != nil {
			return err
		}
	} else {
		if b.active != nil {
			b.active.Close()
			b.active = nil
		}
		if err := writeAcked(b.dir, segName(gone.seq), gone.lines); err != nil {
			return err
		}
	}
	if err := os.Remove(b.path(gone.seq)); err != nil && !os.IsNotExist(err) {
		return err
	}
	b.segs = b.segs[1:]
	b.ackLines, b.ackValid = 0, 0
	return nil
}

// unsent is the number of samples in segs[i] not yet sent.
func (b *Buffer) unsent(i int) int {
	if i == 0 {
		return b.segs[0].valid - b.ackValid
	}
	return b.segs[i].valid
}

// Prune enforces MaxAge and MaxBytes, oldest segments first, and returns how
// many unsent samples were dropped. Age compares a segment's newest sample,
// so a clock jump backwards never drops fresh data.
func (b *Buffer) Prune(now time.Time) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cutoff := now.Add(-b.opt.MaxAge)
	dropped := 0
	for len(b.segs) > 0 {
		s := b.segs[0]
		old := !s.newest.IsZero() && s.newest.Before(cutoff)
		empty := s.valid == 0 && len(b.segs) > 1
		if !old && !empty {
			break
		}
		dropped += b.unsent(0)
		if err := b.dropFirst(); err != nil {
			return dropped, err
		}
	}
	var total int64
	for _, s := range b.segs {
		total += s.size
	}
	for len(b.segs) > 1 && total > b.opt.MaxBytes {
		total -= b.segs[0].size
		dropped += b.unsent(0)
		if err := b.dropFirst(); err != nil {
			return dropped, err
		}
	}
	return dropped, nil
}

// Len is the number of samples not yet sent.
func (b *Buffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for i := range b.segs {
		n += b.unsent(i)
	}
	return n
}

func (b *Buffer) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active != nil {
		b.active.Close()
		b.active = nil
	}
	if b.lock != nil {
		err := b.lock.Close() // closing the file releases the flock
		b.lock = nil
		return err
	}
	return nil
}
