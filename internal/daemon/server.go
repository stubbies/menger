// Package daemon exposes read-only, one-request connections on a private socket.
package daemon

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/stubbies/menger/internal/ledger"
)

const Socket = "menger.sock"

type query struct {
	Op      string `json:"op"`
	Project string `json:"project_id"`
	After   int64  `json:"after"`
	Limit   int    `json:"limit"`
}

func handle(ctx context.Context, conn net.Conn, db *sql.DB) {
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if conn.SetDeadline(deadline) != nil {
		return
	}
	line, e := bufio.NewReaderSize(conn, 4096).ReadSlice('\n')
	if e != nil {
		return
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var q query
	enc := json.NewEncoder(conn)
	if dec.Decode(&q) == nil && dec.Decode(new(any)) == io.EOF {
		switch q.Op {
		case "status":
			_ = enc.Encode(map[string]string{"status": "ready"})
			return
		case "history":
			if q.Limit == 0 {
				q.Limit = 50
			}
			page, e := ledger.History(ctx, db, q.Project, q.After, q.Limit)
			if e == nil {
				_ = enc.Encode(page)
				return
			}
		}
	}
	_ = enc.Encode(map[string]string{"error": "invalid_request"})
}

func safe(info os.FileInfo, kind os.FileMode) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && info.Mode().Type() == kind && info.Mode().Perm()&0077 == 0
}

func Serve(ctx context.Context, db *sql.DB, dir string, ready func()) error {
	info, e := os.Lstat(dir)
	if e != nil || !safe(info, os.ModeDir) {
		return os.ErrPermission
	}
	// A cooperating second daemon cannot race stale socket replacement.
	lock, e := os.OpenFile(filepath.Join(dir, "daemon.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if info, e = lock.Stat(); e != nil || !safe(info, 0) {
		return os.ErrPermission
	}
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return e
	}
	path := filepath.Join(dir, Socket)
	if info, e = os.Lstat(path); e == nil {
		if !safe(info, os.ModeSocket) {
			return os.ErrPermission
		}
		conn, err := net.DialTimeout("unix", path, 100*time.Millisecond)
		if err == nil {
			conn.Close()
			return os.ErrExist
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return err
		}
		if e = os.Remove(path); e != nil {
			return e
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	ln, e := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if e != nil {
		return e
	}
	defer ln.Close()
	if e = os.Chmod(path, 0600); e != nil {
		return e
	}
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, 8)
	if ready != nil {
		ready()
	}
	for {
		c, e := ln.AcceptUnix()
		if e != nil {
			if ctx.Err() != nil {
				return nil
			}
			return e
		}
		select {
		case slots <- struct{}{}:
			wg.Go(func() { defer func() { <-slots }(); handle(ctx, c, db) })
		default:
			c.Close()
		}
	}
}
