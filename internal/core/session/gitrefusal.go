package session

import (
	"context"
	"slices"
	"strings"

	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	GitHostOnlyEngine = "Software Factory refuses every grant and credential that would open a git host"
	credDroppedEvent  = "dropped"
	GitToolsWords     = "Software Factory reaches the git host for you: push with factory_push, open a pull request with factory_pull_request or an issue with factory_issue, and read CI with factory_checks; don't reach the git host another way, and tell the person what was refused and why"
	gitDroppedEvent   = "git-host-dropped"
)

func gitAPIHost(host string) string {
	if strings.HasSuffix(host, ".ghe.com") && !strings.HasPrefix(host, "api.") {
		return "api." + host
	}
	return ""
}

func withAPIHosts(hosts []string) []string {
	out := slices.Clone(hosts)
	for _, h := range hosts {
		if api := gitAPIHost(h); api != "" {
			out = append(out, api)
		}
	}
	return out
}

func gitRefusal(a accessTarget) error {
	switch {
	case len(a.gits) == 0:
		return nil
	case a.cred != "":
		return onField("credential", conflict("git host", "Bound to a git host: only Software Factory reaches it."))
	case a.gitAddr != "":
		return onField("host", conflict("git host", "An address of a git host: only Software Factory reaches it."))
	}
	return onField("host", conflict("git host", "A git host: only Software Factory reaches it."))
}

func agentGitWords(a accessTarget) string {
	if a.cred != "" {
		return "a grant can never hand over " + a.cred + ": it is bound to " + hostList(a.gits) + ", a git host, and " + GitHostOnlyEngine + ". " + GitToolsWords
	}
	host := targetHost(a.what())
	why := host + " is a git host"
	switch {
	case a.gitAddr != "":
		why = host + " is an address of " + a.gitAddr + ", a git host"
	case strings.HasPrefix(host, "."):
		why = host + " covers a git host"
	}
	return "a grant can never open " + a.what() + ": " + why + ", and " + GitHostOnlyEngine + ". " + GitToolsWords
}

type droppedCard struct {
	sid  string
	what string
	gits []string
}

func (g *Grants) cardHostsLocked(c *accessCard) ([]string, string) {
	if c.cred == "" {
		return []string{c.target()}, c.target()
	}
	cred, ok := g.credentialByID(c.cred)
	if !ok {
		return nil, ""
	}
	return cred.Bound, cred.Name
}

func (g *Grants) dropGitCardsLocked(git func(string) string) []droppedCard {
	var out []droppedCard
	for sid, list := range g.cards {
		kept := make([]*accessCard, 0, len(list))
		for _, c := range list {
			if c.kind != AccessAction {
				hosts, what := g.cardHostsLocked(c)
				if gits := gitsIn(hosts, git); len(gits) > 0 {
					if c.kind == AccessRequest {
						out = append(out, droppedCard{sid: sid, what: what, gits: gits})
					}
					continue
				}
			}
			kept = append(kept, c)
		}
		if len(kept) == 0 {
			delete(g.cards, sid)
		} else {
			g.cards[sid] = kept
		}
	}
	return out
}

func (g *Grants) tellGitTaken(taken []Grant, targets map[string]GrantTarget, git func(string) string) {
	for _, gr := range taken {
		g.tellTaken([]Grant{gr}, targets, "Software Factory took back "+gr.what()+" for "+scopeWords(gr.Scope, gr.Project)+": "+hostList(gitsIn(gr.Hosts(), git))+" became a git host, and "+GitHostOnlyEngine+".", " "+GitToolsWords+".")
	}
}

func (g *Grants) tellTaken(taken []Grant, targets map[string]GrantTarget, said, more string) {
	told := map[string]bool{}
	for _, gr := range taken {
		for _, t := range targets {
			if !t.Live || !covers(gr, t) || told[t.SID] {
				continue
			}
			told[t.SID] = true
			g.mu.Lock()
			notes := append(g.notes[t.SID], AccessNote{ID: newGrantID(), Text: said})
			if len(notes) > MaxAccessNotes {
				notes = notes[len(notes)-MaxAccessNotes:]
			}
			g.notes[t.SID] = notes
			g.mu.Unlock()
			g.cfg.Note(t.SID, said+more)
		}
	}
}

var droppedWords = map[string]string{
	"git-token": "its secret is a git host token, and " + GitHostOnlyEngine,
	"model-api": "it is bound to a model's API or the company LLM gateway, and Software Factory never holds a model credential",
	"name":      "Software Factory refuses its variable name or file path now",
}

func credentialRefusal(c Credential, tokens []string, gw string) string {
	switch {
	case c.holdsGitToken(tokens):
		return "git-token"
	case slices.ContainsFunc(c.Bound, func(b string) bool { return modelRefusal(targetHost(b), gw) != nil }):
		return "model-api"
	case c.Type == CredentialToken && checkVariable("variable", c.Secret.Variable) != nil,
		c.Type == CredentialFile && checkHomePath(c.Secret.Path) != nil,
		c.Type == CredentialVars && slices.ContainsFunc(c.Secret.Vars, func(v CredentialVar) bool { return checkVariable("vars", v.Name) != nil }):
		return "name"
	}
	return ""
}

