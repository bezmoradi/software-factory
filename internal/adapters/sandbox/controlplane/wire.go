package controlplane

const WireVersion = "1"

type startJSON struct {
	Version string `json:"version"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Files   string `json:"files"`
	Digest  string `json:"digest,omitempty"`
	Browser bool   `json:"browser,omitempty"`
	Secret  string `json:"secret,omitempty"`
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

	Place string            `json:"place"`
	Facts map[string]string `json:"facts"`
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

type sessionCreateJSON struct {
	Version string `json:"version"`
	Kind    string `json:"kind"`
}

type secretJSON struct {
	Version string `json:"version"`
	Secret  string `json:"secret"`
}

type sessionJSON struct {
	Box       string            `json:"box"`
	State     string            `json:"state"`
	Host      string            `json:"host"`
	Place     string            `json:"place"`
	Recipe    string            `json:"recipe"`
	Facts     map[string]string `json:"facts"`
	StartedAt int64             `json:"startedAt"`
	Error     string            `json:"error"`
}

type sessionAnswerJSON struct {
	Version string       `json:"version"`
	Session *sessionJSON `json:"session"`
}

type sessionListJSON struct {
	Version  string        `json:"version"`
	Sessions []sessionJSON `json:"sessions"`
}

type egressJSON struct {
	State     string `json:"state"`
	Control   string `json:"control"`
	Agents    string `json:"agents"`
	Reviewers string `json:"reviewers"`
	Recipe    string `json:"recipe"`
}

type egressAnswerJSON struct {
	Version string      `json:"version"`
	Egress  *egressJSON `json:"egress"`
}
