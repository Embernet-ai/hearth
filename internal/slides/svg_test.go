package slides

import (
	"strings"
	"testing"
)

func TestSlideSVGEscapesAndDraws(t *testing.T) {
	d := New("Hello <script>")
	d.Slides[0].Els = append(d.Slides[0].Els, El{T: "rect", X: 10, Y: 10, W: 50, H: 50, Fill: "javascript:alert(1)"}, El{T: "img", X: 0, Y: 0, W: 5, H: 5, Src: "https://evil.example/x.png"})
	svg, err := d.SlideSVG(1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(svg, "<script") || strings.Contains(svg, "javascript:") || strings.Contains(svg, "evil.example") {
		t.Fatalf("unsafe output: %s", svg)
	}
	if !strings.Contains(svg, "Hello &lt;script&gt;") || !strings.Contains(svg, "<rect") {
		t.Fatalf("missing content: %s", svg)
	}
	if _, err := d.SlideSVG(2); err == nil {
		t.Fatal("slide 2 should not exist")
	}
}
