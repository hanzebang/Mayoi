package main

import (
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// writePNG writes a w×h image, half of it transparent.
func writePNG(t testing.TB, path string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w / 2 {
			img.Set(x, y, color.NRGBA{200, 60, 40, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

const testSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="32" viewBox="0 0 64 32"><rect width="64" height="32" fill="#36c"/></svg>
`

// until settles until ok, failing after as long as settle waits: what
// it waits for comes after the work a slow machine runs slowly, as a
// host's over the network.
func (hs *harness) until(what string, ok func() bool) {
	hs.t.Helper()
	deadline := time.Now().Add(settleTimeout)
	for !ok() {
		if time.Now().After(deadline) {
			hs.t.Fatalf("timed out waiting for %s: %q", what, hs.tt.Texts())
		}
		hs.settle()
	}
}

func TestImageOpensInAViewer(t *testing.T) {
	hs := newHarness(t, true)
	a, tt := hs.a, hs.tt
	path := hs.path("art.png")
	writePNG(t, path, 40, 30)
	a.openFile(path, true)
	hs.until("the picture", func() bool { v := a.activeViewer(); return v != nil && v.src != nil })
	v := a.activeTab().view
	if a.activeEditor() != nil || len(a.docs) != 0 || v.w != 40 || v.h != 30 {
		t.Fatalf("editor %v, %d docs, picture %v×%v", a.activeEditor(), len(a.docs), v.w, v.h)
	}
	for _, s := range []string{"40 × 30", "100%", "art.png"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	hs.shot("30-image")
	// Opening it again shows the same tab.
	a.openFile(path, true)
	if n := len(a.column().tabs); n != 1 {
		t.Fatalf("%d tabs", n)
	}

	// Window zoom leaves the picture's own zoom and base font size alone.
	size := a.settings.FontSize
	a.run("view.zoomIn")
	hs.settle()
	if a.settings.ZoomLevel != 1 || v.zoom != 0 || a.settings.FontSize != size {
		t.Fatalf("window zoom %v, picture zoom %v, font %v", a.settings.ZoomLevel, v.zoom, a.settings.FontSize)
	}
	a.run("view.zoomReset")
	// Image commands zoom only the picture.
	a.run("image.zoomIn")
	hs.settle()
	if v.zoom != 1.5 || a.settings.FontSize != size || !tt.HasText("150%") {
		t.Fatalf("zoom %v, font size %v", v.zoom, a.settings.FontSize)
	}
	a.run("image.zoomOut")
	a.run("image.zoomOut")
	if v.zoom != 2.0/3 {
		t.Fatalf("zoomed out to %v", v.zoom)
	}
	a.run("image.zoomReset")
	if v.zoom != 0 {
		t.Fatalf("reset to %v", v.zoom)
	}

	// Scrolling with Cmd held zooms around the pointer, and dragging moves
	// the picture once it is larger than the pane.
	box, ok := tt.Find("Image art.png")
	if !ok {
		t.Fatal("no pane")
	}
	cx, cy := box.X+box.W/2, box.Y+box.H/2
	// (The tester's scrolling has no modifiers: the event goes straight.)
	for range 20 {
		a.viewerInput(v, ui.InputEvent{Kind: ui.InputScroll, Mods: ui.Cmd, X: box.W/2 + 30, Y: box.H / 2, DY: -100, Precise: true})
	}
	hs.settle()
	if v.zoom <= 4 || v.panX >= 0 {
		t.Fatalf("scrolled to zoom %v, pan %v", v.zoom, v.panX)
	}
	// Scrolling that coasts on with Cmd pressed meanwhile moves it.
	z0, y0 := v.zoom, v.panY
	a.viewerInput(v, ui.InputEvent{Kind: ui.InputScroll, Mods: ui.Cmd, X: box.W / 2, Y: box.H / 2, DY: 10, Precise: true, Momentum: true})
	if v.zoom != z0 || v.panY >= y0 {
		t.Fatalf("coasting zoomed %v to %v, moved %v to %v", z0, v.zoom, y0, v.panY)
	}
	x0 := v.panX
	hs.drag(cx, cy, cx+80, cy)
	if v.panX <= x0 {
		t.Fatalf("dragged from %v to %v", x0, v.panX)
	}
	// Editing commands leave the picture be.
	a.run("sel.comment")
	a.run("edit.find")
	hs.settle()
	if a.activeTab().view != v || len(a.docs) != 0 {
		t.Fatal("an editing command changed the tab")
	}
}

func TestOtherBinaryFilesStillRefuse(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	os.WriteFile(hs.path("blob.bin"), []byte("a\x00b"), 0o644)
	os.WriteFile(hs.path("broken.png"), []byte("not a png"), 0o644)
	a.openFile(hs.path("blob.bin"), true)
	hs.settle()
	if d := a.activeEditor(); d.sync != syncLoadFailed || d.loadErr != errBinary || hs.tt.HasText("Try Again") || len(a.column().tabs) != 1 {
		t.Fatal("binary file did not keep its failed tab and retry action")
	}
	// An image that does not decode says why in its tab.
	a.openFile(hs.path("broken.png"), true)
	hs.until("the error", func() bool { return a.activeViewer().loaded })
	if v := a.activeViewer(); v.src != nil || v.err == "" || !hs.tt.HasText("Cannot show broken.png: "+v.err) {
		t.Fatalf("err %q, texts %q", v.err, hs.tt.Texts())
	}
}

func TestLongLineRefuses(t *testing.T) {
	line := strings.Repeat("x", maxLineBytes)
	for _, c := range []struct {
		data string
		long bool
	}{
		{"", false},
		{line, false},
		{line + "\n" + line, false},
		{line + "x", true},
		{"a\n" + line + "x\nb", true},
		{line + "\n" + line + "x", true},
	} {
		if got := hasLongLine([]byte(c.data)); got != c.long {
			t.Errorf("%d bytes: long %v", len(c.data), got)
		}
	}
	hs := newHarness(t, true)
	a := hs.a
	os.WriteFile(hs.path("index.js.map"), []byte(line+"x"), 0o644)
	a.openFile(hs.path("index.js.map"), true)
	hs.settle()
	if d := a.activeEditor(); d.sync != syncLoadFailed || d.loadErr != errLongLine || hs.tt.HasText("Try Again") || len(a.column().tabs) != 1 {
		t.Fatal("long line did not keep its failed tab and retry action")
	}
}

func TestImageFollowsTheDisk(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	path := hs.path("art.png")
	writePNG(t, path, 40, 30)
	a.openFile(path, true)
	hs.until("the picture", func() bool { return a.activeViewer().src != nil })
	v := a.activeViewer()
	writePNG(t, path, 80, 20)
	hs.until("the new picture", func() bool { return v.w == 80 && v.h == 20 })
	os.Remove(path)
	hs.until("the file gone", func() bool { return v.diskGone })
	if !hs.tt.HasText("Deleted on disk") {
		t.Error("the status bar does not say the file is gone")
	}
}

func TestImageTabsMoveAndRestore(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	path := hs.path("art.png")
	writePNG(t, path, 40, 30)
	a.openFile(hs.path("main.go"), true)
	a.openFile(path, true)
	hs.until("the picture", func() bool { return a.activeViewer().src != nil })
	// Split: the picture in both columns, each with its own zoom.
	a.run("view.splitRight")
	hs.settle()
	if len(a.cols) != 2 || a.cols[1].tab().view == nil || a.cols[1].tab().view == a.cols[0].tab().view || a.cols[1].tab().view.src == nil {
		t.Fatalf("%d columns", len(a.cols))
	}
	a.run("image.zoomIn")
	if a.cols[0].tab().view.zoom != 0 {
		t.Error("zooming one column zoomed the other")
	}
	// Moved where the picture shows already, the tab goes.
	a.run("view.moveTabPrev")
	hs.settle()
	if len(a.cols) != 1 || len(a.cols[0].tabs) != 2 || a.activeViewer() == nil {
		t.Fatalf("%d columns, %d tabs", len(a.cols), len(a.cols[0].tabs))
	}
	if got := a.window.Columns[0].Tabs; len(got) != 2 || got[1].File != path {
		t.Fatalf("remembered %+v", got)
	}

	// The next start opens it again.
	b := newApp(&fakeHost{folder: hs.root}, a.settings, a.window)
	t.Cleanup(b.shutdown)
	tt := ui.NewTester(b.view, 1200, 760)
	deadline := time.Now().Add(settleTimeout)
	for (b.activeViewer() == nil || b.activeViewer().src == nil) && time.Now().Before(deadline) {
		step(tt)
		time.Sleep(5 * time.Millisecond)
	}
	if v := b.activeViewer(); v == nil || v.src == nil || v.path != path {
		t.Fatalf("restored %v", b.activeTab())
	}
	// Closing it leaves nothing behind.
	b.run("file.close")
	if len(b.column().tabs) != 1 || b.activeTab().ed == nil {
		t.Fatalf("%d tabs after closing", len(b.column().tabs))
	}
}

// TestSVGPreviewDrawsText checks the preview of an SVG draws its text, as
// issue #198 found it did not.
func TestSVGPreviewDrawsText(t *testing.T) {
	hs := newHarness(t, true)
	a, tt := hs.a, hs.tt
	path := hs.path("text.svg")
	os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="320" height="100">
  <rect width="320" height="100" fill="white"/>
  <text x="16" y="55" font-size="24" fill="black">中文 Hello</text>
</svg>
`), 0o644)
	a.openFile(path, true)
	hs.settle()
	a.run("view.togglePreview")
	d := a.activeEditor()
	hs.until("the preview", func() bool { return d.preview != nil && d.preview.src != nil })
	hs.settle()
	box, ok := tt.Find("Preview text.svg")
	if !ok {
		t.Fatal("no pane")
	}
	v := d.preview
	at := v.place(v.paneW, v.paneH)
	img := tt.Image()
	// Within the picture, clear of its edges, only the text is dark.
	dark := 0
	for y := int(box.Y+at.Y) + 2; y < int(box.Y+at.Y+at.H)-2; y++ {
		for x := int(box.X+at.X) + 2; x < int(box.X+at.X+at.W)-2; x++ {
			if c := img.RGBAAt(x, y); c.R < 100 && c.G < 100 && c.B < 100 {
				dark++
			}
		}
	}
	if dark < 50 {
		t.Fatalf("the picture %+v shows %d dark pixels of text", at, dark)
	}
}

func TestSVGPreview(t *testing.T) {
	hs := newHarness(t, true)
	a, tt := hs.a, hs.tt
	path := hs.path("logo.svg")
	os.WriteFile(path, []byte(testSVG), 0o644)
	a.openFile(path, true)
	hs.settle()
	d := a.activeEditor()
	if d == nil || d.preview != nil || !tt.HasText("Show Preview (⇧⌘V)") {
		t.Fatalf("not opened as text: %v", d)
	}
	if err := tt.Click("Show Preview (⇧⌘V)"); err != nil {
		t.Fatal(err)
	}
	hs.until("the preview", func() bool { return d.preview != nil && d.preview.src != nil })
	v := d.preview
	if v.w != 64 || v.h != 32 || !tt.HasText("64 × 32") || !tt.HasText("Show Source (⇧⌘V)") {
		t.Fatalf("preview %v×%v, texts %q", v.w, v.h, tt.Texts())
	}
	hs.shot("31-svg-preview")
	if got := a.window.Columns[0].Tabs[0]; !got.Preview {
		t.Errorf("preview not remembered: %+v", got)
	}
	a.run("image.zoomIn")
	if v.zoom != 1.5 {
		t.Fatalf("zoom %v", v.zoom)
	}
	a.run("image.zoomReset")

	// Pinching zooms around the pointer, as far as the picture zooms.
	box, ok := tt.Find("Preview logo.svg")
	if !ok {
		t.Fatal("no pane")
	}
	tt.Pinch(box.X+box.W/2, box.Y+box.H/2, 2)
	hs.settle()
	if v.zoom != 2 {
		t.Fatalf("pinched to %v", v.zoom)
	}
	// Larger than the pane, the point under the pointer stays there.
	v.zoomBy(0)
	v.zoomAt(24, box.W/2, box.H/2, v.paneW, v.paneH)
	px, py := box.W/2+20, box.H/2+10
	before := v.place(v.paneW, v.paneH)
	tt.Pinch(box.X+px, box.Y+py, 1.25)
	hs.settle()
	after := v.place(v.paneW, v.paneH)
	if v.zoom != 30 ||
		math.Abs(float64((px-after.X)-1.25*(px-before.X))) > 0.5 || math.Abs(float64((py-after.Y)-1.25*(py-before.Y))) > 0.5 {
		t.Fatalf("pinched to %v, %+v to %+v", v.zoom, before, after)
	}
	tt.Pinch(box.X+px, box.Y+py, 1e6)
	hs.settle()
	if v.zoom != v.maxScale() {
		t.Fatalf("pinched in to %v, past %v", v.zoom, v.maxScale())
	}
	tt.Pinch(box.X+px, box.Y+py, 1e-6)
	hs.settle()
	if v.zoom != zoomSteps[0] {
		t.Fatalf("pinched out to %v", v.zoom)
	}
	a.run("image.zoomReset")

	// The preview follows the text, saved or not.
	snap := d.buf.Snapshot()
	at := strings.Index(snap.String(), `width="64"`)
	d.edit(d.sel, textEdit{at, at + len(`width="64"`), `width="96"`})
	hs.until("the edit", func() bool { return v.w == 96 })
	// Text that does not parse keeps the picture, saying what is wrong.
	d.edit(d.sel, textEdit{0, 1, "x"})
	hs.until("the error", func() bool { return v.err != "" })
	if v.src == nil || !tt.HasText(v.err) {
		t.Fatalf("picture %v, error %q shown %v", v.src, v.err, tt.HasText(v.err))
	}
	d.edit(d.sel, textEdit{0, 1, "<"})
	hs.until("the fix", func() bool { return v.err == "" })

	// Editing commands show the text again.
	text := d.buf.Snapshot().String()
	a.run("sel.comment")
	hs.settle()
	if d.preview != nil || !tt.HasText("Show Preview (⇧⌘V)") {
		t.Fatal("still previewing after an edit")
	}
	if got := a.window.Columns[0].Tabs[0]; got.Preview {
		t.Errorf("preview still remembered: %+v", got)
	}
	// The comment wraps the line, and toggling it again restores the SVG.
	if got, want := d.buf.Snapshot().String(), "<!-- "+strings.TrimSuffix(text, "\n")+" -->\n"; got != want {
		t.Fatalf("commented to %q, want %q", got, want)
	}
	a.run("sel.comment")
	hs.settle()
	if got := d.buf.Snapshot().String(); got != text {
		t.Fatalf("uncommented to %q, want %q", got, text)
	}
	a.run("view.togglePreview")
	hs.settle()
	if d.preview == nil {
		t.Fatal("⇧⌘V did not show the preview")
	}

	// The next start shows it as it was.
	a.saveAll()
	b := newApp(&fakeHost{folder: hs.root}, a.settings, a.window)
	t.Cleanup(b.shutdown)
	bt := ui.NewTester(b.view, 1200, 760)
	restored := func() bool {
		e := b.activeEditor()
		return e != nil && e.preview != nil && e.preview.src != nil
	}
	deadline := time.Now().Add(settleTimeout)
	for !restored() && time.Now().Before(deadline) {
		step(bt)
		time.Sleep(5 * time.Millisecond)
	}
	if e := b.activeEditor(); e == nil || e.preview == nil || e.preview.src == nil {
		t.Fatalf("restored %v", b.activeTab())
	}
}

func writeGIF(t testing.TB, path string, w, h int, colors []color.RGBA, delay, loopCount int) {
	t.Helper()
	g := &gif.GIF{
		LoopCount: loopCount,
		Config:    image.Config{Width: w, Height: h},
	}
	for _, c := range colors {
		pal := color.Palette{color.Transparent, c}
		img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for i := range img.Pix {
			img.Pix[i] = 1
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, delay)
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := gif.EncodeAll(f, g); err != nil {
		t.Fatal(err)
	}
}

func TestAnimatedGIFPlaysInViewer(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	path := hs.path("anim.gif")
	writeGIF(t, path, 40, 30, []color.RGBA{
		{220, 40, 40, 255},
		{40, 200, 80, 255},
	}, 3, 0)
	a.openFile(path, true)
	hs.until("the gif", func() bool { v := a.activeViewer(); return v != nil && v.anim != nil })
	v := a.activeViewer()
	if len(v.anim.frames) != 2 || v.w != 40 || v.h != 30 {
		t.Fatalf("got %d frames %v×%v", len(v.anim.frames), v.w, v.h)
	}
	hs.until("frame 1", func() bool { return v.animFrame == 1 && v.src == v.anim.frames[1].bitmap })
	hs.until("loop to frame 0", func() bool { return v.animFrame == 0 && v.src == v.anim.frames[0].bitmap })

	// Splitting shares the decoded frames and animates independently.
	a.run("view.splitRight")
	hs.settle()
	v2 := a.cols[1].tab().view
	if v2 == nil || v2.anim != v.anim {
		t.Fatalf("split viewer did not share decoded frames")
	}

	// Closing the tab stops its animation timer.
	a.run("file.close")
	if v2.animTimer != nil {
		t.Fatal("closing tab left animation timer running")
	}
}

func TestAnimatedGIFOneShotAndStatic(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a

	once := hs.path("once.gif")
	writeGIF(t, once, 24, 24, []color.RGBA{
		{200, 50, 50, 255},
		{50, 50, 200, 255},
	}, 2, -1)
	a.openFile(once, true)
	hs.until("one-shot done", func() bool {
		v := a.activeViewer()
		return v != nil && v.animDone
	})
	v := a.activeViewer()
	if v.animFrame != 1 || v.animTimer != nil {
		t.Fatalf("one-shot ended at frame %d, timer %v", v.animFrame, v.animTimer)
	}

	still := hs.path("still.gif")
	writeGIF(t, still, 24, 24, []color.RGBA{{100, 120, 140, 255}}, 10, 0)
	a.openFile(still, true)
	hs.until("static gif", func() bool {
		v := a.activeViewer()
		return v != nil && v.path == still && v.src != nil
	})
	if v := a.activeViewer(); v.anim != nil {
		t.Fatal("single-frame gif should not allocate animation state")
	}
}
