package pubsearch

import "testing"

const sample = `<!doctype html><html lang="ja"><head><title>  ゼロ  インバウンド </title>
<meta name="description" content="Keep the line running">
<meta name="robots" content="index, follow"><link rel="canonical" href="https://hotloop.io/ja/x"></head>
<body><header>Menu Login</header><nav>Home Pricing</nav>
<main><h1>Lose the WAN</h1><p>The historian runs <b>beside</b> the machine.</p><script>var x="secret"</script><h2>Alarms</h2><p>Hello</p></main>
<footer>Copyright</footer></body></html>`

func TestExtract(t *testing.T) {
	p, err := Extract("https://hotloop.io/ja/x", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "ゼロ インバウンド" || p.Lang != "ja" || p.Description != "Keep the line running" || p.Canonical != "https://hotloop.io/ja/x" || p.NoIndex {
		t.Fatalf("head fields wrong: %+v", p)
	}
	if p.Headings != "Lose the WAN Alarms" {
		t.Errorf("headings = %q", p.Headings)
	}
	for _, bad := range []string{"Menu", "Pricing", "secret", "Copyright"} {
		if contains(p.Body, bad) {
			t.Errorf("body keeps %q: %q", bad, p.Body)
		}
	}
	if !contains(p.Body, "historian runs beside the machine") {
		t.Errorf("body lost the page text: %q", p.Body)
	}
}

func TestExtractNoindex(t *testing.T) {
	p, _ := Extract("https://embernet.ai/a", []byte(`<html><head><meta name="robots" content="noindex"></head><body><main>x</main></body></html>`))
	if !p.NoIndex || p.Lang != "en" {
		t.Fatalf("%+v", p)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
