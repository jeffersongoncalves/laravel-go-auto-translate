// Package autotranslate is machine translation for Laravel for Go through MyMemory
// (api.mymemory.translated.net, free, no key): protected terms, `code`, vendor/package ids and
// CamelCase identifiers are kept verbatim; text over 450 bytes is sent sentence by sentence;
// quota warnings (which MyMemory sends as HTTP 200) become a *QuotaError with the seconds until
// the reset; results are cached by text and locale pair so the same text never spends the quota
// twice.
package autotranslate

import (
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/httpclient"
)

const (
	maxBytes = 450
	endpoint = "https://api.mymemory.translated.net/get"
)

// QuotaError is returned when the daily quota is spent: try again in RetryAfter seconds.
type QuotaError struct {
	Message    string
	RetryAfter int
}

func (e *QuotaError) Error() string { return "MyMemory quota exceeded: " + e.Message }

// FailedError is returned when MyMemory answered without a translation.
type FailedError struct{ Reason string }

func (e *FailedError) Error() string { return "MyMemory translation failed: " + e.Reason }

// Config is the package config.
type Config struct {
	// Cache (AUTO_TRANSLATE_CACHE, default true) keeps translations in the app cache for CacheTTL.
	Cache    bool
	CacheTTL time.Duration
	// ProtectedTerms are kept verbatim ("Filament" would come back as "filamento"). Longer terms win.
	ProtectedTerms []string
	// Email (MYMEMORY_EMAIL) raises the free quota from ~5k to ~50k characters a day.
	Email   string
	Timeout time.Duration
	// Locales maps an app locale to a MyMemory code (it reads pt as pt-PT).
	Locales map[string]string
}

// DefaultConfig caches for 30 days and protects common framework names.
func DefaultConfig() Config {
	return Config{
		Cache:    true,
		CacheTTL: 30 * 24 * time.Hour,
		ProtectedTerms: []string{"Laravel", "Laravel Zero", "Filament", "Livewire", "Alpine.js", "Tailwind", "Blade",
			"Eloquent", "Pest", "PHPUnit", "Composer", "Packagist", "npm", "pnpm", "Horizon", "Spatie", "GitHub"},
		Timeout: 15 * time.Second,
		Locales: map[string]string{"pt": "pt-BR", "pt_BR": "pt-BR"},
	}
}

// Package holds the config.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. configure runs after the env vars.
func New(configure ...func(cfg *Config)) *Package {
	p := &Package{configure: configure, config: DefaultConfig()}
	for _, c := range configure {
		c(&p.config)
	}
	return p
}

// Register reads AUTO_TRANSLATE_CACHE and MYMEMORY_EMAIL and installs the service.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg := DefaultConfig()
	cfg.Cache = app.Env().Bool("AUTO_TRANSLATE_CACHE", true)
	cfg.Email = app.Env().String("MYMEMORY_EMAIL", "")
	for _, c := range p.configure {
		c(&cfg)
	}
	p.config = cfg
	app.Services(p)
	return nil
}

// From resolves the registered service.
func From(ctx context.Context) *Package { return laravel.ServicesOf[*Package](ctx) }

// protect swaps protected spans for T0X-style placeholders, which MyMemory keeps verbatim.
func protect(text string, terms []string) (string, []string) {
	terms = slices.DeleteFunc(slices.Clone(terms), func(t string) bool { return t == "" })
	slices.SortStableFunc(terms, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	patterns := []string{"`[^`]+`", `\b[\w.-]+/[\w.-]+\b`}
	if len(terms) > 0 {
		quoted := make([]string, len(terms))
		for i, t := range terms {
			quoted[i] = regexp.QuoteMeta(t)
		}
		patterns = append(patterns, `\b(?:`+strings.Join(quoted, "|")+`)\b`)
	}
	patterns = append(patterns, `\b[A-Z][a-z]+[A-Z]\w*\b`)
	var tokens []string
	masked := regexp.MustCompile(strings.Join(patterns, "|")).ReplaceAllStringFunc(text, func(match string) string {
		tokens = append(tokens, match)
		return "T" + strconv.Itoa(len(tokens)-1) + "X"
	})
	return masked, tokens
}

func restore(text string, tokens []string) string {
	// Highest index first, so T1X never eats into T10X.
	for i := len(tokens) - 1; i >= 0; i-- {
		text = strings.ReplaceAll(text, "T"+strconv.Itoa(i)+"X", tokens[i])
	}
	return text
}

// sentences splits after ., ! or ? plus whitespace.
func sentences(text string) []string {
	var parts []string
	start := 0
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		if strings.ContainsRune(".!?", runes[i]) && i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
			parts = append(parts, string(runes[start:i+1]))
			for i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
				i++
			}
			start = i + 1
		}
	}
	if start < len(runes) {
		parts = append(parts, string(runes[start:]))
	}
	return parts
}

// wrap cuts a sentence between words into pieces of at most maxBytes.
func wrap(sentence string) []string {
	var pieces []string
	current := ""
	for _, word := range strings.Fields(sentence) {
		if current != "" && len(current)+1+len(word) > maxBytes {
			pieces = append(pieces, current)
			current = ""
		}
		if current != "" {
			current += " "
		}
		current += word
	}
	if current != "" {
		pieces = append(pieces, current)
	}
	return pieces
}

