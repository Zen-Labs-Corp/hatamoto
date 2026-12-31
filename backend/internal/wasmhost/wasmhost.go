// Package wasmhost runs Hatamoto plugins: Extism (wazero) modules built from
// standard Go (or any Extism PDK language) with a hard sandbox.
//
// Every plugin gets, from its manifest: a cap on linear memory, a per-hook
// call timeout (always on: without it neither the timeout nor a cancelled
// request can stop a spinning guest; 250 ms for filters and 10 s for actions
// unless the manifest says otherwise; it starts once an instance is ready,
// waiting for a slot and starting a cold instance are bounded separately), an empty filesystem, no network, and a pool of
// instances with an admission cap. An instance that saw any error is thrown
// away, because a Go runtime that trapped is poisoned. Plugins load and
// unload without restarting; the registry is an immutable map behind an
// atomic pointer, so the request path takes no host-wide lock.
package wasmhost

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	extism "github.com/extism/go-sdk"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/sdk"
)

// Per-call limits that are not plugin-tunable.
const (
	maxHTTPResponseBytes = 0        // no network: Extism http_request is never granted (see http.fetch)
	maxVarBytes          = 64 << 10 // Extism var store

	maxLogBytes = 4 << 10 // one guest log line, truncated beyond this
	logBurst    = 20      // guest log lines allowed at once ...
	logPerSec   = 10      // ... refilled at this rate; the rest are dropped

	// A hook that traps or times out breakerThreshold calls in a row is skipped,
	// per plugin and export (the circuit breaker): for breakerFirstCooldown the
	// first time, doubling on each re-open without a success in between, at
	// most breakerCooldown. A transient burst (a CPU-starved host) blanks
	// output for seconds; a broken hook settles at one probe per breakerCooldown.
	breakerThreshold     = 3
	breakerFirstCooldown = 5 * time.Second
	breakerCooldown      = 30 * time.Second

	// Getting ready for a call is bounded apart from the guest's deadline
	// (see Call): a call waits at most slotWait(export, timeout) for a free instance
	// slot and maxStartWait for a cold instance to start.
	minSlotWait  = 2 * time.Second
	maxStartWait = 5 * time.Second
	// The guest's own runtime start (a Go reactor's _initialize) runs inside
	// the first call of a new instance, not when the instance is made, so a
	// cold instance's first call gets this much on top of the hook's timeout.
	// Idle it is a few milliseconds; with every core busy it can take longer
	// than a whole filter timeout.
	maxInitWait = time.Second

	// maxTableEntries bounds the summed declared table minimums of a module.
	// Go guests declare about 8k entries.
	maxTableEntries = 1 << 20
)

// callBackstopMS is the Extism timeout every call of the plugin is bounded by,
// on top of its hook's own, shorter deadline (see Call). A rewrite provider's
// answers.rewrite timeout may reach sdk.MaxRewriteTimeoutMS (ADR 0019); every
// other plugin keeps sdk.MaxTimeoutMS.
func callBackstopMS(m sdk.Manifest) uint64 {
	if m.RewriteProvider {
		return sdk.MaxRewriteTimeoutMS
	}
	return sdk.MaxTimeoutMS
}

// slotWait is how long a call to export with the given hook timeout may wait
// for a free slot. Request-path exports (filters and template funcs) wait
// minSlotWait at most, however long their own timeout is: a page that calls
// several of them under load must not queue for each one's full timeout.
// Actions, routes and cron jobs wait as long as their own timeout if that is
// longer.
func slotWait(export string, timeout time.Duration) time.Duration {
	if strings.HasPrefix(export, "filter_") || strings.HasPrefix(export, "func_") {
		return minSlotWait
	}
	return max(minSlotWait, timeout)
}

// ErrNotLoaded is returned when calling a plugin that is not (or no longer) loaded.
var ErrNotLoaded = errors.New("wasmhost: plugin not loaded")

// ErrSaturated wraps the context error of a call that gave up waiting for a
// free instance slot.
var ErrSaturated = errors.New("wasmhost: plugin saturated")

// ErrOutputTooLarge is returned when a call's output exceeds the plugin's
// max_output_bytes.
var ErrOutputTooLarge = errors.New("wasmhost: plugin output too large")

// ErrCircuitOpen is returned without running the guest while the circuit
// breaker for that plugin export is open.
var ErrCircuitOpen = errors.New("wasmhost: plugin hook disabled after repeated failures")

// Host owns every loaded plugin.
type Host struct {
	log   *slog.Logger
	cache wazero.CompilationCache
	reg   atomic.Pointer[map[string]*plugin]
	mu    sync.Mutex // serialises Load/Unload writers only

	hostCall HostCall // set before the first Load

	cacheDir string // set only when the on-disk compilation cache opened

	// now, idleWindow and evicted drive idle eviction (see sweepIdle). now and
	// idleWindow are fixed at New; tests replace them before the first Load.
	now        func() time.Time
	idleWindow time.Duration
	evicted    atomic.Int64 // instances closed for idleness since start

	// The sweeper is one goroutine per host, started by the first load. started
	// and closed are guarded by mu; sweepEvery is fixed like idleWindow.
	sweepEvery time.Duration
	stop       chan struct{}
	wg         sync.WaitGroup
	started    bool
	closed     bool
	closeOnce  sync.Once
}

