package san_e2e

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func spaServer(t testing.TB) string {
	t.Helper()
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello from %s", r.URL.Path)
	})
	return ServeHandler(t, SPAHandler(filepath.Join("testdata", "spa"), api))
}

func TestSPANavigation(t *testing.T) {
	t.Parallel()
	base := spaServer(t)
	p := NewPage(t, PageOptions{BaseURL: base})
	p.Goto("/")
	Expect(p.Role("heading", "Home")).ToBeVisible()
	Expect(p.Text("/^API: /")).ToHaveText("API: hello from /api/hello")

	p.Role("link", "Products").Click() // pushState, no page load
	p.ExpectURL(`/products$`)
	Expect(p.Role("heading", "Products")).ToBeVisible()
	if p.Title() != "SPA - Products" {
		t.Fatalf("Title = %q", p.Title())
	}
	p.Role("link", "Settings").Click()
	p.ExpectURL(`/settings$`)
	p.Back()
	p.ExpectURL(`/products$`)
	Expect(p.Role("heading", "Products")).ToBeVisible()

	// A deep link is served index.html by SPAHandler.
	p.Goto("/settings")
	Expect(p.Role("heading", "Settings")).ToBeVisible()
	p.Reload()
	Expect(p.Role("heading", "Settings")).ToBeVisible()
	if !strings.HasSuffix(p.URL(), "/settings") {
		t.Fatalf("URL = %s", p.URL())
	}

	base2 := fixtures(t)
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base2, Timeout: 300 * time.Millisecond})
		p.Goto("/locators.html")
		p.ExpectURL(`/nowhere$`)
	})
	mustContain(t, f.message(), "did not match /nowhere$", "locators.html")
}

func TestLocalStorageSeeding(t *testing.T) {
	t.Parallel()
	base := spaServer(t)
	p := NewPage(t, PageOptions{BaseURL: base, LocalStorage: map[string]string{"token": "owner-123"}})
	p.Goto("/products")
	Expect(p.Role("status", "")).ToHaveText("Logged in as owner-123") // read at boot
	p.Reload()
	Expect(p.Role("status", "")).ToHaveText("Logged in as owner-123")
	p.Role("button", "Logout").Click()
	Expect(p.Role("status", "")).ToHaveText("Guest")
	p.Reload() // seeded once per tab: a logout stays a logout
	Expect(p.Role("status", "")).ToHaveText("Guest")

	other := NewPage(t, PageOptions{BaseURL: base})
	other.Goto("/")
	Expect(other.Role("status", "")).ToHaveText("Guest")
}

func TestConsole(t *testing.T) {
	t.Parallel()
	base := spaServer(t)
	p := NewPage(t, PageOptions{BaseURL: base})
	p.Goto("/")
	p.Role("button", "Make error").Click()
	p.Role("button", "Throw").Click()
	var msgs []ConsoleMessage
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		msgs = p.Console()
		if len(msgs) >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	all := fmt.Sprint(msgs)
	mustContain(t, all, "error: boom 42", "exception: ", "kaboom")

	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, FailOnConsoleError: true})
		p.Goto("/")
		p.Role("button", "Make error").Click()
		time.Sleep(100 * time.Millisecond)
	})
	mustContain(t, f.message(), "console error", "FailOnConsoleError", "error: boom 42")

	// Allowed messages do not fail the test.
	ok := &fakeTB{TB: t, name: t.Name()}
	func() {
		p := NewPage(ok, PageOptions{BaseURL: base, FailOnConsoleError: true, AllowConsole: []string{"boom"}})
		p.Goto("/")
		p.Role("button", "Make error").Click()
		time.Sleep(100 * time.Millisecond)
	}()
	ok.runCleanups()
	if ok.Failed() {
		t.Fatalf("AllowConsole did not allow the message: %s", ok.message())
	}
}

func TestArtifactsOnFailure(t *testing.T) {
	t.Parallel()
	base := spaServer(t)
	var dir string
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: base, Timeout: 300 * time.Millisecond})
		dir = p.ArtifactsDir()
		p.Goto("/products")
		p.Evaluate(`fetch("/assets/missing.js").then(r => r.status)`, nil) // a 404 for network.txt
		p.Role("button", "Make error").Click()
		Expect(p.Role("heading", "Products")).ToHaveText("Basket")
	})
	t.Cleanup(func() { os.RemoveAll(dir) })
	mustContain(t, f.message(), `its text is "Products"`)
	if !strings.Contains(strings.Join(f.logs, "\n"), "artifacts of the failed test") {
		t.Fatalf("the artifacts path was not logged: %v", f.logs)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("artifact %s: %v", name, err)
		}
		return string(b)
	}
	if png := read("screenshot.png"); !strings.HasPrefix(png, "\x89PNG") {
		t.Fatal("screenshot.png is not a PNG")
	}
	mustContain(t, read("page.html"), "<!DOCTYPE html>", "<h1>Products</h1>")
	mustContain(t, read("console.txt"), "error: boom 42")
	mustContain(t, read("network.txt"), "404 GET "+base+"/assets/missing.js")
	mustContain(t, read("steps.txt"), "Goto /products", "Click Role(\"button\", \"Make error\")  ok", "ToHaveText(\"Basket\")", "FAILED")
	mustContain(t, read("url.txt"), base+"/products", "title: SPA - Products")
}

