// SPDX-License-Identifier: GPL-2.0-or-later

package translate

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func validVID(id string) bool {
	n, err := strconv.Atoi(id)
	return err == nil && n >= 1 && n <= 4094 && strconv.Itoa(n) == id
}

func vlanPorts(value string) []string {
	return strings.Fields(strings.ReplaceAll(value, "'", ""))
}

// planBridgeVLAN reuses the logical network on bridge.VID, including lan.
// Filtering must already be active: enabling it here could cut off management.
func planBridgeVLAN(cur UCI, f Features, networks map[string]string, ids []string, r *Result) error {
	bridge, port := f.VLANBridge, f.UplinkPort
	var device string
	vlans := map[string]string{}
	ifaces := map[string]string{}
	for key, kind := range cur {
		name, ok := strings.CutPrefix(key, "network.")
		if !ok || strings.Contains(name, ".") {
			continue
		}
		dev := cur[key+".device"]
		switch kind {
		case "device":
			if cur[key+".name"] == bridge && cur[key+".type"] == "bridge" {
				device = key
			}
		case "bridge-vlan":
			if dev == bridge {
				id := cur[key+".vlan"]
				if vlans[id] != "" {
					return fmt.Errorf("duplicate bridge VLAN %s on %s", id, bridge)
				}
				vlans[id] = key
			}
		case "interface":
			if id, ok := strings.CutPrefix(dev, bridge+"."); ok && slices.Contains(ids, id) {
				if ifaces[id] != "" || strings.HasPrefix(name, "@") {
					return fmt.Errorf("%s needs a single named interface", dev)
				}
				ifaces[id] = name
			}
		}
	}
	if device == "" || !slices.Contains(vlanPorts(cur[device+".ports"]), port) {
		return fmt.Errorf("set uplink_port to a member of %s", bridge)
	}
	// netifd enables filtering implicitly when bridge-vlan sections exist.
	filter := cur[device+".vlan_filtering"]
	if filter == "" && len(vlans) > 0 {
		filter = "1"
	}
	if filter != "1" {
		return fmt.Errorf("enable VLAN filtering on %s first", bridge)
	}

	for _, id := range ids {
		if !validVID(id) {
			return fmt.Errorf("invalid VLAN ID %q", id)
		}
		if key := vlans[id]; key != "" {
			ports := vlanPorts(cur[key+".ports"])
			if !slices.Contains(ports, port+":t") && !slices.Contains(ports, port+":t*") {
				return fmt.Errorf("VLAN %s on %s needs tagged port %s", id, bridge, port)
			}
			if cur[key+".local"] == "0" {
				return fmt.Errorf("VLAN %s on %s has local access disabled", id, bridge)
			}
		} else if ifaces[id] != "" {
			return fmt.Errorf("%s.%s has an interface but no bridge-vlan", bridge, id)
		} else {
			key := "network.uow_bv" + id
			if cur[key] != "" {
				return fmt.Errorf("%s already exists", key)
			}
			r.Ops = append(r.Ops, Op{Key: key, Value: "bridge-vlan"},
				Op{Key: key + ".device", Value: bridge}, Op{Key: key + ".vlan", Value: id},
				Op{Key: key + ".ports", List: []string{port + ":t"}}, Op{Key: key + ".uow_managed", Value: "1"})
		}
		if ifaces[id] == "" {
			ifaces[id] = "uow_if" + id
			key := "network." + ifaces[id]
			if cur[key] != "" {
				return fmt.Errorf("%s already exists", key)
			}
			r.Ops = append(r.Ops, Op{Key: key, Value: "interface"},
				Op{Key: key + ".device", Value: bridge + "." + id}, Op{Key: key + ".proto", Value: "none"},
				Op{Key: key + ".uow_managed", Value: "1"})
		}
	}
	for vap, id := range networks {
		networks[vap] = ifaces[id]
	}
	for id, key := range vlans {
		if !slices.Contains(ids, id) && validVID(id) {
			removeUnusedVLAN(cur, bridge, port, id, key, r)
		}
	}
	return nil
}

// Keep edited sections and networks still used by another interface or WLAN.
func removeUnusedVLAN(cur UCI, bridge, port, id, vlan string, r *Result) {
	name := "uow_if" + id
	iface := "network." + name
	dev := bridge + "." + id
	if cur[iface] != "interface" || cur[iface+".uow_managed"] != "1" ||
		cur[iface+".device"] != dev || cur[iface+".proto"] != "none" {
		return
	}
	owned := vlan == "network.uow_bv"+id && cur[vlan+".uow_managed"] == "1"
	if owned && !listEq(cur[vlan+".ports"], []string{port + ":t"}) {
		return
	}
	for k, v := range cur {
		switch {
		case strings.HasPrefix(k, iface+"."):
			if k != iface+".device" && k != iface+".proto" && k != iface+".uow_managed" {
				return
			}
		case owned && strings.HasPrefix(k, vlan+"."):
			if k != vlan+".device" && k != vlan+".vlan" && k != vlan+".ports" && k != vlan+".uow_managed" {
				return
			}
		case slices.Contains(vlanPorts(v), name) || slices.Contains(vlanPorts(v), dev):
			return
		}
	}
	r.Ops = append(r.Ops, Op{Key: iface, Del: true, Old: "interface"})
	if owned {
		r.Ops = append(r.Ops, Op{Key: vlan, Del: true, Old: "bridge-vlan"})
	}
}