// IdleWindow is how long a pooled instance may sit unused before it is closed,
// down to one warm instance per plugin. Fixed: there is no knob for it.
const IdleWindow = 5 * time.Minute

// HostCall serves a plugin's hm_call import: in is the guest's request, the
// result goes back to it. ctx is the context of the hook call that is running
// the guest (its values and deadline), so the callee can bind itself to the
// call. The callee never fails: errors are encoded in the response.
type HostCall func(ctx context.Context, plugin string, in []byte) []byte

// New returns a Host. cacheDir != "" persists wazero's compiled code there so
// a restart does not recompile every module (about a second per Go guest);
// otherwise compiled code is cached in memory only. The directory is created
// private (0700): it holds native machine code the server executes. The cache
// is rebuildable, so a directory that cannot be used costs speed, not
// correctness: it is logged and the cache stays in memory.
func New(log *slog.Logger, cacheDir string) (*Host, error) {
	if log == nil {
		log = slog.Default()
	}
	h := &Host{log: log, now: time.Now, idleWindow: IdleWindow, sweepEvery: IdleWindow / 5, stop: make(chan struct{})}
	h.cache = wazero.NewCompilationCache()
	if cacheDir != "" {
		if c, err := openCache(cacheDir); err != nil {
			log.Warn("wasmhost: compilation cache directory unusable; compiled code stays in memory",
				slog.String("dir", cacheDir), slog.Any("error", err))
		} else {
			h.cache = c
			h.cacheDir = cacheDir
		}
	}
	empty := map[string]*plugin{}
	h.reg.Store(&empty)
	extism.SetLogLevel(extism.LogLevelInfo)
	return h, nil
}

func openCache(dir string) (wazero.CompilationCache, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return wazero.NewCompilationCacheWithDir(dir)
}

type plugin struct {
	manifest  sdk.Manifest
	compiled  *extism.CompiledPlugin
	slots     chan struct{} // one token per concurrent call; bounds live instances
	wasmBytes int64         // size of the retained .wasm module

	// idle is the pool, a stack: [0] is the oldest returned instance, the
	// last the newest, which the next call takes first (LIFO) so that under
	// light traffic the older ones go idle and the sweep can close them. Its
	// size is capped at cap(slots). pmu guards idle only; it is a leaf lock
	// (order p.mu, then pmu) and is never held across Close, instanceBytes or
	// a call.
	pmu  sync.Mutex
	idle []*extism.Plugin

	// pooledMem holds a pooledRec (measured memory and return time) of each instance that sits
	// in idle, keyed by *extism.Plugin. See tryPushPooled and popPooled.
	pooledMem sync.Map
	// unrun holds the instance made at load, until its first call: the guest
	// runtime has not started in it yet (see maxInitWait).
	unrun sync.Map
	log   *slog.Logger
	now   func() time.Time // the host's clock; stamps pooledMem records

	mu     sync.RWMutex // RLock per call; Lock to close
	closed bool

	// closing ends closeGraceFor after close starts: it cancels the calls still
	// in flight, so close does not wait out a long hook timeout.
	closing       context.Context
	cancelClosing context.CancelFunc

	discarded atomic.Int64

	brkMu    sync.Mutex
	breakers map[string]*breaker // by export

	// Test seams, nil in production: beforeCall runs on the instance about to
	// be called, afterCall right after the call with the per-call cancel.
	beforeCall func(*extism.Plugin)
	afterCall  func(context.CancelFunc)

	logMu     sync.Mutex
	logTokens float64
	logLast   time.Time
	logMuted  bool
}

// breaker counts consecutive traps and timeouts of one export.
type breaker struct {
	fails     int
	opens     int // times it opened since the last success
	openUntil time.Time
}

// allow reports whether export may run now. A closed breaker always allows;
// an open one refuses until its cool-down ends, then lets calls probe again
// (one more failure re-opens it at once).
func (p *plugin) allow(export string) bool {
	p.brkMu.Lock()
	defer p.brkMu.Unlock()
	b := p.breakers[export]
	return b == nil || !p.now().Before(b.openUntil)
}

func (p *plugin) succeeded(export string) {
	p.brkMu.Lock()
	defer p.brkMu.Unlock()
	delete(p.breakers, export)
}

// failed charges one failed call of export. admitted is when the call passed
// allow (the plugin clock): a call admitted before the current pause ended
// is counted but never re-opens or escalates the breaker, since it says
// nothing about the guest after the pause.
func (p *plugin) failed(export string, admitted time.Time) {
	p.brkMu.Lock()
	defer p.brkMu.Unlock()
	if p.breakers == nil {
		p.breakers = map[string]*breaker{}
	}
	b := p.breakers[export]
	if b == nil {
		b = &breaker{}
		p.breakers[export] = b
	}
	b.fails++
	now := p.now()
	// A failure of a call already in flight while open, or admitted before the
	// pause ended, neither extends nor escalates.
	if b.fails >= breakerThreshold && !now.Before(b.openUntil) && !admitted.Before(b.openUntil) {
		cool := breakerCooldown
		if b.opens < 8 { // keeps the shift small; 5 s << 3 already exceeds the cap
			cool = min(breakerCooldown, breakerFirstCooldown<<b.opens)
			b.opens++
		}
		p.log.Error("plugin hook disabled after repeated failures",
			slog.String("export", export), slog.Int("failures", b.fails), slog.Duration("cooldown", cool))
		b.openUntil = now.Add(cool)
	}
}

