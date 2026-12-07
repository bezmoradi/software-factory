package controlplane

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

type Egress struct {
	Control   string
	Agents    string
	Reviewers string
	Recipe    string
}

func validEgress(v *egressJSON) bool {
	return v != nil && v.State == stateRunning && validHost(v.Control) && validHost(v.Agents) && validHost(v.Reviewers) && hex64.MatchString(v.Recipe)
}

func (c *Client) StartEgress(ctx context.Context) (Egress, error) {
	secret, err := session.NewStartSecret()
	if err != nil {
		return Egress{}, fmt.Errorf("%w: the engine couldn't make a start secret", session.ErrBoxRefused)
	}
	c.secrets.Drop(EgressSecret)
	body, err := json.Marshal(secretJSON{Version: WireVersion, Secret: secret})
	if err != nil {
		return Egress{}, fmt.Errorf("%w: the request couldn't be made", session.ErrBoxRefused)
	}
	data, err := c.do(ctx, http.MethodPut, "/v1/egress", body, maxAnswer, startWait)
	if err != nil {
		return Egress{}, err
	}
	var a egressAnswerJSON
	if json.Unmarshal(data, &a) != nil || a.Version != WireVersion || !validEgress(a.Egress) {
		return Egress{}, unreadable("egress")
	}
	c.secrets.Put(EgressSecret, secret)
	e := a.Egress
	return Egress{Control: e.Control, Agents: e.Agents, Reviewers: e.Reviewers, Recipe: e.Recipe}, nil
}
