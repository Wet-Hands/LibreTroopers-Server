package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Term is a name the website uses for something, singular and plural.
type Term struct {
	One   string `json:"one"`
	Other string `json:"other"`
}

// Link is a footer link.
type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// FilePrefix marks a font setting whose font is an uploaded file:
// "file:<asset name>".
const FilePrefix = "file:"

// Uploaded files are named after their contents' SHA-256.
var (
	imageAsset = regexp.MustCompile(`^[0-9a-f]{16}\.(png|jpg|webp)$`)
	fontAsset  = regexp.MustCompile(`^[0-9a-f]{16}\.woff2$`)
	colorRE    = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	localeRE   = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)
)

// FontIDs are the fonts bundled with the website, by ID. Keep them in
// step with web/src/lib/fonts.ts.
var FontIDs = []string{
	"system", "system-serif", "system-mono",
	"inter", "ibm-plex-sans", "space-grotesk", "titillium-web", "exo-2", "rajdhani",
	"orbitron", "oxanium", "chakra-petch",
	"source-serif-4",
	"jetbrains-mono", "ibm-plex-mono", "share-tech-mono",
}

// FontStacks are the CSS font-family values of the bundled fonts. The
// website registers the font files under these family names.
var FontStacks = map[string]string{
	"system":          "system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif",
	"system-serif":    "ui-serif, Georgia, 'Times New Roman', serif",
	"system-mono":     "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
	"inter":           "'Inter', sans-serif",
	"ibm-plex-sans":   "'IBM Plex Sans', sans-serif",
	"space-grotesk":   "'Space Grotesk', sans-serif",
	"titillium-web":   "'Titillium Web', sans-serif",
	"exo-2":           "'Exo 2', sans-serif",
	"rajdhani":        "'Rajdhani', sans-serif",
	"orbitron":        "'Orbitron', sans-serif",
	"oxanium":         "'Oxanium', sans-serif",
	"chakra-petch":    "'Chakra Petch', sans-serif",
	"source-serif-4":  "'Source Serif 4', serif",
	"jetbrains-mono":  "'JetBrains Mono', monospace",
	"ibm-plex-mono":   "'IBM Plex Mono', monospace",
	"share-tech-mono": "'Share Tech Mono', monospace",
}

// HomeSections are the parts of the home page a GM can show, hide and
// order.
var HomeSections = []string{"control", "fronts", "news", "join", "sectors", "factions"}

// Palette names the colors of one color scheme, in the order the
// settings page shows them, with their labels.
var Palette = []struct{ Name, Label, Help string }{
	{"background", "Page background", ""},
	{"panel", "Cards", "The background of cards and the sidebar."},
	{"panel_raised", "Buttons and headers", "Buttons, table headers, and what the pointer is over."},
	{"line", "Lines", "Borders and dividers."},
	{"text", "Text", ""},
	{"muted", "Secondary text", "Hints, dates and labels."},
	{"accent", "Accent", "Links, main buttons and the selected planet."},
	{"good", "Good", "Saved, active, and other good news."},
	{"warn", "Warning", "Waiting, paused."},
	{"bad", "Bad", "Errors, bans and planets under attack."},
}

// Default colors of each scheme.
var (
	DarkColors = map[string]string{
		"background": "#0b0e14", "panel": "#121821", "panel_raised": "#1a2230", "line": "#222a36", "text": "#e6e6e6",
		"muted": "#8b96a8", "accent": "#4ea1ff", "good": "#3ecf8e", "warn": "#f5b942", "bad": "#ff6b6b",
	}
	LightColors = map[string]string{
		"background": "#f5f7fa", "panel": "#ffffff", "panel_raised": "#eef1f5", "line": "#d8dee7", "text": "#18202b",
		"muted": "#566275", "accent": "#1d6fd6", "good": "#177e52", "warn": "#9a6200", "bad": "#c62f2f",
	}
)