// guestLog forwards one guest log line, truncated and rate limited so a
// chatty guest cannot flood the host's log.
func (p *plugin) guestLog(level extism.LogLevel, msg string) {
	now := time.Now()
	p.logMu.Lock()
	if p.logLast.IsZero() {
		p.logTokens = logBurst
	} else {
		p.logTokens = min(logBurst, p.logTokens+now.Sub(p.logLast).Seconds()*logPerSec)
	}
	p.logLast = now
	ok := p.logTokens >= 1
	first := !ok && !p.logMuted
	if ok {
		p.logTokens--
	}
	p.logMuted = !ok
	p.logMu.Unlock()
	if first {
		p.log.Warn("plugin log output suppressed (rate limit)")
	}
	if !ok {
		return
	}
	if len(msg) > maxLogBytes {
		msg = msg[:maxLogBytes] + "...(truncated)"
	}
	p.log.Log(context.Background(), slogLevel(level), msg)
}

// readU32 decodes an unsigned LEB128 value of at most 32 bits from the start
// of b and returns it with the number of bytes used. ok is false for an empty,
// truncated, overlong or out-of-range encoding.
func readU32(b []byte) (v uint64, n int, ok bool) {
	for i := 0; i < len(b) && i < 5; i++ {
		v |= uint64(b[i]&0x7f) << (7 * uint(i))
		if b[i]&0x80 == 0 {
			return v, i + 1, v <= math.MaxUint32
		}
	}
	return 0, 0, false
}

// checkTables refuses a module whose table section is malformed or declares
// more than maxTableEntries entries in total. It walks every section of the
// module and refuses a repeated section: wazero does not enforce section
// order or uniqueness and keeps the last section it reads, so looking only at
// the first table section would not describe the table that gets allocated.
// It fails closed: anything it cannot parse is an error.
func checkTables(wasm []byte) error {
	if len(wasm) < 8 || string(wasm[:4]) != "\x00asm" || binary.LittleEndian.Uint32(wasm[4:8]) != 1 {
		return errors.New("not a wasm module")
	}
	b := wasm[8:]
	var seen [13]bool
	for len(b) > 0 {
		id := b[0]
		size, n, ok := readU32(b[1:])
		if !ok {
			return errors.New("malformed section size")
		}
		b = b[1+n:]
		if size > uint64(len(b)) {
			return errors.New("section extends past the end of the module")
		}
		sec := b[:size]
		b = b[size:]
		if id != 0 {
			if id > 12 {
				return fmt.Errorf("unknown section %d", id)
			}
			if seen[id] {
				return fmt.Errorf("duplicate section %d", id)
			}
			seen[id] = true
		}
		if id != 4 {
			continue
		}
		count, n, ok := readU32(sec)
		if !ok {
			return errors.New("malformed table count")
		}
		sec = sec[n:]
		var total uint64
		for i := uint64(0); i < count; i++ {
			if len(sec) < 2 || sec[0] != 0x70 {
				return errors.New("table is not a funcref table")
			}
			flags := sec[1]
			if flags > 1 {
				return fmt.Errorf("unsupported table limits flag %#x", flags)
			}
			sec = sec[2:]
			min, n, ok := readU32(sec)
			if !ok {
				return errors.New("malformed table minimum")
			}
			sec = sec[n:]
			if flags == 1 {
				if _, n, ok = readU32(sec); !ok {
					return errors.New("malformed table maximum")
				}
				sec = sec[n:]
			}
			total += min // at most 2^32 per table, so no overflow for any realistic count
			if total > maxTableEntries {
				return fmt.Errorf("tables declare %d entries (max %d)", total, maxTableEntries)
			}
		}
		if len(sec) != 0 {
			return errors.New("trailing bytes in table section")
		}
	}
	return nil
}

// Load compiles wasm and places the plugin under m.Name, replacing a plugin
// of the same name once the old one's in-flight calls have finished. The
// manifest is validated and defaulted here; a module that cannot be
// compiled and instantiated fails the load. A Go guest's init() runs on the
// first call, not here, so a panicking init() fails every call instead.
func (h *Host) Load(ctx context.Context, m sdk.Manifest, wasm []byte) error {
	if err := m.Validate(); err != nil {
		return err
	}
	return h.load(ctx, m, wasm)
}

