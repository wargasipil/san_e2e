package san_e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/accessibility"
	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/log"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// Page is one tab in its own browser context. Its methods fail the test (with
// t.Fatalf) when they cannot do what they say within the timeout, so a test
// reads as a list of steps with no error handling.
//
// A Page belongs to one test goroutine: do not use it from two goroutines at
// the same time. Open one page per parallel test instead.
type Page struct {
	t       testing.TB
	b       *Browser
	opts    PageOptions
	timeout time.Duration
	ctx     context.Context
	cancel  context.CancelFunc
	dir     string // artifacts directory name
	once    sync.Once

	mu       sync.Mutex
	console  []ConsoleMessage
	network  []string
	requests map[network.RequestID]string
	steps    []stepRecord
}

// ConsoleMessage is one message of the page console: a console API call
// (Type "log", "info", "warning", "error", ...), an uncaught exception or
// unhandled rejection (Type "exception") or an entry of the browser log
// (Source is set, for example "network" for "Failed to load resource").
type ConsoleMessage struct {
	Type   string
	Text   string
	URL    string
	Line   int64
	Source string
	Time   time.Time
}

// String formats the message as "error: text (url:line)".
func (m ConsoleMessage) String() string {
	s := m.Type + ": " + m.Text
	if m.Source != "" {
		s = m.Type + " [" + m.Source + "]: " + m.Text
	}
	if m.URL != "" {
		s += fmt.Sprintf(" (%s:%d)", m.URL, m.Line+1)
	}
	return s
}

type stepRecord struct {
	at   time.Time
	name string
	dur  time.Duration
	err  string
}

// NewPage opens a page in its own browser context. It waits for a free slot
// when MaxWorkers pages are open already. The page closes when the test ends,
// and when the test failed its artifacts are written first.
func (b *Browser) NewPage(t testing.TB, opts PageOptions) *Page {
	t.Helper()
	b.acquire(t.Name())
	p := &Page{
		t: t, b: b, opts: opts,
		requests: map[network.RequestID]string{},
		timeout:  opts.Timeout,
	}
	if p.timeout <= 0 {
		p.timeout = b.opts.Timeout
	}
	p.dir = b.artifactsName(t.Name())
	p.ctx, p.cancel = chromedp.NewContext(b.browserCtx,
		chromedp.WithNewBrowserContext(),
		chromedp.WithListener(p.onEvent),
	)
	t.Cleanup(p.Close)
	if err := chromedp.Do(p.ctx); err != nil {
		t.Fatalf("san_e2e: open a page: %v", err)
	}
	if err := p.setup(); err != nil {
		t.Fatalf("san_e2e: set up the page: %v", err)
	}
	return p
}

