# san_e2e guide

- [The browser: Main, NewBrowser, MaxWorkers](#the-browser)
- [Pages](#pages)
- [Locators](#locators)
- [Visible only, and strict](#visible-only-and-strict)
- [Actions and when they act](#actions)
- [Reading values](#reading-values)
- [Assertions](#assertions)
- [Logging in: LocalStorage](#logging-in)
- [Console errors](#console-errors)
- [Artifacts of a failed test](#artifacts)
- [Parallel tests](#parallel-tests)
- [Serving the app](#serving-the-app)
- [CI](#ci)
- [Troubleshooting](#troubleshooting)

Every method that can fail takes the test from its page and fails it with `t.Fatalf` (assertions
too), so a test is a list of steps with no `err` handling. A `Page` and its locators belong to one
test goroutine.

## The browser

`Main` starts one browser for the whole test binary and closes it after the tests:

```go
func TestMain(m *testing.M) { os.Exit(san_e2e.Main(m, san_e2e.Options{})) }
```

`san_e2e.NewPage(t, opts)` opens a page in that browser. Without `Main`, `NewPage` starts a browser
for the test and closes it at the end: correct, but a browser start costs about half a second.
`NewBrowser(opts)` starts a browser that you manage yourself (`b.NewPage`, `b.Close`), for example a
second browser with other options.

`Options` (every field also reads an environment variable, see the README):

| Field | Meaning |
|---|---|
| `ExecPath` | the browser binary; empty = found (see below) |
| `Headful` | show a window. chrome-headless-shell has none, so a headful run uses an installed Chrome |
| `SlowMo` | sleep after every action, to watch a headful run |
| `Timeout` | how long actions and assertions wait (default 10s) |
| `ArtifactsDir` | where failed tests write artifacts (default `e2e-artifacts`, relative to the package) |
| `Verbose` | log every step with `t.Logf` |
| `MaxWorkers` | how many tests can have pages open at the same time (default 4) |
| `Flags` | extra Chrome flags, without dashes: `{"disable-gpu": true}` |

The binary is found in this order: `ExecPath`, `SAN_E2E_CHROME`, the chrome-headless-shell that
`go run github.com/wargasipil/san_e2e/cmd/san_e2e@latest install` put in the user cache, the
chrome-headless-shell of a Playwright install (`ms-playwright`), then an installed Chrome, Chromium
or Edge. `san_e2e which` prints the choice, its source and its version.

### MaxWorkers

Every open page costs memory in the browser (a renderer process: tens to a few hundred MB for a
real app). `MaxWorkers` bounds how many tests have pages at the same time: `NewPage` waits for a free
slot, and the slot is freed when the test's last page closes (when the test ends, or earlier with
`p.Close()`). With one page per test, `MaxWorkers` is the number of open pages.

The slot belongs to the test: its second and later pages share it. A test that opens two pages
(two users, say) therefore never waits for itself; it would deadlock otherwise when every slot is
held by a test that waits for its own second page.

`go test -parallel N` still decides how many parallel tests run; `MaxWorkers` only decides how many
of them hold a page. Tests that wait for a slot have not opened anything yet.

## Pages

```go
p := san_e2e.NewPage(t, san_e2e.PageOptions{
	BaseURL:            base,                // Goto("/x") is base + "/x"; the origin of LocalStorage
	Viewport:           san_e2e.Phone,       // default Desktop 1280x720; Phone is 390x844, touch, scale 3
	Locale:             "id-ID",             // navigator.language, Intl, Accept-Language
	Timezone:           "Asia/Jakarta",
	LocalStorage:       map[string]string{"token": tok},
	FailOnConsoleError: true,
	AllowConsole:       []string{"React Router Future Flag"},
	Timeout:            15 * time.Second,    // overrides Options.Timeout for this page
})
```

Each page is a tab in its own browser context: its own cookies, localStorage, sessionStorage and
cache. Two pages of the same test are two separate users.

| Page method | |
|---|---|
| `Goto(pathOrURL)` | open a path (joined with BaseURL) or an absolute URL; waits for the load event |
| `Reload()`, `Back()` | `Back` works for `pushState` navigations too |
| `URL()`, `Title()` | |
| `ExpectURL(re)` | wait until the URL matches a Go regular expression: `p.ExpectURL(`/orders/\d+$`)` |
| `Evaluate(js, &out)` | run JavaScript, await a promise, decode the JSON result (`nil` to ignore) |
| `Press(keys...)` | keys to the focused element or the page: `p.Press("F8")` |
| `Screenshot(path)` | PNG of the viewport |
| `Console()` | the console messages so far |
| `FailedRequests()` | requests that failed or got a status >= 400 |
| `Close()` | close early and free the MaxWorkers slot (runs by itself at the end of the test) |
| `Context()` | the chromedp context of the tab, for anything else: `chromedp.Do(p.Context(), ...)` |

## Locators

A locator describes how to find elements; it finds them again for every action and every poll of
an assertion, so a re-rendered element is no problem. Locators are immutable values: every method
returns a new locator.

| Locator | Finds |
|---|---|
| `p.Role(role, name)` | elements by ARIA role and accessible name, as Chrome computes them |
| `p.Label(text)` | form controls by their label: `<label for>`, a wrapping `<label>`, `aria-labelledby`, `aria-label` |
| `p.Text(text)` | the innermost elements whose text matches (`<input type=submit>` by its value) |
| `p.Placeholder(text)` | inputs and textareas by placeholder |
| `p.TestID(id)` | `data-testid="id"` (exact) |
| `p.CSS(selector)` | a CSS selector |

The same methods exist on a locator and search inside its elements:

```go
p.CSS("tr").Filter("Paracetamol").Role("button", "Edit").Click()
p.Role("dialog", "Hapus produk").Role("button", "Hapus").Click()
```

| Refinement | |
|---|---|
| `.Filter(hasText)` | keep elements whose text contains `hasText` (or matches `/re/`) |
| `.Nth(i)`, `.First()`, `.Last()` | pick one of the visible matches; `Nth(-1)` is the last |
| `.IncludeHidden()` | match hidden elements too |
| `.WithTimeout(d)` | another timeout for actions and assertions on this locator |

### Text matching

Names and texts match **exactly after whitespace normalization** (runs of spaces, tabs and new lines
are one space; leading and trailing space is ignored), case sensitive. `Filter` and `ToContainText`
match a **substring** instead. For a pattern, write a regular expression between slashes, with
optional flags `i`, `m`, `s`:

```go
p.Role("button", `/^WH1 · /`)
p.Text(`/total: rp \d+/i`)
```

The pattern runs in the page's JavaScript for locators (Role, Text, Label, Placeholder, Filter)
and in Go for assertions, and every pattern is compiled by Go when the locator is made. Use the
subset that Go (RE2) and JavaScript share: literals, `.`, `[...]`, `\d \w \s \b`, `^ $`,
`* + ? {n,m}` (and their lazy forms), groups `(...)` and `(?:...)`, `|`. Not in Go: lookahead and
lookbehind, backreferences. Not in JavaScript: `(?i)` inline flags (use `/.../i`), `\A \z`,
`[[:alpha:]]`, `\pL` (JavaScript needs the `u` flag). A literal text that starts and ends with `/`
must be written as a pattern.

### Roles

`Role` uses the role and accessible name that Chrome itself computes for its accessibility tree
(`Element.computedRole` and `computedName`, which san_e2e turns on with the Chrome flag
`--enable-blink-features=ComputedAccessibilityInfo`; keep it if you set that flag in `Flags`), so
implicit roles count and the name is the real accessible name (from content, `aria-label`,
`aria-labelledby`, `<label>`, `alt`, `title`). Every page enables Chrome's accessibility domain,
so the tree stays built (as with a screen reader on) and a lookup over a 700-element page takes
about 2 ms. The whole locator is resolved in one call to the page, so a re-render cannot fall
between two of its steps. The roles you will use most:

| Role | Elements |
|---|---|
| `button` | `<button>`, `<input type=button/submit/reset/image>`, `[role=button]` |
| `link` | `<a href>`, `[role=link]` |
| `textbox` | `<input>` (text, email, tel, url, password, no type), `<textarea>` |
| `searchbox` | `<input type=search>` |
| `spinbutton` | `<input type=number>` |
| `checkbox`, `radio` | `<input type=checkbox/radio>`, `[role=checkbox/radio]` |
| `switch` | `[role=switch]` |
| `combobox` | `<select>` (single), `<input list>`, `[role=combobox]` |
| `listbox`, `option` | `<select multiple>`, `<option>`, `[role=listbox/option]` |
| `heading` | `<h1>`..`<h6>` |
| `dialog` | `<dialog>`, `[role=dialog]` |
| `table`, `row`, `cell`, `columnheader` | `<table>`, `<tr>`, `<td>`, `<th>` |
| `list`, `listitem` | `<ul>`, `<ol>`, `<li>` |
| `navigation`, `main`, `form` | `<nav>`, `<main>`, `<form>` (a form needs a name) |
| `img` | `<img alt>` |
| `status`, `alert` | `[role=status]`, `[role=alert]` |
| `tab`, `tablist`, `tabpanel`, `menu`, `menuitem` | their ARIA roles |

An empty name matches any name: `p.Role("status", "")`. When a name does not match, open the
DevTools Accessibility pane: it shows the role and name that `Role` sees.

## Visible only, and strict

**Visible only.** By default a locator matches only visible elements: attached, rendered (no
`display:none` or `visibility:hidden` on it or an ancestor), with a non-zero width and height, and
for `Role`, not hidden from accessibility (`aria-hidden`, `inert`). An app that renders a desktop and a phone
copy of the same control matches the copy the viewport shows. `.IncludeHidden()` turns this off.

When nothing visible matches, the failure lists the hidden matches with their size and why they
are hidden, so a "component width is 0" bug is obvious:

```
san_e2e: Click Role("button", "WH1 · Gudang"): timeout 10s: no visible element matches Role("button", "WH1 · Gudang"); 1 hidden:
    1) <button class="topbar-select"> "WH1 · Gudang" 0x32 hidden (zero size)
```

Reasons: `zero size`, `display:none`, `display:none on <div class="phone">` (an ancestor),
`visibility:hidden`, `hidden from accessibility: ...`, `detached`.

**Strict.** An action, a read or a single-element assertion on a locator that matches more than one
element fails at once (no waiting) with the list of matches:

```
san_e2e: Click Role("button", "Save"): strict mode: Role("button", "Save") matched 2 elements:
    1) <button> "Save" 47x21
    2) <button> "Save" 47x21
  use .First(), .Nth(i) or a narrower locator
```

`Count`, `IsVisible`, `ToHaveCount` and `ToBeHidden` are not strict.

## Actions

| Action | |
|---|---|
| `Click()`, `DblClick()` | real mouse events at the center: moved, pressed, released |
| `Hover()` | mouse moved to the center |
| `Fill(text)` | focus, select all, insert text like typing (input events fire); `""` empties |
| `Clear()` | `Fill("")` |
| `Type(text)` | focus, then one key at a time (keydown, keypress, input, keyup) |
| `Press(keys...)` | focus, then keys: `"Enter"`, `"F8"`, `"Control+A"`, `"Shift+Tab"` |
| `Check()`, `Uncheck()` | click unless already in that state, then verify the state changed |
| `SelectOption(values...)` | a native `<select>` by option value or label; fires input and change |
| `Focus()`, `ScrollIntoView()` | |

### When an action acts

Every action resolves its locator again and checks the element until the checks pass or the timeout
ends (polling at 0, 20, 50, 100, 100, then every 200 ms; at once again when the element was
re-rendered). The timeout is checked between attempts, and an attempt always gets at least 2 s, so
on a slow machine a short `WithTimeout` still reports what it saw instead of a bare "deadline
exceeded". `Goto`, `Reload` and `Back` wait at least 30 s for the load event.

| Check | Click, DblClick, Check | Hover | Fill, Type | SelectOption | Press, Focus, ScrollIntoView |
|---|---|---|---|---|---|
| exactly one match (strict) | yes | yes | yes | yes | yes |
| attached and visible | yes | yes | yes | yes | yes |
| enabled (not `:disabled`, no disabled `<fieldset>`, no `aria-disabled=true`) | yes | | yes | yes | |
| editable (not readonly, a text field or contenteditable) | | | yes | | |
| stable: the same box over two animation frames | yes | yes | | | |
| receives the pointer: `elementFromPoint` at its center is it or inside it | yes | yes | | | |

Click scrolls the element into view first when it is outside the viewport. When the hit test
fails, the message names the element on top (`the element is covered by <div class="overlay">`),
so a spinner or a modal backdrop over the button shows up in the message.

The mouse events go to the center of the element only after the checks passed in the same attempt,
and an attempt that has sent its click is never repeated: a re-rendered button is clicked once.
`Check` never clicks twice either; it waits for the state to change after its one click.

Re-renders: when a framework replaced the element (a new DOM node) during the checks, the locator
is resolved again inside the page; when exactly one element matches and it has the same box, the
checks go on with it. React normally keeps the node and only changes its content, which needs
nothing special. A node that is replaced between the press and the release gets no `click` event
from the browser, as with a real mouse; san_e2e still sends exactly one press and one release.

`Fill` inserts the text the way the browser inserts typed text (`Input.insertText`), so React,
Vue and other frameworks see a normal `input` event. `date`, `time`, `datetime-local`, `month`,
`week`, `color` and `range` inputs get the value set directly, with `input` and `change` events. A
`<select>`, checkbox, radio or file input fails at once with a hint to the right action.

### Keys

Key names are DOM key names: `Enter`, `Tab`, `Escape` (`Esc`), `Backspace`, `Delete`, `Home`,
`End`, `PageUp`, `PageDown`, `ArrowUp/Down/Left/Right`, `F1`..`F12`, `Space`, or one character.
Modifiers: `Control` (`Ctrl`), `Shift`, `Alt`, `Meta` (`Command`). `p.Press("F8")` sends the key
to whatever has the focus (a global shortcut); `loc.Press("Enter")` focuses the element first.

## Reading values

These wait for exactly one visible element, like an action, then return:

| Read | Returns |
|---|---|
| `InnerText()` | the rendered text (`innerText`), whitespace normalized |
| `Value()` | the value of an input, textarea or select (or `aria-valuenow`) |
| `Attr(name)` | an attribute, `""` when missing |
| `BoundingBox()` | `Rect{X, Y, Width, Height}` in CSS pixels |

These do not wait (they retry only while the page is loading):

| Read | Returns |
|---|---|
| `Count()` | the number of matches now |
| `IsVisible()` | whether a visible element matches now |

Prefer assertions to reads: `Expect(loc).ToHaveText("3")` waits, `loc.InnerText() == "3"` does not.

## Assertions

```go
san_e2e.Expect(p.Role("status", "")).ToHaveText("Tersimpan")
```

| Assertion | Holds when |
|---|---|
| `ToBeVisible()` | exactly one visible element matches |
| `ToBeHidden()` | no visible element matches |
| `ToHaveCount(n)` | n elements match (visible ones, unless IncludeHidden) |
| `ToHaveText(s)` | the rendered text equals s (normalized) or matches `/re/` |
| `ToContainText(s)` | the rendered text contains s or matches `/re/` |
| `ToHaveValue(s)` | the value equals s (not normalized) or matches `/re/` |
| `ToBeEnabled()`, `ToBeDisabled()` | |
| `ToBeChecked()`, `ToBeUnchecked()` | checkbox, radio, `aria-checked` (or `aria-pressed`/`aria-selected`) |
| `ToHaveAttr(name, s)` | the attribute equals s or matches `/re/` |

They poll until the condition holds or the timeout ends; the failure says what was seen last:

```
san_e2e: Expect(TestID("total")).ToHaveText("Rp 13.000") failed after 10s: its text is "Rp 12.000"
```

An empty element has no height, so it is hidden: assert `ToBeHidden()` or use `IncludeHidden()`.

## Logging in

Logging in through the form in every test is slow and fills the login rate limiter. Log in once
over the API (or create the token with the backend's own code) and give the tokens to the page:

```go
p := san_e2e.NewPage(t, san_e2e.PageOptions{
	BaseURL: base,
	LocalStorage: map[string]string{
		"justmart_access_token":  tok.Access,
		"justmart_refresh_token": tok.Refresh,
	},
})
p.Goto("/purchasing/new") // the app boots logged in
```

The values are written into the BaseURL origin by a script that runs before the app's first script
(`Page.addScriptToEvaluateOnNewDocument`), once per tab: a reload after the app cleared them (a
logout) does not log the user in again. Keep one test that logs in through the form.

## Console errors

`p.Console()` returns every console message: `console.*` calls (`Type` "log", "error", ...),
uncaught exceptions and unhandled rejections (`Type` "exception"), and browser log entries such as
`Failed to load resource` (with `Source`, for example "network").

With `FailOnConsoleError: true` the test fails at its end when the page called `console.error` or
threw an uncaught exception, except for messages that contain one of `AllowConsole`. Browser log
entries (failed resources) do not count; failed requests are in `FailedRequests()` and in
`network.txt`.

## Artifacts

When a test fails, each of its pages writes, before it closes, into
`<ArtifactsDir>/<TestName>/` (a second page of the test: `<TestName>-page2/`):

| File | |
|---|---|
| `screenshot.png` | the viewport |
| `page.html` | the DOM as it was (`outerHTML`) |
| `console.txt` | every console message with its time |
| `network.txt` | failed requests and responses with status >= 400 |
| `steps.txt` | the last 50 steps with their time, duration and result |
| `url.txt` | the URL and the title |

The path is logged with the failure. The directory of a test is replaced on its next failure.

## Parallel tests

Pages are isolated, so tests can call `t.Parallel()`:

```go
func TestCheckout(t *testing.T) {
	t.Parallel()
	p := san_e2e.NewPage(t, san_e2e.PageOptions{BaseURL: base})
	...
}
```

`go test -parallel N` (default GOMAXPROCS) bounds the running tests and `MaxWorkers` the tests with
open pages. On a laptop 4 is a good start; each page of a real SPA takes 50 to 300 MB in the browser.
Give each test its own data (its own warehouse, product names with a unique marker), or its own
server and database, so parallel tests do not see each other's rows.

## Serving the app

`ServeHandler(t, h)` serves a handler on `127.0.0.1` at a free port for the test and returns the
base URL. `SPAHandler(distDir, api, prefixes...)` serves a built single page app like production:

- `/api/...` (or the given prefixes) goes to `api`;
- an existing file of `distDir` is served;
- any other page request (the browser asks for `text/html`, or the path has no extension) gets
  `index.html`, so client routes such as `/purchasing/new` work on a reload;
- a missing asset (`/assets/x.js`) is a 404, so a stale or broken build shows up as an error.

Build the SPA once before the tests (`vite build`) and fail early when the build is older than its
source. No dev server is needed. For an app in another process, `WaitHTTP(t, url, timeout)` waits
until it answers.

## CI

```yaml
- uses: actions/setup-go@v5
  with: { go-version: stable }
- run: go run github.com/wargasipil/san_e2e/cmd/san_e2e@latest install
- run: go test ./...
```

On Linux the shell needs a few system libraries (on Ubuntu runners they are there). Upload
`e2e-artifacts/` when the job fails:

```yaml
- if: failure()
  uses: actions/upload-artifact@v4
  with: { name: e2e-artifacts, path: "**/e2e-artifacts/" }
```

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `start ...: exec: ... not found` | no browser: run `san_e2e install` or set `SAN_E2E_CHROME` |
| `no element matches Role("button", "Simpan")` | wrong role or name: check the Accessibility pane in DevTools; the name may come from an `aria-label` |
| `no visible element matches ...; 1 hidden: ... 0x32 hidden (zero size)` | the element is there but has no size: a layout bug, or the wrong copy (desktop/phone) |
| `strict mode: ... matched 2 elements` | narrow the locator (search inside a row or dialog) or pick with `.First()` |
| `the element is covered by <div class="backdrop">` | something lies over it: a modal, a spinner, a toast; close it or wait for it to go |
| `the element is not stable` | it moves (an animation that never ends): wait for the animation, or turn animations off in test builds |
| `Role needs Chrome's computed accessibility info` | the browser does not expose `Element.computedRole` (a very old Chromium, or not Chromium): use `san_e2e install` |
| `timeout` while the page looks right in the screenshot | the locator is right but too strict about text: compare `steps.txt` and `page.html`, use `/re/` or `Filter` |
| a test hangs in `NewPage` | all `MaxWorkers` slots are held by tests that wait for something; raise `MaxWorkers` or close pages earlier |
| a headful run shows no window | `SAN_E2E_HEADFUL=1` needs an installed Chrome; chrome-headless-shell has no window |
| works alone, fails in parallel | shared data: give every test its own rows or server |
