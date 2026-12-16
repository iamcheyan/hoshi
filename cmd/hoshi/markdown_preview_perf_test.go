package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestPaintedReplyPreviewRendersOncePerFrame(t *testing.T) {
	var renders, paints int
	var source string
	var frame []string
	p := replyPreview{
		size: func() (int, int) { return 7, 2 },
		render: func(s string) string {
			renders++
			source = s
			return s
		},
		paint: func(rows []string) {
			paints++
			frame = rows
		},
	}
	const first = "\x1b[31m中文\x1b[0mXYz"
	p.last = time.Now().Add(time.Hour) // Force throttling without sleeping.
	p.feed(first)
	if renders != 0 || paints != 0 {
		t.Fatalf("throttled chunk rendered %d times and painted %d frames", renders, paints)
	}
	const second = "\n\n末行"
	p.last = time.Time{}
	p.feed(second)
	if renders != 1 || paints != 1 || source != first+second {
		t.Fatalf("rendered %d times, painted %d frames, source = %q", renders, paints, source)
	}
	var visible []string
	for _, row := range frame {
		visible = append(visible, ansi.Strip(row))
	}
	if want := []string{"中文XY", "z", "", "末行"}; !slices.Equal(visible, want) || p.rows != len(want) || !strings.Contains(frame[0], "\x1b[31m") {
		t.Fatalf("unexpected painted rows (%d): %q", p.rows, frame)
	}
}

func BenchmarkPaintedReplyPreviewFeed(b *testing.B) {
	const block = "## 中文标题\n\n| 字段 | Value |\n| --- | --- |\n| 示例 | `code` |\n\n- **粗体** and *emphasis*\n\n"
	for _, blocks := range []int{8, 64, 256} {
		b.Run(fmt.Sprintf("blocks=%d", blocks), func(b *testing.B) {
			source := strings.Repeat(block, blocks)
			a := app{markdown: newReplyRenderer(80), color: true}
			renders := 0
			p := replyPreview{
				size: func() (int, int) { return 80, 24 },
				render: func(s string) string {
					renders++
					return a.formatReplyPreview(s)
				},
				paint: func([]string) {},
			}
			b.ReportAllocs()
			for b.Loop() {
				// Measure one eligible frame of fixed size, not throttle delay or I/O.
				p.last = time.Time{}
				p.text.Reset()
				p.feed(source)
			}
			b.ReportMetric(float64(renders)/float64(b.N), "renders/op")
		})
	}
}
