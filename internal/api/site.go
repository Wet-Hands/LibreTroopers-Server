package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/wet-hands/libretroopers-server/internal/roles"
	"github.com/wet-hands/libretroopers-server/internal/settings"
	"github.com/wet-hands/libretroopers-server/internal/siteassets"
	"github.com/wet-hands/libretroopers-server/web"
)

// assetPath is where uploaded files are served.
const assetPath = "/site/assets/"

// GetSite implements ServerInterface.
func (s *Server) GetSite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, http.StatusOK, s.site())
}

func (s *Server) site() Site {
	v := s.deps.Settings.Site()
	str := func(key string) string { x, _ := v[key].(string); return x }
	asset := func(key string) *string {
		if name := str(key); name != "" {
			u := assetPath + name
			return &u
		}
		return nil
	}
	out := Site{
		Title:                 s.siteTitle(),
		LogoUrl:               asset("site.logo"),
		FaviconUrl:            asset("site.favicon"),
		PreviewImageUrl:       asset("site.preview_image"),
		Description:           str("site.description"),
		FooterLinks:           []SiteLink{},
		Scheme:                SiteScheme(str("theme.scheme")),
		FontSize:              v["font.size"].(int),
		SectorLabelsUppercase: v["font.sector_labels_uppercase"].(bool),
		Terms:                 map[string]SiteTerm{},
		Words:                 map[string]string{},
		CustomCssAdmin:        v["theme.custom_css_admin"].(bool),
		ThemeCssUrl:           "/site/theme.css?v=" + shortHash(s.themeCSS()),
	}
	for _, l := range v["site.footer_links"].([]settings.Link) {
		out.FooterLinks = append(out.FooterLinks, SiteLink{Label: l.Label, Url: l.URL})
	}
	out.Colors.Dark = palette(v, "dark")
	out.Colors.Light = palette(v, "light")
	out.Fonts.Body = siteFont(str("font.body"))
	out.Fonts.Headings = out.Fonts.Body
	if h := str("font.headings"); h != "" {
		out.Fonts.Headings = siteFont(h)
	}
	out.Fonts.Mono = siteFont(str("font.mono"))
	for _, t := range settings.NounTerms {
		term := v["terms."+t.Key].(settings.Term)
		out.Terms[t.Key] = SiteTerm{One: term.One, Other: term.Other}
	}
	for _, t := range settings.WordTerms {
		out.Words[t.Key] = str("terms." + t.Key)
	}
	out.Home.Sections = append([]string{}, v["home.sections"].([]string)...)
	out.Home.ShowPlayerCount = v["home.show_player_count"].(bool)
	out.Home.JoinText = str("home.join_text")
	out.Nav.Map, out.Nav.News, out.Nav.Clans, out.Nav.Account, out.Nav.Admin = str("nav.map"), str("nav.news"), str("nav.clans"), str("nav.account"), str("nav.admin")
	out.Format.Locale = str("format.locale")
	out.Format.Clock = SiteFormatClock(str("format.clock"))
	if css := str("theme.custom_css"); strings.TrimSpace(css) != "" {
		u := "/site/custom.css?v=" + shortHash(css)
		out.CustomCssUrl = &u
	}
	return out
}

// siteTitle is the website's title: the GMs' choice, or the galaxy name.
func (s *Server) siteTitle() string {
	if t := s.deps.Settings.String("site.title"); t != "" {
		return t
	}
	return s.cfg().Galaxy.Name
}

func palette(v map[string]any, scheme string) SitePalette {
	c := func(name string) string { x, _ := v["theme."+scheme+"."+name].(string); return x }
	return SitePalette{
		Background: c("background"), Panel: c("panel"), PanelRaised: c("panel_raised"), Line: c("line"), Text: c("text"),
		Muted: c("muted"), Accent: c("accent"), Good: c("good"), Warn: c("warn"), Bad: c("bad"),
	}
}

func siteFont(value string) SiteFont {
	if name, ok := strings.CutPrefix(value, settings.FilePrefix); ok {
		u := assetPath + name
		return SiteFont{Id: "file", Url: &u}
	}
	return SiteFont{Id: value}
}

// GetThemeCSS implements ServerInterface.
func (s *Server) GetThemeCSS(w http.ResponseWriter, r *http.Request) {
	serveCSS(w, r, s.themeCSS())
}

