package mgr

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChooseKeys(t *testing.T) {
	InitColor(false, 8)
	items := []Item{{Label: "Tunnels"}, {Label: "New tunnel", Key: "n"}, {Label: "Exit", Key: "q"}}
	head := func(w io.Writer) {}
	for _, c := range []struct {
		in       string
		idx, sel int
		key      string
	}{
		{"\r", 0, 0, "enter"},
		{"\x1b[B", -1, 1, "move"}, // down arrow moves, does not pick
		{"\x1b[A", -1, 2, "move"}, // up from 0 wraps to the last row
		{"n", 1, 1, "n"},          // hotkey picks and selects
		{"Q", 2, 2, "Q"},          // hotkeys ignore case
		{"1", 0, 0, "1"},          // a number picks a row without a hotkey
		{"2", -1, 0, "2"},         // ...but not one that has its own hotkey
		{"x", -1, 0, "x"},         // unknown keys go back to the caller
		{"\x1b", -1, 0, "esc"},
		{"", -1, 0, "eof"},
	} {
		restore := feed(c.in)
		sel := 0
		var idx int
		var key string
		capture(t, func() { idx, key = Choose(head, items, &sel, nil, 0) })
		restore()
		if idx != c.idx || key != c.key || sel != c.sel {
			t.Errorf("%q: got idx=%d key=%q sel=%d, want %d %q %d", c.in, idx, key, sel, c.idx, c.key, c.sel)
		}
	}
}

func TestChooseDrawsSelection(t *testing.T) {
	InitColor(false, 8)
	t.Setenv("COLUMNS", "100")
	restore := feed("\r")
	defer restore()
	sel := 1
	out := capture(t, func() {
		Choose(func(w io.Writer) {}, []Item{{Label: "A", Desc: "first"}, {Label: "Bee", Desc: "second"}}, &sel, []string{"⏎", "open"}, 0)
	})
	// the drawn key is the one Choose acts on: hotkey, else number unless a hotkey owns it
	its := []Item{{Label: "a"}, {Label: "b", Key: "x"}, {Label: "c", Key: "1"}, {Label: "d"}, {Label: "e", Key: "esc"}}
	for i, want := range []string{"", "x", "1", "4", ""} {
		if got := itemKey(its, i); got != want {
			t.Errorf("itemKey(%d) = %q, want %q", i, got, want)
		}
	}
	if a, b := p2NewKey(), p2NewKey(); len(a) != 40 || a == b {
		t.Errorf("p2NewKey not a fresh 40-char key: %q %q", a, b)
	}
	if !strings.Contains(out, "▸ [2]  Bee   second") || !strings.Contains(out, "   1   A     first") || !strings.Contains(out, "⏎ open") {
		t.Errorf("selection drawing wrong:\n%s", out)
	}
}

func TestGradAndSpark(t *testing.T) {
	InitColor(false, 8)
	if Grad("ab", 0) != "ab" {
		t.Error("colour-off Grad must be plain")
	}
	if s := Spark([]float64{0, 5, 10}, 5); s != "▁▁▁▄█" {
		t.Errorf("Spark = %q", s)
	}
	InitColor(true, 24)
	defer InitColor(false, 8)
	g := Grad("ab", 2)
	if !strings.HasPrefix(g, "\x1b[38;2;139;124;255ma") || !strings.Contains(g, "\x1b[38;2;56;189;248mb") {
		t.Errorf("gradient ends wrong: %q", g)
	}
	if StripANSI(Grad("█ █", 3)) != "█ █" {
		t.Error("Grad must keep the text")
	}
}

func TestGraphRows(t *testing.T) {
	InitColor(false, 8)
	out := capture(t, func() {
		Graph(Stdout, []float64{0, 4, 8}, 3, 2, "", func(v float64) string { return "8" })
	})
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "  █") || !strings.HasSuffix(lines[1], " ██") {
		t.Errorf("graph wrong:\n%q", out)
	}
}

func TestBox(t *testing.T) {
	InitColor(false, 8)
	out := capture(t, func() { Box(Stdout, "Token", "rift1:abc", "hint") })
	want := "  ╭─ Token ───╮\n  │ rift1:abc │\n  │ hint      │\n  ╰───────────╯\n"
	if out != want {
		t.Errorf("box =\n%s\nwant\n%s", out, want)
	}
}

// j/k move the cursor unless an item uses the letter (the tunnel page's k = New key).
func TestChooseViKeysYieldToHotkeys(t *testing.T) {
	InitColor(false, 8)
	for _, c := range []struct {
		items    []Item
		in       string
		idx, sel int
	}{
		{[]Item{{Label: "A"}, {Label: "B"}}, "j", -1, 1},
		{[]Item{{Label: "A"}, {Label: "New key", Key: "k"}}, "k", 1, 1},
	} {
		restore := feed(c.in)
		sel := 0
		var idx int
		capture(t, func() { idx, _ = Choose(func(io.Writer) {}, c.items, &sel, nil, 0) })
		restore()
		if idx != c.idx || sel != c.sel {
			t.Errorf("%q: got idx=%d sel=%d, want %d %d", c.in, idx, sel, c.idx, c.sel)
		}
	}
}

