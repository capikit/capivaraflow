package rolelink

import (
	"errors"
	"math"
	"net"
	"strings"
	"testing"
)

// Frames cross whole and in order; one too large to read is not sent, and
// the link goes on for the others.
func TestWireCarriesFramesAndRefusesWhatIsTooLarge(t *testing.T) {
	a, b := net.Pipe()
	wa, wb := NewWire(a), NewWire(b)
	defer wa.Close()
	defer wb.Close()
	got := make(chan Frame, 4)
	go func() {
		for {
			f, err := wb.Read()
			if err != nil {
				wb.Leave()
				wb.Leave() // twice is once
				return
			}
			got <- f
		}
	}()
	if err := wa.Send(Frame{Op: "run", Turn: "t1", ID: 7, Body: Body(map[string]int{"n": 1})}); err != nil {
		t.Fatal(err)
	}
	if f := <-got; f.Op != "run" || f.Turn != "t1" || f.ID != 7 || string(f.Body) != `{"n":1}` {
		t.Fatalf("frame: %+v", f)
	}
	huge := Frame{Op: "done", Body: Body(strings.Repeat("a", MaxFrame))}
	if err := wa.Send(huge); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("an oversized frame: %v", err)
	}
	if err := wa.Send(Frame{Op: "after", Err: "still here"}); err != nil {
		t.Fatal(err)
	}
	if f := <-got; f.Op != "after" || f.Err != "still here" {
		t.Fatalf("the frame after the refused one: %+v", f)
	}
	wa.Close()
	<-wb.Gone
}

func TestEncode(t *testing.T) {
	if b, err := Encode(map[string]any{"a": 1}); err != nil || string(b) != `{"a":1}` {
		t.Fatalf("%s %v", b, err)
	}
	if _, err := Encode(map[string]any{"x": math.NaN()}); err == nil || errors.Is(err, ErrTooLarge) {
		t.Fatalf("NaN: %v", err)
	}
	if _, err := Encode(strings.Repeat("a", MaxFrame)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}
	if Body(math.Inf(1)) != nil {
		t.Fatal("Body of what cannot be encoded")
	}
}

// A line that is not a frame ends the reading.
func TestReadRefusesWhatIsNotAFrame(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	go func() { b.Write([]byte("not json\n")); b.Close() }()
	if _, err := NewWire(a).Read(); err == nil {
		t.Fatal("a broken line was read as a frame")
	}
}