func TestPhoneViewport(t *testing.T) {
	t.Parallel()
	p := fixture(t, "locators.html", PageOptions{Viewport: Phone})
	var w int
	p.Evaluate(`window.innerWidth`, &w)
	if w != 390 {
		t.Fatalf("innerWidth = %d, want 390", w)
	}
	var touch bool
	p.Evaluate(`navigator.maxTouchPoints > 0`, &touch)
	if !touch {
		t.Fatal("no touch emulation")
	}
	Expect(p.Role("button", "Pay")).ToHaveCount(1)
	p.Role("button", "Pay").Click()
	Expect(p.Role("status", "")).ToHaveText("pay-phone")
}

func TestLocaleAndTimezone(t *testing.T) {
	t.Parallel()
	p := fixture(t, "locators.html", PageOptions{Locale: "id-ID", Timezone: "Asia/Jakarta"})
	var got struct{ Lang, Zone, Num string }
	p.Evaluate(`({Lang: navigator.language, Zone: Intl.DateTimeFormat().resolvedOptions().timeZone, Num: (1234.5).toLocaleString()})`, &got)
	if got.Lang != "id-ID" || got.Zone != "Asia/Jakarta" || got.Num != "1.234,5" {
		t.Fatalf("got %+v", got)
	}
}

func TestEvaluateScreenshotContext(t *testing.T) {
	t.Parallel()
	p := fixture(t, "locators.html")
	var n int
	p.Evaluate(`new Promise(r => setTimeout(() => r(document.querySelectorAll("button").length), 10))`, &n)
	if n < 5 {
		t.Fatalf("buttons = %d", n)
	}
	p.Evaluate(`void 0`, nil)
	path := filepath.Join(t.TempDir(), "shot", "a.png")
	p.Screenshot(path)
	if st, err := os.Stat(path); err != nil || st.Size() < 100 {
		t.Fatalf("screenshot: %v", err)
	}
	if p.Context() == nil || p.Timeout() != 10*time.Second {
		t.Fatal("Context or Timeout")
	}
	f := expectFailure(t, func(tb testing.TB) {
		p := NewPage(tb, PageOptions{BaseURL: "http://127.0.0.1:1"})
		p.Evaluate(`(() => { throw new Error("bad js") })()`, nil)
	})
	mustContain(t, f.message(), "bad js")
}

