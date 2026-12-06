package boxes

import (
	"context"
	"fmt"
	"io"

	"github.com/bezmoradi/software-factory/internal/core/session"
)

var _ session.Workloads = (*Client)(nil)

type workloadOps struct {
	start  func(ctx context.Context, r session.WorkloadRequest) (session.Workload, error)
	state  func(ctx context.Context, id string) (session.WorkloadState, error)
	log    func(ctx context.Context, id string) (string, error)
	out    func(ctx context.Context, id string) (io.ReadCloser, error)
	remove func(ctx context.Context, id string) error
	list   func(ctx context.Context) ([]session.BoxInfo, error)
}

func (c *Client) workloadOps(k session.WorkloadKind) (workloadOps, error) {
	switch k {
	case session.WorkloadReviewer:
		return workloadOps{start: c.startReviewerWorkload, remove: c.removeReviewer, list: c.listReviewers}, nil
	case session.WorkloadVerification:
		return workloadOps{start: c.startVerifierWorkload, state: c.verifierState, log: c.verifierLog, out: c.verifierOut, remove: c.removeVerifier, list: c.listVerifiers}, nil
	}
	return workloadOps{}, fmt.Errorf("%w: it runs no workload of the kind %q", session.ErrBoxRefused, clipMessage(string(k)))
}

func noWorkloadOp(k session.WorkloadKind, what string) error {
	return fmt.Errorf("%w: a %s workload has no %s", session.ErrBoxRefused, k, what)
}

func (c *Client) startReviewerWorkload(ctx context.Context, r session.WorkloadRequest) (session.Workload, error) {
	if r.Digest != "" || r.Browser {
		return session.Workload{}, fmt.Errorf("%w: a reviewer run takes no image digest and no /out folder", session.ErrBoxRefused)
	}
	info, err := c.startReviewer(ctx, r.ID, r.Files)
	if err != nil {
		return session.Workload{}, err
	}
	return session.Workload{Kind: session.WorkloadReviewer, ID: info.Box, Recipe: info.Recipe, Box: info}, nil
}

func (c *Client) startVerifierWorkload(ctx context.Context, r session.WorkloadRequest) (session.Workload, error) {
	if r.Files != r.ID {
		return session.Workload{}, fmt.Errorf("%w: a verification run reads only its own run's files", session.ErrBoxRefused)
	}
	return c.startVerifier(ctx, r.ID, r.Digest, r.Browser)
}

func (c *Client) StartWorkload(ctx context.Context, r session.WorkloadRequest) (session.Workload, error) {
	ops, err := c.workloadOps(r.Kind)
	if err != nil {
		return session.Workload{}, err
	}
	return ops.start(ctx, r)
}

func (c *Client) WorkloadState(ctx context.Context, k session.WorkloadKind, id string) (session.WorkloadState, error) {
	ops, err := c.workloadOps(k)
	if err != nil {
		return session.WorkloadState{}, err
	}
	if ops.state == nil {
		return session.WorkloadState{}, noWorkloadOp(k, "state the box helper reports")
	}
	return ops.state(ctx, id)
}

func (c *Client) WorkloadLog(ctx context.Context, k session.WorkloadKind, id string) (string, error) {
	ops, err := c.workloadOps(k)
	if err != nil {
		return "", err
	}
	if ops.log == nil {
		return "", noWorkloadOp(k, "output the box helper keeps")
	}
	return ops.log(ctx, id)
}

func (c *Client) WorkloadOut(ctx context.Context, k session.WorkloadKind, id string) (io.ReadCloser, error) {
	ops, err := c.workloadOps(k)
	if err != nil {
		return nil, err
	}
	if ops.out == nil {
		return nil, noWorkloadOp(k, "/out folder")
	}
	return ops.out(ctx, id)
}

func (c *Client) RemoveWorkload(ctx context.Context, k session.WorkloadKind, id string) error {
	ops, err := c.workloadOps(k)
	if err != nil {
		return err
	}
	return ops.remove(ctx, id)
}

func (c *Client) ListWorkloads(ctx context.Context, k session.WorkloadKind) ([]session.BoxInfo, error) {
	ops, err := c.workloadOps(k)
	if err != nil {
		return nil, err
	}
	return ops.list(ctx)
}
