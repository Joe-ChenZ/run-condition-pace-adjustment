package api

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Joe-ChenZ/run-condition-pace-adjustment/internal/pace"
)

// openBrowser starts the server with Houston and Austin, and a hidden Chrome
// that has the page open. It returns Chrome's context and the server's address.
func openBrowser(t *testing.T) (context.Context, string) {
	t.Helper()
	t.Setenv("WEB_DIR", "") // use the built-in page, whatever .env says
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
		chromedp.WaitVisible("#pace-list table"),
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

	err = chromedp.Do(ctx, chromedp.Reload(), chromedp.WaitVisible("#pace-list table"))
	require.NoError(t, err)
	afterReload, err = chromedp.Run(ctx, chromedp.Text("#pace-list"))
	require.NoError(t, err)

	assert.Contains(t, paces, "8:14–8:22")
	assert.Contains(t, paces, "78° · dew point 67°")
	assert.Equal(t, paces, afterReload)

	assert.Equal(t, "?city=Austin,TX&paces=8:00", loadedFromForm)

	// 4. The address has the settings. A friend's link shows the friend's, but
	// the page still remembers your own.
	open := func(path string) (city, search string) {
		require.NoError(t, chromedp.Do(ctx,
			chromedp.Navigate(url+path), chromedp.WaitVisible("#pace-list table")))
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
			title, err := chromedp.Run(ctx, chromedp.Text("#pace-list h3"))
			require.NoError(t, err)
			assert.Equal(t, "8:00 target", title) // nothing saved yet, so it's the link

			require.NoError(t, chromedp.Do(ctx,
				chromedp.Click("#edit"),
				chromedp.SetValue(`[aria-label="Minutes"]`, "9"),
				chromedp.Click(`[type="submit"]`),
				chromedp.WaitVisible("#paces-view"),
				chromedp.Navigate(url+iconLink), // open the icon again
				chromedp.WaitVisible("#paces-view"),
			))
			title, err = chromedp.Run(ctx, chromedp.Text("#pace-list h3"))
			require.NoError(t, err)
			assert.Equal(t, "9:00 target", title)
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