// Terms are the names the website uses, with their defaults. Nouns have a
// singular and plural; the rest are single words or phrases.
var (
	NounTerms = []struct {
		Key, Label string
		Default    Term
		Help       string
	}{
		{"galaxy", "Galaxy", Term{"galaxy", "galaxies"}, "The join box and the launcher."},
		{"planet", "Planet", Term{"planet", "planets"}, ""},
		{"sector", "Sector", Term{"sector", "sectors"}, ""},
		{"faction", "Faction", Term{"faction", "factions"}, ""},
		{"player", "Player", Term{"player", "players"}, ""},
		{"enlisted", "Player count", Term{"player", "players"}, `The word after the number of players, as in "37 players".`},
		{"turn", "Turn", Term{"turn", "turns"}, `"Turn 2,016", "last turn".`},
		{"supply_line", "Supply line", Term{"supply line", "supply lines"}, ""},
		{"objective", "Objective", Term{"objective", "objectives"}, "A galaxy-wide goal GMs set for the players."},
		{"mission", "Mission", Term{"mission", "missions"}, ""},
	}
	WordTerms = []struct{ Key, Label, Default, Help string }{
		{"war", "War", "war", `"War map", "War paused".`},
		{"liberation", "Control", "control", `How much of a planet the players hold, as in "Control 63%".`},
		{"liberated", "Controlled", "controlled", `As in "63% controlled".`},
		{"under_attack", "Under attack", "under attack", ""},
		{"defended", "Defended", "defended", `As in "41% defended".`},
		{"fronts", "Fronts", "Fronts", "The heading of the list of planets being fought over."},
	}
)

var siteDefs = buildSiteDefs()

