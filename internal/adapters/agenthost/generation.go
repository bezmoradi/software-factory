package agenthost

import (
	"net"
	"net/http"
	"strconv"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	GenerationHeader = session.EngineGenerationHeader
	generationCode   = "engine-generation"
	maxGenerationLen = 19
)

func generationOf(r *http.Request) (int64, bool) {
	values := r.Header.Values(GenerationHeader)
	switch {
	case len(values) == 0:
		return 0, true
	case len(values) > 1 || values[0] == "" || len(values[0]) > maxGenerationLen || values[0][0] == '0':
		return 0, false
	}
	for _, c := range values[0] {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	g, err := strconv.ParseInt(values[0], 10, 64)
	return g, err == nil && g > 0
}

func (s *Server) checkGeneration(r *http.Request) *problem {
	if r.URL.Path == "/healthz" {
		return nil
	}
	g, ok := generationOf(r)
	if !ok {
		return fail(http.StatusBadRequest, generationCode, "The engine's generation isn't a whole number above 0.")
	}
	s.mu.Lock()
	if g < s.generation {
		s.mu.Unlock()
		return fail(http.StatusConflict, generationCode, "A newer engine runs this session, so agent-host refuses this older engine's request.")
	}
	var older []net.Conn
	if g > s.generation && r.URL.Path != KeyRoute {
		s.generation = g
		for _, p := range s.procs {
			if p.stream != nil && p.generation < g {
				older = append(older, p.stream)
				p.stream = nil
			}
		}
	}
	s.mu.Unlock()
	for _, c := range older {
		_ = c.Close()
	}
	if len(older) > 0 {
		s.log.Info("agent-host engine generation", "event", "raised", "generation", g, "streams_closed", len(older))
	}
	return nil
}

func (s *Server) holdStream(p *process, conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.generation < s.generation {
		return false
	}
	p.stream = conn
	return true
}