func (p *Page) setup() error {
	ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
	defer cancel()
	vp := p.opts.Viewport
	if vp.Width == 0 || vp.Height == 0 {
		vp = Desktop
	}
	// Keep Chrome's accessibility tree alive for the documents of this tab:
	// without it every Element.computedRole call (Role locators) builds the
	// whole tree again and throws it away.
	if _, err := chromedp.Call(ctx, accessibility.Enable, cdp.Empty{}); err != nil {
		return err
	}
	scale := vp.Scale
	if scale == 0 {
		scale = 1
	}
	if _, err := chromedp.Call(ctx, emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
		Width: int64(vp.Width), Height: int64(vp.Height), DeviceScaleFactor: scale, Mobile: vp.Mobile,
	}); err != nil {
		return err
	}
	if vp.Mobile {
		if _, err := chromedp.Call(ctx, emulation.SetTouchEmulationEnabled, emulation.SetTouchEmulationEnabledParams{Enabled: true}); err != nil {
			return err
		}
	}
	if p.opts.Locale != "" {
		if _, err := chromedp.Call(ctx, emulation.SetLocaleOverride, emulation.SetLocaleOverrideParams{Locale: p.opts.Locale}); err != nil {
			return fmt.Errorf("locale %q: %w", p.opts.Locale, err)
		}
		// navigator.language and the Accept-Language header.
		v, err := chromedp.CallBrowser(ctx, browser.GetVersion, cdp.Empty{})
		if err != nil {
			return err
		}
		if _, err := chromedp.Call(ctx, emulation.SetUserAgentOverride, emulation.SetUserAgentOverrideParams{
			UserAgent: v.UserAgent, AcceptLanguage: p.opts.Locale,
		}); err != nil {
			return fmt.Errorf("locale %q: %w", p.opts.Locale, err)
		}
	}
	if p.opts.Timezone != "" {
		if _, err := chromedp.Call(ctx, emulation.SetTimezoneOverride, emulation.SetTimezoneOverrideParams{TimezoneID: p.opts.Timezone}); err != nil {
			return fmt.Errorf("timezone %q: %w", p.opts.Timezone, err)
		}
	}
	if len(p.opts.LocalStorage) > 0 {
		origin, err := originOf(p.opts.BaseURL)
		if err != nil {
			return fmt.Errorf("LocalStorage needs a BaseURL: %w", err)
		}
		data, _ := json.Marshal(p.opts.LocalStorage)
		org, _ := json.Marshal(origin)
		// Once per tab: sessionStorage survives reloads, so an app that clears
		// localStorage (a logout) is not logged in again by a reload.
		src := `(() => { try {
  if (location.origin !== ` + string(org) + `) return;
  const k = "__san_e2e_seeded";
  if (sessionStorage.getItem(k)) return;
  const d = ` + string(data) + `;
  for (const n of Object.keys(d)) localStorage.setItem(n, d[n]);
  sessionStorage.setItem(k, "1");
} catch (e) {} })();`
		if _, err := chromedp.Call(ctx, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{Source: src}); err != nil {
			return err
		}
	}
	return nil
}

func originOf(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	if u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("%q is not an absolute URL", base)
	}
	return u.Scheme + "://" + u.Host, nil
}

// onEvent runs in the event loop of the tab, in the order of the events.
func (p *Page) onEvent(ev any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch e := ev.(type) {
	case *runtime.EventConsoleAPICalled:
		m := ConsoleMessage{Type: string(e.Type), Text: formatArgs(e.Args), Time: time.Now()}
		if e.StackTrace != nil && len(e.StackTrace.CallFrames) > 0 {
			f := e.StackTrace.CallFrames[0]
			m.URL, m.Line = f.URL, f.LineNumber
		}
		p.console = append(p.console, m)
	case *runtime.EventExceptionThrown:
		d := e.ExceptionDetails
		m := ConsoleMessage{Type: "exception", Text: exceptionText(d), URL: d.URL, Line: d.LineNumber, Time: time.Now()}
		p.console = append(p.console, m)
	case *log.EventEntryAdded:
		en := e.Entry
		p.console = append(p.console, ConsoleMessage{
			Type: string(en.Level), Text: en.Text, URL: en.URL, Line: en.LineNumber,
			Source: string(en.Source), Time: time.Now(),
		})
	case *network.EventRequestWillBeSent:
		if len(p.requests) < 10000 {
			p.requests[e.RequestID] = e.Request.Method + " " + e.Request.URL
		}
	case *network.EventResponseReceived:
		if e.Response.Status >= 400 {
			req := p.requests[e.RequestID]
			if req == "" {
				req = e.Response.URL
			}
			p.network = append(p.network, fmt.Sprintf("%s %d %s", time.Now().Format("15:04:05.000"), e.Response.Status, req))
		}
	case *network.EventLoadingFailed:
		req := p.requests[e.RequestID]
		what := e.ErrorText
		if e.Canceled {
			what += " (canceled)"
		}
		p.network = append(p.network, fmt.Sprintf("%s FAILED %s: %s", time.Now().Format("15:04:05.000"), req, what))
		delete(p.requests, e.RequestID)
	case *network.EventLoadingFinished:
		delete(p.requests, e.RequestID)
	}
	if len(p.network) > 1000 {
		p.network = p.network[len(p.network)-1000:]
	}
	if len(p.console) > 5000 {
		p.console = p.console[len(p.console)-5000:]
	}
}