// load is Load for a manifest that is already validated.
func (h *Host) load(ctx context.Context, m sdk.Manifest, wasm []byte) error {
	m = m.WithDefaults()
	if err := checkTables(wasm); err != nil {
		return fmt.Errorf("wasmhost: %s: %w", m.Name, err)
	}
	manifest := extism.Manifest{
		Wasm: []extism.Wasm{extism.WasmData{Data: wasm, Name: "main"}},
		// MaxPages bounds every module of the runtime (kernel and guest), so
		// the real ceiling per instance is about twice MemoryPages.
		Memory: &extism.ManifestMemory{
			MaxPages:             m.Limits.MemoryPages,
			MaxHttpResponseBytes: maxHTTPResponseBytes,
			MaxVarBytes:          maxVarBytes,
		},
		Config: m.Config,
		// No network: Extism's http_request would follow redirects to hosts
		// outside the list (it uses http.DefaultClient). m.AllowedHosts feeds
		// the guarded http.fetch host function and is deliberately NOT
		// passed on.
		AllowedHosts: nil,
		AllowedPaths: nil, // no filesystem
		// Extism enables its deadline checks (CloseOnContextDone) when this
		// is non-zero and bounds every call by it; each call also gets its
		// hook's own, shorter, deadline (see Call). A rewrite provider gets a
		// longer backstop (callBackstopMS).
		Timeout: callBackstopMS(m),
	}
	funcs := []extism.HostFunction{h.hostFunction(m.Name, h.log.With(slog.String("plugin", m.Name)))}
	compiled, err := extism.NewCompiledPlugin(ctx, manifest, extism.PluginConfig{
		EnableWasi: true, // Go wasip1 needs clock, random and proc_exit; nothing else is mounted
		// Reference types stay off: the module cannot grow tables at run time
		// or declare more than one, and checkTables sees the one table section wazero keeps.
		RuntimeConfig: wazero.NewRuntimeConfig().
			WithCoreFeatures(api.CoreFeaturesV2 &^ api.CoreFeatureReferenceTypes).
			WithCompilationCache(h.cache),
	}, funcs)
	if err != nil {
		return fmt.Errorf("wasmhost: compile %s: %w", m.Name, err)
	}
	closing, cancelClosing := context.WithCancel(context.Background())
	p := &plugin{
		closing:       closing,
		cancelClosing: cancelClosing,
		manifest:      m,
		compiled:      compiled,
		slots:         make(chan struct{}, m.Limits.MaxInstances),
		log:           h.log.With(slog.String("plugin", m.Name)),
		wasmBytes:     int64(len(wasm)),
		now:           h.now,
	}
	// A wasm start section runs during instantiation: bound it like a cold
	// start in Call.
	startCtx, cancelStart := context.WithTimeout(ctx, maxStartWait)
	inst, err := p.newInstance(startCtx)
	cancelStart()
	if err != nil {
		_ = compiled.Close(ctx)
		return fmt.Errorf("wasmhost: instantiate %s: %w", m.Name, err)
	}
	p.unrun.Store(inst, struct{}{})
	p.release(inst) // the pool is empty and has room

	h.mu.Lock()
	old := *h.reg.Load()
	next := make(map[string]*plugin, len(old)+1)
	for k, v := range old {
		next[k] = v
	}
	prev := next[m.Name]
	next[m.Name] = p
	h.reg.Store(&next)
	h.startSweeper()
	h.mu.Unlock()

	if prev != nil {
		prev.close(ctx)
	}
	return nil
}

// Unload removes the plugin and frees its runtime. Calls in flight get
// closeGraceFor to finish, then are cancelled.
func (h *Host) Unload(ctx context.Context, name string) bool {
	h.mu.Lock()
	old := *h.reg.Load()
	p, ok := old[name]
	if ok {
		next := make(map[string]*plugin, len(old))
		for k, v := range old {
			if k != name {
				next[k] = v
			}
		}
		h.reg.Store(&next)
	}
	h.mu.Unlock()
	if ok {
		p.close(ctx)
	}
	return ok
}

// SetHostCall sets who answers hm_call for plugins loaded from now on.
// Without it every call fails with an "unavailable" error response.
func (h *Host) SetHostCall(fn HostCall) { h.hostCall = fn }

// maxHostCallBytes bounds one guest request to hm_call.
const maxHostCallBytes = 1 << 20

// hostFunction builds the hm_call import of one plugin.
func (h *Host) hostFunction(name string, log *slog.Logger) extism.HostFunction {
	fail := func(code, msg string) []byte {
		b, _ := jsonx.MarshalPinned(sdk.CallResponse{Error: &sdk.HostError{Code: code, Message: msg}})
		return b
	}
	call := h.hostCall
	if call == nil {
		call = func(context.Context, string, []byte) []byte { return fail(sdk.ErrUnavailable, "no host functions") }
	}
	return extism.NewHostFunctionWithStack(sdk.HostFunc,
		func(ctx context.Context, cp *extism.CurrentPlugin, stack []uint64) {
			var out []byte
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Error("host call panicked", slog.Any("panic", r))
						out = fail(sdk.ErrInternal, "host call failed")
					}
				}()
				in, err := cp.ReadBytes(stack[0])
				switch {
				case err != nil:
					out = fail(sdk.ErrInvalidArgument, "unreadable request")
				case len(in) > maxHostCallBytes:
					out = fail(sdk.ErrInvalidArgument, "request too large")
				default:
					out = call(ctx, name, in)
				}
			}()
			off, err := cp.WriteBytes(out)
			if err != nil {
				log.Error("host call: write response", slog.Any("error", err))
				off = 0
			}
			stack[0] = off
		},
		[]extism.ValueType{extism.ValueTypePTR}, []extism.ValueType{extism.ValueTypePTR})
}