// GetCustomCSS implements ServerInterface.
func (s *Server) GetCustomCSS(w http.ResponseWriter, r *http.Request) {
	serveCSS(w, r, s.deps.Settings.String("theme.custom_css"))
}

func serveCSS(w http.ResponseWriter, r *http.Request, css string) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", `"`+shortHash(css)+`"`)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "theme.css", time.Time{}, strings.NewReader(css))
}

// themeCSS turns the site settings into CSS variables. :root:root wins
// over the app's own :root defaults whatever order they load in.
func (s *Server) themeCSS() string {
	v := s.deps.Settings.Site()
	str := func(key string) string { x, _ := v[key].(string); return x }
	var b strings.Builder
	b.WriteString("/* The galaxy's theme, from the admin panel's Settings. */\n")

	var faces strings.Builder
	font := func(role, value string) string {
		if name, ok := strings.CutPrefix(value, settings.FilePrefix); ok {
			family := "LT " + role
			fmt.Fprintf(&faces, "@font-face { font-family: %q; src: url(%q) format(\"woff2\"); font-display: swap; }\n", family, assetPath+name)
			return strconv.Quote(family) + ", " + settings.FontStacks["system"]
		}
		if stack, ok := settings.FontStacks[value]; ok {
			return stack
		}
		return settings.FontStacks["system"]
	}
	body := font("Body", str("font.body"))
	headings := body
	if h := str("font.headings"); h != "" {
		headings = font("Headings", h)
	}
	mono := font("Mono", str("font.mono"))
	transform, spacing := "none", "0.04em"
	if v["font.sector_labels_uppercase"].(bool) {
		transform, spacing = "uppercase", "0.14em"
	}

	vars := func(scheme string) {
		p := palette(v, scheme)
		fmt.Fprintf(&b, "  color-scheme: %s;\n", scheme)
		for _, kv := range [][2]string{
			{"bg", p.Background}, {"panel", p.Panel}, {"panel-raised", p.PanelRaised}, {"line", p.Line}, {"text", p.Text},
			{"muted", p.Muted}, {"accent", p.Accent}, {"good", p.Good}, {"warn", p.Warn}, {"bad", p.Bad},
			{"on-accent", onColor(p.Accent)}, {"on-bad", onColor(p.Bad)},
		} {
			fmt.Fprintf(&b, "  --%s: %s;\n", kv[0], kv[1])
		}
	}
	scheme := str("theme.scheme")
	first := scheme
	if scheme == "auto" {
		first = "dark"
	}
	b.WriteString(":root:root {\n")
	vars(first)
	fmt.Fprintf(&b, "  --font-body: %s;\n  --font-headings: %s;\n  --font-mono: %s;\n  --font-size: %dpx;\n", body, headings, mono, v["font.size"].(int))
	fmt.Fprintf(&b, "  --sector-label-transform: %s;\n  --sector-label-spacing: %s;\n}\n", transform, spacing)
	if scheme == "auto" {
		b.WriteString("@media (prefers-color-scheme: light) {\n:root:root {\n")
		vars("light")
		b.WriteString("}\n}\n")
	}
	b.WriteString(faces.String())
	return b.String()
}

// onColor is the text color that reads best on a background color:
// near-black or white, whichever has more contrast.
func onColor(hex string) string {
	l := luminance(hex)
	dark, light := (l+0.05)/(luminance("#06111f")+0.05), 1.05/(l+0.05)
	if dark >= light {
		return "#06111f"
	}
	return "#ffffff"
}

// luminance is a #rrggbb color's relative luminance (WCAG 2).
func luminance(hex string) float64 {
	if len(hex) != 7 {
		return 0
	}
	ch := func(i int) float64 {
		n, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
		c := float64(n) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(1) + 0.7152*ch(3) + 0.0722*ch(5)
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:6])
}

// GetSiteAsset implements ServerInterface.
func (s *Server) GetSiteAsset(w http.ResponseWriter, r *http.Request, name string) {
	if s.deps.Assets == nil {
		writeError(w, http.StatusNotFound, "not_found", "no such file")
		return
	}
	p, ok := s.deps.Assets.Path(name)
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "no such file")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer func() { _ = f.Close() }()
	w.Header().Set("Content-Type", siteassets.Types[strings.TrimPrefix(path.Ext(name), ".")])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	// The name is the contents' hash, so the file never changes.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, name, time.Time{}, f)
}

