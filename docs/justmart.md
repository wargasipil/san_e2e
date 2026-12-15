# Justmart on san_e2e

How Justmart's browser acceptance tests (`🟫 e2e_test` rows) run on san_e2e instead of Playwright.
This is the plan for card E2; the proof below already ran against a real Justmart build.

## What changes

| | Playwright today | san_e2e |
|---|---|---|
| Test language | TypeScript (`frontend/tests/e2e/*.spec.ts`) | Go, next to the backend |
| Runner | Node runner + workers (~490 MB) | `go test` (~20 MB driver) |
| Browser | Chromium (~560 MB) | chrome-headless-shell (~300 MB) |
| App | Go backend on :18080 + Vite dev server on :15175 (~1 GB) | backend handler stack **in the test process**, built SPA read from disk by Justmart's own web handler |
| Database | one SQLite file for the run | a fresh SQLite per test (or per package) in `t.TempDir()` |
| Seeding | JSON over HTTP from the spec | the backend's typed Connect clients |

No Vite at test time: the SPA is built once with `vite build`, and the test serves the build.

## The harness

One helper package, for example `backend/e2e/browser/`, does what `backend/e2e/SetupEnv` does
today and adds the SPA. San decided (2026-12-15) that Justmart serves the build through **its own**
web handler and root mux, not `san_e2e.SPAHandler`, so the tests run the production routing:

- `backend/internal/web`: `HandlerFS(fsys fs.FS) http.Handler` holds today's logic (file serving,
  cache headers, `/assets` 404, `index.html` fallback); `Handler()` becomes
  `HandlerFS(<the embedded dist>)`, so production is unchanged.
- The test reads the build from disk: `web.HandlerFS(os.DirFS("<repo>/frontend/dist"))`
  (configurable to `frontend_v2/dist`). One `vite build`; no copy into
  `backend/internal/web/dist`, no Go rebuild after a UI change, no dev server.
- The test server is built with the **same root mux function** the app uses
  (`backend/cmd/server/providers.go`: `/api/` StripPrefix, `/healthz`, `/`).

```go
package browser

func TestMain(m *testing.M) {
	os.Exit(san_e2e.Main(m, san_e2e.Options{MaxWorkers: 3}))
}

// Shop is one throwaway Justmart: handler stack, fresh SQLite, built SPA.
type Shop struct {
	URL   string // http://127.0.0.1:<port>, SPA + /api
	Env   *e2e.Env
	Owner Tokens
}

func NewShop(t *testing.T) *Shop {
	t.Helper()
	dist := spaDist(t) // frontend/dist (JUSTMART_E2E_DIST to use frontend_v2/dist)
	env := e2e.SetupEnvAt(t, filepath.Join(t.TempDir(), "justmart.db")) // config in code, not config.yaml
	root := rootMux(env.Handlers, web.HandlerFS(os.DirFS(dist)))        // the app's own root mux
	return &Shop{URL: san_e2e.ServeHandler(t, root), Env: env}
}
```

(`san_e2e.SPAHandler(distDir, api)` does the same job for an app without its own SPA handler; the
proof below used it because it ran against an unchanged Justmart binary.)

- **Config in code**: SQLite path in `t.TempDir()`, `auto_migrate`, `update.disabled`,
  `JUSTMART_CLOUDFLARE_TUNNEL_TOKEN=off`, `access_token_ttl: 1h`, a random JWT secret, a known
  bootstrap owner. Never `config.yaml`, never the dev database.
- **Never an old bundle**: `spaDist` compares the newest modification time under `frontend/src`
  (plus `index.html`, `vite.config.ts`, `package.json`) with `dist/index.html` and fails with
  `the SPA build is older than its source: run make build-web` (or runs `vite build` itself into
  a cache directory). A test must never pass against yesterday's UI.
