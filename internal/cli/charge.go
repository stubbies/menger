package cli

import (
	"io"
	"os"
	"syscall"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/ledger"
)

func charge(r request) error {
	f, e := os.OpenFile(r.flags["price"], os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return usage
	}
	defer f.Close()
	if s, e := f.Stat(); e != nil || !s.Mode().IsRegular() || s.Size() > 65536 {
		return usage
	}
	p, e := accounting.Parse(io.LimitReader(f, 65537))
	if e != nil {
		return usage
	}
	return ledger.Charge(r.ctx, r.db, r.flags["project"], r.flags["step"], p)
}