func buildSiteDefs() []Def {
	defs := []Def{
		// Identity.
		{Key: "site.title", Group: "Identity", Label: "Website title", Kind: KindString, Min: 0, Max: 64, Default: "",
			Help: "The name in the browser tab and the page header. Leave empty to use the galaxy name."},
		{Key: "site.logo", Group: "Identity", Label: "Logo", Kind: KindImage, Default: "",
			Help: "Shown next to the title. PNG, JPEG or WebP, up to 4 MiB."},
		{Key: "site.favicon", Group: "Identity", Label: "Browser tab icon", Kind: KindImage, Default: "",
			Help: "A square PNG of at least 64 × 64 pixels works best."},
		{Key: "site.description", Group: "Identity", Label: "Link preview text", Kind: KindText, Max: 300, Default: "",
			Help: "Shown when the website's address is shared in Discord or on social media. Not shown on the page."},
		{Key: "site.preview_image", Group: "Identity", Label: "Link preview image", Kind: KindImage, Default: "",
			Help: "Shown with the link preview text. 1200 × 630 pixels works best."},
		{Key: "site.footer_links", Group: "Identity", Label: "Footer links", Kind: KindLinks, Max: 8, Default: []Link{},
			Help: "Links at the bottom of every page, such as a Discord server or the rules."},

		// Colors.
		{Key: "theme.scheme", Group: "Colors", Label: "Color scheme", Kind: KindEnum, Options: []string{"dark", "light", "auto"}, Default: "dark",
			Help: "auto follows each visitor's device setting."},
	}
	for _, scheme := range []struct {
		name, group string
		colors      map[string]string
	}{{"dark", "Dark colors", DarkColors}, {"light", "Light colors", LightColors}} {
		for _, c := range Palette {
			defs = append(defs, Def{Key: "theme." + scheme.name + "." + c.Name, Group: scheme.group, Label: c.Label, Help: c.Help, Kind: KindColor, Default: scheme.colors[c.Name]})
		}
	}
	defs = append(defs,
		// Fonts.
		Def{Key: "font.body", Group: "Fonts", Label: "Text", Kind: KindFont, Options: FontIDs, Default: "system",
			Help: "Bundled fonts are served by this server; nothing is loaded from elsewhere. You can also upload a WOFF2 file."},
		Def{Key: "font.headings", Group: "Fonts", Label: "Headings and sector names", Kind: KindFont, Options: FontIDs, Optional: true, Default: "",
			Help: "Leave on automatic to use the text font."},
		Def{Key: "font.mono", Group: "Fonts", Label: "IDs and codes", Kind: KindFont, Options: FontIDs, Default: "system-mono",
			Help: "Fingerprints, invite codes and other fixed-width text."},
		Def{Key: "font.size", Group: "Fonts", Label: "Text size (pixels)", Kind: KindInt, Min: 12, Max: 22, Default: 15},
		Def{Key: "font.sector_labels_uppercase", Group: "Fonts", Label: "Sector names in capitals", Kind: KindBool, Default: true,
			Help: "Writes sector names on the map in spaced-out capital letters."},
	)
	// Names.
	for _, t := range NounTerms {
		defs = append(defs, Def{Key: "terms." + t.Key, Group: "Names", Label: t.Label, Help: t.Help, Kind: KindTerm, Max: 40, Default: t.Default})
	}
	for _, t := range WordTerms {
		defs = append(defs, Def{Key: "terms." + t.Key, Group: "Names", Label: t.Label, Help: t.Help, Kind: KindString, Min: 1, Max: 40, Default: t.Default})
	}
	defs = append(defs,
		// Home page and formats.
		Def{Key: "home.sections", Group: "Home page", Label: "Sections", Kind: KindList, Options: HomeSections, Default: slices.Clone(HomeSections),
			Help: "Which parts of the home page show, and in what order. The map and planet details always show. Fronts, News and Join share the sidebar; Sectors and Factions go under the map. News shows the latest posts once there are any."},
		Def{Key: "home.show_player_count", Group: "Home page", Label: "Show the number of players", Kind: KindBool, Default: true},
		Def{Key: "home.join_text", Group: "Home page", Label: "Join box text", Kind: KindText, Min: 1, Max: 300, Default: "Add this galaxy in the LibreTroopers launcher:",
			Help: "Shown above the galaxy's address."},
		Def{Key: "nav.map", Group: "Home page", Label: "Map link", Kind: KindString, Min: 1, Max: 40, Default: "War map"},
		Def{Key: "nav.news", Group: "Home page", Label: "News link", Kind: KindString, Min: 1, Max: 40, Default: "News"},
		Def{Key: "nav.clans", Group: "Home page", Label: "Clans link", Kind: KindString, Min: 1, Max: 40, Default: "Clans"},
		Def{Key: "nav.account", Group: "Home page", Label: "Account link", Kind: KindString, Min: 1, Max: 40, Default: "Account"},
		Def{Key: "nav.admin", Group: "Home page", Label: "Admin link", Kind: KindString, Min: 1, Max: 40, Default: "Admin"},
		Def{Key: "format.locale", Group: "Home page", Label: "Date and number format", Kind: KindString, Min: 0, Max: 35, Pattern: localeRE, Default: "",
			Help: "A language and region such as en-GB or de-DE. Leave empty to use each visitor's browser setting."},
		Def{Key: "format.clock", Group: "Home page", Label: "Clock", Kind: KindEnum, Options: []string{"browser", "24h", "12h"}, Default: "browser"},

		// Clans.
		Def{Key: "clans.max_members", Group: "Clans", Label: "Most members in a clan", Kind: KindInt, Min: 2, Max: 1000, Default: 50,
			Help: "Clans already bigger keep their members, but take no new ones. Who may found a clan is a permission: see Roles."},

		// Advanced.
		Def{Key: "theme.custom_css", Group: "Advanced", Label: "Custom CSS", Kind: KindText, Max: 50000, Default: "",
			Help: "Added after the theme, for anything the settings don't cover. It can change or hide anything, and a url() in it makes visitors' browsers contact that address."},
		Def{Key: "theme.custom_css_admin", Group: "Advanced", Label: "Use custom CSS in the admin panel", Kind: KindBool, Default: false,
			Help: "Off keeps the admin panel in the standard look, so a mistake in the CSS can't lock GMs out."},
	)
	return defs
}