- **Login as a role**: create the user and its warehouse grants with the typed clients, log in
  over the API, and seed the tokens:

  ```go
  func (s *Shop) PageAs(t *testing.T, u User, warehouseID string) *san_e2e.Page {
  	tok := s.Login(t, u.Email, u.Password)
  	return san_e2e.NewPage(t, san_e2e.PageOptions{
  		BaseURL: s.URL,
  		LocalStorage: map[string]string{
  			"justmart_access_token":  tok.Access,
  			"justmart_refresh_token": tok.Refresh,
  			"justmart_warehouse_id":  warehouseID,
  			"justmart_lang":          "en",
  		},
  		FailOnConsoleError: true,
  		AllowConsole:       []string{"React Router Future Flag"},
  	})
  }
  ```

  Keep one test that logs in through the form (the proof below does).
- **Shop seeding**: `s.Warehouse(t, code)`, `s.Product(t, ...)` with units and stock, `s.Supplier`,
  `s.GrosirTier`: the same helpers the Playwright `_saleReport.ts` has, as Go over the typed clients.
  Use a unique marker per test (`XX<marker>`) so parallel tests never see each other's rows.
- **Parallel**: every test calls `t.Parallel()`; `MaxWorkers: 3` keeps San's PC responsive (each
  Justmart page is ~100-250 MB in the browser).

## The acceptance marker

Go tests carry the row Id the way the Go tests of `backend/` already do: a comment line directly
above the func.

```go
// acceptance: RESTOCK-3
func TestRestockWarehouseSelect(t *testing.T) {
	t.Parallel()
	shop := NewShop(t)
	a := shop.Warehouse(t, "RA")
	b := shop.Warehouse(t, "RB")
	admin := shop.User(t, "ROLE_PHARMACIST", a, b)

	p := shop.PageAs(t, admin, a.ID)
	p.Goto("/purchasing/new")
	p.ExpectURL(`/purchasing/new$`)
	sel := p.Role("button", `/^`+a.Code+` · /`)
	san_e2e.Expect(sel).ToBeVisible()
	if sel.BoundingBox().Width <= 0 {
		t.Fatal("the warehouse select has no width")
	}
}
```

`scripts/acceptance/run.mjs` counts Go tests under the harness folder as `e2e_test` and runs them
with `go test -json -run '^(TestA|TestB)$'`, like the `integration_test` step. `t.Skip("unimplemented:
...")` gives 🟡 unimplemented. Artifacts of failed tests land in `e2e-artifacts/<Test>/` of the
harness package (screenshot, DOM, console, failed requests, steps); the run can copy them into
`.acceptance/run-<time>/`.

## Proof (scratch, not in the repo)

A throwaway test in a scratch folder outside both repos ran
against a real Justmart backend (`backend/cmd/server`, built from branch `accounting`, SQLite in
scratch, 127.0.0.1, `auto_migrate`, update disabled, tunnel off, `access_token_ttl: 1h`) and the
`frontend/` SPA built with `vite build --outDir <scratch>/dist` (35 s), served by `SPAHandler` with
`/api` proxied to the backend. Seeded over the API: two warehouses `XXA<m>`, `XXB<m>` and an Admin
(PHARMACIST) with access to both, `justmart_warehouse_id` = XXA (as the Playwright spec). The page
(`FailOnConsoleError: true`) logged in through the form, opened `/purchasing/new`, found the TopBar
warehouse select with `p.Role("button", "/^XX.* · /")` (visible, 180x36), opened it, picked
`XXB<m>` in the "Select warehouse" dialog and saw the select switch to it. Server up in ~0.5-1 s,
UI part ~2-5 s, whole test ~6 s; `-count=5` passed in 19 s.

Note for the harness: a new Admin also gets the default `MAIN` warehouse, so seed
`justmart_warehouse_id` (or pick the warehouse in the UI) before asserting on the select's label.

## Playwright to san_e2e

