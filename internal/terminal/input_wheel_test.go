package terminal

import (
	"bufio"
	"strings"
	"testing"
)

func TestBufferedWheelRunStopsBeforeOtherInput(t *testing.T) {
	const up = "\x1b[<64;12;8M"
	const down = "\x1b[<65;12;8M"
	const click = "\x1b[<0;12;8M"
	for _, tc := range []struct {
		name, suffix string
		want         inputEvent
	}{
		{"typing", "字", inputEvent{keyText, "字"}},
		{"alt", "\x1bz", inputEvent{keyExpandComposer, ""}},
		{"click", click, inputEvent{keyMousePress, "12;8"}},
		{"reversal", down, inputEvent{keyWheelDown, "12;8"}},
		{"other-position", "\x1b[<64;13;8M", inputEvent{keyWheelUp, "13;8"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := input{r: bufio.NewReader(strings.NewReader(up + up + tc.suffix + "x"))}
			k, text, err := in.next()
			if err != nil || k != keyWheelUp || text != "12;8" {
				t.Fatalf("first event: %v %q %v", k, text, err)
			}
			if got := in.consumeBufferedWheelRun(k, text, 24); got != 1 {
				t.Fatalf("consumed %d extra wheels; want 1", got)
			}
			if k, text, err := in.next(); err != nil || (inputEvent{k, text}) != tc.want {
				t.Fatalf("second event: %v %q %v; want %+v", k, text, err, tc.want)
			}
			if k, text, err := in.next(); err != nil || k != keyText || text != "x" {
				t.Fatalf("last event: %v %q %v", k, text, err)
			}
		})
	}
}

func TestBufferedWheelRunPartialAndPending(t *testing.T) {
	const packet = "\x1b[<65;12;8M"
	// Use a small reader with fewer than one complete packet remaining.
	in := input{r: bufio.NewReaderSize(strings.NewReader("x12345678"+packet+packet), 16)}
	if _, err := in.r.Discard(9); err != nil {
		t.Fatal(err)
	}
	if got := in.consumeBufferedWheelRun(keyWheelDown, "12;8", 24); got != 0 || in.r.Buffered() != 7 {
		t.Fatalf("split packet was read ahead: consumed=%d buffered=%d", got, in.r.Buffered())
	}
	// Refill explicitly from memory so normal parsing never polls a real fd.
	if _, err := in.r.Peek(len(packet)); err != nil {
		t.Fatal(err)
	}
	if k, text, err := in.next(); err != nil || k != keyWheelDown || text != "12;8" {
		t.Fatalf("split packet: %v %q %v", k, text, err)
	}
	if _, err := in.r.Peek(len(packet)); err != nil {
		t.Fatal(err)
	}
	in.enqueue(keyText, "a")
	in.enqueue(keyText, "b")
	if got := in.consumeBufferedWheelRun(keyWheelDown, "12;8", 24); got != 0 {
		t.Fatalf("read past pending input: %d wheels", got)
	}
	for _, want := range []inputEvent{{keyText, "a"}, {keyText, "b"}, {keyWheelDown, "12;8"}} {
		if k, text, err := in.next(); err != nil || (inputEvent{k, text}) != want {
			t.Fatalf("event: %v %q %v; want %+v", k, text, err, want)
		}
	}
}

func TestBufferedWheelRunRespectsLimit(t *testing.T) {
	const packet = "\x1b[<65;12;8M"
	in := input{r: bufio.NewReader(strings.NewReader(strings.Repeat(packet, 4)))}
	k, text, err := in.next()
	if err != nil || k != keyWheelDown || text != "12;8" {
		t.Fatalf("first event: %v %q %v", k, text, err)
	}
	if got := in.consumeBufferedWheelRun(k, text, 1); got != 1 || in.r.Buffered() != 2*len(packet) {
		t.Fatalf("limit ignored: consumed=%d buffered=%d", got, in.r.Buffered())
	}
}

func TestTranscriptWheelRunLimit(t *testing.T) {
	for _, tc := range []struct {
		name string
		top  int
		key  key
		exit bool
		want int
	}{
		{"exit-after-first", 15, keyWheelDown, true, 0},
		{"exit-after-two", 14, keyWheelDown, true, 1},
		{"already-latest", 18, keyWheelDown, true, 0},
		{"keep-reader-open", 14, keyWheelDown, false, 24},
		{"up-does-not-exit", 1, keyWheelUp, true, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := transcriptView{top: tc.top, rows: make([]string, 23)}
			if got := v.wheelRunLimit(tc.key, 5, tc.exit); got != tc.want {
				t.Fatalf("limit=%d; want %d", got, tc.want)
			}
		})
	}
}

func TestTranscriptSameDirectionWheelState(t *testing.T) {
	rows := []string{"a", "中文", "e\u0301x", "abc", "你", "", "last"}
	const visible = 3
	for _, visual := range []bool{false, true} {
		for _, delta := range []int{-3, 3} {
			initial := transcriptView{rows: rows, top: 2, row: 1, preferred: 2, visual: visual, viewportDetached: true, messageActive: true}
			step, batch := initial, initial
			for range 3 {
				step.scrollViewport(delta, visible)
				clampTranscriptViewport(&step, visible)
			}
			batch.scrollViewport(3*delta, visible)
			clampTranscriptViewport(&batch, visible)
			if step.top != batch.top || step.row != batch.row || step.column != batch.column || step.preferred != batch.preferred || step.viewportDetached != batch.viewportDetached || step.messageActive != batch.messageActive {
				t.Fatalf("visual=%t delta=%d: step=%+v batch=%+v", visual, delta, step, batch)
			}
		}
	}
}

func BenchmarkBufferedWheelRun(b *testing.B) {
	const packet = "\x1b[<64;12;8M"
	burst := strings.Repeat(packet, 24)
	for _, coalesce := range []bool{false, true} {
		name := "DecodeEach"
		if coalesce {
			name = "Coalesce"
		}
		b.Run(name, func(b *testing.B) {
			var source strings.Reader
			in := input{r: bufio.NewReader(&source)}
			b.ReportAllocs()
			for b.Loop() {
				source.Reset(burst)
				in.r.Reset(&source)
				k, text, _ := in.nextRaw()
				if coalesce {
					in.consumeBufferedWheelRun(k, text, 23)
				} else {
					for range 23 {
						_, _, _ = in.nextRaw()
					}
				}
			}
		})
	}
}
