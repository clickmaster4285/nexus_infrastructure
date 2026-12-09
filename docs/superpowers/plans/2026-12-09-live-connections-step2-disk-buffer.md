# Live connections · Step 2: Disk buffer in the agent (implementation plan)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Samples the agent couldn't send yet survive an agent restart or a host reboot while the API is down, for up to 24 h (or 50 MB), and are sent once the API is back. Nothing is lost and nothing is doubled.

**Architecture:** `internal/buffer` is rewritten in place. Instead of an in-memory slice, it keeps samples in plain append-only files: one JSON line per sample, rotated into small segment files under `/var/lib/nexus-agent/buffer/`. A small `acked` file records "sent up to here". The runner keeps its loop: Prune → Push → Batch → send → Commit, now against disk. Sample times are rounded to whole milliseconds when they are taken, so a resend always carries the exact same time (Step 1's duplicate check depends on that). Transport stays HTTP; Step 3 reuses this buffer.

**Tech Stack:** Go 1.27 (`backend/agent`, its own module), standard library only (no new dependency), Linux `flock`.

**Spec:** [docs/superpowers/specs/2026-12-07-live-connections-design.md](../specs/2026-12-07-live-connections-design.md), section "Step 2: Disk buffer in the agent" (approved 2026-12-09). Step 1 review notes: [.superpowers ledger](../../../.superpowers/sdd/2026-12-09-live-connections-step1-no-duplicates/progress.md), "Final: minor" lines.

## Global Constraints

- **Limits (spec):** keep at most **24 h** of samples or **50 MB** on disk, whichever is hit first. The oldest are dropped first and the drop is logged.
- **Where:** `/var/lib/nexus-agent/buffer/` (inside `config.StateDir`, already writable under systemd's `ProtectSystem=strict`). Use `config.Path(...)`, so `NEXUS_AGENT_ROOT` dev runs work.
- **Format (owner's preference, readable with `cat`):** one JSON line per `wire.Sample`, exactly the JSON the API receives. No new dependency.
- **Written before sending, removed only after the API confirms.** A batch the API rejects as invalid (`client.ErrRejected`, the 400) is dropped and logged, never retried forever (as today).
- **While revoked (401):** keep sampling into the buffer within the same limits. The runner already does this during its 60 s waits; keep it.
- **A half-written or corrupt line** (power cut) is skipped with a log line, never a crash.
- **Agent footprint (spec anti-goal):** < 1 % CPU, < 30 MB RAM, disk ≤ 50 MB. The buffer must **not** load all samples into memory.
- **Agent version:** `0.1.2` (`-ldflags "-X main.version=0.1.2"`). `0.2.0` is kept for the gRPC agent (Step 3). The upgrade replaces the binary only: no re-enroll, config and key unchanged.
- **Values chosen by the planner (spec left them to the builder):** segment rotates at **256 KiB** or when its first sample is **1 h** old. The `acked` file is written via temp + fsync + rename. Each Push is fsynced (one small write every 15 s; it survives power loss). Batches still stop at ≤ 5000 values.
- **No tests in the repo.** Scratch tests live in `/tmp/claude-1000/s/472827029050/scratchpad/ls2/` and run with `go test -overlay ls2/overlay.json`. Test files are overlaid as `backend/agent/internal/<pkg>/zz_ls2_<topic>_test.go`. Tests use `t.TempDir()` and never touch `/var/lib`.
- **Don't delete files**: list them for the user. **The user commits**: give a commit message. **Don't touch `:5000`**: VM checks that stop the API are the user's steps.
- **After each task:** list every changed file with before → now → why, short.

## Review Focus

1. **Two agents on the same buffer dir** (someone runs `sudo nexus-agent run` by hand while the service runs) → the second one fails at start with a clear message instead of corrupting files. Test: `TestOpenLocked` (Task 2).
2. **Disk full or the buffer dir unwritable** → the agent keeps reporting live (the sample goes straight out, unbuffered) and logs it at most once a minute, instead of stopping or crash-looping. Test: `TestRunnerPushFailsStillSends` (Task 3).
3. **A crash between "API said OK" and "acked written"** → after restart that batch is sent again and the API counts it as duplicates; nothing is stored twice. Test: `TestRunnerResendAfterCrash` (Task 3).
4. **The host clock jumps backwards** (NTP fix) → samples with older times than ones already buffered are still kept and sent in buffer order. Age pruning compares each sample's own time, and a sample isn't dropped as "old" just because of where it sits. Test: `TestPruneClockJump` (Task 2).
5. **Very long outage** (50 MB worth of samples) → disk stays ≤ 50 MB, memory stays flat (< 30 MB heap), the oldest samples are dropped and logged. Test: `TestLongOutageLimits` (Task 2).

---

### Task 1: Sample times in whole milliseconds

**Files:**
- Modify: `backend/agent/internal/collect/metrics.go` (`Sample`)
- Modify: `backend/agent/internal/wire/wire.go` (comment on `Sample.Time`)
- Test: `scratchpad/ls2/zz_ls2_collect_test.go` → `backend/agent/internal/collect/`

**Interfaces:**
- Produces: `wire.Sample.Time` always has `Nanosecond() % 1_000_000 == 0` and no monotonic clock reading. Task 2 relies on this to write and read back identical times.

- [ ] **Step 1: Write `TestSampleTimeWholeMillis`.** Call `NewCollector().Sample(ctx, t)` with `t = time.Date(2026,12,9,10,0,0,123456789,time.UTC)`. Assert `s.Time.Equal(time.Date(2026,12,9,10,0,0,123000000,time.UTC))`. Also assert that `json.Marshal` → `json.Unmarshal` of `s` gives a `Time` that is `Equal` and has the same `Format(time.RFC3339Nano)` string.
- [ ] **Step 2: Run it and see it fail.** `cd backend/agent && go test -overlay /tmp/claude-1000/s/472827029050/scratchpad/ls2/overlay.json ./internal/collect -run TestSampleTimeWholeMillis -v` → FAIL (`.123456789` kept).
- [ ] **Step 3: Implement.** In `Sample`, set `Time: now.Truncate(time.Millisecond)`; `Truncate` also drops the monotonic reading. Add a comment on `wire.Sample.Time`: "Whole milliseconds; a resend must carry exactly this value (the API skips duplicates by time)."
- [ ] **Step 4: Run it and see it pass.** Same command → PASS.

---

### Task 2: Disk-backed `buffer` package

**Files:**
- Rewrite: `backend/agent/internal/buffer/buffer.go`. Keep the package name; the in-memory `Queue` is replaced.
- Create (if `buffer.go` would pass ~250 lines): `backend/agent/internal/buffer/segment.go` (file reading/writing helpers)
- Test: `scratchpad/ls2/zz_ls2_buffer_test.go` → `backend/agent/internal/buffer/`

**Interfaces:**
- Produces:
  ```go
  type Options struct {
      MaxAge       time.Duration // 24 h
      MaxBytes     int64         // 50 MB (50 << 20)
      SegmentBytes int64         // 256 KiB
      SegmentAge   time.Duration // 1 h
  }
  func DefaultOptions() Options
  func Open(dir string, opt Options) (*Buffer, error) // creates dir 0750, takes an flock on dir/lock
  func (b *Buffer) Push(s wire.Sample) error          // append one JSON line + fsync
  func (b *Buffer) Batch(maxValues int) ([]wire.Sample, Cursor, error) // oldest unacked; never splits a sample; ≥1 when non-empty
  func (b *Buffer) Commit(c Cursor) error              // marks everything up to c as sent
  func (b *Buffer) Prune(now time.Time) (dropped int, err error) // age + size limits
  func (b *Buffer) Len() int                           // unacked samples
  func (b *Buffer) Close() error
  type Cursor struct{ /* unexported: segment + line */ }
  ```
- Test hook: `var syncFile = func(f *os.File) error { return f.Sync() }`, so the long-outage test can skip fsync.

**Layout on disk:**
```
/var/lib/nexus-agent/buffer/
  lock                              flock, held while the agent runs
  seg-00000000000000000001.jsonl    one JSON line per sample, oldest segment
  seg-00000000000000000002.jsonl    newest segment (appended to)
  acked                             "seg-00000000000000000001.jsonl 42\n" = first 42 lines of that segment are sent
```
- Segment names use a zero-padded increasing sequence, so sorting by name = sorting by order. Do not name segments by time: the clock can jump.
- When every line of a non-newest segment is acked, delete that segment and move `acked` to the next one.
- `Open` rebuilds the in-memory index (segment name, line count, size, first and last sample time) by scanning the files once. It logs `buffer: N samples pending from previous run` when N > 0. Memory holds only this index, never the samples.
- A line that fails to parse (including a half-written last line) is skipped with `buffer: skipped corrupt line in <seg>:<line>`. `Batch` returns a Cursor past it, so `Commit` moves on. Before appending, `Push` truncates the newest segment's unparsable last line, so new lines never stick to it.
- `Prune`: first drop whole acked or unacked segments whose **last** sample is older than `now − MaxAge`. Then, while total size > `MaxBytes`, drop the oldest segment. Return the number of unacked samples dropped. `Batch` also skips individual samples older than `now − MaxAge` (they're counted in the next Prune's log), so the API never receives points beyond its 25 h window.

- [ ] **Step 1: Write the tests.**
  - `TestPushBatchCommit`: push 3 → `Len()==3`. `Batch(5000)` returns the 3 in push order. Commit → `Len()==0`.
  - `TestBatchLimit`: 3 samples × 3 values, `Batch(4)` → first 1 sample. A sample of 10 values with `Batch(4)` → that 1 sample.
  - `TestSurvivesRestart`: push 5, commit the first 2 (`Batch(6)` → 2 samples), `Close`. `Open` the same dir → `Len()==3`. Batch returns samples 3–5, each with `Time.Equal` and the same `Format(RFC3339Nano)` as pushed.
  - `TestCorruptLastLine`: push 2, close, append `{"time":"2026-` to the newest segment, reopen → `Len()==2`, no error. Push 1 more → `Len()==3`. Batch returns all 3 valid samples.
  - `TestCorruptMiddleLine`: write a segment by hand with valid / `garbage` / valid → Batch returns the 2 valid ones. Commit → `Len()==0`, and the log mentions `corrupt line`.
  - `TestRotateAndDeleteAcked`: `SegmentBytes: 1024`. Push until there are ≥ 3 `seg-*.jsonl` files, then Batch/Commit everything → exactly 1 segment file left (the newest), and `Len()==0`.
  - `TestSegmentAgeRotate`: `SegmentAge: time.Hour`. Push a sample at T, then one at T+61 min → 2 segment files.
  - `TestPruneByAge`: push samples at now−30 h, now−25 h, now−1 h (`SegmentBytes` small, so each sits in its own segment). `Prune(now)` → `dropped==2`, `Len()==1`.
  - `TestPruneClockJump`: push at now, then at now−2 h (clock moved back), then now+1 s → `Prune(now)` drops nothing, Batch returns all 3 in push order.
  - `TestPruneBySize`: `MaxBytes: 4096, SegmentBytes: 1024`. Push ~40 samples of ~200 B → the total size of `seg-*` files ≤ 4096 + 1024. The oldest samples are gone and the newest is present.
  - `TestOpenLocked`: `Open(dir)` twice without Close → the 2nd returns an error containing `another nexus-agent`.
  - `TestLongOutageLimits` (slow, `syncFile` stubbed): `DefaultOptions()`. Push 60 000 realistic samples (17 values each, 15 s apart, ending now) with `Prune` after each push, as the runner does. At the end: `seg-*` total ≤ 50 MB + 256 KiB, `runtime.MemStats.HeapAlloc` after `runtime.GC()` < 30 MB, and the first Batch sample is newer than now − 24 h.
- [ ] **Step 2: Run them and see them fail.** `cd backend/agent && go test -overlay …/ls2/overlay.json ./internal/buffer -v` → build failure (`Open` undefined).
- [ ] **Step 3: Implement** the interface and layout above. `acked` is written to `acked.tmp`, fsynced, then renamed. A missing `acked` means nothing has been sent yet.
- [ ] **Step 4: Run them and see them pass.** Same command with `-timeout 5m` → all PASS. Log the `TestLongOutageLimits` time and heap.

---

### Task 3: Runner uses the disk buffer; agent 0.1.2

**Files:**
- Modify: `backend/agent/internal/runner/runner.go`
- Test: `scratchpad/ls2/zz_ls2_runner_test.go` → `backend/agent/internal/runner/`

**Interfaces:**
- Consumes: Task 2's `buffer.Open`, `DefaultOptions`, `Push`, `Batch`, `Commit`, `Prune`, `Len`, `Close`.
- Produces: test hook `var bufferDir = func() string { return config.Path(config.StateDir + "/buffer") }`. `run(...)` opens the buffer from `bufferDir()` and closes it on return.

- [ ] **Step 1: Write the tests.** Use an `httptest` server standing in for the API (counts samples per `time`, can be switched to fail with 500 or 401). Set `intervalOverride = 20ms`, point `bufferDir` at `t.TempDir()`, and use a fake sampler that returns 3 values with increasing times.
  - `TestRunnerSendsAndEmptiesBuffer`: server OK. Run for ~10 ticks → every sample sent exactly once, and the buffer `Len()==0` after the stop.
  - `TestRunnerRestartDuringOutage`: server returns 500. Run ~10 ticks, cancel, start `run` again with the same dir and the server OK → the server receives every sample from both runs, in time order, with no time missing.
  - `TestRunnerResendAfterCrash`: a server that stores and replies OK, but the test makes `Commit` fail once through a hook (simulating a crash before `acked`). Restart → the server receives that batch again. Each time reaches the server at most twice, and is stored once (the server dedupes by time, like the API).
  - `TestRunnerPushFailsStillSends`: `bufferDir` is a path under a read-only dir → `run` still sends each new sample directly. The log line `buffer unavailable` appears at most once per minute, and `run` does not return an error.
  - `TestRunnerUnauthorizedKeepsBuffering`: server returns 401. After ~5 ticks the buffer `Len()` has grown. Switch the server to OK and set the key file hook to a new key → everything is sent.
  - `TestRunnerRejectedDropped`: the server returns 400 for the first batch → that batch is committed (dropped) and logged, and later batches are sent.
- [ ] **Step 2: Run them and see them fail.** `cd backend/agent && go test -overlay …/ls2/overlay.json ./internal/runner -v` → build failure (`bufferDir` undefined / `buffer.New` gone).
- [ ] **Step 3: Implement.**
  - Replace `buffer.New(bufferMaxAge)` with `buffer.Open(bufferDir(), buffer.DefaultOptions())`.
  - If `Open` fails, log `buffer unavailable: <err> — sending without buffer` and run unbuffered: each tick sends only the new sample, and nothing is retried. If `Push` fails, do the same for that sample. Rate-limit that log line to once a minute.
  - `bufferMaxAge` (10 min) goes away. The Prune log becomes `buffer: dropped N samples (older than 24h or over 50MB)`.
  - The send-failure log keeps `(%d buffered)`.
  - `Commit` errors are logged. The batch then stays unacked and will be resent; Step 1 makes that safe.
- [ ] **Step 4: Run all agent tests and see them pass.** Run `cd backend/agent && go test -overlay …/ls2/overlay.json ./... -timeout 5m`, then `go vet ./...` and `go build ./...` → PASS and no errors.
- [ ] **Step 5: Dev run without root.** Run `NEXUS_AGENT_ROOT=$SCRATCH/ls2/root` with a config pointing at `http://192.168.88.36:5099` and a stopped `:5099` (no server). Run `go run ./cmd/nexus-agent run` for ~1 min, then Ctrl-C → `ls $SCRATCH/ls2/root/var/lib/nexus-agent/buffer` shows a segment, and `cat` shows readable JSON lines. (The key is a dummy; this only checks writing.)

---

### Task 4: Upgrade the VM, check the "Done when", write it down

**Files:**
- Modify: `docs/PHASE3.md`:
  - "How it works": one paragraph on the buffer layout and how to look inside it.
  - Install guide: an "Upgrade the agent" block.
  - `backend/agent` row: `buffer` (disk, 24 h / 50 MB).
  - Tick Step 2 under "Next".
- Modify: `PLAN.md`: tick "2 Agent disk buffer".

- [ ] **Step 1: Build.** `cd backend/agent && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-X main.version=0.1.2" -o /tmp/claude-1000/s/472827029050/scratchpad/ls2/nexus-agent ./cmd/nexus-agent`
- [ ] **Step 2: The user upgrades the VM** (no re-enroll):
  ```
  scp /tmp/claude-1000/s/472827029050/scratchpad/ls2/nexus-agent server@192.168.122.212:~
  ssh server@192.168.122.212 'sudo install -m 0755 ~/nexus-agent /usr/local/bin/nexus-agent && sudo systemctl restart nexus-agent && /usr/local/bin/nexus-agent version'
  ```
  Expected: `0.1.2`, and the 1h chart keeps moving.
- [ ] **Step 3: The user runs the spec's "Done when" checks on the VM.** In each case the 1h chart afterwards must show **no gap**. Run the duplicate check (`TestNoExistingDuplicates` from Step 1) after each.
  1. **Look inside:** `sudo ls -la /var/lib/nexus-agent/buffer/` and `sudo tail -n 2 /var/lib/nexus-agent/buffer/seg-*.jsonl` → readable JSON lines.
  2. **Agent restart during an outage:** stop `:5000` → wait 2 min → `sudo systemctl restart nexus-agent` → wait 1 min → start `:5000`. The journal shows `samples pending from previous run`, then the batch sent.
  3. **VM reboot during an outage:** stop `:5000` → `sudo reboot` the VM → wait until it's up plus 1 min → start `:5000`.
  4. **Footprint:** `systemctl status nexus-agent` shows Memory < 30 MB; `sudo du -sh /var/lib/nexus-agent/buffer` is small.
- [ ] **Step 4: Update PHASE3.md and PLAN.md** as listed under Files.
- [ ] **Step 5: Give the commit message** (Tasks 1–4): subject `feat(agent): disk buffer keeps unsent samples across restarts (0.1.2)`, plus 2–3 lines of why.
