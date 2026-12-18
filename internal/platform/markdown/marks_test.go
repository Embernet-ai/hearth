package markdown

import "testing"

func TestMarksRender(t *testing.T) {
	cases := []struct{ in, want string }{
		{"a ++under++ b", "<p>a <u>under</u> b</p>\n"},
		{"a ~~gone~~ b", "<p>a <s>gone</s> b</p>\n"},
		{"[size=large]big[/size] text", "<p><span class=\"sz sz-large\">big</span> text</p>\n"},
		{"[size=giant]**x**[/size]", "<p><span class=\"sz sz-giant\"><strong>x</strong></span></p>\n"},
		{"C++ and C++ are fine", "<p>C++ and C++ are fine</p>\n"},
		{"++see https://example.com/a++b ok++", "<p><u>see <a href=\"https://example.com/a++b\" rel=\"noreferrer noopener\" target=\"_blank\">https://example.com/a++b</a> ok</u></p>\n"},
		{"`++code++` and ++real++", "<p><code>++code++</code> and <u>real</u></p>\n"},
		{"[size=nope]x[/size]", "<p>[size=nope]x[/size]</p>\n"},
		{"[size=large]no end", "<p>[size=large]no end</p>\n"},
		{"++[a link](https://example.com)++", "<p><u><a href=\"https://example.com\" rel=\"noreferrer noopener\" target=\"_blank\">a link</a></u></p>\n"},
		{"[size=large]x[/size] [a](https://example.com)", "<p><span class=\"sz sz-large\">x</span> <a href=\"https://example.com\" rel=\"noreferrer noopener\" target=\"_blank\">a</a></p>\n"},
		{"++<b>x</b>++", "<p><u>&lt;b&gt;x&lt;/b&gt;</u></p>\n"},
	}
	for _, c := range cases {
		if got := Render(c.in, Options{}); got != c.want {
			t.Errorf("Render(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

func TestPlain(t *testing.T) {
	cases := []struct{ in, want string }{
		{"a ++under++ ~~gone~~ [size=huge]big[/size]", "a under gone big"},
		{"C++ and C++", "C++ and C++"},
		{"no marks **bold**", "no marks **bold**"},
		{"see https://x.com/a++b++", "see https://x.com/a++b++"},
	}
	for _, c := range cases {
		if got := Plain(c.in); got != c.want {
			t.Errorf("Plain(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
