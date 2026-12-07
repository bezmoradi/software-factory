package controlplane

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	maxRuns      = 1024
	maxState     = 32
	logKeep      = 64 << 10
	minLimit     = time.Minute
	maxLimit     = 120 * time.Minute
	stateWords   = "abcdefghijklmnopqrstuvwxyz"
	verifyOnlyOp = "%w: the control plane keeps no %s for a %s run"
)

var (
	hex64   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	imageID = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

func kindOf(k session.WorkloadKind) (string, error) {
	switch k {
	case session.WorkloadReviewer, session.WorkloadVerification:
		return string(k), nil
	}
	return "", fmt.Errorf("%w: it runs no workload of the kind %q", session.ErrBoxRefused, clipMessage(string(k)))
}

func runPath(k session.WorkloadKind, id string) (string, error) {
	kind, err := kindOf(k)
	if err != nil {
		return "", err
	}
	if !session.ValidBox(id) {
		return "", fmt.Errorf("%w: a run is 16 lowercase hexadecimal digits", session.ErrBoxRefused)
	}
	return "/v1/workloads/" + kind + "/" + id, nil
}

func checkRequest(r session.WorkloadRequest) error {
	if _, err := kindOf(r.Kind); err != nil {
		return err
	}
	if !session.ValidBox(r.ID) {
		return fmt.Errorf("%w: a run is 16 lowercase hexadecimal digits", session.ErrBoxRefused)
	}
	switch r.Kind {
	case session.WorkloadReviewer:
		if r.Digest != "" || r.Browser {
			return fmt.Errorf("%w: a reviewer run takes no image digest and no /out folder", session.ErrBoxRefused)
		}
		if r.Files != "" && !session.ValidBox(r.Files) {
			return fmt.Errorf("%w: a review snapshot is 16 lowercase hexadecimal digits", session.ErrBoxRefused)
		}
	case session.WorkloadVerification:
		if r.Files != r.ID {
			return fmt.Errorf("%w: a verification run reads only its own run's files", session.ErrBoxRefused)
		}
		if !hex64.MatchString(r.Digest) {
			return fmt.Errorf("%w: a verification run needs its image's digest, 64 lowercase hexadecimal digits", session.ErrBoxRefused)
		}
	}
	return nil
}

func unreadable(what string) error {
	return fmt.Errorf("%w: its answer about the %s isn't one the engine reads", session.ErrBoxUnavailable, what)
}

func validHost(s string) bool {
	ap, err := netip.ParseAddrPort(s)
	if err != nil || ap.Port() == 0 || ap.String() != s {
		return false
	}
	a := ap.Addr()
	return a.Zone() == "" && a.IsPrivate() && !a.Is4In6()
}

func validRun(v runJSON, k session.WorkloadKind) bool {
	if v.Kind != string(k) || !session.ValidBox(v.ID) || len(v.State) == 0 || len(v.State) > maxState || strings.Trim(v.State, stateWords) != "" {
		return false
	}
	if v.Recipe != "" && !hex64.MatchString(v.Recipe) {
		return false
	}
	if len(v.Error) > maxMessage || !utf8.ValidString(v.Error) || v.StartedAt < 0 || v.FinishedAt < 0 {
		return false
	}
	if v.Image != "" && !imageID.MatchString(v.Image) {
		return false
	}
	if v.Digest != "" && !hex64.MatchString(v.Digest) {
		return false
	}
	switch k {
	case session.WorkloadReviewer:
		if v.Place != "" && !placeWord.MatchString(v.Place) {
			return false
		}
		if v.Facts != nil {
			if _, ok := factsList(v.Facts); !ok {
				return false
			}
		}
		return v.Host == "" || validHost(v.Host)
	case session.WorkloadVerification:
		return v.Host == ""
	}
	return false
}

func limitOf(v runJSON) (time.Duration, bool) {
	if v.LimitSeconds < int64(minLimit/time.Second) || v.LimitSeconds > int64(maxLimit/time.Second) {
		return 0, false
	}
	return time.Duration(v.LimitSeconds) * time.Second, true
}

func runFrom(data []byte, k session.WorkloadKind, id string) (runJSON, error) {
	var a runAnswerJSON
	if json.Unmarshal(data, &a) != nil || a.Version != WireVersion || a.Workload == nil || a.Workload.ID != id || !validRun(*a.Workload, k) {
		return runJSON{}, unreadable(string(k) + " run")
	}
	return *a.Workload, nil
}

func timeOf(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

func (c *Client) StartWorkload(ctx context.Context, r session.WorkloadRequest) (session.Workload, error) {
	if err := checkRequest(r); err != nil {
		return session.Workload{}, err
	}
	q := startJSON{Version: WireVersion, Kind: string(r.Kind), ID: r.ID, Files: r.Files, Digest: r.Digest, Browser: r.Browser}
	if r.Kind == session.WorkloadReviewer {
		secret, err := session.NewStartSecret()
		if err != nil {
			return session.Workload{}, fmt.Errorf("%w: the engine couldn't make a start secret", session.ErrBoxRefused)
		}
		c.secrets.Drop(ReviewerSecret(r.ID))
		q.Secret = secret
	}
	body, err := json.Marshal(q)
	if err != nil {
		return session.Workload{}, fmt.Errorf("%w: the request couldn't be made", session.ErrBoxRefused)
	}
	data, err := c.do(ctx, http.MethodPost, "/v1/workloads", body, maxAnswer, startWait)
	if err != nil {
		return session.Workload{}, err
	}
	v, err := runFrom(data, r.Kind, r.ID)
	if err != nil {
		return session.Workload{}, err
	}
	if v.Recipe == "" {
		return session.Workload{}, unreadable(string(r.Kind) + " run")
	}
	if r.Kind == session.WorkloadReviewer {
		if v.Host == "" {
			return session.Workload{}, fmt.Errorf("%w: it started the reviewer run without saying where its agent-host answers", session.ErrBoxUnavailable)
		}
		facts, ok := factsList(v.Facts)
		if v.Place == "" || !ok {
			return session.Workload{}, fmt.Errorf("%w: it started the reviewer run without saying where it runs and what it vouches for", session.ErrBoxUnavailable)
		}
		c.secrets.Put(ReviewerSecret(r.ID), q.Secret)
		info := session.BoxInfo{Box: v.ID, State: v.State, Recipe: v.Recipe, Host: v.Host, Place: PlaceOf(v.Place, v.Host), Facts: append(facts, recipeVerified)}
		return session.Workload{Kind: session.WorkloadReviewer, ID: v.ID, Recipe: v.Recipe, Box: info}, nil
	}
	limit, ok := limitOf(v)
	if !ok || v.Image == "" {
		return session.Workload{}, unreadable("verification run")
	}
	if v.Digest != r.Digest {
		return session.Workload{}, fmt.Errorf("%w: its answer names another image than the one asked for", session.ErrBoxUnavailable)
	}
	return session.Workload{Kind: session.WorkloadVerification, ID: v.ID, Recipe: v.Recipe, Image: v.Image, Digest: v.Digest, Limit: limit}, nil
}

func verifyOnly(k session.WorkloadKind, what string) error {
	if _, err := kindOf(k); err != nil {
		return err
	}
	if k != session.WorkloadVerification {
		return fmt.Errorf(verifyOnlyOp, session.ErrBoxRefused, what, k)
	}
	return nil
}

func (c *Client) WorkloadState(ctx context.Context, k session.WorkloadKind, id string) (session.WorkloadState, error) {
	if err := verifyOnly(k, "state"); err != nil {
		return session.WorkloadState{}, err
	}
	p, err := runPath(k, id)
	if err != nil {
		return session.WorkloadState{}, err
	}
	data, err := c.do(ctx, http.MethodGet, p, nil, maxAnswer, callWait)
	if err != nil {
		return session.WorkloadState{}, err
	}
	v, err := runFrom(data, k, id)
	if err != nil {
		return session.WorkloadState{}, err
	}
	limit, ok := limitOf(v)
	if !ok {
		return session.WorkloadState{}, unreadable("verification run")
	}
	return session.WorkloadState{Run: v.ID, State: v.State, ExitCode: v.ExitCode, OOMKilled: v.OOMKilled, Error: clipMessage(v.Error), StartedAt: timeOf(v.StartedAt),
		FinishedAt: timeOf(v.FinishedAt), Image: v.Image, Digest: v.Digest, Limit: limit}, nil
}

func (c *Client) WorkloadLog(ctx context.Context, k session.WorkloadKind, id string) (string, error) {
	if err := verifyOnly(k, "output"); err != nil {
		return "", err
	}
	p, err := runPath(k, id)
	if err != nil {
		return "", err
	}
	data, err := c.do(ctx, http.MethodGet, p+"/log", nil, maxLogAnswer, callWait)
	if err != nil {
		return "", err
	}
	var l logJSON
	if json.Unmarshal(data, &l) != nil || l.Version != WireVersion || l.Log == nil || len(*l.Log) > logKeep*3 || !utf8.ValidString(*l.Log) {
		return "", unreadable("verification run's output")
	}
	return *l.Log, nil
}

func (c *Client) WorkloadOut(ctx context.Context, k session.WorkloadKind, id string) (io.ReadCloser, error) {
	if err := verifyOnly(k, "/out folder"); err != nil {
		return nil, err
	}
	p, err := runPath(k, id)
	if err != nil {
		return nil, err
	}
	return c.stream(ctx, p+"/out")
}

func (c *Client) RemoveWorkload(ctx context.Context, k session.WorkloadKind, id string) error {
	p, err := runPath(k, id)
	if err != nil {
		return err
	}
	if k == session.WorkloadReviewer {
		c.secrets.Drop(ReviewerSecret(id))
	}
	_, err = c.do(ctx, http.MethodDelete, p, nil, maxAnswer, callWait)
	return err
}

func (c *Client) ListWorkloads(ctx context.Context, k session.WorkloadKind) ([]session.BoxInfo, error) {
	kind, err := kindOf(k)
	if err != nil {
		return nil, err
	}
	data, err := c.do(ctx, http.MethodGet, "/v1/workloads?kind="+kind, nil, maxListAnswer, callWait)
	if err != nil {
		return nil, err
	}
	var l listJSON
	if json.Unmarshal(data, &l) != nil || l.Version != WireVersion || l.Workloads == nil || len(l.Workloads) > maxRuns {
		return nil, unreadable("list of " + kind + " runs")
	}
	out := make([]session.BoxInfo, 0, len(l.Workloads))
	for _, v := range l.Workloads {
		if !validRun(v, k) {
			return nil, unreadable("list of " + kind + " runs")
		}
		info := session.BoxInfo{Box: v.ID, State: v.State, Recipe: v.Recipe, Host: v.Host}
		if k == session.WorkloadReviewer && v.Place != "" && v.Host != "" {
			info.Place = PlaceOf(v.Place, v.Host)
		}
		out = append(out, info)
	}
	return out, nil
}