// startSweeper starts the idle sweeper unless it runs or the host is closed.
// The caller holds h.mu, which orders it against Close (no wg.Add after Wait).
func (h *Host) startSweeper() {
	if h.started || h.closed {
		return
	}
	h.started = true
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		t := time.NewTicker(h.sweepEvery)
		defer t.Stop()
		for {
			select {
			case <-h.stop:
				return
			case <-t.C:
				h.sweepAll()
			}
		}
	}()
}

// sweepAll runs one idle sweep over the plugins loaded now. It reads the
// lock-free registry and takes no host lock.
func (h *Host) sweepAll() {
	now := h.now()
	for _, p := range *h.reg.Load() {
		h.evicted.Add(int64(p.sweepIdle(now, h.idleWindow)))
	}
}

// Close stops the sweeper, then unloads every plugin and the compilation
// cache. It is safe to call more than once.
func (h *Host) Close(ctx context.Context) {
	h.closeOnce.Do(func() {
		h.mu.Lock()
		h.closed = true
		close(h.stop)
		h.mu.Unlock()
		h.wg.Wait() // not under h.mu: the sweeper never takes it, but Unload does
		for _, name := range h.Loaded() {
			h.Unload(ctx, name)
		}
		_ = h.cache.Close(ctx)
	})
}