func formatArgs(args []*runtime.RemoteObject) string {
	parts := make([]string, 0, len(args))
	for _, a := range args {
		switch {
		case a.Type == runtime.RemoteObjectTypeString:
			var s string
			if json.Unmarshal(a.Value, &s) == nil {
				parts = append(parts, s)
				continue
			}
			parts = append(parts, string(a.Value))
		case a.UnserializableValue != "":
			parts = append(parts, string(a.UnserializableValue))
		case len(a.Value) > 0:
			parts = append(parts, string(a.Value))
		case a.Description != "":
			parts = append(parts, a.Description)
		default:
			parts = append(parts, string(a.Type))
		}
	}
	return strings.Join(parts, " ")
}

// Close closes the page now and frees its MaxWorkers slot. It runs by itself
// when the test ends; call it to free the slot earlier. Before it closes the
// page it checks FailOnConsoleError and, when the test failed, writes the
// artifacts.
func (p *Page) Close() {
	p.once.Do(func() {
		defer p.b.release(p.t.Name())
		if p.opts.FailOnConsoleError {
			if errs := p.consoleErrors(); len(errs) > 0 {
				p.t.Errorf("san_e2e: the page logged %d console error(s) (FailOnConsoleError):\n  %s",
					len(errs), strings.Join(errs, "\n  "))
			}
		}
		if p.t.Failed() {
			p.writeArtifacts()
		}
		done := make(chan struct{})
		go func() {
			_ = chromedp.Cancel(p.ctx)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
		}
		p.cancel()
	})
}

func (p *Page) consoleErrors() []string {
	var out []string
	for _, m := range p.Console() {
		if m.Source != "" || (m.Type != "error" && m.Type != "exception") {
			continue
		}
		allowed := false
		for _, a := range p.opts.AllowConsole {
			if a != "" && strings.Contains(m.Text, a) {
				allowed = true
				break
			}
		}
		if !allowed {
			out = append(out, m.String())
		}
	}
	return out
}

// sync makes one round trip to the tab. The events that arrived before its
// reply have been handled by onEvent when it returns.
func (p *Page) sync() {
	ctx, cancel := context.WithTimeout(p.ctx, 2*time.Second)
	defer cancel()
	_, _ = chromedp.Call(ctx, runtime.Evaluate, runtime.EvaluateParams{Expression: "0"})
}

// Console returns the console messages so far, oldest first.
func (p *Page) Console() []ConsoleMessage {
	p.sync()
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]ConsoleMessage(nil), p.console...)
}

// FailedRequests returns the requests that failed or got a status >= 400.
func (p *Page) FailedRequests() []string {
	p.sync()
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.network...)
}

// Context is the chromedp context of the tab, for raw chromedp calls:
//
//	chromedp.Do(p.Context(), chromedp.Navigate(u))
func (p *Page) Context() context.Context { return p.ctx }

// Timeout is the time this page's actions and assertions wait.
func (p *Page) Timeout() time.Duration { return p.timeout }

// T is the test of the page.
func (p *Page) T() testing.TB { return p.t }

// step starts recording an action; call the returned func with its error.
func (p *Page) step(name string) func(err error) {
	start := time.Now()
	return func(err error) {
		rec := stepRecord{at: start, name: name, dur: time.Since(start)}
		if err != nil {
			rec.err = err.Error()
		}
		p.mu.Lock()
		p.steps = append(p.steps, rec)
		if len(p.steps) > 50 {
			p.steps = p.steps[len(p.steps)-50:]
		}
		p.mu.Unlock()
		if p.b.opts.Verbose {
			p.t.Logf("san_e2e: %s (%s)%s", name, rec.dur.Round(time.Millisecond), errSuffix(err))
		}
		if err == nil && p.b.opts.SlowMo > 0 {
			time.Sleep(p.b.opts.SlowMo)
		}
	}
}

