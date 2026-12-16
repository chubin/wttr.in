package query

import (
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/chubin/wttr.in/internal/defs"
	"github.com/chubin/wttr.in/internal/options"
	"github.com/chubin/wttr.in/internal/util"
)

// FromRequest creates an options.Options struct based on the provided HTTP request.
// It processes the URL path, domain name, and headers according to the specified rules.
func FromRequest(r *http.Request) (*options.Options, error) {
	opts := &options.Options{}

	// Step 1: Extract components from the URL path
	urlPath := r.URL.Path
	// Remove leading and trailing slashes for consistency
	urlPath = strings.Trim(urlPath, "/")

	// Split the path into components
	components := strings.Split(urlPath, "/")
	if len(components) == 0 {
		components = []string{""}
	}

	if strings.HasPrefix(urlPath, "files/") {
		opts.View = "files"
	}

	// Step 2: Process domain name for VIEW or LANG
	host := r.Host
	domainParts := strings.SplitN(host, ".", 2)
	if len(domainParts) > 0 {
		domainPrefix := strings.ToLower(domainParts[0])
		// Check if the domain prefix is a valid language code (e.g., "de" for German)
		// Assuming a simple check for 2-letter codes for languages
		if len(domainPrefix) == 2 && isValidLanguageCode(domainPrefix) {
			opts.Lang = domainPrefix
		} else if isValidView(domainPrefix) {
			// Check if it's a valid view name (e.g., "v2")
			opts.View = domainPrefix
		}
	}

	// Step 3: Process the first path component for VIEW or LANG if not set by domain
	firstComponent := ""
	if len(components) > 0 && components[0] != "" {
		firstComponent = strings.ToLower(components[0])
		if isValidLanguageCode(firstComponent) && opts.Lang == "" {
			opts.Lang = firstComponent
		} else if isValidView(firstComponent) && opts.View == "" {
			opts.View = firstComponent
		}
	}

	// Step 4: Extract location and format from the path
	location := ""
	if len(components) > 1 && components[1] != "" {
		location = components[1]
	} else if len(components) == 1 && firstComponent != "" && !isValidLanguageCode(firstComponent) && !isValidView(firstComponent) {
		location = components[0]
	}

	// Check for file extension in the location to determine output format
	if location != "" {
		ext := path.Ext(location)
		if ext != "" {
			ext = strings.ToLower(strings.TrimPrefix(ext, "."))
			switch ext {
			case "png", "jpg", "jpeg":
				opts.Output = ext
				location = strings.TrimSuffix(location, "."+ext)
			case "json":
				opts.Output = "json"
				location = strings.TrimSuffix(location, "."+ext)
			}
			// Remove the extension from the location
		}

		opts.Location = location
	}
	opts.Location = strings.ReplaceAll(opts.Location, "+", " ")
	opts.Location = strings.TrimPrefix(opts.Location, "~")

	// Step 5: Set default language from header if not set by domain or URL
	if opts.Lang == "" {
		acceptLang := r.Header.Get("Accept-Language")
		if acceptLang != "" {
			// Take the first language from the Accept-Language header
			langs := strings.Split(acceptLang, ",")
			if len(langs) > 0 {
				lang := strings.Split(langs[0], ";")[0]
				lang = strings.TrimSpace(strings.ToLower(lang))
				if len(lang) >= 2 {
					lang = lang[:2] // Take first two letters (e.g., "en" from "en-US")
					if isValidLanguageCode(lang) {
						opts.Lang = lang
					}
				}
			}
		}
	}
	// Default language if still unset
	if opts.Lang == "" {
		opts.Lang = "en"
	}

	// Step 6: Set User-Agent from header. Output defaulting based on the
	// agent is deferred to ApplyAutoFixes, where the view is known.
	opts.Agent = r.Header.Get("User-Agent")

	return opts, nil
}

