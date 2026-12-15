# Changelog

## v0.1.0 (unreleased)

First release.

- `Main`, `NewBrowser`, `NewPage`: one browser per test binary, one browser context per page,
  `Options.MaxWorkers` (default 4, `SAN_E2E_MAX_WORKERS`) to bound the tests that hold pages.
- Browser lookup: `SAN_E2E_CHROME`, `san_e2e install` (Chrome for Testing chrome-headless-shell),
  Playwright's cache, an installed Chrome. `cmd/san_e2e`: `install`, `which`.
- Options from the environment: `SAN_E2E_HEADFUL`, `SAN_E2E_SLOWMO`, `SAN_E2E_TIMEOUT`,
  `SAN_E2E_ARTIFACTS`, `SAN_E2E_VERBOSE`.
- Page options: `BaseURL`, `Viewport` (`Desktop`, `Phone`), `Locale`, `Timezone`, `LocalStorage`
  (seeded before the first script, once per tab), `FailOnConsoleError` + `AllowConsole`, `Timeout`.
- Page: `Goto`, `Reload`, `Back`, `URL`, `Title`, `ExpectURL`, `Evaluate`, `Press`, `Screenshot`,
  `Console`, `FailedRequests`, `Close`, `Context`.
- Locators: `Role` (Chrome's computed role and name), `Label`, `Text`, `Placeholder`, `TestID`,
  `CSS`, chained; `Filter`, `Nth`, `First`, `Last`, `IncludeHidden`, `WithTimeout`. Exact matching
  after whitespace normalization, `/regex/flags` patterns. Visible elements only by default; strict.
- Actions with auto-wait: `Click`, `DblClick`, `Hover` (attached, visible, stable, enabled, hit
  test; real mouse events), `Fill`, `Clear`, `Type`, `Press`, `Check`, `Uncheck`, `SelectOption`,
  `Focus`, `ScrollIntoView`. Reads: `InnerText`, `Value`, `Attr`, `BoundingBox`, `Count`,
  `IsVisible`.
- Assertions: `Expect(loc).ToBeVisible`, `ToBeHidden`, `ToHaveCount`, `ToHaveText`,
  `ToContainText`, `ToHaveValue`, `ToBeEnabled`, `ToBeDisabled`, `ToBeChecked`, `ToBeUnchecked`,
  `ToHaveAttr`.
- Failure messages list the matches (strict mode) or the hidden matches with size and reason.
- Stability: a locator is resolved in one call to the page (`Role` reads Chrome's
  `computedRole`/`computedName`, with the accessibility domain enabled per page so this is fast);
  an element replaced by a re-render is
  resolved again in the page; every attempt gets at least 2 s even with a shorter timeout;
  navigations wait at least 30 s. Tested with `-count=20`, `-race` and under CPU load.
- Artifacts of failed tests: `screenshot.png`, `page.html`, `console.txt`, `network.txt`,
  `steps.txt`, `url.txt`.
- Helpers: `ServeHandler`, `WaitHTTP`, `SPAHandler`.
