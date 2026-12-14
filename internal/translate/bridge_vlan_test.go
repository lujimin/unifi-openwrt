// SPDX-License-Identifier: GPL-2.0-or-later

package translate

import (
	"strings"
	"testing"
)

const filteredBridge = `network.@device[0]=device
network.@device[0].type='bridge'
network.@device[0].name='br-lan'
network.@device[0].ports='lan1' 'wan'
network.@bridge-vlan[0]=bridge-vlan
network.@bridge-vlan[0].device='br-lan'
network.@bridge-vlan[0].vlan='6'
network.@bridge-vlan[0].ports='wan:t'
network.lan=interface
network.lan.device='br-lan.6'
network.lan.proto='dhcp'
network.@bridge-vlan[1]=bridge-vlan
network.@bridge-vlan[1].device='br-lan'
network.@bridge-vlan[1].vlan='10'
network.@bridge-vlan[1].ports='lan1:u*' 'wan:t'
network.staff=interface
network.staff.device='br-lan.10'
network.staff.proto='none'
`

const taggedWLANs = `wireless.1.devname=ath0
wireless.2.devname=ath1
bridge.1.devname=br0.6
bridge.1.port.1.devname=ath0
bridge.2.devname=br0.10
bridge.2.port.1.devname=ath1
`

func TestBridgeVLANReuse(t *testing.T) {
	u := ParseUCI(cur + filteredBridge)
	u["wireless.ap0.network"] = "old"
	r := Plan(ParseCfg(cfg+taggedWLANs), u, Features{VLANBridge: "br-lan", UplinkPort: "wan"})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	got := map[string]string{}
	for _, op := range r.Ops {
		if strings.HasPrefix(op.Key, "network.") {
			t.Fatalf("unexpected change: %s", op)
		}
		got[op.Key] = op.Value
	}
	if got["wireless.ap0.network"] != "lan" || got["wireless.unifi_radio0_2.network"] != "staff" {
		t.Fatal("WLANs did not reuse the existing logical networks")
	}
}

func TestBridgeVLANConflict(t *testing.T) {
	for name, change := range map[string]string{
		"filter off":      "network.@device[0].vlan_filtering=0",
		"no trunk":        "network.@device[0].ports=lan1",
		"untagged":        "network.@bridge-vlan[1].ports=wan:u*",
		"no local access": "network.@bridge-vlan[1].local=0",
		"ambiguous":       "network.other=interface\nnetwork.other.device=br-lan.10",
		"collision":       "network.@bridge-vlan[1].vlan=12\nnetwork.staff.device=br-lan.12\nnetwork.uow_bv10=device",
	} {
		t.Run(name, func(t *testing.T) {
			r := Plan(ParseCfg(cfg+taggedWLANs), ParseUCI(cur+filteredBridge+change), Features{VLANBridge: "br-lan", UplinkPort: "wan"})
			if r.Err == nil || len(r.Ops) != 0 {
				t.Fatal("expected a rejected plan with no changes")
			}
		})
	}
}

func TestBridgeVLANLifecycle(t *testing.T) {
	u := ParseUCI(filteredBridge)
	f := Features{VLANBridge: "br-lan", UplinkPort: "wan"}
	c := Cfg{"wireless.1.devname": "ath0", "bridge.1.devname": "br0.40", "bridge.1.port.1.devname": "ath0"}
	r := Plan(c, u, f)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	for _, op := range r.Ops {
		if op.Del {
			t.Fatalf("unexpected deletion: %s", op)
		}
		u[op.Key] = op.Value
		if op.List != nil {
			u[op.Key] = strings.Join(op.List, " ")
		}
	}
	if u["network.uow_bv40.ports"] != "wan:t" || u["network.uow_bv40.device"] != "br-lan" || u["network.uow_bv40.vlan"] != "40" || u["network.uow_if40.device"] != "br-lan.40" || u["network.uow_if40.proto"] != "none" {
		t.Fatal("missing tagged bridge VLAN or logical network")
	}
	if again := Plan(c, u, f); again.Err != nil || len(again.Ops) != 0 {
		t.Fatalf("second plan: %v %v", again.Err, again.Ops)
	}
	for key, value := range map[string]string{"wireless.other.network": "uow_if40", "network.uow_bv40.alias": "keep", "network.uow_if40.proto": "dhcp", "network.uow_bv40.ports": "lan1:t"} {
		old := u[key]
		u[key] = value
		if got := Plan(nil, u, f); got.Err != nil || len(got.Ops) != 0 {
			t.Errorf("must preserve %s", key)
		}
		if old == "" {
			delete(u, key)
		} else {
			u[key] = old
		}
	}
	gone := Plan(nil, u, f)
	if len(gone.Ops) != 2 || !gone.Ops[0].Del || !gone.Ops[1].Del || gone.Ops[0].Key != "network.uow_bv40" || gone.Ops[1].Key != "network.uow_if40" {
		t.Fatalf("cleanup: %v", gone.Ops)
	}
}
