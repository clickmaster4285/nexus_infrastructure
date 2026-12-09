package buffer

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/agent/internal/wire"
)

const (
	segPrefix     = "seg-"
	segSuffix     = ".jsonl"
	ackedFile     = "acked"
	lockFile      = "lock"
	maxCorruptLog = 10
)

// segment is the in-memory index of one segment file. The samples
// themselves stay on disk.
type segment struct {
	seq    uint64
	lines  int   // complete lines in the file (corrupt ones included)
	valid  int   // lines that parse as a sample
	size   int64 // bytes of complete lines
	first  time.Time
	newest time.Time // latest sample time in the file (clocks can jump back)
}

func segName(seq uint64) string { return fmt.Sprintf("%s%020d%s", segPrefix, seq, segSuffix) }

func parseSeq(name string) (uint64, bool) {
	if !strings.HasPrefix(name, segPrefix) || !strings.HasSuffix(name, segSuffix) {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(name, segPrefix), segSuffix), 10, 64)
	return n, err == nil && n > 0
}

func (s *segment) add(t time.Time, size int) {
	s.lines++
	s.valid++
	s.size += int64(size)
	if s.first.IsZero() {
		s.first = t
	}
	if t.After(s.newest) {
		s.newest = t
	}
}

// jsonLine is one buffer line: exactly the JSON the API receives, plus '\n'.
func jsonLine(s wire.Sample) ([]byte, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func parseLine(line []byte) (wire.Sample, bool) {
	var s wire.Sample
	if err := json.Unmarshal(line, &s); err != nil || s.Time.IsZero() {
		return s, false
	}
	return s, true
}

// scanSegment builds the index of one file. A half-written last line (power
// cut during a write) is cut off. validInAck counts valid lines among the
// first ackLines lines (pass -1 when this is not the acked segment).
func scanSegment(path string, seq uint64, ackLines int, corrupt *int) (seg *segment, validInAck int, err error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	seg = &segment{seq: seq}
	r := bufio.NewReader(f)
	for {
		line, rerr := r.ReadBytes('\n')
		if rerr == io.EOF {
			if len(line) > 0 {
				log.Printf("buffer: cut half-written last line in %s", filepath.Base(path))
				if err := f.Truncate(seg.size); err != nil {
					return nil, 0, err
				}
			}
			return seg, validInAck, nil
		}
		if rerr != nil {
			return nil, 0, rerr
		}
		s, ok := parseLine(line)
		if !ok {
			seg.lines++
			seg.size += int64(len(line))
			*corrupt++
			if *corrupt <= maxCorruptLog {
				log.Printf("buffer: skipped corrupt line in %s:%d", filepath.Base(path), seg.lines)
			}
			continue
		}
		seg.add(s.Time, len(line))
		if ackLines >= 0 && seg.lines <= ackLines {
			validInAck++
		}
	}
}

// lineReader reads whole lines ('\n'-terminated) of any length.
type lineReader struct{ r *bufio.Reader }

func newLineReader(f io.Reader) *lineReader { return &lineReader{bufio.NewReader(f)} }

// next returns the next complete line; a missing or half line is an error
// (the index said it exists, so the file changed under us).
func (l *lineReader) next() ([]byte, error) {
	line, err := l.r.ReadBytes('\n')
	if err == io.EOF {
		return nil, io.ErrUnexpectedEOF
	}
	return line, err
}

// readAcked returns the segment name and line count from the acked file, or
// "" when it is missing or unreadable (nothing sent yet).
func readAcked(dir string) (string, int) {
	b, err := os.ReadFile(filepath.Join(dir, ackedFile))
	if err != nil {
		return "", 0
	}
	f := strings.Fields(string(b))
	if len(f) != 2 {
		return "", 0
	}
	n, err := strconv.Atoi(f[1])
	if _, ok := parseSeq(f[0]); !ok || err != nil || n < 0 {
		return "", 0
	}
	return f[0], n
}

// writeAcked replaces the acked file atomically (temp file, fsync, rename).
func writeAcked(dir, name string, lines int) error {
	tmp := filepath.Join(dir, ackedFile+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(f, "%s %d\n", name, lines); err != nil {
		f.Close()
		return err
	}
	if err := syncFile(f); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, ackedFile))
}

// lockDir takes an exclusive flock so two agents never share one buffer.
func lockDir(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, lockFile), os.O_CREATE|os.O_RDWR, 0o640)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("buffer %s is in use by another nexus-agent (is the service already running?)", dir)
		}
		return nil, err
	}
	return f, nil
}

// syncDir makes a new or removed file name survive a power cut.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = syncFile(d)
		d.Close()
	}
}
