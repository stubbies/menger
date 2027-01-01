package cli

import (
	"os"
	"testing"
	"time"
)

// Simulate a client that stops reading while a reply is being written.
func TestCloseStalledMCPPipe(t *testing.T) {
	r, w, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	defer w.Close()
	p, e := responsePipe(w)
	if e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() {
		_, e := p.Write(make([]byte, 4<<20))
		done <- e
	}()
	// Wait until the writer has filled at least part of the pipe.
	if e = r.SetReadDeadline(time.Now().Add(time.Second)); e != nil {
		t.Fatal(e)
	}
	if _, e = r.Read(make([]byte, 1)); e != nil {
		t.Fatal(e)
	}
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	select {
	case e := <-done:
		if e == nil {
			t.Fatal("unexpected completed write")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked on stalled client")
	}
}
