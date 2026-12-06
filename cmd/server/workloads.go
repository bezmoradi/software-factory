package server

import (
	"errors"
	"fmt"

	"github.com/bezmoradi/software-factory/internal/adapters/sandbox/controlplane"
	"github.com/bezmoradi/software-factory/internal/core/session"
)

const (
	workloadsURLSetting   = "SF_WORKLOADS_URL"
	workloadsTokenSetting = "SF_WORKLOADS_TOKEN_FILE"
	cloudReviewRefusal    = "reviews don't run while " + workloadsURLSetting + " is set: the engine has no way yet to let a reviewer run the control plane starts through egress, hand its agent-host the key, or check its sandbox"
)

type cloudWorkloads struct {
	client *controlplane.Client
	host   string
}

func parseWorkloads(getenv func(string) string, helper string) (*cloudWorkloads, error) {
	raw, file := getenv(workloadsURLSetting), getenv(workloadsTokenSetting)
	switch {
	case raw == "" && file == "":
		return nil, nil
	case raw == "":
		return nil, fmt.Errorf("%s is set without %s; set the control plane's URL too, or unset it", workloadsTokenSetting, workloadsURLSetting)
	}
	u, err := controlplane.ParseBase(raw)
	if err != nil {
		return nil, fmt.Errorf("%s must be the control plane's base URL, https://, or http:// on 127.0.0.1, ::1 or localhost: %s", workloadsURLSetting, err.Error())
	}
	if file == "" {
		return nil, fmt.Errorf("%s needs %s, the file holding the token the control plane gave this engine", workloadsURLSetting, workloadsTokenSetting)
	}
	tokens, err := controlplane.NewTokenFile(file)
	if err != nil {
		return nil, fmt.Errorf("%s must name a regular file holding the token the control plane gave this engine: %s; got %q", workloadsTokenSetting, err.Error(), file)
	}
	if helper == "" {
		return nil, errors.New(workloadsURLSetting + " is set without SF_HELPER: sessions still run in the box helper's containers, so without it no review or verification run starts; set SF_HELPER too, or unset " + workloadsURLSetting)
	}
	client, err := controlplane.New(raw, tokens)
	if err != nil {
		return nil, err
	}
	return &cloudWorkloads{client: client, host: u.Host}, nil
}

func (c *cloudWorkloads) workloads() session.Workloads {
	if c == nil {
		return nil
	}
	return c.client
}