// TestParallelIsolation runs 12 parallel tests on a browser with
// MaxWorkers 2: never more than 2 pages are open, every page has its own
// localStorage, and all of them finish.
func TestParallelIsolation(t *testing.T) {
	b, err := NewBrowser(Options{MaxWorkers: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	base := spaServer(t)
	var mu sync.Mutex
	maxSeen := 0
	t.Run("group", func(t *testing.T) {
		for i := range 12 {
			t.Run(fmt.Sprintf("page%02d", i), func(t *testing.T) {
				t.Parallel()
				p := b.NewPage(t, PageOptions{BaseURL: base, LocalStorage: map[string]string{"token": fmt.Sprintf("user-%d", i)}})
				now, _ := b.OpenPages()
				mu.Lock()
				maxSeen = max(maxSeen, now)
				mu.Unlock()
				p.Goto("/")
				Expect(p.Role("status", "")).ToHaveText(fmt.Sprintf("Logged in as user-%d", i))
				p.Evaluate(fmt.Sprintf(`localStorage.setItem("mine", "%d")`, i), nil)
				time.Sleep(50 * time.Millisecond)
				var keys []string
				p.Evaluate(`Object.keys(localStorage).sort()`, &keys)
				var mine string
				p.Evaluate(`localStorage.getItem("mine")`, &mine)
				if strings.Join(keys, ",") != "mine,token" || mine != fmt.Sprint(i) {
					t.Fatalf("localStorage is shared: keys %v mine %q", keys, mine)
				}
			})
		}
	})
	now, peak := b.OpenPages()
	if peak > 2 || maxSeen > 2 {
		t.Fatalf("MaxWorkers 2 was not enforced: peak %d, seen %d", peak, maxSeen)
	}
	if peak != 2 {
		t.Fatalf("peak %d: the pages did not run in parallel", peak)
	}
	if now != 0 {
		t.Fatalf("%d pages are still open", now)
	}
}

// TestSharedBrowserParallel runs 16 parallel tests on the shared browser
// (MaxWorkers 4 by default): never more than 4 of them hold a page.
func TestSharedBrowserParallel(t *testing.T) {
	base := fixtures(t)
	limit := Shared().Options().MaxWorkers
	var mu sync.Mutex
	holding, most := 0, 0
	t.Run("group", func(t *testing.T) {
		for i := range 16 {
			t.Run(fmt.Sprintf("p%02d", i), func(t *testing.T) {
				t.Parallel()
				// Registered before NewPage, so it runs after the page closed.
				t.Cleanup(func() { mu.Lock(); holding--; mu.Unlock() })
				p := NewPage(t, PageOptions{BaseURL: base})
				mu.Lock()
				holding++
				most = max(most, holding)
				mu.Unlock()
				p.Goto("/timing.html")
				p.Evaluate(`startDelayed()`, nil)
				p.Role("button", "Delayed").Click()
				Expect(p.Role("status", "")).ToHaveText("delayed 1")
			})
		}
	})
	if most > limit {
		t.Fatalf("%d tests held a page at once, MaxWorkers is %d", most, limit)
	}
	t.Logf("at most %d of 16 parallel tests held a page (MaxWorkers %d)", most, limit)
}

func TestSPAHandler(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "api "+r.URL.Path) })
	h := SPAHandler(filepath.Join("testdata", "spa"), api)
	get := func(path, accept string) (int, string) {
		r := httptest.NewRequest("GET", path, nil)
		if accept != "" {
			r.Header.Set("Accept", accept)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if c, b := get("/api/x.y/Call", ""); c != 200 || b != "api /api/x.y/Call" {
		t.Fatalf("api: %d %q", c, b)
	}
	if c, b := get("/assets/app.js", ""); c != 200 || !strings.Contains(b, "client side router") {
		t.Fatalf("asset: %d", c)
	}
	if c, b := get("/products/12", "text/html"); c != 200 || !strings.Contains(b, "<title>SPA</title>") {
		t.Fatalf("fallback: %d", c)
	}
	if c, b := get("/", ""); c != 200 || !strings.Contains(b, "<title>SPA</title>") {
		t.Fatalf("root: %d", c)
	}
	if c, _ := get("/assets/missing.js", "*/*"); c != 404 {
		t.Fatalf("missing asset: %d, want 404", c)
	}
	if c, b := get("/p/v1.2", "text/html,*/*"); c != 200 || !strings.Contains(b, "<title>SPA</title>") {
		t.Fatalf("page with a dot: %d", c)
	}
	if c, _ := get("/../go.mod", ""); c == 200 {
		t.Fatal("path traversal")
	}
	h2 := SPAHandler(t.TempDir(), nil)
	r := httptest.NewRequest("GET", "/x", nil)
	w := httptest.NewRecorder()
	h2.ServeHTTP(w, r)
	if w.Code != 500 || !strings.Contains(w.Body.String(), "build the app first") {
		t.Fatalf("no index.html: %d %s", w.Code, w.Body.String())
	}
}

func TestWaitHTTP(t *testing.T) {
	base := ServeHandler(t, http.NotFoundHandler())
	WaitHTTP(t, base, time.Second) // any status counts
	f := expectFailure(t, func(tb testing.TB) {
		WaitHTTP(tb, "http://127.0.0.1:1/", 300*time.Millisecond)
	})
	mustContain(t, f.message(), "did not answer within 300ms")
}

func TestOptionsFromEnv(t *testing.T) {
	t.Setenv("SAN_E2E_TIMEOUT", "1500")
	t.Setenv("SAN_E2E_MAX_WORKERS", "7")
	t.Setenv("SAN_E2E_SLOWMO", "20ms")
	t.Setenv("SAN_E2E_VERBOSE", "yes")
	t.Setenv("SAN_E2E_ARTIFACTS", "out")
	o := Options{}.withEnv()
	if o.Timeout != 1500*time.Millisecond || o.MaxWorkers != 7 || o.SlowMo != 20*time.Millisecond || !o.Verbose || o.ArtifactsDir != "out" {
		t.Fatalf("%+v", o)
	}
	o = Options{MaxWorkers: 3, Timeout: time.Second}.withEnv()
	if o.MaxWorkers != 3 || o.Timeout != time.Second {
		t.Fatalf("explicit options must win: %+v", o)
	}
	t.Setenv("SAN_E2E_MAX_WORKERS", "")
	t.Setenv("SAN_E2E_TIMEOUT", "")
	if o := (Options{}).withEnv(); o.MaxWorkers != 4 || o.Timeout != 10*time.Second || o.ArtifactsDir != "out" {
		t.Fatalf("defaults: %+v", o)
	}
}
