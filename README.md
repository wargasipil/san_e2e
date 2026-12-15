# san_e2e

End-to-end browser tests for web apps, written in Go and run with `go test`.
san_e2e drives a real headless Chrome through [chromedp](https://github.com/chromedp/chromedp):
no Node.js, no Playwright, no WebDriver, no dev server.

```go
func TestMain(m *testing.M) { os.Exit(san_e2e.Main(m, san_e2e.Options{})) }

func TestLogin(t *testing.T) {
	t.Parallel()
	base := san_e2e.ServeHandler(t, san_e2e.SPAHandler("frontend/dist", apiHandler))
	p := san_e2e.NewPage(t, san_e2e.PageOptions{BaseURL: base})

	p.Goto("/login")
	p.Label("Email").Fill("owner@example.com")
	p.Label("Password").Fill("secret")
	p.Role("button", "Sign in").Click()
	p.ExpectURL(`/dashboard$`)
	san_e2e.Expect(p.Role("heading", "Dashboard")).ToBeVisible()
}
```

## Why

Playwright is a good tool, but a browser test run with it carries a lot that is not the browser.
Measured on one Windows PC, the same login-and-check flow, peak private memory:

| Part of the run | Playwright stack | san_e2e |
|---|---|---|
| Test driver | Node runner + worker: **489 MB** | Go test binary (chromedp): **20 MB** |
| Browser | full Chrome: 559 MB | chrome-headless-shell: **298 MB** |
| App server | Vite dev server: ~1 GB | none: the built SPA is served by `SPAHandler` |

The tests are Go, like the backend: one language, one `go test`, the app server can run in-process
with a fresh database per test, and the test can seed data with the backend's own typed clients.

What san_e2e adds on top of chromedp is what makes browser tests stable:

- **Locators by role and accessible name**, computed by Chrome itself (the values of its
  accessibility tree, `Element.computedRole`/`computedName`), plus label, text, placeholder, test
  id and CSS. A locator is resolved in one call to the page. Chainable, immutable, **visible
  elements only** by default, and **strict**: an action on a locator that matches two elements
  fails with the list.
- **Auto-waiting actions**: `Click` waits until the element is attached, visible, stable (not
  moving), enabled and not covered by another element, then sends real mouse events. A re-rendered
  element is found again.
- **Retrying assertions**: `Expect(loc).ToHaveText("Saved")` polls until it holds or the timeout
  ends, and the failure says what it saw last, including hidden matches and their size
  (`<button> "Save" 0x32 hidden (zero size)`).
- **Artifacts on failure**: screenshot, page HTML, console, failed requests and the last 50 steps.
- **One browser per test binary, one browser context per page**, so `t.Parallel()` works, with
  `MaxWorkers` to bound how many pages are open at once.

## Install

```bash
go get github.com/wargasipil/san_e2e@latest
# the browser: chrome-headless-shell (Chrome for Testing, Stable, ~124 MB download) into the user cache
go run github.com/wargasipil/san_e2e/cmd/san_e2e@latest install
# which browser will the tests use?
go run github.com/wargasipil/san_e2e/cmd/san_e2e@latest which
```

The browser is found in this order: `Options.ExecPath`, `SAN_E2E_CHROME`, the shell that
`san_e2e install` downloaded, the shell that Playwright downloaded (`ms-playwright`), then an
installed Chrome, Chromium or Edge. Go 1.25 or later.

## Quick start

1. One browser for the test binary, in any `_test.go` file of the package:

   ```go
   func TestMain(m *testing.M) { os.Exit(san_e2e.Main(m, san_e2e.Options{})) }
   ```

2. Serve the app. For a single page app, build it once (`vite build`) and serve the build with
   the API next to it, in the test process:

   ```go
   base := san_e2e.ServeHandler(t, san_e2e.SPAHandler("frontend/dist", api)) // /api/* -> api
   ```

   For a server in another process use its URL and `san_e2e.WaitHTTP(t, url, 30*time.Second)`.

3. Open a page and write the steps:

   ```go
   p := san_e2e.NewPage(t, san_e2e.PageOptions{
       BaseURL:            base,
       LocalStorage:       map[string]string{"access_token": tok}, // logged in before the app boots
       FailOnConsoleError: true,
   })
   p.Goto("/purchasing/new")
   p.Role("button", `/^WH1 · /`).Click()
   san_e2e.Expect(p.Role("option", "WH2 · Gudang 2")).ToBeVisible()
   ```

`example_test.go` is a complete runnable example (`go test -run Example`).

## Run and debug

```bash
go test ./...                                   # headless, parallel tests share one browser
SAN_E2E_HEADFUL=1 SAN_E2E_SLOWMO=300ms go test -run TestLogin   # watch it in a window
SAN_E2E_VERBOSE=1 go test -run TestLogin -v     # log every step
```

| Variable | Option | Default | |
|---|---|---|---|
| `SAN_E2E_CHROME` | `ExecPath` | found | browser binary |
| `SAN_E2E_HEADFUL` | `Headful` | off | show a window (uses an installed Chrome) |
| `SAN_E2E_SLOWMO` | `SlowMo` | 0 | pause after every action (`300ms`, or a number of ms) |
| `SAN_E2E_TIMEOUT` | `Timeout` | `10s` | how long actions and assertions wait |
| `SAN_E2E_MAX_WORKERS` | `MaxWorkers` | 4 | tests with open pages at the same time |
| `SAN_E2E_ARTIFACTS` | `ArtifactsDir` | `e2e-artifacts` | where failed tests write artifacts |
| `SAN_E2E_VERBOSE` | `Verbose` | off | log every action with `t.Logf` |

A failed test writes `screenshot.png`, `page.html`, `console.txt`, `network.txt`, `steps.txt` and
`url.txt` to `e2e-artifacts/<TestName>/` and logs the path. Add `e2e-artifacts/` to `.gitignore`.

## Documentation

- [docs/guide.md](docs/guide.md): the full guide (browser, pages, every locator, actions and their
  waiting rules, assertions, auth, console errors, artifacts, parallel tests, CI, troubleshooting).
- [docs/justmart.md](docs/justmart.md): how Justmart runs its acceptance tests on san_e2e, with a
  Playwright to san_e2e cheat sheet.
- [CHANGELOG.md](CHANGELOG.md)
- API reference: `go doc github.com/wargasipil/san_e2e`

## License

MIT, see [LICENSE](LICENSE).
