![Laravel Go Auto Translate](banners/laravel-go-auto-translate.png)

# Laravel Go Auto Translate

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-auto-translate?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-auto-translate/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-auto-translate/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-auto-translate/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-auto-translate?style=flat-square)](LICENSE.md)

Machine translation for [Laravel for Go](https://go.laravel.com) through [MyMemory](https://mymemory.translated.net) (free, no API key): protected terms, `` `code` ``, `vendor/package` ids and CamelCase identifiers are kept verbatim; text over 450 bytes is sent sentence by sentence; quota warnings become a `*QuotaError` with the seconds until the reset; results are cached so the same text never spends the quota twice.

Go port of [jeffersongoncalves/laravel-auto-translate](https://github.com/jeffersongoncalves/laravel-auto-translate).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-auto-translate
```

```go
import autotranslate "github.com/jeffersongoncalves/laravel-go-auto-translate"

laravel.Options{
	Packages: []laravel.Package{autotranslate.New(func(cfg *autotranslate.Config) {
		cfg.ProtectedTerms = append(cfg.ProtectedTerms, "Acme")
	})},
}
```

| Env | Default | |
|---|---|---|
| `AUTO_TRANSLATE_CACHE` | `true` | Cache translations in the app cache (30 days) |
| `MYMEMORY_EMAIL` | | Raises the free quota from ~5k to ~50k characters a day |

`Config` also holds the protected terms (Laravel, Filament, Livewire, Pest, Composer, GitHub...), the timeout (15s) and the locale map (`pt` and `pt_BR` → `pt-BR`; other locales turn `_` into `-`).

## Usage

```go
text, err := autotranslate.Translate(ctx, "Use Filament with `npm run dev`", "en", "pt_BR")
// "Use Filament com `npm run dev`"

var quota *autotranslate.QuotaError
if errors.As(err, &quota) {
	// try again in quota.RetryAfter seconds
}

result := autotranslate.TranslateAll(ctx, description, "en", "es", "fr", "de")
result.Translated // map[locale]text
result.Failed     // map[locale]reason
result.RetryAfter // > 0 when the quota ran out: the remaining locales were not tried
```

Errors come back as `error` (`*QuotaError`, `*FailedError`, HTTP errors) where the PHP package returns `null`. Differences from the PHP package: no Artisan command or facade; the app's default cache store is used.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
