package agenthost

import (
	"encoding/base64"
	"net/http"
	"sync"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	BoxPassHeader  = session.BoxPassHeader
	BoxPassRoute   = "/v1/box-pass"
	proxyPassUser  = "sf"
	proxyAuthField = "Proxy-Authorization"
)

type BoxPass struct {
	mu   sync.Mutex
	pass string
}

func NewBoxPass() *BoxPass {
	return &BoxPass{}
}

func (p *BoxPass) set(pass string) {
	p.mu.Lock()
	p.pass = pass
	p.mu.Unlock()
}

func (p *BoxPass) held() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pass
}

func (p *BoxPass) put(h http.Header) {
	h.Del(BoxPassHeader)
	if pass := p.held(); pass != "" {
		h.Set(BoxPassHeader, pass)
	}
}

func (p *BoxPass) proxyAuth() string {
	pass := p.held()
	if pass == "" {
		return ""
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(proxyPassUser+":"+pass))
}

func (s *Server) takeBoxPass(w http.ResponseWriter, r *http.Request) {
	values := r.Header.Values(BoxPassHeader)
	if len(values) != 1 || !session.ValidBoxPass(values[0]) {
		refuse(w, fail(http.StatusBadRequest, "pass", "The pass is 43 base64url characters in one header."))
		return
	}
	if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		refuse(w, fail(http.StatusBadRequest, "body", "This route takes no body."))
		return
	}
	s.pass.set(values[0])
	send(w, http.StatusOK, map[string]bool{"ok": true})
}