// parseSite checks a JSON value against a site setting's kind.
func (d Def) parseSite(raw json.RawMessage) (any, error) {
	switch d.Kind {
	case KindColor:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errors.New("want a color as #rrggbb")
		}
		if v == "" && d.Optional {
			return v, nil
		}
		if !colorRE.MatchString(v) {
			return nil, errors.New("want a color as #rrggbb")
		}
		return strings.ToLower(v), nil
	case KindFont:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errors.New("want a font")
		}
		switch {
		case v == "" && d.Optional, slices.Contains(d.Options, v):
			return v, nil
		case strings.HasPrefix(v, FilePrefix) && fontAsset.MatchString(strings.TrimPrefix(v, FilePrefix)):
			return v, nil
		}
		return nil, fmt.Errorf("want one of %v, or an uploaded font", d.Options)
	case KindImage:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil || (v != "" && !imageAsset.MatchString(v)) {
			return nil, errors.New("want an uploaded image, or none")
		}
		return v, nil
	case KindTerm:
		var t Term
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, errors.New(`want {"one": ..., "other": ...}`)
		}
		t.One, t.Other = strings.TrimSpace(t.One), strings.TrimSpace(t.Other)
		for _, s := range []string{t.One, t.Other} {
			if n := len([]rune(s)); n < 1 || float64(n) > d.Max || strings.ContainsAny(s, "\r\n") {
				return nil, fmt.Errorf("want a singular and a plural of 1 to %g characters", d.Max)
			}
		}
		return t, nil
	case KindList:
		var v []string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errors.New("want a list")
		}
		seen := map[string]bool{}
		for _, s := range v {
			if !slices.Contains(d.Options, s) || seen[s] {
				return nil, fmt.Errorf("want some of %v, each once", d.Options)
			}
			seen[s] = true
		}
		if v == nil {
			v = []string{}
		}
		return v, nil
	case KindLinks:
		var v []Link
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errors.New(`want a list of {"label": ..., "url": ...}`)
		}
		if float64(len(v)) > d.Max {
			return nil, fmt.Errorf("want at most %g links", d.Max)
		}
		for i, l := range v {
			l.Label, l.URL = strings.TrimSpace(l.Label), strings.TrimSpace(l.URL)
			if n := len([]rune(l.Label)); n < 1 || n > 40 {
				return nil, errors.New("each link needs a label of 1 to 40 characters")
			}
			if !linkURL(l.URL) {
				return nil, fmt.Errorf("%s: want an http or https address, or a path on this site", l.Label)
			}
			v[i] = l
		}
		if v == nil {
			v = []Link{}
		}
		return v, nil
	case KindText:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errors.New("want text")
		}
		if n := len([]rune(v)); float64(n) < d.Min || float64(n) > d.Max {
			return nil, fmt.Errorf("want %g to %g characters", d.Min, d.Max)
		}
		return v, nil
	}
	return nil, fmt.Errorf("unknown kind %q", d.Kind)
}

func linkURL(s string) bool {
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return len(s) <= 500
	}
	u, err := url.Parse(s)
	return err == nil && len(s) <= 500 && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// TakesFile reports whether the setting's value is an uploaded file.
func (d Def) TakesFile() bool { return d.Kind == KindImage || d.Kind == KindFont }

// FileValue is the setting value for an uploaded file called name.
func (d Def) FileValue(name string) string {
	if d.Kind == KindFont {
		return FilePrefix + name
	}
	return name
}

// FilesInUse lists the uploaded files the site settings refer to.
func (s *Service) FilesInUse() map[string]bool {
	used := map[string]bool{}
	site := s.Site()
	for _, d := range siteDefs {
		v, _ := site[d.Key].(string)
		switch {
		case d.Kind == KindImage && v != "":
			used[v] = true
		case d.Kind == KindFont && strings.HasPrefix(v, FilePrefix):
			used[strings.TrimPrefix(v, FilePrefix)] = true
		}
	}
	return used
}

// String returns a string site setting.
func (s *Service) String(key string) string {
	v, _ := s.Site()[key].(string)
	return v
}