func ApplyAutoFixes(opts *options.Options) {
	pages := []string{
		":help",
		":translation",
		":bash.function",
	}
	subprocess := []string{
		"moon",
	}

	if util.InSlice(opts.Location, pages) {
		opts.View = "page"
	}

	location := strings.ToLower(opts.Location)
	if util.InSlice(location, subprocess) || util.HasPrefixInSlice(location, subprocess, "@") {
		opts.View = "subprocess"
	}

	// Format and View are not fully orthogonal,
	// but for the compatibility reasons the behavior should be kept:
	// If both View and Format are both specified, Format should override View.
	viewFormats := []string{"j1", "j2", "v2", "v4", "v4h", "p1"}
	if util.InSlice(opts.Format, viewFormats) {
		opts.View = opts.Format
	}

	if opts.View == "" {
		if util.InSlice(opts.Format, viewFormats) {
			opts.View = opts.Format
		} else if opts.Format != "" {
			opts.View = "line"
		} else {
			opts.View = "v1"
		}
	}
	// The views drawing the weather for a terminal have no JSON form:
	// asked for JSON, they give the weather data, as j1 does, unless the
	// terminal output is forced (A).
	if opts.Output == "json" && !opts.ForceAnsi && util.InSlice(opts.View, []string{"v1", "v2", "v2d", "v2n", "v4", "v4h"}) {
		opts.View = "j1"
	}
	if opts.View == "j1" || opts.View == "j2" {
		opts.Output = "json"
	}
	if opts.View == "line" && opts.Output == "html" {
		opts.Output = "text"
	}
	if opts.View == "p1" {
		opts.Output = "text"
	}

	if opts.ForceAnsi {
		opts.Output = "text"
	}

	if opts.View == "v2" && opts.Output == "png" {
		opts.Emoji = "narrow"
	}

	// ATTENTION:
	// This block is not active at the moment, because Output format is explicitly set above.
	//
	// Default output based on User-Agent. Compact/line views default to text
	// for non-browsers (they are primarily consumed by scripts and terminals).
	// The main views (v1, v2, etc.) only switch to text for known CLI clients,
	// to preserve the rich HTML experience for anything that might be a browser.
	if opts.Output == "" && opts.Agent != "" {
		if opts.View == "line" {
			if isPlainTextClient(opts.Agent) {
				opts.Output = "text"
			} else if isBrowserClient(opts.Agent) {
				opts.Output = "html"
			} else {
				opts.Output = "text"
			}
		} else {
			if isPlainTextClient(opts.Agent) {
				opts.Output = "text"
			} else {
				opts.Output = "html"
			}
		}
	}

	if !util.InSlice(opts.View, []string{"v1", "v2"}) {
		opts.NoFollowLine = true
	}

	// USCS and Imperial are, strictly speaking, not the same,
	// but in our context, there is no difference between them.
	// If at least one of them is set, the other must be set as well.
	opts.UseImperial = opts.UseImperial || opts.UseUscs
	opts.UseUscs = opts.UseImperial
}