// A screen can render zero items (an empty view, an ops menu gated out by the
// credential): the movement math used to be %len(items) — a modulo by zero
// panic on the first up/down (debug round 3, 2026-11-23). The empty state
// renders, up/down return without touching sel, and any key returns.
func TestChooseZeroItems(t *testing.T) {
	InitColor(false, 8)
	t.Setenv("COLUMNS", "100")
	for _, c := range []struct{ in, key string }{
		{"\x1b[B", "move"}, // down must not panic
		{"\x1b[A", "move"},
		{"j", "move"},
		{"k", "move"},
		{"\r", "enter"},
		{"q", "q"},
		{"1", "1"}, // a number with no row to pick
		{"", "eof"},
	} {
		restore := feed(c.in)
		sel := 0
		var idx int
		var key string
		out := capture(t, func() { idx, key = Choose(func(io.Writer) {}, nil, &sel, nil, 0) })
		restore()
		if idx != -1 || key != c.key || sel != 0 {
			t.Errorf("%q: got idx=%d key=%q sel=%d, want -1 %q 0", c.in, idx, key, sel, c.key)
		}
		if !strings.Contains(out, "Nothing here yet") {
			t.Errorf("%q: empty state not drawn:\n%s", c.in, out)
		}
	}
}

// RIFT_COLORS is the explicit knob: it beats detection (debug round 3,
// 2026-11-23 — COLORTERM was checked first, so RIFT_COLORS=8 could not
// downforce a truecolor terminal).
func TestColorTierFromEnv(t *testing.T) {
	t.Setenv("TERM", "dumb")
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("RIFT_COLORS", "8")
	if got := colorTierFromEnv(); got != 8 {
		t.Errorf("RIFT_COLORS=8 under COLORTERM=truecolor = %d, want 8", got)
	}
	t.Setenv("RIFT_COLORS", "24")
	if got := colorTierFromEnv(); got != 24 {
		t.Errorf("RIFT_COLORS=24 = %d, want 24", got)
	}
	if err := os.Unsetenv("RIFT_COLORS"); err != nil {
		t.Fatal(err)
	}
	if got := colorTierFromEnv(); got != 24 {
		t.Errorf("COLORTERM=truecolor alone = %d, want 24 (detection still works)", got)
	}
	t.Setenv("RIFT_COLORS", "16") // not one of the tiers: falls through to detection
	if got := colorTierFromEnv(); got != 24 {
		t.Errorf("RIFT_COLORS=16 must fall through to COLORTERM = %d, want 24", got)
	}
}

func TestFrameSyncAndDedup(t *testing.T) {
	oldTTY := IsTTY
	IsTTY = true
	resetFrame()
	t.Cleanup(func() {
		IsTTY = oldTTY
		resetFrame()
	})

	var buf bytes.Buffer
	buf.WriteString("line1\nline2\n")
	out1 := capture(t, func() { Frame(&buf) })
	if !strings.HasPrefix(out1, "\x1b[?2026h\x1b[?25l\x1b[H") || !strings.HasSuffix(out1, "\x1b[J\x1b[?2026l") {
		t.Fatalf("Frame missing synchronized output / hidden cursor wrapper: %q", out1)
	}
	if !strings.Contains(out1, "line1\x1b[K\nline2\x1b[K\n") {
		t.Fatalf("Frame missing erase-to-EOL: %q", out1)
	}
	if strings.Contains(out1, "\x1b[2J") {
		t.Fatalf("Frame must not emit scrollback-pushing 2J: %q", out1)
	}

	// Identical second frame writes zero bytes.
	out2 := capture(t, func() { Frame(&buf) })
	if out2 != "" {
		t.Fatalf("identical Frame wrote %q, want empty", out2)
	}

	// ClearScreen uses in-place H+J (no 2J) and resets the cache.
	clr := capture(t, func() { ClearScreen() })
	if clr != "\x1b[H\x1b[J" {
		t.Fatalf("ClearScreen = %q, want \\x1b[H\\x1b[J", clr)
	}
	out3 := capture(t, func() { Frame(&buf) })
	if out3 != out1 {
		t.Fatalf("Frame after ClearScreen did not redraw: %q", out3)
	}
}

func TestTunnelsScreenNoClearOnTickOrMove(t *testing.T) {
	dir := homeTestHost(t)
	t.Setenv("COLUMNS", "120")
	if err := os.WriteFile(filepath.Join(dir, "alpha.yml"), []byte("role: server\ncarrier: auto\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tok := MakeToken("auto", "198.51.100.1", "testkey12345", "/api/1", "", "", "", "", "d=tcp:12345")
	if err := os.WriteFile(filepath.Join(dir, "alpha.token"), []byte(tok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alpha.trimmed"), []byte("gue-ipip\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTTY := IsTTY
	IsTTY = true
	resetFrame()
	t.Cleanup(func() {
		IsTTY = oldTTY
		resetFrame()
	})
	oldActive := p1IsActive
	p1IsActive = func(string) bool { return false }
	t.Cleanup(func() { p1IsActive = oldActive })

	restore := feed("\x1b[B\x1b") // move, then esc
	defer restore()
	out := capture(t, func() { tunnelsScreen() })
	if strings.Contains(out, "\x1b[2J") {
		t.Fatalf("tunnelsScreen emitted \\x1b[2J: %q", out)
	}
	if got := strings.Count(out, "\x1b[H\x1b[J\x1b[?2026h"); got != 1 {
		t.Fatalf("expected exactly 1 entry ClearScreen before first Frame, got %d in %q", got, out)
	}
	if !strings.Contains(out, "gue-ipip") {
		t.Errorf("expected trimmed carrier label gue-ipip in tunnelsScreen:\n%s", out)
	}
}
