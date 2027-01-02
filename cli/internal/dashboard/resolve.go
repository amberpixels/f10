package dashboard

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// MaxFile is the largest web file served, since one call carries it whole.
const MaxFile = 8 << 20

// The kinds of file a web directory holds, by extension, to the type each is
// served as. Nothing else in the directory is served.
var types = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".gif":   "image/gif",
	".woff2": "font/woff2",
	".woff":  "font/woff",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
}

var (
	fontExts  = []string{".woff2", ".woff", ".ttf", ".otf"}
	imageExts = []string{".svg", ".png", ".jpg", ".jpeg", ".webp", ".gif"}
	htmlExts  = []string{".html"}
)

// The client writes a colour into a style, so its grammar is closed.
// It is a hex value, or rgb() or hsl() over numbers.
var colorRE = regexp.MustCompile(
	`^(#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})|(?:rgb|hsl)a?\([0-9.,%/ ]+(?:deg)?[0-9.,%/ ]*\))$`,
)

// A Page is one page as the client draws it.
type Page struct {
	Name     string
	Blocks   []string // the blocks shown, in order
	Catalog  []string // every block the page can show
	Template string   // the HTML file that replaces the page, "" for the built-in one
	Declared bool     // the project named the blocks, which are else the built-in ones
}

// Resolved is a project's declared look with every wrong value dropped for the
// built-in default and named in Problems.
type Resolved struct {
	Colors   map[string]string
	Dark     map[string]string
	Fonts    map[string]string // a role to its file's name
	Logo     string
	Pages    []Page
	Problems []string

	dirs []string
}

// A File is a web file found on disk. Path never leaves the daemon.
type File struct {
	Name string
	Path string
	Type string
	Size int64
}

// Resolve reads d against the web directories dirs, the winning
// layer's first.
func Resolve(d Decl, dirs []string) *Resolved {
	r := &Resolved{Colors: map[string]string{}, Dark: map[string]string{}, Fonts: map[string]string{}, dirs: dirs}

	colors := func(key string, src, dst map[string]string) {
		for _, token := range slices.Sorted(maps.Keys(src)) {
			value := strings.TrimSpace(src[token])
			if !colorRE.MatchString(value) {
				r.problem("web.theme.%s.%s: %q is not a hex, rgb() or hsl() colour", key, token, src[token])

				continue
			}

			dst[token] = value
		}
	}

	colors("colors", d.Theme.Colors, r.Colors)
	colors("dark", d.Theme.Dark, r.Dark)
	r.contrast("colors", lightDefaults, r.Colors)
	r.contrast("dark", darkDefaults, r.Dark)

	for _, role := range slices.Sorted(maps.Keys(d.Theme.Fonts)) {
		if name, ok := r.declared("web.theme.fonts."+role, d.Theme.Fonts[role], fontExts, "a font"); ok {
			r.Fonts[role] = name
		}
	}

	if d.Theme.Logo != "" {
		r.Logo, _ = r.declared("web.theme.logo", d.Theme.Logo, imageExts, "an image")
	}

	for _, spec := range Pages {
		decl := d.Pages[spec.Name]
		page := Page{Name: spec.Name, Blocks: spec.Default, Catalog: spec.Blocks}

		if decl.Blocks != nil {
			page.Blocks = nil

			for _, b := range decl.Blocks {
				if slices.Contains(spec.Gone, b) {
					r.problem("web.pages.%s.blocks: the %q block is gone and draws nothing: "+
						"what an agent does now shows on each task", spec.Name, b)

					continue
				}

				page.Blocks = append(page.Blocks, b)
			}

			// a list that named only gone blocks would draw an empty page
			page.Declared = len(page.Blocks) > 0
			if !page.Declared {
				page.Blocks = spec.Default
			}
		}

		if decl.Template != "" && spec.Template {
			page.Template, _ = r.declared(
				"web.pages."+spec.Name+".template",
				decl.Template,
				htmlExts,
				"an HTML file",
			)
		}

		r.Pages = append(r.Pages, page)
	}

	return r
}

