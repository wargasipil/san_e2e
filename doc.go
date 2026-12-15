// Package san_e2e is a small end-to-end test library for web apps, built on
// chromedp. It drives a real headless Chrome from `go test` with no Node.js,
// no Selenium and no WebDriver.
//
// It adds what chromedp leaves to you and what makes browser tests stable:
//
//   - Locators by role and accessible name (computed by Chrome itself), label,
//     text, placeholder, test id and CSS, chainable and strict: an action on a
//     locator that matches two elements fails instead of picking one.
//   - Auto-waiting actions: Click waits until the element is attached, visible,
//     stable (not moving), enabled and not covered by another element, then
//     sends real mouse events at its center. Re-rendered (detached) elements
//     are found again.
//   - Retrying assertions: Expect(loc).ToHaveText(...) polls until it holds or
//     the timeout ends, and the failure says what it saw last.
//   - Artifacts on failure: screenshot, page HTML, console, failed requests and
//     the last steps, written to e2e-artifacts/<TestName>/.
//   - One shared browser per test binary (Main) and one isolated browser
//     context per page, so tests can run with t.Parallel().
//
// A minimal test:
//
//	func TestMain(m *testing.M) { os.Exit(san_e2e.Main(m, san_e2e.Options{})) }
//
//	func TestLogin(t *testing.T) {
//		p := san_e2e.NewPage(t, san_e2e.PageOptions{BaseURL: srv.URL})
//		p.Goto("/login")
//		p.Label("Email").Fill("owner@example.com")
//		p.Label("Password").Fill("secret")
//		p.Role("button", "Sign in").Click()
//		p.ExpectURL(`/dashboard$`)
//		san_e2e.Expect(p.Role("heading", "Dashboard")).ToBeVisible()
//	}
//
// See README.md and docs/guide.md for the full guide.
package san_e2e
