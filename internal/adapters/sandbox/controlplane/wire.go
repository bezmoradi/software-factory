package controlplane

const WireVersion = "1"

type startJSON struct {
	Version string `json:"version"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Files   string `json:"files"`
	Digest  string `json:"digest,omitempty"`
	Browser bool   `json:"browser,omitempty"`
}

type runJSON struct {
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	State        string `json:"state"`
	ExitCode     int    `json:"exitCode"`
	OOMKilled    bool   `json:"oomKilled"`
	Error        string `json:"error"`
	StartedAt    int64  `json:"startedAt"`
	FinishedAt   int64  `json:"finishedAt"`
	Image        string `json:"image"`
	Digest       string `json:"digest"`
	LimitSeconds int64  `json:"limitSeconds"`
	Recipe       string `json:"recipe"`
	Host         string `json:"host"`
}

type runAnswerJSON struct {
	Version  string   `json:"version"`
	Workload *runJSON `json:"workload"`
}

type listJSON struct {
	Version   string    `json:"version"`
	Workloads []runJSON `json:"workloads"`
}

type logJSON struct {
	Version string  `json:"version"`
	Log     *string `json:"log"`
}

type errorJSON struct {
	Version string `json:"version"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}
