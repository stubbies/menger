package accounting

import (
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"regexp"
	"time"

	"github.com/stubbies/menger/internal/observation"
)

var Invalid = errors.New("invalid pricing evidence")
var currency = regexp.MustCompile("^[A-Z]{3}$")

type Price struct {
	Version     int    `json:"version"`
	Source      string `json:"source"`
	Currency    string `json:"currency"`
	Category    string `json:"category"`
	From        string `json:"from"`
	Until       string `json:"until"`
	Unit        string `json:"unit"`
	Micros      *int64 `json:"micros"`
	Units       *int64 `json:"units,omitempty"`
	Denominator *int64 `json:"denominator,omitempty"`
}

func Parse(r io.Reader) (Price, error) {
	var p Price
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF {
		return p, Invalid
	}
	if p.Version != 1 || p.Source == "" || len(p.Source) > 128 || !currency.MatchString(p.Currency) || p.Micros == nil || *p.Micros < 0 {
		return p, Invalid
	}
	for _, stamp := range []*string{&p.From, &p.Until} {
		t, e := time.Parse(time.RFC3339, *stamp)
		if e != nil {
			return p, Invalid
		}
		*stamp = t.UTC().Format(time.RFC3339Nano)
	}
	return p, nil
}

// Scale rounds half up to whole millionths without intermediate overflow.
func scale(rate, n, den int64) (*int64, error) {
	if n < 0 || den <= 0 || rate < 0 {
		return nil, Invalid
	}
	v := new(big.Int).Mul(big.NewInt(rate), big.NewInt(n))
	v.Add(v, big.NewInt(den/2))
	v.Quo(v, big.NewInt(den))
	if !v.IsInt64() {
		return nil, Invalid
	}
	a := v.Int64()
	return &a, nil
}

func (p Price) Amount(at string, t observation.Totals) (*int64, error) {
	start, a := time.Parse(time.RFC3339, p.From)
	end, b := time.Parse(time.RFC3339, p.Until)
	stamp, c := time.Parse(time.RFC3339, at)
	if a != nil || b != nil || c != nil || stamp.Before(start) || !stamp.Before(end) || p.Micros == nil || *p.Micros < 0 {
		return nil, Invalid
	}
	switch p.Category {
	case "allocated":
		return p.Allocation(0)
	case "actual":
		if p.Unit != "step" {
			return nil, Invalid
		}
	case "estimated", "hypothetical":
	default:
		return nil, Invalid
	}
	if p.Units != nil || p.Denominator != nil {
		return nil, Invalid
	}
	if p.Unit == "step" {
		return p.Micros, nil
	}
	if p.Unit != "per_million_tokens" {
		return nil, Invalid
	}
	if t.Incomplete || t.Samples == 0 || t.Seen[0] != t.Samples || t.Seen[2] != t.Samples || t.Values[0] == nil || t.Values[2] == nil {
		return nil, nil
	}
	n := *t.Values[0] + *t.Values[2]
	return scale(*p.Micros, n, 1000000)
}

// Allocation uses the difference of rounded cumulative amounts, so a fully
// covered period reconciles exactly to its price even for indivisible amounts.
func (p Price) Allocation(prior int64) (*int64, error) {
	if p.Unit != "quota" || p.Units == nil || *p.Units < 0 || prior < 0 {
		return nil, Invalid
	}
	if p.Denominator == nil || *p.Denominator == 0 {
		return nil, nil
	}
	d := *p.Denominator
	if d < prior || *p.Units > d-prior {
		return nil, Invalid
	}
	first, e := scale(*p.Micros, prior, d)
	if e != nil {
		return nil, e
	}
	last, e := scale(*p.Micros, prior+*p.Units, d)
	if e != nil {
		return nil, e
	}
	*last -= *first
	return last, nil
}