| Playwright | san_e2e |
|---|---|
| `await page.goto("/x")` | `p.Goto("/x")` |
| `await expect(page).toHaveURL(/\/x$/)` | `p.ExpectURL(`/x$`)` |
| `page.getByRole("button", { name: "Simpan" })` | `p.Role("button", "Simpan")` |
| `page.getByRole("button", { name: /^RA.* · / })` | `p.Role("button", `/^RA.* · /`)` |
| `page.getByRole("button", { name: "Simpan", exact: false })` | `p.Role("button", "/Simpan/")` |
| `page.getByLabel("Email")` | `p.Label("Email")` |
| `page.getByText("Tersimpan")` | `p.Text("Tersimpan")` |
| `page.getByPlaceholder("Cari")` | `p.Placeholder("Cari")` |
| `page.getByTestId("total")` | `p.TestID("total")` |
| `page.locator("tr.row")` | `p.CSS("tr.row")` |
| `row.getByRole("button", ...)` | `row.Role("button", ...)` |
| `locator.filter({ hasText: "Paracetamol" })` | `loc.Filter("Paracetamol")` |
| `locator.first()`, `.last()`, `.nth(2)` | `.First()`, `.Last()`, `.Nth(2)` |
| `await locator.click()` | `loc.Click()` |
| `await locator.dblclick()`, `.hover()` | `loc.DblClick()`, `loc.Hover()` |
| `await locator.fill("12")` | `loc.Fill("12")` |
| `await locator.pressSequentially("12")` | `loc.Type("12")` |
| `await locator.press("Enter")` | `loc.Press("Enter")` |
| `await page.keyboard.press("F8")` | `p.Press("F8")` |
| `await locator.check()`, `.uncheck()` | `loc.Check()`, `loc.Uncheck()` |
| `await locator.selectOption("box")` | `loc.SelectOption("box")` |
| `await expect(locator).toBeVisible()` | `san_e2e.Expect(loc).ToBeVisible()` |
| `await expect(locator).toBeHidden()` | `san_e2e.Expect(loc).ToBeHidden()` |
| `await expect(locator).toHaveText("x")` | `san_e2e.Expect(loc).ToHaveText("x")` |
| `await expect(locator).toContainText("x")` | `san_e2e.Expect(loc).ToContainText("x")` |
| `await expect(locator).toHaveValue("x")` | `san_e2e.Expect(loc).ToHaveValue("x")` |
| `await expect(locator).toHaveCount(3)` | `san_e2e.Expect(loc).ToHaveCount(3)` |
| `await expect(locator).toBeEnabled()` / `toBeDisabled()` | `ToBeEnabled()` / `ToBeDisabled()` |
| `await expect(locator).toBeChecked()` | `ToBeChecked()` |
| `await expect(locator).toHaveAttribute("aria-current", "page")` | `ToHaveAttr("aria-current", "page")` |
| `await locator.boundingBox()` | `loc.BoundingBox()` |
| `await locator.count()` | `loc.Count()` |
| `await locator.innerText()`, `.inputValue()` | `loc.InnerText()`, `loc.Value()` |
| `await page.evaluate(() => x)` | `p.Evaluate("x", &out)` |
| `page.on("console")` / `page.on("pageerror")` | `p.Console()`, or `FailOnConsoleError: true` |
| `storageState: { origins: [{ localStorage }] }` | `PageOptions{LocalStorage: map[string]string{...}}` |
| `browser.newContext()` (a second user) | a second `san_e2e.NewPage(t, ...)` |
| `test.use({ viewport: { width: 390, height: 844 } })` | `PageOptions{Viewport: san_e2e.Phone}` |
| `{ tag: "@RESTOCK-3" }` | `// acceptance: RESTOCK-3` above `func Test...` |
| `test.fixme(...)` | `t.Skip("unimplemented: ...")` |
| `page.waitForTimeout(500)` | don't: assertions and actions wait by themselves |

Differences to keep in mind:

- san_e2e locators match **visible elements only** by default; Playwright's `getByRole` skips
  hidden ones too, but `locator("css")` does not. Use `.IncludeHidden()` for hidden ones.
- Text matching is exact (after whitespace normalization) and case sensitive; Playwright's
  `getByText` is a case-insensitive substring unless `exact: true`. Use `/.../i` for that.
- `Filter(hasText)` is a case-sensitive substring.
