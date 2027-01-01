package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/serviceworker"
	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// openBrowser starts the server with Houston and Austin, and a hidden Chrome
// that has the page open. It returns Chrome's context and the server's address.
func openBrowser(t *testing.T) (context.Context, string) {
	t.Helper()
	t.Setenv("WEB_DIR", "")       // use the built-in page, whatever .env says
	t.Setenv("LANGUAGE", "en_US") // Chrome's language decides the units to start with
	now := time.Now().Truncate(time.Hour)
	hot := fakeForecast{{Start: now, Conditions: pace.Conditions{TempF: 78, DewPointF: 67}}}

	// 1. Your real routes, with a temporary database and a fake forecast
	server := httptest.NewServer(Handler(testDB(t), hot, nil))
	t.Cleanup(server.Close)

	// 2. A hidden Chrome
	ctx, cancel := chromedp.NewContext(t.Context())
	t.Cleanup(cancel)

	// accessing the page
	_, err := chromedp.Run(ctx, chromedp.Navigate(server.URL))
	require.NoError(t, err)
	ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
	t.Cleanup(cancel)
	return ctx, server.URL
}

func TestBrowser(t *testing.T) {
	ctx, url := openBrowser(t)

	// 3. Do what a person would do
	var paces, afterReload string
	err := chromedp.Do(ctx,
		chromedp.SendKeys("#city", "aus"),
		chromedp.Click("#city-results button"),
		chromedp.SendKeys(`[aria-label="Minutes"]`, "8"),
		chromedp.Click(`[type="submit"]`),
		chromedp.WaitVisible("#pace-list .block"),
	)
	require.NoError(t, err)
	paces, err = chromedp.Run(ctx, chromedp.Text("#pace-list"))
	require.NoError(t, err)

	// An iPhone's Home Screen icon opens the address that the page was loaded
	// with, so changing the address afterwards isn't enough.
	loadedWith := func() string {
		address, err := chromedp.Run(ctx, chromedp.Evaluate[string](
			`new URL(performance.getEntriesByType("navigation")[0].name).search`))
		require.NoError(t, err)
		return address
	}
	loadedFromForm := loadedWith()

	err = chromedp.Do(ctx, chromedp.Reload(), chromedp.WaitVisible("#pace-list .block"))
	require.NoError(t, err)
	afterReload, err = chromedp.Run(ctx, chromedp.Text("#pace-list"))
	require.NoError(t, err)

	assert.Contains(t, paces, "8:14–8:22")
	assert.Contains(t, paces, "78° · dew 67°")
	assert.Equal(t, paces, afterReload)

	assert.Equal(t, "?city=Austin,TX&paces=8:00", loadedFromForm)

	// 4. The address has the settings. A friend's link shows the friend's, but
	// the page still remembers your own.
	open := func(path string) (city, search string) {
		require.NoError(t, chromedp.Do(ctx,
			chromedp.Navigate(url+path), chromedp.WaitVisible("#pace-list .block")))
		city, err := chromedp.Run(ctx, chromedp.Text("#city-name"))
		require.NoError(t, err)
		search, err = chromedp.Run(ctx, chromedp.Evaluate[string]("location.search"))
		require.NoError(t, err)
		return city, search
	}
	city, search := open("/")
	assert.Equal(t, "Austin, TX", city)
	assert.Equal(t, "?city=Austin,TX&paces=8:00", search)
	assert.Equal(t, search, loadedWith())

	city, search = open("/?city=houston,tx&paces=10:00")
	assert.Equal(t, "Houston, TX", city)
	assert.Equal(t, "?city=Houston,TX&paces=10:00", search)

	city, _ = open("/")
	assert.Equal(t, "Austin, TX", city)
}