func (g *Grants) hostTokens(ctx context.Context) []string {
	tokens, err := g.cfg.HostTokens()
	if err != nil {
		shared.For(ctx, g.cfg.Logger).Warn("credentials", "event", "tokens-unread")
	}
	return tokens
}

func (g *Grants) dropRefusedCredentials(ctx context.Context, targets map[string]GrantTarget) {
	tokens, gw := g.hostTokens(ctx), g.gateway()
	type dropping struct {
		cred  Credential
		why   string
		taken []Grant
	}
	g.mu.Lock()
	if g.credsBroken {
		g.mu.Unlock()
		return
	}
	var drops []dropping
	for _, c := range g.creds {
		if why := credentialRefusal(c, tokens, gw); why != "" {
			drops = append(drops, dropping{cred: c, why: why})
		}
	}
	done := drops[:0]
	for _, d := range drops {
		taken, _, err := g.dropCredentialLocked(d.cred.ID, true)
		if err == nil {
			_, err = g.dropActionsOfLocked(d.cred.ID)
		}
		if err == nil {
			err = g.saveCredsLocked(slices.DeleteFunc(slices.Clone(g.creds), func(x Credential) bool { return x.ID == d.cred.ID }))
		}
		if err != nil {
			break
		}
		d.taken = taken
		done = append(done, d)
	}
	g.mu.Unlock()
	for _, d := range done {
		shared.For(ctx, g.cfg.Logger).Info("credentials", "event", credDroppedEvent, "name", d.cred.Name, "why", d.why)
		g.endActionWork(ctx, func(x actionKey) bool { return x.credential == d.cred.ID }, "its credential was deleted")
		words := droppedWords[d.why]
		for _, gr := range d.taken {
			g.auditGrant(ctx, gr, ByEngine, ResultTakenBack, gr.what()+" for "+scopeWords(gr.Scope, gr.Project)+", which the engine took back when it deleted the credential: "+words)
		}
		g.tellTaken(d.taken, targets, "Software Factory deleted the credential "+d.cred.Name+" and took back its grants: "+words+".", "")
	}
}

func (g *Grants) dropGitOnLoad() {
	git := g.gitHosts()
	gone := map[string]bool{}
	if !g.credsBroken {
		tokens, gw := g.hostTokens(context.Background()), g.gateway()
		kept := slices.DeleteFunc(slices.Clone(g.creds), func(c Credential) bool {
			if why := credentialRefusal(c, tokens, gw); why != "" {
				gone[c.ID] = true
				g.cfg.Logger.Info("credentials", "event", credDroppedEvent, "name", c.Name, "why", why)
				return true
			}
			gits := gitsIn(c.Bound, git)
			if len(gits) == 0 {
				return false
			}
			gone[c.ID] = true
			g.cfg.Logger.Info("credentials", "event", gitDroppedEvent, "name", c.Name, "host", gits[0])
			return true
		})
		if len(gone) > 0 && g.saveCredsLocked(kept) != nil {
			g.creds = kept
		}
	}
	if !g.broken {
		kept := slices.DeleteFunc(slices.Clone(g.grants), func(gr Grant) bool {
			gits := gitsIn(gr.Hosts(), git)
			if len(gits) == 0 {
				return false
			}
			g.cfg.Logger.Info("grants", "event", gitDroppedEvent, "host", gits[0])
			return true
		})
		if len(kept) != len(g.grants) && g.saveLocked(kept) != nil {
			g.grants = kept
		}
	}
	if !g.presetsBroken {
		kept := slices.DeleteFunc(slices.Clone(g.presets), func(p Preset) bool {
			hosts := []string{p.Host}
			switch {
			case gone[p.Credential]:
				g.cfg.Logger.Info("presets", "event", gitDroppedEvent, "name", p.Name)
				return true
			case p.Credential != "":
				c, ok := g.credentialByID(p.Credential)
				if !ok {
					return false
				}
				hosts = c.Bound
			case p.Port > 0:
				hosts = []string{PortTarget(p.Host, p.Port)}
			}
			gits := gitsIn(hosts, git)
			if len(gits) == 0 {
				return false
			}
			g.cfg.Logger.Info("presets", "event", gitDroppedEvent, "name", p.Name, "host", gits[0])
			return true
		})
		if len(kept) != len(g.presets) && g.savePresetsLocked(kept) != nil {
			g.presets = kept
		}
	}
	if g.cfg.Actions.Store != nil && !g.actionsBroken {
		kept := slices.DeleteFunc(slices.Clone(g.actions), func(a Action) bool {
			host := g.actionGitHost(a.Target)
			if host == "" {
				return false
			}
			g.cfg.Logger.Info("actions", "event", gitDroppedEvent, "name", a.Name, "host", host)
			return true
		})
		if len(kept) != len(g.actions) && g.saveActionsLocked(kept) != nil {
			g.actions = kept
		}
	}
}
