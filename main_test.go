package san_e2e

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	os.Exit(Main(m, Options{}))
}

// fixtures serves testdata/ for the test and returns its base URL.
func fixtures(t testing.TB) string {
	t.Helper()
	return ServeHandler(t, http.FileServer(http.Dir("testdata")))
}

// fixture opens a page on testdata/<file>.
func fixture(t testing.TB, file string, opts ...PageOptions) *Page {
	t.Helper()
	o := PageOptions{}
	if len(opts) > 0 {
		o = opts[0]
	}
	if o.BaseURL == "" {
		o.BaseURL = fixtures(t)
	}
	p := NewPage(t, o)
	p.Goto("/" + file)
	return p
}

// fakeTB records failures instead of failing the real test, so the failure
// paths of san_e2e can be tested. Fatalf panics with stopSentinel, which
// expectFailure recovers, like t.Fatalf ends a test goroutine.
type fakeTB struct {
	testing.TB
	name     string
	mu       sync.Mutex
	failed   bool
	msgs     []string
	logs     []string
	cleanups []func()
}

type stopSentinel struct{}

func (f *fakeTB) Name() string { return f.name }
func (f *fakeTB) Helper()      {}
func (f *fakeTB) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed = true
	f.msgs = append(f.msgs, s)
}
func (f *fakeTB) Errorf(format string, args ...any) { f.record(fmt.Sprintf(format, args...)) }
func (f *fakeTB) Error(args ...any)                 { f.record(fmt.Sprint(args...)) }
func (f *fakeTB) Fatalf(format string, args ...any) {
	f.record(fmt.Sprintf(format, args...))
	panic(stopSentinel{})
}
func (f *fakeTB) Fatal(args ...any) { f.record(fmt.Sprint(args...)); panic(stopSentinel{}) }
func (f *fakeTB) Fail()             { f.mu.Lock(); f.failed = true; f.mu.Unlock() }
func (f *fakeTB) FailNow()          { f.Fail(); panic(stopSentinel{}) }
func (f *fakeTB) Failed() bool      { f.mu.Lock(); defer f.mu.Unlock(); return f.failed }
func (f *fakeTB) Logf(format string, args ...any) {
	f.mu.Lock()
	f.logs = append(f.logs, fmt.Sprintf(format, args...))
	f.mu.Unlock()
}
func (f *fakeTB) Log(args ...any)   { f.Logf("%s", fmt.Sprint(args...)) }
func (f *fakeTB) Cleanup(fn func()) { f.mu.Lock(); f.cleanups = append(f.cleanups, fn); f.mu.Unlock() }

func (f *fakeTB) runCleanups() {
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
	f.cleanups = nil
}

func (f *fakeTB) message() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.msgs, "\n")
}

// expectFailure runs fn with a fake test, runs its cleanups and returns it.
// It fails the real test when fn did not fail.
func expectFailure(t *testing.T, fn func(tb testing.TB)) *fakeTB {
	t.Helper()
	f := &fakeTB{TB: t, name: t.Name()} // same name: it shares the MaxWorkers slot of t
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stopSentinel); !ok {
					panic(r)
				}
			}
		}()
		fn(f)
	}()
	f.runCleanups()
	// The expected failure wrote artifacts; remove them when the test ends.
	for _, l := range f.logs {
		if _, dir, ok := strings.Cut(l, "artifacts of the failed test: "); ok {
			t.Cleanup(func() { os.RemoveAll(dir) })
		}
	}
	if !f.Failed() {
		t.Fatalf("expected a failure, the fake test passed")
	}
	return f
}

func mustContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Fatalf("message does not contain %q:\n%s", w, got)
		}
	}
}

func since(start time.Time) time.Duration { return time.Since(start).Round(time.Millisecond) }
