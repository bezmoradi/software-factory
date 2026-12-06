package agenthost

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/session"
	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	frontConns      = 128
	frontHeaderFor  = 10 * time.Second
	frontHeaderSize = 8 << 10
)

type EgressFront struct {
	proxy string
	pass  *BoxPass
	log   shared.Logger
	slots chan struct{}
}

func NewEgressFront(proxy string, pass *BoxPass, logger shared.Logger) *EgressFront {
	if logger == nil {
		logger = quiet{}
	}
	return &EgressFront{proxy: proxy, pass: pass, log: logger, slots: make(chan struct{}, frontConns)}
}

func ListenEgressFront() (net.Listener, error) {
	return net.Listen("tcp", session.EgressFrontAt)
}

func (f *EgressFront) Serve(ctx context.Context, ln net.Listener) error {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case f.slots <- struct{}{}:
			go func() {
				defer func() { <-f.slots }()
				f.serve(c)
			}()
		default:
			f.answer(c, http.StatusServiceUnavailable, "busy")
			_ = c.Close()
		}
	}
}

func (f *EgressFront) answer(c net.Conn, status int, word string) {
	_ = c.SetWriteDeadline(time.Now().Add(time.Second))
	body := word + "\n"
	_, _ = fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", status, http.StatusText(status), len(body), body)
}

func cleanAuthority(target string) bool {
	host, port, err := net.SplitHostPort(target)
	if err != nil || host == "" || port == "" || len(target) > 300 {
		return false
	}
	return !strings.ContainsFunc(target, func(r rune) bool { return r <= ' ' || r == 0x7f })
}

func (f *EgressFront) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.SetReadDeadline(time.Now().Add(frontHeaderFor))
	br := bufio.NewReader(io.LimitReader(c, frontHeaderSize))
	req, err := http.ReadRequest(br)
	if err != nil {
		f.answer(c, http.StatusBadRequest, "bad_request")
		return
	}
	if req.Method != http.MethodConnect {
		f.answer(c, http.StatusMethodNotAllowed, "method")
		return
	}
	target := req.RequestURI
	if !cleanAuthority(target) {
		f.answer(c, http.StatusBadRequest, "bad_target")
		return
	}
	up, status, word, err := connectAnswer(f.proxy, target, f.pass.proxyAuth())
	if err != nil {
		f.log.Warn("egress front", "event", "egress-unreachable", "why", relayFailure(err))
		f.answer(c, http.StatusBadGateway, "egress")
		return
	}
	if status != http.StatusOK {
		if word == "" || !cleanWord(word) {
			word = "refused"
		}
		f.answer(c, status, word)
		return
	}
	defer func() { _ = up.Close() }()
	_ = c.SetReadDeadline(time.Time{})
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	early, _ := br.Peek(br.Buffered())
	client := &readAhead{Conn: c, r: bufio.NewReader(io.MultiReader(strings.NewReader(string(early)), c))}
	splice(client, up)
}

func cleanWord(w string) bool {
	return len(w) <= maxRefusalWord && !strings.ContainsFunc(w, func(r rune) bool { return (r < 'a' || r > 'z') && r != '_' })
}
