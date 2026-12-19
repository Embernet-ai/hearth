package sheets

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

const page = `<html><body><h1>Prices</h1><a class="buy" href="/x">Buy</a><a class="more" href="/y">More</a>
<table><tr><th>Item</th><th>Cost</th></tr><tr><td>Bolt</td><td>1,250</td></tr><tr><td colspan="2">Total</td></tr></table>
<ul><li>one</li><li>two</li></ul><ol><li>a</li></ol></body></html>`

const rss = `<?xml version="1.0"?><rss version="2.0"><channel><title>News</title><link>https://n.example/</link><description>All of it</description>
<item><title>First</title><link>https://n.example/1</link><pubDate>Mon, 14 Dec 2026 10:00:00 GMT</pubDate><description>one</description></item>
<item><title>Second</title><link>https://n.example/2</link></item></channel></rss>`

func testResolver() *Resolver {
	return &Resolver{
		Fetch: func(ctx context.Context, u string) ([]byte, error) {
			switch {
			case strings.HasSuffix(u, ".csv"):
				return []byte("a,b\n1,\"x,y\"\n2.5,z\n"), nil
			case strings.HasSuffix(u, "feed.xml"):
				return []byte(rss), nil
			case strings.HasSuffix(u, "page"):
				return []byte(page), nil
			}
			return nil, fmt.Errorf("blocked")
		},
		Range: func(ctx context.Context, ref, rng string) ([][]any, error) {
			if ref == "other" && rng == "Sheet1!A1:B1" {
				return [][]any{{1.0, "two"}}, nil
			}
			return nil, fmt.Errorf("no access")
		},
		Ask: func(ctx context.Context, p string) (string, error) { return "summary of: " + p, nil },
	}
}

func ans(t *testing.T, fn string, args ...string) Answer {
	t.Helper()
	return testResolver().Answer(context.Background(), Request{Key: FeedKey(fn, args), Fn: fn, Args: args})
}

func TestImportFunctions(t *testing.T) {
	if a := ans(t, "IMPORTDATA", "https://x/d.csv"); a.Err != "" || len(a.Rows) != 3 || a.Rows[1][1] != "x,y" || a.Rows[2][0] != 2.5 {
		t.Fatalf("data: %+v", a)
	}
	if a := ans(t, "IMPORTHTML", "https://x/page", "table", "1"); a.Err != "" || len(a.Rows) != 3 || a.Rows[1][1] != 1250.0 || a.Rows[2][0] != "Total" || len(a.Rows[2]) != 2 {
		t.Fatalf("table: %+v", a)
	}
	if a := ans(t, "IMPORTHTML", "https://x/page", "list", "1"); len(a.Rows) != 2 || a.Rows[1][0] != "two" {
		t.Fatalf("list: %+v", a)
	}
	if a := ans(t, "IMPORTHTML", "https://x/page", "list", "9"); a.Err != ErrValue {
		t.Fatalf("no such list: %+v", a)
	}
	for q, want := range map[string]string{"//h1": "Prices", "//a[@class='more']/@href": "/y", "//a[contains(@class,'buy')]": "Buy", "//ul/li[2]": "two", "//table//th[2]": "Cost", "//li[last()]": "a"} {
		a := ans(t, "IMPORTXML", "https://x/page", q)
		if a.Err != "" || len(a.Rows) == 0 || a.Rows[len(a.Rows)-1][0] != want {
			t.Fatalf("xpath %s: %+v", q, a)
		}
	}
	if a := ans(t, "IMPORTXML", "https://x/feed.xml", "//item/title"); len(a.Rows) != 2 || a.Rows[0][0] != "First" {
		t.Fatalf("xml: %+v", a)
	}
	if a := ans(t, "IMPORTFEED", "https://x/feed.xml"); len(a.Rows) != 2 || a.Rows[0][0] != "First" || a.Rows[0][2] != "https://n.example/1" {
		t.Fatalf("feed items: %+v", a)
	}
	if a := ans(t, "IMPORTFEED", "https://x/feed.xml", "feed title"); a.Rows[0][0] != "News" {
		t.Fatalf("feed title: %+v", a)
	}
	if a := ans(t, "IMPORTFEED", "https://x/feed.xml", "items title", "true", "1"); len(a.Rows) != 2 || a.Rows[0][0] != "Item title" {
		t.Fatalf("feed headers: %+v", a)
	}
	if a := ans(t, "IMPORTRANGE", "other", "Sheet1!A1:B1"); a.Err != "" || a.Rows[0][1] != "two" {
		t.Fatalf("range: %+v", a)
	}
	if a := ans(t, "IMPORTRANGE", "secret", "A1"); a.Err != ErrRef {
		t.Fatalf("a sheet the person may not read is #REF!: %+v", a)
	}
	if a := ans(t, "AI", "shorten", "long text"); a.Rows[0][0] != "summary of: shorten\n\nData:\nlong text" {
		t.Fatalf("ai: %+v", a)
	}
	if a := ans(t, "IMPORTDATA", "http://10.0.0.1/secret"); a.Err != ErrNA {
		t.Fatalf("a fetch the server refuses: %+v", a)
	}
}

