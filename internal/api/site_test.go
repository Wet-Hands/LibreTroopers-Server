package api

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wet-hands/libretroopers-server/internal/config"
	"github.com/wet-hands/libretroopers-server/internal/siteassets"
)

const testWOFF2 = "wOF2\x00\x01\x00\x00not really a font"

func (ts *testServer) get(t *testing.T, path string) (result, string) {
	t.Helper()
	resp, err := http.Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return result{StatusCode: resp.StatusCode, Header: resp.Header}, string(body)
}

func (ts *testServer) uploadFile(t *testing.T, token, key string, data []byte) int {
	t.Helper()
	req, _ := http.NewRequest("PUT", ts.URL+"/api/v1/admin/settings/"+key+"/file", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestSiteDefaults(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	var site Site
	if resp := ts.call(t, "GET", "/api/v1/site", "", nil, &site); resp.StatusCode != http.StatusOK {
		t.Fatalf("site: %d", resp.StatusCode)
	}
	if site.Title != "Test Galaxy" || site.Scheme != "dark" || site.Colors.Dark.Accent != "#4ea1ff" || site.Fonts.Body.Id != "system" || site.Fonts.Headings.Id != "system" {
		t.Errorf("site = %+v", site)
	}
	if site.Terms["planet"] != (SiteTerm{One: "planet", Other: "planets"}) || site.Words["fronts"] != "Fronts" || len(site.Home.Sections) != 5 || site.Nav.Map != "War map" {
		t.Errorf("site = %+v", site)
	}
	if site.LogoUrl != nil || site.CustomCssUrl != nil || len(site.FooterLinks) != 0 {
		t.Errorf("site = %+v", site)
	}
	resp, css := ts.get(t, site.ThemeCssUrl)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/css") ||
		!strings.Contains(css, "--accent: #4ea1ff;") || !strings.Contains(css, "--on-accent: #06111f;") || strings.Contains(css, "@media") {
		t.Errorf("theme.css: %d\n%s", resp.StatusCode, css)
	}
}

func TestSiteSettingsApply(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gm := ts.consoleToken(t)
	set := func(key string, value any) {
		t.Helper()
		if resp := ts.call(t, "PUT", "/api/v1/admin/settings/"+key, gm, map[string]any{"value": value}, nil); resp.StatusCode != http.StatusOK {
			t.Fatalf("set %s: %d", key, resp.StatusCode)
		}
	}
	set("site.title", "Orion <Front>")
	set("site.description", `A war for "the rim" & beyond`)
	set("theme.scheme", "auto")
	set("theme.light.accent", "#1d6fd6")
	set("font.body", "orbitron")
	set("terms.planet", map[string]string{"one": "world", "other": "worlds"})
	set("theme.custom_css", "nav { letter-spacing: 1px }")
	set("site.footer_links", []map[string]string{{"label": "Discord", "url": "https://discord.gg/x"}})

	var site Site
	ts.call(t, "GET", "/api/v1/site", "", nil, &site)
	if site.Title != "Orion <Front>" || site.Terms["planet"].Other != "worlds" || site.Fonts.Body.Id != "orbitron" || site.CustomCssUrl == nil || len(site.FooterLinks) != 1 {
		t.Fatalf("site = %+v", site)
	}
	_, css := ts.get(t, site.ThemeCssUrl)
	for _, want := range []string{"--font-body: 'Orbitron', sans-serif;", "@media (prefers-color-scheme: light)", "--accent: #1d6fd6;", "--on-accent: #ffffff;"} {
		if !strings.Contains(css, want) {
			t.Errorf("theme.css lacks %q:\n%s", want, css)
		}
	}
	if _, custom := ts.get(t, *site.CustomCssUrl); custom != "nav { letter-spacing: 1px }" {
		t.Errorf("custom.css = %q", custom)
	}

	// Pages get the galaxy's head, escaped.
	_, page := ts.get(t, "/planets")
	for _, want := range []string{
		"<title>Orion &lt;Front&gt;</title>",
		`<meta name="description" content="A war for &#34;the rim&#34; &amp; beyond">`,
		`<link rel="stylesheet" id="custom-css" href="/site/custom.css?v=`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}
}

func TestSiteUploads(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	gm := ts.consoleToken(t)

	if code := ts.uploadFile(t, gm, "site.logo", []byte(testWOFF2)); code != http.StatusBadRequest {
		t.Errorf("font as a logo: %d", code)
	}
	if code := ts.uploadFile(t, gm, "font.body", []byte(testPNG)); code != http.StatusBadRequest {
		t.Errorf("image as a font: %d", code)
	}
	if code := ts.uploadFile(t, gm, "site.title", []byte(testPNG)); code != http.StatusBadRequest {
		t.Errorf("file for a text setting: %d", code)
	}
	if code := ts.uploadFile(t, gm, "site.logo", append([]byte(testPNG), bytes.Repeat([]byte{0}, siteassets.MaxBytes)...)); code != http.StatusRequestEntityTooLarge {
		t.Errorf("huge logo: %d", code)
	}
	if code := ts.uploadFile(t, "", "site.logo", []byte(testPNG)); code != http.StatusUnauthorized {
		t.Errorf("upload without a session: %d", code)
	}

	if code := ts.uploadFile(t, gm, "site.logo", []byte(testPNG)); code != http.StatusOK {
		t.Fatalf("logo: %d", code)
	}
	if code := ts.uploadFile(t, gm, "site.preview_image", []byte(testPNG+"2")); code != http.StatusOK {
		t.Fatalf("preview image: %d", code)
	}
	if code := ts.uploadFile(t, gm, "font.headings", []byte(testWOFF2)); code != http.StatusOK {
		t.Fatalf("font: %d", code)
	}
	var site Site
	ts.call(t, "GET", "/api/v1/site", "", nil, &site)
	if site.LogoUrl == nil || site.Fonts.Headings.Id != "file" || site.Fonts.Headings.Url == nil || site.Fonts.Body.Id != "system" {
		t.Fatalf("site = %+v", site)
	}
	resp, body := ts.get(t, *site.LogoUrl)
	if resp.StatusCode != http.StatusOK || body != testPNG || resp.Header.Get("Content-Type") != "image/png" ||
		!strings.Contains(resp.Header.Get("Cache-Control"), "immutable") || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("logo: %d %v", resp.StatusCode, resp.Header)
	}
	_, css := ts.get(t, site.ThemeCssUrl)
	if !strings.Contains(css, `@font-face { font-family: "LT Headings"; src: url("`+*site.Fonts.Headings.Url+`")`) {
		t.Errorf("theme.css lacks the uploaded font:\n%s", css)
	}
	_, page := ts.get(t, "/")
	if !strings.Contains(page, `<meta property="og:image" content="http://localhost:8080`+*site.PreviewImageUrl+`">`) {
		t.Errorf("page lacks the preview image:\n%s", page)
	}

	// Replacing or resetting a file deletes the one nobody uses.
	old := filepath.Join(ts.dataDir, siteassets.DirName, strings.TrimPrefix(*site.LogoUrl, assetPath))
	if code := ts.uploadFile(t, gm, "site.logo", []byte(testPNG+"new")); code != http.StatusOK {
		t.Fatalf("new logo: %d", code)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the old logo is still there: %v", err)
	}
	if resp := ts.call(t, "DELETE", "/api/v1/admin/settings/font.headings", gm, nil, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("reset font: %d", resp.StatusCode)
	}
	if resp, _ := ts.get(t, *site.Fonts.Headings.Url); resp.StatusCode != http.StatusNotFound {
		t.Errorf("reset font still served: %d", resp.StatusCode)
	}
	if resp, _ := ts.get(t, "/site/assets/..%2Fgalaxy.db"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("path escape: %d", resp.StatusCode)
	}
}

func TestAdminSettingsListGroups(t *testing.T) {
	ts := newTestServer(t, config.RegistrationOpen)
	var out AdminSettings
	ts.call(t, "GET", "/api/v1/admin/settings", ts.consoleToken(t), nil, &out)
	groups := map[string]int{}
	for _, s := range out.Settings {
		groups[s.Group]++
		if s.Key == "terms.planet" && (!s.Site || s.Kind != "term") {
			t.Errorf("terms.planet = %+v", s)
		}
		if s.Key == "galaxy.name" && s.Site {
			t.Error("galaxy.name listed as a site setting")
		}
	}
	for _, g := range []string{"Galaxy", "Sign-in", "War", "Identity", "Colours", "Dark colours", "Light colours", "Fonts", "Names", "Home page", "Advanced"} {
		if groups[g] == 0 {
			t.Errorf("no settings in group %s", g)
		}
	}
}
