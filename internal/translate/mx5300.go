// SPDX-License-Identifier: GPL-2.0-or-later

package translate

import (
	"fmt"
	"strconv"
	"strings"
)

// MX5300Board identifies the physical board, regardless of the simulated model.
const MX5300Board = "linksys,mx5300"

// UniFi reports 11nght on 2.4 GHz even when the radio runs HE.
// Keep its current family there and use the standard htmode mapping on 5 GHz.
func (f Features) mx5300Radio(sec, band, current string, want map[string]string, r *Result) AutoChannel {
	pick := f.AutoChannel[sec]
	mode := want["htmode"]
	if band != "5g" {
		if band == "2g" && mode != "" {
			family := strings.TrimRight(current, "0123456789+-")
			if family == "" {
				family = f.mx5300Family(sec, mode)
			}
			want["htmode"] = family + strings.TrimLeft(mode, "VHET")
		}
		return pick
	}
	if mode == "" {
		mode = current
	} else if family, ok := strings.CutSuffix(mode, "160"); ok && f.mx5300Family(sec, current) == "VHT" {
		mode = family + "80"
		want["htmode"] = mode
		r.Notes = append(r.Notes, fmt.Sprintf("MX5300: limiting %s to 80 MHz", sec))
	}
	if ch := want["channel"]; ch != "" && ch != "auto" && f.Valid5GHz != nil {
		n, err := strconv.Atoi(ch)
		if err != nil || !f.Valid5GHz(sec, mode, n, false) {
			r.Notes = append(r.Notes, fmt.Sprintf("MX5300: %s channel %s unavailable at %s, using auto", sec, ch, mode))
			want["channel"] = "auto"
		}
	}
	if want["channel"] == "auto" && pick.Channel > 0 && pick.HTMode == mode &&
		(f.Valid5GHz == nil || !f.Valid5GHz(sec, mode, pick.Channel, true)) {
		r.Notes = append(r.Notes, fmt.Sprintf("MX5300: ignoring unverified ACS channel %d on %s", pick.Channel, sec))
		return AutoChannel{}
	}
	return pick
}

func (f Features) mx5300Family(sec, current string) string {
	if family := f.RadioFamily[sec]; family != "" {
		return family
	}
	// An idle radio has no interface for iwinfo to query.
	return strings.TrimRight(current, "0123456789+-")
}

// mx5300Targets maps wireless.N to a wifi-device. A nil map leaves the
// controller's assignments intact. Radio numbers can change across boots.
func mx5300Targets(cfg Cfg, cur UCI, f Features, bands, networks map[string]string, r *Result) map[string]string {
	var ac, ax string
	for phy, band := range f.Phys {
		if band != "5g" {
			continue
		}
		sec := f.Sections[phy]
		if sec == "" {
			return nil
		}
		mode := f.mx5300Family(sec, cur["wireless."+sec+".htmode"])
		switch {
		case strings.HasPrefix(mode, "VHT") && ac == "":
			ac = sec
		case strings.HasPrefix(mode, "HE") && ax == "":
			ax = sec
		default:
			return nil
		}
	}
	if ac == "" || ax == "" || ac == ax {
		r.Notes = append(r.Notes, "MX5300: no distinct 5 GHz VHT/HE pair, keeping controller assignments")
		return nil
	}
	for _, n := range indices(cfg, "radio") {
		p := "radio." + n + "."
		if bands[cfg[p+"phyname"]] == "5g" && cfg[p+"status"] == "disabled" {
			return nil
		}
	}

	// Prefer the copy already on the destination radio, including its
	// security and schedule. Move a lone copy even if its parent differs.
	type wlan struct{ ssid, device string }
	chosen := map[wlan]string{}
	targets := map[string]string{}
	for _, n := range indices(cfg, "wireless") {
		w := "wireless." + n + "."
		phy := cfg[w+"parent"]
		if bands[phy] != "5g" || meshVAP(cfg, w) {
			continue
		}
		network := networks[cfg[w+"devname"]]
		dest := ax
		if network == "uow20" {
			dest = ac
		}
		key := wlan{wlanSSID(cfg, n), dest}
		if prev := chosen[key]; prev != "" {
			if networks[cfg["wireless."+prev+".devname"]] != network {
				r.Notes = append(r.Notes, "MX5300: conflicting VLANs for one SSID, keeping controller assignments")
				return nil
			}
			if f.Sections[phy] != dest {
				continue
			}
			delete(targets, prev)
		}
		chosen[key] = n
		targets[n] = dest
	}
	r.Notes = append(r.Notes, fmt.Sprintf("MX5300: 5 GHz VLAN 20 on %s, other 5 GHz WLANs on %s", ac, ax))
	return targets
}