// A formula says Loading until the server has answered, then spills the answer beside itself.
func TestImportsFillTheSheet(t *testing.T) {
	g := grid(map[string]string{"A1": `=IMPORTDATA("https://x/d.csv")`, "E1": `=AI("hi")`, "E2": `=IMPORTXML("https://x/page","//h1")&"!"`})
	ev := NewEval(g.WithFeeds(NewFeeds()))
	if v := ev.Cell("A1"); v.Text() != "Loading..." {
		t.Fatalf("before: %+v", v)
	}
	f := ResolveFeeds(context.Background(), g, testResolver())
	if len(f.Wanted()) != 0 {
		t.Fatalf("still wanted: %+v", f.Wanted())
	}
	ev = NewEval(g)
	if v := ev.Cell("A1"); v.Text() != "a" {
		t.Fatalf("A1: %+v", v)
	}
	if v := ev.Cell("B2"); v.Text() != "x,y" {
		t.Fatalf("B2 spilled: %+v", v)
	}
	if v := ev.Cell("A3"); v.Text() != "2.5" {
		t.Fatalf("A3: %+v", v)
	}
	if v := ev.Cell("E1"); v.Text() != "summary of: hi" {
		t.Fatalf("E1: %+v", v)
	}
	if v := ev.Cell("E2"); v.Text() != "Prices!" {
		t.Fatalf("E2: %+v", v)
	}
}

// The page's session asks, is answered, and shows the same.
func TestImportsInASession(t *testing.T) {
	s, err := Open(`{"rows":10,"cols":6}`, "\x1fA1\x1f=IMPORTDATA(\"https://x/d.csv\")\x1e")
	if err != nil {
		t.Fatal(err)
	}
	if s.Get("", "A1") != "sLoading..." || !strings.Contains(s.Wanted(), "IMPORTDATA") {
		t.Fatalf("before: %q %s", s.Get("", "A1"), s.Wanted())
	}
	s.Feed(`[{"k":"IMPORTDATA\u001fhttps://x/d.csv","rows":[["a","b"],[1,"x"]]}]`)
	if s.Get("", "A1") != "sa" || s.Get("", "B2") != "sx" || s.Get("", "A2") != "n1" || s.Wanted() != "[]" {
		t.Fatalf("after: %q %q %q %s", s.Get("", "A1"), s.Get("", "B2"), s.Get("", "A2"), s.Wanted())
	}
}

func TestReadRange(t *testing.T) {
	g := grid(map[string]string{"A1": "1", "B1": "=A1*2", "A2": "x"})
	rows, err := ReadRange(g, "A1:B2")
	if err != nil || len(rows) != 2 || rows[0][1] != 2.0 || rows[1][0] != "x" || rows[1][1] != nil {
		t.Fatalf("%v %v", rows, err)
	}
	if _, err := ReadRange(g, "Nope!A1"); err == nil {
		t.Fatal("a tab that is not there")
	}
}