// ParseOptionsInFilename converts a wttr.in-style PNG filename into *options.Options
// using the same parsing/validation pipeline as normal ?query=string requests.
//
// Examples:
//
//	"Paris.png"                  → location=Paris
//	"Moscow_200x_m_q.png"        → location=Moscow, use_metric=true, no_caption=true, width=200
//	"Rome_0pq_lang=it_T.png"     → days=0, padding=true, no-caption=true, lang=it, no-terminal=true
//	"Berlin_u_300x150.png"       → use_imperial=true, width=300, height=150
//
// Returns location separately so caller can decide what to do with it.
func ParseOptionsInFilename(filename string, cfg *defs.WttrInOptions) (*options.Options, string, error) {
	if cfg == nil {
		return nil, "", fmt.Errorf("config required")
	}

	// 1. Normalize filename
	name := strings.TrimSuffix(strings.ToLower(filename), ".png")
	name = strings.TrimSuffix(name, ".PNG") // just in case

	if name == "" {
		return &options.Options{Output: "png"}, "", nil
	}

	// 2. Split into location + option parts
	parts := strings.Split(name, "_")
	if len(parts) == 0 {
		return &options.Options{Output: "png"}, "", nil
	}

	location := parts[0]
	location = strings.ReplaceAll(location, "+", " ") // standard wttr.in normalization

	// 3. Build fake query string from the remaining parts
	var qParams url.Values = make(url.Values)

	for _, part := range parts[1:] {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		// Special case: dimension tokens (most common in PNG URLs)
		if strings.Contains(part, "x") {
			dims := strings.SplitN(part, "x", 2)
			widthStr, heightStr := "", ""

			if len(dims) == 2 {
				widthStr = dims[0]
				heightStr = dims[1]
			} else if strings.HasPrefix(part, "x") {
				heightStr = part[1:]
			} else {
				widthStr = part[:len(part)-1] // 300x → width=300
			}

			if widthStr != "" {
				qParams.Add("width", widthStr) // assuming you support width=... (add to config if needed)
			}
			if heightStr != "" {
				qParams.Add("height", heightStr)
			}
			continue
		}

		// key=value long option
		if strings.Contains(part, "=") {
			kv := strings.SplitN(part, "=", 2)
			if len(kv) == 2 && kv[0] != "" {
				key := strings.ToLower(kv[0])
				val := kv[1]

				// Some common aliases / normalizations
				if key == "t" {
					key = "transparency"
				}
				if key == "view" || key == "format" {
					key = "view" // normalize
				}

				qParams.Add(key, val)
			}
			continue
		}

		// Otherwise: bundle of short flags (mMuIpq etc.)
		for _, ch := range part {
			if ch == 0 {
				continue
			}
			qParams.Add(string(ch), "") // empty value = flag
		}
	}

	// 4. Turn into query string and parse with the real parser
	queryStr := qParams.Encode()

	rawMap, err := ParseQueryString(queryStr, cfg)
	if err != nil {
		return nil, "", fmt.Errorf("failed to parse converted PNG query: %w (query was: %s)", err, queryStr)
	}

	// 5. Build options.Options the standard way
	opts := &options.Options{
		Output:   "png",
		Location: location,
	}

	opts, err = options.ApplyParsedMap(opts, rawMap)
	if err != nil {
		return nil, "", err
	}

	return opts, location, nil
}

func Validate(opts *options.Options) error {
	if !isValidView(opts.View) {
		return fmt.Errorf("invalid view: %s", opts.View)
	}
	return nil
}

// isValidLanguageCode checks if the provided code is a valid 2-letter language code.
// This is a simplified check; in a real application, you'd have a list of supported languages.
func isValidLanguageCode(code string) bool {
	// Simplified: assume any 2-letter lowercase code is a language
	return len(code) == 2 && strings.ToLower(code) == code && !util.InSlice(code, []string{"v2", "v3", "v4"})
}

// isValidView checks if the provided string is a valid view name.
// This is a placeholder; in a real application, you'd have a list of supported views.
func isValidView(view string) bool {
	validViews := []string{
		"files", "page", "line",
		"v1",
		"v2", "v2d", "v2n",
		"v4", "v4h",
		"p1",
		"j1", "j2",
		"subprocess",
	}
	return util.InSlice(view, validViews)
}

// isBrowserClient determines if the User-Agent indicates a web browser.
// All real browsers include "Mozilla/" in their User-Agent string for
// historical Netscape-compatibility reasons.
func isBrowserClient(userAgent string) bool {
	return strings.Contains(strings.ToLower(userAgent), "mozilla/")
}

// isPlainTextClient determines if the User-Agent indicates a plain text client like curl or wget.
func isPlainTextClient(userAgent string) bool {
	plainTextAgents := []string{
		"curl",
		"httpie",
		"lwp-request",
		"wget",
		"python-httpx",
		"python-requests",
		"openbsd ftp",
		"powershell",
		"fetch",
		"aiohttp",
		"http_get",
		"xh",
		"nushell",
		"zig",
		"utils.web Limnoria module",
	}

	ua := strings.ToLower(userAgent)
	for _, textAgentSignature := range plainTextAgents {
		if strings.Contains(ua, textAgentSignature) {
			return true
		}
	}

	return false
}
