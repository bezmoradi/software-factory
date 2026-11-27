package agenthost

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	hostsFile          = "/etc/hosts"
	dockerConfigFolder = ".docker"
	dockerConfigName   = "config.json"
	maxDockerConfig    = 1 << 20
	maxHostsFile       = 1 << 20
)

type dockerProxies struct {
	HTTP  string
	HTTPS string
	No    string
}

func proxyValue(environ []string, upper string) string {
	if v := envOf(environ, upper); v != "" {
		return v
	}
	return envOf(environ, strings.ToLower(upper))
}

func readHosts(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	data, _ := io.ReadAll(io.LimitReader(f, maxHostsFile))
	return data
}

func addressIn(hosts []byte, name string) (netip.Addr, bool) {
	sc := bufio.NewScanner(bytes.NewReader(hosts))
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		addr, err := netip.ParseAddr(fields[0])
		if err != nil {
			continue
		}
		for _, n := range fields[1:] {
			if strings.EqualFold(n, name) {
				return addr.Unmap(), true
			}
		}
	}
	return netip.Addr{}, false
}

func proxyByAddress(raw string, hosts []byte) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "", false
	}
	host := u.Hostname()
	if _, err := netip.ParseAddr(host); err == nil {
		return raw, true
	}
	addr, ok := addressIn(hosts, host)
	if !ok {
		return "", false
	}
	if port := u.Port(); port != "" {
		u.Host = net.JoinHostPort(addr.String(), port)
	} else if addr.Is6() {
		u.Host = "[" + addr.String() + "]"
	} else {
		u.Host = addr.String()
	}
	return u.String(), true
}

func nestedProxies(environ []string, hosts []byte) (dockerProxies, bool) {
	httpProxy, okHTTP := proxyByAddress(proxyValue(environ, "HTTP_PROXY"), hosts)
	httpsProxy, okHTTPS := proxyByAddress(proxyValue(environ, "HTTPS_PROXY"), hosts)
	if !okHTTP || !okHTTPS {
		return dockerProxies{}, false
	}
	return dockerProxies{HTTP: httpProxy, HTTPS: httpsProxy, No: proxyValue(environ, "NO_PROXY")}, true
}

func objectOf(raw json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if len(raw) > 0 && json.Unmarshal(raw, &out) == nil && out != nil {
		return out
	}
	return map[string]json.RawMessage{}
}

func withProxies(existing []byte, p dockerProxies) ([]byte, error) {
	top := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := json.Unmarshal(existing, &top); err != nil || top == nil {
			return nil, errors.New("not a JSON object")
		}
	}
	proxies := objectOf(top["proxies"])
	def := objectOf(proxies["default"])
	for key, value := range map[string]string{"httpProxy": p.HTTP, "httpsProxy": p.HTTPS, "noProxy": p.No} {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		def[key] = encoded
	}
	var err error
	if proxies["default"], err = json.Marshal(def); err != nil {
		return nil, err
	}
	if top["proxies"], err = json.Marshal(proxies); err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(top, "", "\t")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func readDockerConfig(path string) ([]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxDockerConfig+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDockerConfig {
		return nil, errors.New("over the size limit")
	}
	return data, nil
}

func writeDockerConfig(environ []string, log shared.Logger) {
	p, ok := nestedProxies(environ, readHosts(hostsFile))
	if !ok {
		log.Warn("agent-host docker", "event", "proxy-unresolved", "why", "no-hosts-entry")
		return
	}
	path := filepath.Join(envOf(environ, "HOME"), dockerConfigFolder, dockerConfigName)
	existing, err := readDockerConfig(path)
	if err != nil {
		log.Warn("agent-host docker", "event", "config-failed", "why", "read")
		return
	}
	data, err := withProxies(existing, p)
	if err != nil {
		log.Warn("agent-host docker", "event", "config-kept", "why", "not-an-object")
		return
	}
	if err := writePrivate(path, data, 0o700); err != nil {
		log.Warn("agent-host docker", "event", "config-failed", "why", "write")
		return
	}
	log.Info("agent-host docker", "event", "config-written")
}