// Chunks splits text into pieces of at most 450 bytes, sentence by sentence (MyMemory takes 500).
// ponytail: a single word over 450 bytes (a URL) still goes in one request and fails.
func Chunks(text string) []string {
	if len(text) <= maxBytes {
		return []string{text}
	}
	var chunks []string
	current := ""
	for _, sentence := range sentences(text) {
		pieces := []string{sentence}
		if len(sentence) > maxBytes {
			pieces = wrap(sentence)
		}
		for _, piece := range pieces {
			switch {
			case current != "" && len(current)+1+len(piece) > maxBytes:
				chunks = append(chunks, current)
				current = piece
			case current == "":
				current = piece
			default:
				current += " " + piece
			}
		}
	}
	return append(chunks, current)
}

var nextAvailable = regexp.MustCompile(`(?i)NEXT AVAILABLE IN (\d+) HOURS? (\d+) MINUTES? (\d+) SECONDS?`)

// RetryAfter reads the seconds until the quota resets from "NEXT AVAILABLE IN 02 HOURS 52 MINUTES
// 24 SECONDS", or returns the seconds until the next midnight UTC.
func RetryAfter(warning string) int {
	if m := nextAvailable.FindStringSubmatch(warning); m != nil {
		n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
		return n(1)*3600 + n(2)*60 + n(3)
	}
	return 86400 - int(time.Now().Unix()%86400)
}

var entity = regexp.MustCompile(`&(#x[0-9a-fA-F]+|#[0-9]+|amp|lt|gt|quot|apos);`)

// decodeEntities decodes &amp; &lt; &gt; &quot; &apos; and numeric entities.
func decodeEntities(text string) string {
	return entity.ReplaceAllStringFunc(text, func(match string) string {
		name := match[1 : len(match)-1]
		switch name {
		case "amp":
			return "&"
		case "lt":
			return "<"
		case "gt":
			return ">"
		case "quot":
			return `"`
		case "apos":
			return "'"
		}
		base, digits := 10, name[1:]
		if strings.HasPrefix(name, "#x") {
			base, digits = 16, name[2:]
		}
		if code, err := strconv.ParseInt(digits, base, 32); err == nil {
			return string(rune(code))
		}
		return match
	})
}

func (p *Package) code(locale string) string {
	if code, ok := p.config.Locales[locale]; ok {
		return code
	}
	return strings.ReplaceAll(locale, "_", "-")
}

type answer struct {
	ResponseData struct {
		TranslatedText string `json:"translatedText"`
	} `json:"responseData"`
	ResponseStatus  any    `json:"responseStatus"`
	ResponseDetails string `json:"responseDetails"`
}

func (p *Package) request(ctx context.Context, text, from, to string) (string, error) {
	query := url.Values{"q": {text}, "langpair": {p.code(from) + "|" + p.code(to)}}
	if p.config.Email != "" {
		query.Set("de", p.config.Email)
	}
	res, err := httpclient.Timeout(p.config.Timeout).AcceptJSON().Query(query).Get(ctx, endpoint)
	if err != nil {
		return "", err
	}
	body, _ := res.JSON[answer]()
	translated := body.ResponseData.TranslatedText
	warning := translated + " " + body.ResponseDetails
	// Quota errors can come back as HTTP 200 with the warning as the "translation".
	if strings.Contains(warning, "MYMEMORY WARNING") {
		return "", &QuotaError{Message: strings.TrimSpace(warning), RetryAfter: RetryAfter(warning)}
	}
	if res.Failed() || fmt.Sprint(body.ResponseStatus) != "200" || translated == "" {
		reason := body.ResponseDetails
		if reason == "" {
			reason = strconv.Itoa(res.Status)
		}
		return "", &FailedError{Reason: reason}
	}
	return decodeEntities(translated), nil
}

func (p *Package) translate(ctx context.Context, text, from, to string) (string, error) {
	masked, tokens := protect(text, p.config.ProtectedTerms)
	var parts []string
	for _, chunk := range Chunks(masked) {
		part, err := p.request(ctx, chunk, from, to)
		if err != nil {
			return "", err
		}
		parts = append(parts, part)
	}
	return restore(strings.Join(parts, " "), tokens), nil
}

// Translate translates text from one app locale to another (en to pt_BR), cached when enabled.
// Errors: *QuotaError when the daily quota is spent, *FailedError or the HTTP error otherwise.
func Translate(ctx context.Context, text, from, to string) (string, error) {
	p := From(ctx)
	if !p.config.Cache {
		return p.translate(ctx, text, from, to)
	}
	sum := sha1.Sum([]byte(from + "|" + to + "|" + text))
	key := "auto-translate:" + hex.EncodeToString(sum[:])
	if hit, ok, err := cache.Get[string](ctx, key); err != nil || ok {
		return hit, err
	}
	translated, err := p.translate(ctx, text, from, to)
	if err != nil {
		return "", err
	}
	return translated, cache.Put(ctx, key, translated, p.config.CacheTTL)
}

// Translations is the result of TranslateAll.
type Translations struct {
	Translated map[string]string
	Failed     map[string]string
	// RetryAfter is set when the quota ran out: the remaining locales were not tried.
	RetryAfter int
}

// IsComplete reports every target translated.
func (t Translations) IsComplete() bool { return len(t.Failed) == 0 && t.RetryAfter == 0 }

// TranslateAll translates into every target locale, stopping at the first quota error. Blank
// text gives nothing to translate.
func TranslateAll(ctx context.Context, text, from string, targets ...string) Translations {
	result := Translations{Translated: map[string]string{}, Failed: map[string]string{}}
	text = strings.TrimSpace(text)
	if text == "" {
		return result
	}
	for _, locale := range targets {
		translated, err := Translate(ctx, text, from, locale)
		var quota *QuotaError
		switch {
		case errors.As(err, &quota):
			result.RetryAfter = quota.RetryAfter
			return result
		case err != nil:
			result.Failed[locale] = err.Error()
		default:
			result.Translated[locale] = translated
		}
	}
	return result
}