func errSuffix(err error) string {
	if err == nil {
		return ""
	}
	return ": " + err.Error()
}

// withTimeout is a context for one step of the page: d, or the page timeout
// when d is 0, but at least minAttempt (see poll).
func (p *Page) withTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	if d <= 0 {
		d = p.timeout
	}
	return context.WithTimeout(p.ctx, max(d, minAttempt))
}

// navTimeout is the time Goto, Reload and Back wait for the load event: the
// page timeout, but at least 30 s, as a first page load (a cold cache, a
// big bundle, a loaded CI machine) can be slow.
func (p *Page) navTimeout() time.Duration { return max(p.timeout, 30*time.Second) }

// URLFor resolves a path against BaseURL. An absolute URL is returned as is.
func (p *Page) URLFor(path string) (string, error) {
	u, err := url.Parse(path)
	if err != nil {
		return "", err
	}
	if u.IsAbs() {
		return path, nil
	}
	if p.opts.BaseURL == "" {
		return "", fmt.Errorf("%q is relative and PageOptions.BaseURL is empty", path)
	}
	base, err := url.Parse(p.opts.BaseURL)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(u).String(), nil
}

// Goto opens a path (joined with BaseURL) or an absolute URL and waits for
// the load event.
func (p *Page) Goto(path string) {
	p.t.Helper()
	done := p.step("Goto " + path)
	u, err := p.URLFor(path)
	if err == nil {
		ctx, cancel := p.withTimeout(p.navTimeout())
		err = chromedp.Do(ctx, chromedp.Navigate(u))
		cancel()
	}
	done(err)
	if err != nil {
		p.t.Fatalf("san_e2e: Goto %s: %v", path, err)
	}
}

// Reload reloads the page and waits for the load event.
func (p *Page) Reload() {
	p.t.Helper()
	done := p.step("Reload")
	ctx, cancel := p.withTimeout(p.navTimeout())
	err := chromedp.Do(ctx, chromedp.Reload())
	cancel()
	done(err)
	if err != nil {
		p.t.Fatalf("san_e2e: Reload: %v", err)
	}
}