// Loaded reports the names currently loaded, sorted.
func (h *Host) Loaded() []string {
	var out []string
	for k := range *h.reg.Load() {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Discarded reports how many instances of name were dropped after failures
// (-1 when the plugin is not loaded).
func (h *Host) Discarded(name string) int64 {
	if p := (*h.reg.Load())[name]; p != nil {
		return p.discarded.Load()
	}
	return -1
}

// HasExport reports whether the plugin exports a function called export.
func (h *Host) HasExport(name, export string) bool {
	p := (*h.reg.Load())[name]
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		return false
	}
	if inst := p.popTop(); inst != nil {
		ok := inst.FunctionExists(export)
		p.release(inst) // HasExport holds no slot, so the pool may have refilled
		return ok
	}
	startCtx, cancelStart := context.WithTimeout(context.Background(), maxStartWait)
	inst, err := p.newInstance(startCtx)
	cancelStart()
	if err != nil {
		// Callers register hooks from this answer, so say that false here
		// means "could not start", not "no such export".
		p.log.Warn("wasmhost: could not start an instance to look up an export",
			slog.String("export", export), slog.Any("error", err))
		return false
	}
	defer inst.Close(context.Background())
	return inst.FunctionExists(export)
}

// closeGrace is how long close lets the calls of a rewrite provider finish
// before it cancels them: a short call is never cut, the provider's long
// backstop is not waited out. Every other plugin gets its call backstop (see
// closeGraceFor), so a reload or unload never cuts a call that its own
// timeouts would let finish.
var closeGrace = 2 * time.Second

// closeGraceFor is the grace close gives the calls of a plugin in flight.
func closeGraceFor(m sdk.Manifest) time.Duration {
	if m.RewriteProvider {
		return closeGrace
	}
	return time.Duration(callBackstopMS(m)) * time.Millisecond
}

// close frees the plugin once its calls in flight have returned, cancelling
// those still running after closeGraceFor.
func (p *plugin) close(ctx context.Context) {
	defer time.AfterFunc(closeGraceFor(p.manifest), p.cancelClosing).Stop()
	p.mu.Lock() // waits for the calls in flight to return
	defer p.mu.Unlock()
	p.closed = true
	p.pmu.Lock()
	idle := p.idle
	p.idle = nil
	p.pmu.Unlock()
	for _, inst := range idle {
		p.popPooled(inst)
		_ = inst.Close(ctx)
	}
	p.pooledMem.Clear()
	_ = p.compiled.Close(ctx) // closes the wazero runtime and every module
}

func (p *plugin) newInstance(ctx context.Context) (*extism.Plugin, error) {
	inst, err := p.compiled.Instance(ctx, extism.PluginInstanceConfig{
		// No FS, env or args; stdout and stderr are discarded.
		ModuleConfig: wazero.NewModuleConfig().WithSysWalltime().WithSysNanotime().WithRandSource(rand.Reader),
	})
	if err != nil {
		return nil, err
	}
	inst.SetLogger(p.guestLog)
	return inst, nil
}

func slogLevel(l extism.LogLevel) slog.Level {
	switch l {
	case extism.LogLevelDebug, extism.LogLevelTrace:
		return slog.LevelDebug
	case extism.LogLevelWarn:
		return slog.LevelWarn
	case extism.LogLevelError:
		return slog.LevelError
	}
	return slog.LevelInfo
}

// acquire returns the plugin registered as name with its read lock held. A
// plugin that a reload replaced between the registry lookup and the lock is
// closed: look again, so a swap never fails a call.
func (h *Host) acquire(name string) (*plugin, error) {
	for {
		p := (*h.reg.Load())[name]
		if p == nil {
			return nil, ErrNotLoaded
		}
		p.mu.RLock()
		if !p.closed {
			return p, nil
		}
		p.mu.RUnlock() // closed plugins are already out of the registry: the next lookup differs
	}
}

type freshKey struct{}

// WithFreshInstance marks ctx so Call runs on a cold instance and closes it
// afterwards, never touching the pool: the guest's memory cannot carry data
// from one call to the next. A cold start costs a module instantiation.
func WithFreshInstance(ctx context.Context) context.Context {
	return context.WithValue(ctx, freshKey{}, true)
}

type retrySafeKey struct{}

// WithRetrySafe marks ctx so Call may run the export a second time, on a new
// instance, when the guest traps: the caller says repeating the call changes
// nothing (a GET route). Filters (filter_*) and template funcs (func_*) are
// always repeatable; actions and other routes are never run twice.
func WithRetrySafe(ctx context.Context) context.Context {
	return context.WithValue(ctx, retrySafeKey{}, true)
}

// errorObserver is the process-wide callback set by SetErrorObserver.
var errorObserver atomic.Pointer[func(plugin string)]

// SetErrorObserver installs a process-wide callback invoked once per failed
// plugin call with the plugin name only, never the error. Failures are traps,
// timeouts, out-of-memory, oversized output and guest errors; deliberate
// rejections (sdk.RejectPrefix) and consequences such as ErrCircuitOpen or
// ErrSaturated are not reported. f must be cheap and must not block. nil
// clears it.
func SetErrorObserver(f func(plugin string)) {
	if f == nil {
		errorObserver.Store(nil)
		return
	}
	errorObserver.Store(&f)
}

// successObserver is the process-wide callback set by SetSuccessObserver.
var successObserver atomic.Pointer[func(plugin string)]

// SetSuccessObserver installs a process-wide callback invoked once per plugin
// call that ran to the end without error, with the plugin name only. f must be
// cheap and must not block. nil clears it.
func SetSuccessObserver(f func(plugin string)) {
	if f == nil {
		successObserver.Store(nil)
		return
	}
	successObserver.Store(&f)
}

var (
	// addedMu serialises writers of addedObservers.
	addedMu sync.Mutex
	// addedObservers is the copy-on-write list behind AddErrorObserver.
	addedObservers atomic.Pointer[[]*func(plugin string)]
)

// AddErrorObserver adds f to the callbacks invoked once per failed plugin
// call, with the same failures and contract as SetErrorObserver, without
// replacing the callback SetErrorObserver installed. The returned func removes
// f again; it is safe to call more than once.
func AddErrorObserver(f func(plugin string)) (remove func()) {
	entry := &f
	addedMu.Lock()
	defer addedMu.Unlock()
	var next []*func(plugin string)
	if cur := addedObservers.Load(); cur != nil {
		next = append(next, *cur...)
	}
	next = append(next, entry)
	addedObservers.Store(&next)
	return func() {
		addedMu.Lock()
		defer addedMu.Unlock()
		var rest []*func(plugin string)
		if cur := addedObservers.Load(); cur != nil {
			for _, e := range *cur {
				if e != entry {
					rest = append(rest, e)
				}
			}
		}
		addedObservers.Store(&rest)
	}
}

// observeError reports one failed call of plugin to the SetErrorObserver
// callback and then to every added one; a panicking observer is ignored and
// does not stop the others.
func observeError(plugin string) {
	notify := func(f *func(plugin string)) {
		defer func() { _ = recover() }()
		(*f)(plugin)
	}
	if f := errorObserver.Load(); f != nil {
		notify(f)
	}
	if list := addedObservers.Load(); list != nil {
		for _, f := range *list {
			notify(f)
		}
	}
}

func isFresh(ctx context.Context) bool { v, _ := ctx.Value(freshKey{}).(bool); return v }

// Call runs export on plugin name with JSON input and returns its output.
//
// A trap, timeout, out-of-memory or guest error returns an error and discards
// the instance that saw it; only a deliberate rejection (sdk.RejectPrefix)
// keeps its instance. Calls beyond the plugin's max_instances wait for a free
// slot until ctx ends or slotWait passes, then fail with ErrSaturated (the
// instances are untouched), so memory use stays inside
// max_instances x memory_pages x 2. The hook's timeout covers only the guest's
// run: neither the slot wait nor a cold start (at most maxStartWait) is charged
// to it, so the worst latency without a caller deadline is
// slotWait + maxStartWait + the hook's timeout. A caller deadline shortens
// all three together: the wait, the start and the run share it, so hooks
// called with one (render.head, jsonld.enrich) can still be cut short by it;
// that cut is not counted against the circuit breaker when our own waiting
// (slot wait plus cold start) was what shortened the guest's run; a guest cut
// by a short caller deadline that it had to itself is charged as usual. A
// caller that cancels (disconnects) is never charged; the instance is still
// discarded. The hook's own timeout is always charged.
func (h *Host) Call(ctx context.Context, name, export string, in []byte) ([]byte, error) {
	entry := time.Now()
	fresh := isFresh(ctx)
	p, err := h.acquire(name)
	if err != nil {
		return nil, err
	}
	defer p.mu.RUnlock()
	// A close of this plugin cancels the call, as a caller that went away.
	ctx, cancelCaller := context.WithCancel(ctx)
	defer cancelCaller()
	defer context.AfterFunc(p.closing, cancelCaller)()
	admitted := p.now()
	if !p.allow(export) {
		return nil, fmt.Errorf("%w: %s.%s", ErrCircuitOpen, name, export)
	}

	// Three separate bounds, so time spent getting ready never eats the
	// guest's own deadline (and a plugin that is merely busy does not lose a
	// healthy instance to a timeout it did not cause):
	//   1. the wait for a free slot: at most slotWait(export, timeout), and the
	//      caller's deadline, so a deadline-less ctx cannot queue forever;
	//   2. starting a cold instance: at most maxStartWait, and the caller's
	//      deadline;
	//   3. the guest itself: the hook's timeout, started only once an instance
	//      is in hand.
	// Worst case without a caller deadline: slotWait + maxStartWait + timeout.
	timeout := p.manifest.HookTimeout(export)
	wait := time.NewTimer(slotWait(export, timeout))
	defer wait.Stop()
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %s: %w", ErrSaturated, name, ctx.Err())
	case <-wait.C:
		return nil, fmt.Errorf("%w: %s: no free instance within %s", ErrSaturated, name, slotWait(export, timeout))
	}

	var inst *extism.Plugin
	if !fresh { // a fresh call never runs on a pooled instance's memory
		inst = p.popTop() // nil when empty: cold start
	}
	cold := inst == nil
	if !cold {
		_, cold = p.unrun.LoadAndDelete(inst)
	}
	if inst == nil {
		startCtx, cancelStart := context.WithTimeout(ctx, maxStartWait)
		var err error
		inst, err = p.newInstance(startCtx)
		cancelStart()
		if err != nil {
			if ctxErr := startCtx.Err(); ctxErr != nil {
				// The deadline ran out while the instance was starting:
				// report it as the timeout it is, not as a broken module.
				return nil, fmt.Errorf("%s.%s: starting an instance: %w", name, export, ctxErr)
			}
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		// The caller gave up while we waited; the instance never ran, so it
		// is healthy: keep it, still unstarted.
		if cold && !fresh {
			p.unrun.Store(inst, struct{}{})
		}
		p.keep(inst, fresh)
		return nil, fmt.Errorf("%s.%s: caller gave up before the call: %w", name, export, err)
	}
	callerCtx := ctx
	guestTimeout := func() time.Duration {
		if cold {
			return timeout + maxInitWait
		}
		return timeout
	}
	ctx, cancel := context.WithTimeout(callerCtx, guestTimeout())
	defer cancel()
	cancelCall := cancel // the current attempt's; replaced on retry

	var (
		start   time.Time
		rc      uint32
		out     []byte
		callErr error
	)
	run := func() {
		if p.beforeCall != nil {
			p.beforeCall(inst)
		}
		start = time.Now()
		rc, out, callErr = inst.CallWithContext(ctx, export, in)
		if p.afterCall != nil {
			p.afterCall(cancelCall)
		}
	}
	run()
	closedRetry := isClosedErr(callErr) && !isResetErr(callErr)
	// A guest that threw (a trap: the Go runtime inside it died, an
	// unreachable, an out-of-bounds access) leaves an instance that is not
	// trusted again; when repeating the call is safe, it runs once more on a
	// new one. A timeout is not a throw and is never repeated, so a hang costs
	// no more than before.
	trapRetry := !closedRetry && isTrap(callErr) && ctx.Err() == nil && callerCtx.Err() == nil &&
		repeatable(callerCtx, export)
	if closedRetry || trapRetry {
		// A closed instance never ran (the check is the first thing the call
		// does), so one retry on a fresh instance is safe. The slot stays
		// held across it.
		if closedRetry {
			p.discardClosed(export, inst)
		} else {
			p.discardTrapped(export, inst, callErr)
		}
		startCtx, cancelStart := context.WithTimeout(callerCtx, maxStartWait)
		var err error
		inst, err = p.newInstance(startCtx)
		cancelStart()
		if err != nil {
			if ctxErr := startCtx.Err(); ctxErr != nil {
				return nil, fmt.Errorf("%s.%s: starting an instance: %w", name, export, ctxErr)
			}
			return nil, err
		}
		// The cold start must not eat the hook's own timeout.
		cancel()
		cold = true
		var cancelRetry context.CancelFunc
		ctx, cancelRetry = context.WithTimeout(callerCtx, guestTimeout())
		defer cancelRetry()
		cancelCall = cancelRetry
		run()
	}
	err = callErr
	if isClosedErr(err) {
		p.discardClosed(export, inst)
		return nil, fmt.Errorf("%s.%s: %w", name, export, err)
	}
	if err == nil && rc != 0 {
		err = fmt.Errorf("%s.%s returned %d", name, export, rc)
	}
	if err == nil && len(out) > int(p.manifest.Limits.MaxOutputBytes) {
		err = fmt.Errorf("%w: %d bytes (max %d)", ErrOutputTooLarge, len(out), p.manifest.Limits.MaxOutputBytes)
	}
	if err != nil {
		reject := strings.HasPrefix(err.Error(), sdk.RejectPrefix)
		if reject || isGuestError(err) {
			// The guest ran to the end and reported a failure through the
			// PDK: its runtime is healthy and the plugin is not charged. The
			// instance is pooled only if the deadline has not passed, since
			// wazero may be closing the module of a done context.
			p.succeeded(export)
			p.releaseUnlessDone(ctx, inst, fresh)
			if reject {
				return nil, err
			}
			observeError(name)
			return nil, fmt.Errorf("%s.%s: %w", name, export, err)
		}
		// A caller deadline (render.head, jsonld.enrich) that cut the guest
		// short is not the plugin's fault only if our own waiting (slot wait
		// plus cold start) is what left it so little time: it ran for less
		// than it waited. A guest that had the time to itself and still ran
		// into the deadline (a hang) is charged, so it cannot dodge the
		// breaker by declaring a timeout longer than its caller's. The
		// interrupted instance is discarded either way. A caller that went away
		// (cancelled, no deadline) says nothing about the guest: not charged.
		ran := time.Since(start)
		if !errors.Is(callerCtx.Err(), context.Canceled) &&
			(callerCtx.Err() == nil || ran >= timeout || ran >= start.Sub(entry)) {
			p.failed(export, admitted)
			observeError(name)
		}
		p.discarded.Add(1)
		_ = inst.Close(context.Background())
		return nil, fmt.Errorf("%s.%s after %s: %w", name, export, ran.Round(time.Millisecond), err)
	}
	p.succeeded(export)
	if f := successObserver.Load(); f != nil {
		(*f)(name)
	}
	p.releaseUnlessDone(ctx, inst, fresh)
	return out, nil
}

// releaseUnlessDone pools inst, or discards it when ctx is done: a deadline
// that hit at the tail of the call may have had wazero close the module.
func (p *plugin) releaseUnlessDone(ctx context.Context, inst *extism.Plugin, fresh bool) {
	if ctx.Err() != nil {
		p.discarded.Add(1)
		_ = inst.Close(context.Background())
		return
	}
	p.keep(inst, fresh)
}

// keep pools inst, or closes it when the call was fresh: its memory must not
// outlive the call.
func (p *plugin) keep(inst *extism.Plugin, fresh bool) {
	if fresh {
		_ = inst.Close(context.Background())
		return
	}
	p.release(inst)
}

// release returns inst to the pool, or closes it when the pool is full. It
// closes with a background context: a per-call context may already be done.
func (p *plugin) release(inst *extism.Plugin) {
	if !p.tryPushPooled(inst) {
		_ = inst.Close(context.Background())
	}
}

// discardTrapped drops an instance whose guest threw, before its call is run
// again on a new one.
func (p *plugin) discardTrapped(export string, inst *extism.Plugin, err error) {
	p.discarded.Add(1)
	_ = inst.Close(context.Background())
	first, _, _ := strings.Cut(err.Error(), "\n")
	p.log.Warn("wasmhost: guest trapped, repeating the call on a new instance",
		slog.String("export", export), slog.String("error", first))
}

// isTrap reports whether err is wazero's report of a guest that trapped.
func isTrap(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "wasm error:")
}