// A Home Screen icon always opens the link it was made with, so there the
// paces that someone saved later must win. Phones say in different ways that
// the page was opened from an icon.
func TestBrowserIcon(t *testing.T) {
	tests := []struct {
		name    string
		pretend string // JavaScript that runs before the page's own code
	}{
		{"iPhone", `navigator.standalone = true`},
		{"Android", `window.matchMedia = (query) => ({ matches: query === "(display-mode: standalone)" })`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, url := openBrowser(t)
			_, err := chromedp.Call(ctx, page.AddScriptToEvaluateOnNewDocument,
				page.AddScriptToEvaluateOnNewDocumentParams{Source: tt.pretend})
			require.NoError(t, err)

			const iconLink = "/?city=Houston,TX&paces=8:00"
			require.NoError(t, chromedp.Do(ctx, chromedp.Navigate(url+iconLink), chromedp.WaitVisible("#paces-view")))
			target, err := chromedp.Run(ctx, chromedp.Text("#pace-list .target"))
			require.NoError(t, err)
			assert.Equal(t, "8:00", target) // nothing saved yet, so it's the link

			require.NoError(t, chromedp.Do(ctx,
				chromedp.Click("#edit"),
				chromedp.SetValue(`[aria-label="Minutes"]`, "9"),
				chromedp.Click(`[type="submit"]`),
				chromedp.WaitVisible("#paces-view"),
				chromedp.Navigate(url+iconLink), // open the icon again
				chromedp.WaitVisible("#paces-view"),
			))
			target, err = chromedp.Run(ctx, chromedp.Text("#pace-list .target"))
			require.NoError(t, err)
			assert.Equal(t, "9:00", target)
		})
	}
}

func TestBrowserBadLink(t *testing.T) {
	ctx, url := openBrowser(t)
	require.NoError(t, chromedp.Do(ctx,
		chromedp.Navigate(url+"/?city=Nowhere,TX&paces=8:00"), chromedp.WaitVisible("#message")))
	message, err := chromedp.Run(ctx, chromedp.Text("#message"))
	require.NoError(t, err)
	assert.Equal(t, "Can't show these paces: unknown city.", message)
	require.NoError(t, chromedp.Do(ctx, chromedp.WaitVisible("#paces-form"))) // to pick another one
}

// The API and the link stay per mile, so only the page converts.
func TestBrowserUnits(t *testing.T) {
	ctx, url := openBrowser(t)
	text := func(selector string) string {
		text, err := chromedp.Run(ctx, chromedp.Text(selector))
		require.NoError(t, err)
		return text
	}

	require.NoError(t, chromedp.Do(ctx,
		chromedp.SendKeys("#city", "aus"),
		chromedp.Click("#city-results button"),
		chromedp.SendKeys(`[aria-label="Minutes"]`, "5"),
		chromedp.Click(`#paces-form [data-unit="km"]`), // 5:00 stays 5:00
		chromedp.Click(`[type="submit"]`),
		chromedp.WaitVisible("#pace-list .block"),
	))
	link, err := chromedp.Run(ctx, chromedp.Evaluate[string]("location.search"))
	require.NoError(t, err)
	assert.Equal(t, "?city=Austin,TX&paces=8:03&units=km,F", link)
	assert.Equal(t, "5:00", text("#pace-list .target"))
	assert.Equal(t, "5:09–5:14", text("#pace-list .pace"))
	assert.Contains(t, text("#pace-list"), "78° · dew 67°") // the temperature has its own switch

	require.NoError(t, chromedp.Do(ctx, chromedp.Click(`[data-unit="C"]`)))
	assert.Equal(t, "5:00", text("#pace-list .target"))
	assert.Contains(t, text("#pace-list"), "26° · dew 19°")

	require.NoError(t, chromedp.Do(ctx, chromedp.Click(`#paces-view [data-unit="mi"]`)))
	assert.Equal(t, "8:03", text("#pace-list .target"))

	// The browser remembers both units.
	require.NoError(t, chromedp.Do(ctx, chromedp.Navigate(url), chromedp.WaitVisible("#pace-list .block")))
	assert.Equal(t, "8:03", text("#pace-list .target"))
	assert.Contains(t, text("#pace-list"), "26° · dew 19°")
}

// Outside the US, a new visitor starts with km and °C.
func TestBrowserUnitsAbroad(t *testing.T) {
	ctx, url := openBrowser(t)
	_, err := chromedp.Call(ctx, page.AddScriptToEvaluateOnNewDocument,
		page.AddScriptToEvaluateOnNewDocumentParams{
			Source: `Object.defineProperty(navigator, "language", { get: () => "en-SG" })`,
		})
	require.NoError(t, err)

	require.NoError(t, chromedp.Do(ctx,
		chromedp.Navigate(url+"/?city=Houston,TX&paces=8:03"), chromedp.WaitVisible("#pace-list .block")))
	paces, err := chromedp.Run(ctx, chromedp.Text("#pace-list"))
	require.NoError(t, err)
	assert.Contains(t, paces, "26° · dew 19°")
	assert.Contains(t, paces, "5:09–5:14")
}

