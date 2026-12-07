package autotranslate_test

import (
	"errors"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"github.com/jeffersongoncalves/laravel-go-auto-translate"
)

func ok(text string) httpclienttest.Answer {
	return httpclienttest.JSON(map[string]any{"responseData": map[string]any{"translatedText": text},
		"responseStatus": 200, "responseDetails": ""})
}

func newClient(t *testing.T) *laraveltest.Client {
	return laraveltest.New(t, laravel.Options{Packages: []laravel.Package{autotranslate.New()}},
		laraveltest.Env(map[string]string{"CACHE_STORE": "memory"}))
}

func TestTranslatesKeepsProtectedTermsAndCaches(t *testing.T) {
	client := newClient(t)
	http := httpclienttest.New(client).Respond("*", ok("Use T0X com T1X"))
	ctx := client.Context()

	for range 2 {
		text, err := autotranslate.Translate(ctx, "Use Filament with `npm run dev`", "en", "pt_BR")
		if err != nil || text != "Use Filament com `npm run dev`" {
			t.Fatalf("text = %q, %v", text, err)
		}
	}
	sent := http.Sent()
	if len(sent) != 1 {
		t.Fatalf("sent = %d: the second call is cached", len(sent))
	}
	if !strings.Contains(sent[0].URL, "langpair=en%7Cpt-BR") || !strings.Contains(sent[0].URL, "T0X") {
		t.Errorf("url = %s", sent[0].URL)
	}
}

func TestStopsAtTheQuotaAndReportsFailures(t *testing.T) {
	client := newClient(t)
	httpclienttest.New(client).
		Respond("*langpair=en%7Cfr*", httpclienttest.JSON(map[string]any{"responseData": map[string]any{"translatedText": ""},
			"responseStatus": 403, "responseDetails": "INVALID LANGUAGE PAIR"})).
		Respond("*langpair=en%7Ces*", ok("Hola")).
		Respond("*", ok("MYMEMORY WARNING: YOU USED ALL AVAILABLE FREE TRANSLATIONS FOR TODAY. NEXT AVAILABLE IN 01 HOURS 00 MINUTES 05 SECONDS"))
	ctx := client.Context()

	_, err := autotranslate.Translate(ctx, "Hi", "en", "de")
	var quota *autotranslate.QuotaError
	if !errors.As(err, &quota) || quota.RetryAfter != 3605 {
		t.Fatalf("err = %v", err)
	}

	result := autotranslate.TranslateAll(ctx, "Hello", "en", "es", "fr", "de", "it")
	if result.Translated["es"] != "Hola" || !strings.Contains(result.Failed["fr"], "INVALID LANGUAGE PAIR") ||
		result.RetryAfter != 3605 || result.IsComplete() {
		t.Errorf("result = %+v", result)
	}
	if _, tried := result.Translated["it"]; tried {
		t.Error("not tried after the quota")
	}
	if len(autotranslate.TranslateAll(ctx, "  ", "en", "es").Translated) != 0 {
		t.Error("blank")
	}
}
