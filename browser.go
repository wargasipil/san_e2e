package san_e2e

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/chromedp"
)

// Browser is one running browser process. Pages opened from it share the
// process but not their state: each page has its own browser context (its own
// cookies, localStorage and cache). A Browser is safe for concurrent use.
type Browser struct {
	opts       Options
	execPath   string
	source     string
	allocStop  context.CancelFunc
	browserCtx context.Context
	browserEnd context.CancelFunc
	closeOnce  sync.Once

	slots chan struct{} // MaxWorkers semaphore
	open  atomic.Int32  // pages open now
	peak  atomic.Int32  // most pages open at once

	holdMu  sync.Mutex
	holders map[string]*holder // tests that hold a slot

	namesMu sync.Mutex
	names   map[string]int // artifacts directory names in use
}

// NewBrowser starts a browser with opts (empty fields are read from the
// SAN_E2E_* environment variables). Close it when done; Main does both for a
// test binary.
func NewBrowser(opts Options) (*Browser, error) {
	fromEnv := opts.ExecPath == "" && os.Getenv("SAN_E2E_CHROME") != ""
	opts = opts.withEnv()
	path, source := opts.ExecPath, SourceOption
	switch {
	case fromEnv:
		source = SourceEnv
	case path == "":
		path, source = FindChrome()
	}
	// chrome-headless-shell has no window, so a headful run uses an
	// installed Chrome unless the caller named a binary.
	if opts.Headful && (source == SourceInstalled || source == SourcePlaywright) {
		path, source = "", SourceSystem
	}

	allocOpts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	allocOpts = append(allocOpts, chromedp.WindowSize(Desktop.Width, Desktop.Height))
	if path != "" {
		allocOpts = append(allocOpts, chromedp.ExecPath(path))
	}
	if opts.Headful {
		allocOpts = append(allocOpts, chromedp.VisibleWindow)
	}
	if runtime.GOOS == "linux" {
		// Ubuntu 23.10+ blocks the sandbox of a downloaded Chrome (AppArmor);
		// the pages are the app under test, as with Playwright's default.
		allocOpts = append(allocOpts, chromedp.NoSandbox)
	}
	// Role reads Element.computedRole and computedName: Chrome's own
	// accessibility values, behind this feature flag.
	blink := "ComputedAccessibilityInfo"
	for k, v := range opts.Flags {
		if k == "enable-blink-features" {
			if s, ok := v.(string); ok && s != "" {
				blink = s + "," + blink
			}
			continue
		}
		allocOpts = append(allocOpts, chromedp.Flag(k, v))
	}
	allocOpts = append(allocOpts, chromedp.Flag("enable-blink-features", blink))

	allocCtx, allocStop := chromedp.NewExecAllocator(context.Background(), allocOpts...)
	browserCtx, browserEnd := chromedp.NewContext(allocCtx)
	if err := chromedp.Do(browserCtx); err != nil { // starts the process
		browserEnd()
		allocStop()
		where := path
		if where == "" {
			where = "an installed Chrome"
		}
		return nil, fmt.Errorf("san_e2e: start %s (%s): %w\n  run `go run github.com/wargasipil/san_e2e/cmd/san_e2e@latest install` or set SAN_E2E_CHROME", where, source, err)
	}
	return &Browser{
		opts: opts, execPath: path, source: source,
		allocStop: allocStop, browserCtx: browserCtx, browserEnd: browserEnd,
		slots: make(chan struct{}, opts.MaxWorkers),
	}, nil
}

// ExecPath is the binary that runs ("" = an installed Chrome that chromedp
// found) and Source says where it came from (one of the Source constants).
func (b *Browser) ExecPath() (path, source string) { return b.execPath, b.source }

// Options returns the options of the browser after the environment and the
// defaults were applied.
func (b *Browser) Options() Options { return b.opts }

// Version returns the product and version of the running browser, for
// example "HeadlessChrome/143.0.7499.40".
func (b *Browser) Version() (string, error) {
	res, err := chromedp.CallBrowser(b.browserCtx, browser.GetVersion, cdp.Empty{})
	if err != nil {
		return "", err
	}
	return res.Product, nil
}

// Context is the chromedp context of the browser, for raw chromedp calls.
func (b *Browser) Context() context.Context { return b.browserCtx }

// Close stops the browser and waits for the process to exit.
func (b *Browser) Close() error {
	var err error
	b.closeOnce.Do(func() {
		err = chromedp.Cancel(b.browserCtx)
		b.browserEnd()
		b.allocStop()
	})
	return err
}

// OpenPages is the number of pages open now and the most that were open at
// the same time since the browser started. With one page per test the peak
// is at most MaxWorkers.
func (b *Browser) OpenPages() (now, peak int) {
	return int(b.open.Load()), int(b.peak.Load())
}

// acquire takes a MaxWorkers slot for test, waiting for one when all are
// taken. The slot belongs to the test: its second and later pages share it,
// so a test with two pages cannot deadlock against tests that wait for a
// slot while it waits for its second page.
func (b *Browser) acquire(test string) {
	b.holdMu.Lock()
	if h := b.holders[test]; h != nil && h.slots > 0 {
		h.pages++
		b.holdMu.Unlock()
		b.countPage(1)
		return
	}
	b.holdMu.Unlock()

	b.slots <- struct{}{}

	b.holdMu.Lock()
	if b.holders == nil {
		b.holders = map[string]*holder{}
	}
	h := b.holders[test]
	if h == nil {
		h = &holder{}
		b.holders[test] = h
	}
	h.pages++
	h.slots++
	b.holdMu.Unlock()
	b.countPage(1)
}

// release gives back the slots of test when its last page closes.
func (b *Browser) release(test string) {
	b.countPage(-1)
	b.holdMu.Lock()
	h := b.holders[test]
	free := 0
	if h != nil {
		h.pages--
		if h.pages <= 0 {
			free = h.slots
			delete(b.holders, test)
		}
	}
	b.holdMu.Unlock()
	for range free {
		<-b.slots
	}
}

func (b *Browser) countPage(d int32) {
	n := b.open.Add(d)
	for {
		p := b.peak.Load()
		if n <= p || b.peak.CompareAndSwap(p, n) {
			return
		}
	}
}

type holder struct{ pages, slots int }

var (
	sharedMu sync.Mutex
	shared   *Browser
)

// Main starts one browser for the whole test binary, runs the tests and
// closes the browser. Use it from TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(san_e2e.Main(m, san_e2e.Options{})) }
//
// Without Main, NewPage starts a browser per test, which is correct but slower.
func Main(m *testing.M, opts Options) int {
	b, err := NewBrowser(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	sharedMu.Lock()
	shared = b
	sharedMu.Unlock()
	code := m.Run()
	sharedMu.Lock()
	shared = nil
	sharedMu.Unlock()
	_ = b.Close()
	return code
}

// Shared is the browser Main started, or nil.
func Shared() *Browser {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	return shared
}

// NewPage opens a page in the browser of Main. Without Main it starts a
// browser for this test and closes it when the test ends.
func NewPage(t testing.TB, opts PageOptions) *Page {
	t.Helper()
	b := Shared()
	if b == nil {
		var err error
		b, err = NewBrowser(Options{})
		if err != nil {
			t.Fatalf("%v", err)
		}
		t.Cleanup(func() { _ = b.Close() })
	}
	return b.NewPage(t, opts)
}
