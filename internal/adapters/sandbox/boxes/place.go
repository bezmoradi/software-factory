package boxes

import (
	"net/netip"
	"strings"
)

type Place struct {
	Subnet                 netip.Prefix
	Agent, Engine, Gateway netip.Addr
}

func placeOf(subnet netip.Prefix, agent, engine, gateway netip.Addr) string {
	if !subnet.IsValid() || !agent.IsValid() || !engine.IsValid() || !gateway.IsValid() {
		return ""
	}
	return subnet.String() + " " + agent.String() + " " + engine.String() + " " + gateway.String()
}

func ParsePlace(s string) (Place, bool) {
	parts := strings.SplitN(s, " ", 4)
	if len(parts) != 4 {
		return Place{}, false
	}
	subnet, err := netip.ParsePrefix(parts[0])
	if err != nil {
		return Place{}, false
	}
	var addrs [3]netip.Addr
	for i, part := range parts[1:] {
		if addrs[i], err = netip.ParseAddr(part); err != nil {
			return Place{}, false
		}
	}
	p := Place{Subnet: subnet, Agent: addrs[0], Engine: addrs[1], Gateway: addrs[2]}
	if placeOf(p.Subnet, p.Agent, p.Engine, p.Gateway) != s {
		return Place{}, false
	}
	return p, true
}