// AdminUploadSettingFile implements ServerInterface.
func (s *Server) AdminUploadSettingFile(w http.ResponseWriter, r *http.Request, key SettingKey) {
	p, _, ok := s.require(w, r, roles.ManageSettings)
	if !ok {
		return
	}
	d, ok := settings.DefFor(key)
	if !ok {
		s.fail(w, r, settings.ErrUnknownKey)
		return
	}
	if !d.TakesFile() {
		writeError(w, http.StatusBadRequest, "invalid_request", key+" doesn't take a file")
		return
	}
	if s.deps.Assets == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "this server has nowhere to keep uploaded files")
		return
	}
	data, err := io.ReadAll(r.Body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the file is larger than 4 MiB")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "can't read the file: "+err.Error())
		return
	}
	kind, want := siteassets.Image, "a PNG, JPEG or WebP image"
	if d.Kind == settings.KindFont {
		kind, want = siteassets.Font, "a WOFF2 font"
	}
	ext, err := siteassets.Detect(kind, data)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_file", "the file must be "+want)
		return
	}
	name, err := s.deps.Assets.Put(data, ext)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	raw, _ := json.Marshal(d.FileValue(name))
	if err := s.deps.Settings.Set(r.Context(), p.PlayerID, key, raw); err != nil {
		s.fail(w, r, err)
		return
	}
	s.pruneAssets()
	s.writeSetting(w, r, key)
}

// pruneAssets deletes uploaded files no setting uses any more.
func (s *Server) pruneAssets() {
	if s.deps.Assets == nil {
		return
	}
	if err := s.deps.Assets.Prune(s.deps.Settings.FilesInUse()); err != nil {
		s.log.Warn("can't delete unused uploaded files", "err", err)
	}
}

// siteHead is what index.html's <head> gets for this galaxy: its title,
// link previews, tab icon and theme.
func (s *Server) siteHead() string {
	site := s.site()
	esc := html.EscapeString
	base := strings.TrimRight(s.cfg().Galaxy.PublicURL, "/")
	var b strings.Builder
	fmt.Fprintf(&b, "<title>%s</title>\n", esc(site.Title))
	fmt.Fprintf(&b, "<meta property=\"og:site_name\" content=\"%s\">\n<meta property=\"og:title\" content=\"%s\">\n<meta property=\"og:type\" content=\"website\">\n", esc(site.Title), esc(site.Title))
	if base != "" {
		fmt.Fprintf(&b, "<meta property=\"og:url\" content=\"%s/\">\n", esc(base))
	}
	if site.Description != "" {
		fmt.Fprintf(&b, "<meta name=\"description\" content=\"%s\">\n<meta property=\"og:description\" content=\"%s\">\n", esc(site.Description), esc(site.Description))
	}
	if site.PreviewImageUrl != nil {
		fmt.Fprintf(&b, "<meta property=\"og:image\" content=\"%s\">\n<meta name=\"twitter:card\" content=\"summary_large_image\">\n", esc(base+*site.PreviewImageUrl))
	}
	if site.FaviconUrl != nil {
		fmt.Fprintf(&b, "<link rel=\"icon\" href=\"%s\">\n", esc(*site.FaviconUrl))
	}
	bg := site.Colors.Dark.Background
	if site.Scheme == "light" {
		bg = site.Colors.Light.Background
	}
	fmt.Fprintf(&b, "<meta name=\"theme-color\" content=\"%s\">\n", esc(bg))
	fmt.Fprintf(&b, "<link rel=\"stylesheet\" id=\"theme-css\" href=\"%s\">\n", esc(site.ThemeCssUrl))
	if site.CustomCssUrl != nil {
		fmt.Fprintf(&b, "<link rel=\"stylesheet\" id=\"custom-css\" href=\"%s\">\n", esc(*site.CustomCssUrl))
	}
	return b.String()
}

// withSiteHead gives web pages the galaxy's <head>.
func (s *Server) withSiteHead(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			r = r.WithContext(web.WithHead(r.Context(), s.siteHead()))
		}
		next.ServeHTTP(w, r)
	})
}
