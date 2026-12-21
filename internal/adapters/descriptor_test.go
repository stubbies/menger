package adapters

import "testing"

type fake struct{ d Descriptor }

func (f fake) Describe() Descriptor { return f.d }

func TestCapabilities(t *testing.T) {
	for _, a := range []Adapter{fake{Descriptor{Observed: Set(Duration)}}, fake{Descriptor{Controlled: Set(Cancel)}}} {
		d := a.Describe()
		if d.Observed.Supports(Duration) == d.Controlled.Supports(Cancel) || d.Observed.Supports(Tokens) || d.Controlled.Supports(128) || Set(0).Supports(Duration) {
			t.Fatal(d)
		}
		d.Observed = 255
		if a.Describe().Observed == 255 {
			t.Fatal("mutated adapter")
		}
	}
}