// A new Home Screen icon on an iPhone has an empty localStorage, so it only
// knows the units from the address that the page was loaded with.
func TestBrowserUnitsIcon(t *testing.T) {
	ctx, url := openBrowser(t)
	_, err := chromedp.Call(ctx, page.AddScriptToEvaluateOnNewDocument,
		page.AddScriptToEvaluateOnNewDocumentParams{Source: `navigator.standalone = false`}) // Safari
	require.NoError(t, err)

	const loadedWith = `new URL(performance.getEntriesByType("navigation")[0].name).search`
	const want = "?city=Houston,TX&paces=8:03&units=km,F"
	require.NoError(t, chromedp.Do(ctx,
		chromedp.Navigate(url+"/?city=Houston,TX&paces=8:03"),
		chromedp.Click(`#paces-view [data-unit="km"]`),
	))
	require.Eventually(t, func() bool { // the page loads again
		address, err := chromedp.Run(ctx, chromedp.Evaluate[string](loadedWith))
		return err == nil && address == want
	}, 5*time.Second, 50*time.Millisecond)

	_, err = chromedp.Run(ctx, chromedp.Evaluate[any]("localStorage.clear()"))
	require.NoError(t, err)
	require.NoError(t, chromedp.Do(ctx, chromedp.Navigate(url+"/"+want), chromedp.WaitVisible("#pace-list .block")))
	target, err := chromedp.Run(ctx, chromedp.Text("#pace-list .target"))
	require.NoError(t, err)
	assert.Equal(t, "5:00", target)
}

// In India, the hours of the forecast start at half past.
func TestBrowserHalfHours(t *testing.T) {
	ctx, _ := openBrowser(t)
	hours, err := chromedp.Run(ctx, chromedp.Evaluate[string](`formatHours(
		{ start: "2026-07-01T05:30:00+05:30", end: "2026-07-01T07:30:00+05:30" },
		cityTime("2026-07-01T05:30:00+05:30"))`))
	require.NoError(t, err)
	assert.Equal(t, "5:30 AM – 8:30 AM", strings.ReplaceAll(hours, "\u202f", " ")) // Chrome's narrow space
}

// Chrome gives sw.js an alert, as it does when one arrives from the server, and
// the test looks at what sw.js shows.
func TestBrowserAlert(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "disabled:") // don't show it on your own desktop
	ctx, url := openBrowser(t)
	_, err := chromedp.CallBrowser(ctx, browser.SetPermission, browser.SetPermissionParams{
		Permission: &browser.PermissionDescriptor{Name: "notifications"},
		Setting:    "granted",
		Origin:     url,
	})
	require.NoError(t, err)

	// Chrome's own extensions have service workers too, so wait for ours.
	installed := make(chan serviceworker.RegistrationID, 10)
	require.NoError(t, chromedp.Listen(ctx, func(event any) {
		if e, ok := event.(*serviceworker.EventWorkerRegistrationUpdated); ok {
			for _, r := range e.Registrations {
				if r.ScopeURL == url+"/" {
					installed <- r.RegistrationID
				}
			}
		}
	}))
	_, err = chromedp.Call(ctx, serviceworker.Enable, cdp.Empty{})
	require.NoError(t, err)
	_, err = chromedp.Run(ctx, chromedp.Evaluate[bool](
		`navigator.serviceWorker.register("/sw.js").then(() => navigator.serviceWorker.ready).then(() => true)`,
		chromedp.EvalAwaitPromise))
	require.NoError(t, err)

	_, err = chromedp.Call(ctx, serviceworker.DeliverPushMessage, serviceworker.DeliverPushMessageParams{
		Origin:         url,
		RegistrationID: <-installed,
		Data:           `{"title": "Heat in Houston, TX", "body": "Tap to see them."}`,
	})
	require.NoError(t, err)

	var shown string
	require.Eventually(t, func() bool {
		shown, err = chromedp.Run(ctx, chromedp.Evaluate[string](`navigator.serviceWorker.ready
			.then((worker) => worker.getNotifications())
			.then((all) => all.map((n) => n.title + ": " + n.body).join())`, chromedp.EvalAwaitPromise))
		return err == nil && shown != ""
	}, 5*time.Second, 50*time.Millisecond)
	assert.Equal(t, "Heat in Houston, TX: Tap to see them.", shown)
}