// File finds a web file by its name relative to the web
// directory, in the first layer that has it. Only a regular file inside
// that directory, of a served kind and size, is found.
func (r *Resolved) File(name string) (File, error) {
	clean := path.Clean(strings.TrimSpace(name))

	switch {
	case strings.TrimSpace(name) == "":
		return File{}, errors.New("no file is named")
	case strings.Contains(name, `\`),
		path.IsAbs(clean),
		filepath.IsAbs(name),
		clean == "..",
		strings.HasPrefix(clean, "../"):
		return File{}, fmt.Errorf("%s is not a path inside the %s directory", name, Dir)
	}

	ctype, ok := types[strings.ToLower(path.Ext(clean))]
	if !ok {
		return File{}, fmt.Errorf("%s is not a kind of file the web directory serves", name)
	}

	for _, dir := range r.dirs {
		full := filepath.Join(dir, filepath.FromSlash(clean))
		if _, err := os.Lstat(full); err != nil {
			continue
		}

		// a link may point out of the directory, so both ends are resolved
		root, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return File{}, fmt.Errorf("%s: %w", name, err)
		}

		target, err := filepath.EvalSymlinks(full)
		if err != nil {
			return File{}, fmt.Errorf("%s: %w", name, err)
		}

		if !strings.HasPrefix(target, root+string(filepath.Separator)) {
			return File{}, fmt.Errorf("%s leads outside the %s directory", name, Dir)
		}

		fi, err := os.Stat(target)

		switch {
		case err != nil:
			return File{}, fmt.Errorf("%s: %w", name, err)
		case !fi.Mode().IsRegular():
			return File{}, fmt.Errorf("%s is not a file", name)
		case fi.Size() > MaxFile:
			return File{}, fmt.Errorf("%s is %d bytes, over the %d a call carries", name, fi.Size(), MaxFile)
		}

		return File{Name: clean, Path: target, Type: ctype, Size: fi.Size()}, nil
	}

	return File{}, fmt.Errorf("%s: %w", name, fs.ErrNotExist)
}

func (r *Resolved) problem(format string, args ...any) {
	r.Problems = append(r.Problems, fmt.Sprintf(format, args...))
}

// declared is the file a key names, when it is there and of the kind the
// key takes. Otherwise it records the key's problem.
func (r *Resolved) declared(key, value string, exts []string, what string) (string, bool) {
	f, err := r.File(value)

	switch {
	case err != nil:
		r.problem("%s: %v", key, err)
	case !slices.Contains(exts, strings.ToLower(path.Ext(f.Name))):
		r.problem("%s: %s is not %s (%s)", key, value, what, strings.Join(exts, ", "))
	default:
		return f.Name, true
	}

	return "", false
}

// The design's own colours, which a declared one is read against.
var (
	lightDefaults = map[string]string{
		"frame": "#2b6869", "frame-text": "#ffffff", "bg": "#f5f7f3", "surface": "#ffffff",
		"stripe": "#eaeee8", "raised": "#dde3dc", "text": "#182424", "muted": "#4c5a57",
		"line": "#cbd3cb", "line-strong": "#74827d", "accent": "#ffd54a", "accent-text": "#182424",
		"agent": "#2f4fb8", "ok": "#1c6b3c", "warn": "#8a4500", "bad": "#a82a22",
		"merged": "#6a3d9c", "focus": "#2f4fb8",
	}
	darkDefaults = map[string]string{
		"frame": "#1e1f29", "frame-text": "#f8f8f2", "bg": "#282a36", "surface": "#323544",
		"stripe": "#2e303e", "raised": "#44475a", "text": "#f8f8f2", "muted": "#bcc1d8",
		"line": "#44475a", "line-strong": "#878eb0", "accent": "#e6db74", "accent-text": "#21222c",
		"agent": "#8be9fd", "ok": "#50fa7b", "warn": "#ffb86c", "bad": "#ff8080",
		"merged": "#caa9fa", "focus": "#8be9fd",
	}
)

// minContrast is the least a text colour may stand out from what it is drawn on.
const minContrast = 3

// contrast names each declared pair that is hard to read. The colours are
// used as declared: the project decides, and is told.
func (r *Resolved) contrast(key string, defaults, declared map[string]string) {
	if len(declared) == 0 {
		return
	}

	for _, pair := range [][2]string{
		{"text", "bg"},
		{"text", "surface"},
		{"text", "stripe"},
		{"text", "raised"},
		{"accent-text", "accent"},
		{"frame-text", "frame"},
	} {
		_, a := declared[pair[0]]
		_, b := declared[pair[1]]

		if !a && !b {
			continue
		}

		// the client fits these to the declared colours when they are left out,
		// so the design's own value is not what is drawn
		if (pair[0] == "accent-text" && !a) || ((pair[1] == "stripe" || pair[1] == "raised") && !b) {
			continue
		}

		get := func(token string) (float64, bool) {
			if v, ok := declared[token]; ok {
				return luminance(v)
			}

			return luminance(defaults[token])
		}

		fg, ok1 := get(pair[0])
		bg, ok2 := get(pair[1])

		// only hex values are measured
		if !ok1 || !ok2 {
			continue
		}

		ratio := (math.Max(fg, bg) + 0.05) / (math.Min(fg, bg) + 0.05)
		if ratio < minContrast {
			r.problem("web.theme.%s: %s on %s has a contrast of %.1f, under %d, and is hard to read",
				key, pair[0], pair[1], ratio, minContrast)
		}
	}
}

// luminance is a hex colour's relative luminance. It is false for any other form.
func luminance(value string) (float64, bool) {
	hex := strings.TrimPrefix(value, "#")
	if len(hex) == len(value) {
		return 0, false
	}

	if len(hex) == 3 || len(hex) == 4 {
		var long strings.Builder
		for _, c := range hex[:3] {
			long.WriteRune(c)
			long.WriteRune(c)
		}

		hex = long.String()
	}

	n, err := strconv.ParseUint(hex[:6], 16, 32)
	if err != nil {
		return 0, false
	}

	channel := func(v uint64) float64 {
		c := float64(v&0xff) / 255
		if c <= 0.03928 {
			return c / 12.92
		}

		return math.Pow((c+0.055)/1.055, 2.4)
	}

	return 0.2126*channel(n>>16) + 0.7152*channel(n>>8) + 0.0722*channel(n), true
}
