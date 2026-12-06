package session

import (
	"context"
	"io"
	"time"
)

type WorkloadKind string

const (
	WorkloadReviewer     WorkloadKind = "reviewer"
	WorkloadVerification WorkloadKind = "verification"
)

type WorkloadRequest struct {
	Kind    WorkloadKind
	ID      string
	Files   string
	Digest  string
	Browser bool
}

type Workload struct {
	Kind   WorkloadKind
	ID     string
	Recipe string
	Box    BoxInfo
	Image  string
	Digest string
	Limit  time.Duration
}

type WorkloadState struct {
	Run        string
	State      string
	ExitCode   int
	OOMKilled  bool
	Error      string
	StartedAt  time.Time
	FinishedAt time.Time
	Image      string
	Digest     string
	Limit      time.Duration
}

type Workloads interface {
	StartWorkload(ctx context.Context, r WorkloadRequest) (Workload, error)
	WorkloadState(ctx context.Context, k WorkloadKind, id string) (WorkloadState, error)
	WorkloadLog(ctx context.Context, k WorkloadKind, id string) (string, error)
	WorkloadOut(ctx context.Context, k WorkloadKind, id string) (io.ReadCloser, error)
	RemoveWorkload(ctx context.Context, k WorkloadKind, id string) error
	ListWorkloads(ctx context.Context, k WorkloadKind) ([]BoxInfo, error)
}
