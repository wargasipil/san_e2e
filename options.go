package san_e2e

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Options configure a browser. Every field has an environment variable that
// overrides an empty value, so a test can be debugged without code changes.
type Options struct {
	// ExecPath is the browser binary. Empty: SAN_E2E_CHROME, then the
	// chrome-headless-shell that `san_e2e install` downloaded, then the one
	// Playwright downloaded, then an installed Chrome/Chromium/Edge.
	ExecPath string

	// Headful shows a browser window (SAN_E2E_HEADFUL=1). chrome-headless-shell
	// cannot show a window, so a headful run uses an installed Chrome.
	Headful bool

	// SlowMo waits this long after every action (SAN_E2E_SLOWMO=300ms). Use it
	// with Headful to watch a test.
	SlowMo time.Duration

	// Timeout is the default time an action or an assertion waits
	// (SAN_E2E_TIMEOUT=15s). Default 10s.
	Timeout time.Duration

	// ArtifactsDir receives the artifacts of failed tests
	// (SAN_E2E_ARTIFACTS). Default "e2e-artifacts" in the package directory.
	ArtifactsDir string

	// Verbose logs every action with t.Logf (SAN_E2E_VERBOSE=1).
	Verbose bool

	// MaxWorkers is the number of tests that can have pages open at the same
	// time in this browser (SAN_E2E_MAX_WORKERS); with one page per test it
	// is the number of open pages. NewPage waits for a free slot when all are
	// taken, and the slot is freed when the last page of its test closes (at
	// the end of the test, or with Page.Close). The second page of a test
	// shares the slot of the first, so a test with two pages never waits for
	// itself. It bounds the memory of a run with many t.Parallel tests.
	// Default 4; 0 means the default.
	MaxWorkers int

	// Flags are extra command line flags for the browser, without the
	// leading dashes: {"lang": "id-ID", "disable-gpu": true}.
	Flags map[string]any
}

const (
	defaultTimeout    = 10 * time.Second
	defaultMaxWorkers = 4
)

func (o Options) withEnv() Options {
	if o.ExecPath == "" {
		o.ExecPath = os.Getenv("SAN_E2E_CHROME")
	}
	if !o.Headful {
		o.Headful = envBool("SAN_E2E_HEADFUL")
	}
	if o.SlowMo == 0 {
		o.SlowMo = envDuration("SAN_E2E_SLOWMO")
	}
	if o.Timeout == 0 {
		o.Timeout = envDuration("SAN_E2E_TIMEOUT")
	}
	if o.Timeout == 0 {
		o.Timeout = defaultTimeout
	}
	if o.ArtifactsDir == "" {
		o.ArtifactsDir = os.Getenv("SAN_E2E_ARTIFACTS")
	}
	if o.ArtifactsDir == "" {
		o.ArtifactsDir = "e2e-artifacts"
	}
	if !o.Verbose {
		o.Verbose = envBool("SAN_E2E_VERBOSE")
	}
	if o.MaxWorkers <= 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("SAN_E2E_MAX_WORKERS"))); err == nil && n > 0 {
			o.MaxWorkers = n
		}
	}
	if o.MaxWorkers <= 0 {
		o.MaxWorkers = defaultMaxWorkers
	}
	return o
}

func envBool(name string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

// envDuration reads "300ms", "2s" or a bare number of milliseconds.
func envDuration(name string) time.Duration {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return 0
	}
	if d, err := time.ParseDuration(v); err == nil {
		return d
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Millisecond
	}
	return 0
}

// Viewport is the size of the page in CSS pixels.
type Viewport struct {
	Width  int
	Height int
	// Mobile emulates a phone: touch events and a mobile meta viewport.
	Mobile bool
	// Scale is the device scale factor. 0 means 1.
	Scale float64
}

// Desktop and Phone are common viewports.
var (
	Desktop = Viewport{Width: 1280, Height: 720}
	Phone   = Viewport{Width: 390, Height: 844, Mobile: true, Scale: 3}
)

// PageOptions configure one page (one tab in its own browser context: its
// own cookies, localStorage and cache).
type PageOptions struct {
	// BaseURL is joined with the relative paths given to Goto, and its origin
	// receives LocalStorage.
	BaseURL string

	// Viewport defaults to Desktop (1280x720).
	Viewport Viewport

	// Locale overrides navigator.language and Intl ("id-ID").
	Locale string

	// Timezone overrides the time zone ("Asia/Jakarta").
	Timezone string

	// LocalStorage is written into the BaseURL origin before the first script
	// of the first page runs, for example the tokens of a logged-in user.
	LocalStorage map[string]string

	// FailOnConsoleError fails the test at its end when the page logged a
	// console error or threw an uncaught exception, except the messages that
	// contain one of AllowConsole.
	FailOnConsoleError bool
	AllowConsole       []string

	// Timeout overrides Options.Timeout for this page.
	Timeout time.Duration
}