// repeatable reports whether export may run twice for one call: filters and
// template funcs are pure by contract, and a caller can vouch for the rest
// (WithRetrySafe). Actions and other routes may have side effects.
func repeatable(ctx context.Context, export string) bool {
	if strings.HasPrefix(export, "filter_") || strings.HasPrefix(export, "func_") {
		return true
	}
	v, _ := ctx.Value(retrySafeKey{}).(bool)
	return v
}

// discardClosed drops an instance whose module is already closed.
func (p *plugin) discardClosed(export string, inst *extism.Plugin) {
	p.discarded.Add(1)
	_ = inst.Close(context.Background())
	p.log.Warn("wasmhost: discarded closed plugin instance", slog.String("export", export))
}

// isClosedErr reports the two plain errors extism go-sdk v1.7.1 raises when a
// module of the instance is closed: "module is closed" (extism.go:454-455,
// the main module, the first thing CallWithContext checks) and "reset"
// (extism.go:372-375, SetInput on a closed kernel module, before f.Call). The
// SDK has no IsClosed, so the text is the only handle; a bump must keep the
// closed-instance test green.
func isClosedErr(err error) bool {
	return err != nil && (err.Error() == "module is closed" || isResetErr(err))
}

// isResetErr matches "reset" alone. Unlike "module is closed" a guest can
// also report that text through the PDK, so it is not provably pre-guest:
// the instance is discarded but the call is not retried.
func isResetErr(err error) bool { return err != nil && err.Error() == "reset" }

// plainError is the concrete type of errors.New: Extism reports a guest's PDK
// error message that way, whereas traps, timeouts and exits come back as
// wazero (or wrapped) error types.
var plainError = reflect.TypeOf(errors.New(""))

// initFailurePrefix starts extism's plain error for a failed guest
// _initialize (go-sdk v1.7.1 extism.go:486, "failed to initialize runtime: %v").
// It wraps traps and deadline exits, so it is a failure, not a guest error.
// Version-pinned: recheck on an extism bump.
const initFailurePrefix = "failed to initialize runtime: "

func isGuestError(err error) bool {
	return reflect.TypeOf(err) == plainError && !isClosedErr(err) &&
		!strings.HasPrefix(err.Error(), initFailurePrefix)
}