// Back goes one step back in the history, like the browser button. It works
// for a client side (pushState) navigation and for a page load, and waits
// until the document is complete.
func (p *Page) Back() {
	p.t.Helper()
	done := p.step("Back")
	ctx, cancel := p.withTimeout(p.navTimeout())
	defer cancel()
	err := func() error {
		h, err := chromedp.Call(ctx, page.GetNavigationHistory, cdp.Empty{})
		if err != nil {
			return err
		}
		if h.CurrentIndex <= 0 {
			return errors.New("there is no previous page in the history")
		}
		want := h.Entries[h.CurrentIndex-1].ID
		if _, err := chromedp.Call(ctx, page.NavigateToHistoryEntry, page.NavigateToHistoryEntryParams{EntryID: want}); err != nil {
			return err
		}
		for {
			h, err := chromedp.Call(ctx, page.GetNavigationHistory, cdp.Empty{})
			if err == nil && h.CurrentIndex >= 0 && int(h.CurrentIndex) < len(h.Entries) && h.Entries[h.CurrentIndex].ID == want {
				var state string
				if p.eval(ctx, "document.readyState", &state) == nil && state == "complete" {
					return nil
				}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	done(err)
	if err != nil {
		p.t.Fatalf("san_e2e: Back: %v", err)
	}
}

// URL is the current URL of the page.
func (p *Page) URL() string {
	p.t.Helper()
	ctx, cancel := p.withTimeout(0)
	defer cancel()
	u, err := chromedp.Run(ctx, chromedp.Location())
	if err != nil {
		p.t.Fatalf("san_e2e: URL: %v", err)
	}
	return u
}

// Title is the document title.
func (p *Page) Title() string {
	p.t.Helper()
	ctx, cancel := p.withTimeout(0)
	defer cancel()
	s, err := chromedp.Run(ctx, chromedp.Title())
	if err != nil {
		p.t.Fatalf("san_e2e: Title: %v", err)
	}
	return s
}

// ExpectURL waits until the URL matches the regular expression pattern (Go
// syntax), for example `/purchasing/new$`.
func (p *Page) ExpectURL(pattern string) {
	p.t.Helper()
	re, err := regexp.Compile(pattern)
	if err != nil {
		p.t.Fatalf("san_e2e: ExpectURL: %v", err)
	}
	done := p.step("ExpectURL " + pattern)
	last := ""
	_, err = poll(p.ctx, p.timeout, func(ctx context.Context) (bool, string, error) {
		var u string
		if err := p.eval(ctx, "location.href", &u); err != nil {
			return false, "", nil // a navigation is in progress
		}
		last = u
		return re.MatchString(u), "", nil
	})
	if err != nil {
		err = fmt.Errorf("the URL did not match %s within %s; it is %s", pattern, p.timeout, last)
		done(err)
		p.t.Fatalf("san_e2e: ExpectURL: %v", err)
		return
	}
	done(nil)
}

func (p *Page) eval(ctx context.Context, js string, out any) error {
	res, err := chromedp.Call(ctx, runtime.Evaluate, runtime.EvaluateParams{
		Expression: js, ReturnByValue: ptr(true), AwaitPromise: ptr(true),
	})
	if err != nil {
		return err
	}
	if res.ExceptionDetails != nil {
		return errors.New(exceptionText(res.ExceptionDetails))
	}
	if out == nil || res.Result == nil || len(res.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(res.Result.Value, out)
}

// Evaluate runs a JavaScript expression in the page, awaits it when it is a
// promise, and decodes its JSON value into out (nil to ignore it):
//
//	var n int
//	p.Evaluate(`document.querySelectorAll("tr").length`, &n)
func (p *Page) Evaluate(js string, out any) {
	p.t.Helper()
	done := p.step("Evaluate " + oneLine(js, 60))
	ctx, cancel := p.withTimeout(0)
	err := p.eval(ctx, js, out)
	cancel()
	done(err)
	if err != nil {
		p.t.Fatalf("san_e2e: Evaluate %s: %v", oneLine(js, 60), err)
	}
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n] + "..."
	}
	return s
}

// Press presses keys on the focused element, or the page when nothing has the
// focus: "F8", "Enter", "Escape", "Control+A", "Shift+Tab". Several keys in
// one call are pressed one after another: p.Press("Tab", "Tab", "Enter").
func (p *Page) Press(keys ...string) {
	p.t.Helper()
	done := p.step("Press " + strings.Join(keys, " "))
	ctx, cancel := p.withTimeout(0)
	err := p.pressKeys(ctx, keys)
	cancel()
	done(err)
	if err != nil {
		p.t.Fatalf("san_e2e: Press %s: %v", strings.Join(keys, " "), err)
	}
}

func (p *Page) pressKeys(ctx context.Context, keys []string) error {
	for _, k := range keys {
		evs, err := keyEvents(k)
		if err != nil {
			return err
		}
		if err := dispatchKeys(ctx, evs); err != nil {
			return err
		}
	}
	return nil
}

func dispatchKeys(ctx context.Context, evs []input.DispatchKeyEventParams) error {
	for _, e := range evs {
		if _, err := chromedp.Call(ctx, input.DispatchKeyEvent, e); err != nil {
			return err
		}
	}
	return nil
}

// Screenshot saves a PNG of the viewport to path (directories are created).
func (p *Page) Screenshot(path string) {
	p.t.Helper()
	ctx, cancel := p.withTimeout(0)
	defer cancel()
	buf, err := chromedp.Run(ctx, chromedp.CaptureScreenshot())
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, buf, 0o644)
		}
	}
	if err != nil {
		p.t.Fatalf("san_e2e: Screenshot: %v", err)
	}
}
