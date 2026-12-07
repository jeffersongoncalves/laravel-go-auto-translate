package autotranslate

import (
	"strings"
	"testing"
)

func TestProtectsTermsCodePackagesAndCamelCase(t *testing.T) {
	text := "Use `php artisan` with Laravel Zero and jeffersongoncalves/cli in MyClass."
	masked, tokens := protect(text, []string{"Laravel", "Laravel Zero"})
	if masked != "Use T0X with T1X and T2X in T3X." {
		t.Errorf("masked = %q", masked)
	}
	if got := restore(masked, tokens); got != text {
		t.Errorf("restored = %q", got)
	}
}

func TestChunksLongTextBySentence(t *testing.T) {
	sentence := strings.TrimSpace(strings.Repeat("word ", 40)) + "."
	text := strings.Join([]string{sentence, sentence, sentence, sentence}, " ")
	parts := Chunks(text)
	if len(parts) < 2 || strings.Join(parts, " ") != text {
		t.Fatalf("parts = %q", parts)
	}
	for _, p := range parts {
		if len(p) > maxBytes {
			t.Errorf("%d bytes", len(p))
		}
	}
	if got := Chunks("short"); len(got) != 1 || got[0] != "short" {
		t.Errorf("short = %q", got)
	}
}

func TestReadsTheRetryTimeAndDecodesEntities(t *testing.T) {
	if got := RetryAfter("MYMEMORY WARNING: NEXT AVAILABLE IN 02 HOURS 52 MINUTES 24 SECONDS"); got != 10344 {
		t.Errorf("retry = %d", got)
	}
	if got := RetryAfter("MYMEMORY WARNING"); got > 86400 {
		t.Errorf("retry = %d", got)
	}
	if got := decodeEntities("it&#39;s &quot;ok&quot; &amp; &#x263A;"); got != `it's "ok" & ☺` {
		t.Errorf("decoded = %q", got)
	}
}
