// SPDX-License-Identifier: GPL-2.0-or-later

package openwrt

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// A Wi-Fi 6 radio can advertise both ac and ax, even when configured for VHT.
func (s *Snapshot) radioFamilies() map[string]string {
	families := map[string]string{}
	for _, r := range s.Radios {
		if r.Section == "" {
			continue
		}
		switch {
		case r.HE:
			families[r.Section] = "HE"
		case r.VHT:
			families[r.Section] = "VHT"
		}
	}
	return families
}

// Query only the two 5 GHz devices, in one call per plan.
func (cl *Client) mx5300Channels(radios []Radio) func(string, string, int, bool) bool {
	var script strings.Builder
	for _, r := range radios {
		if r.Band == "na" && r.Section != "" && r.Phy != "" {
			fmt.Fprintf(&script, `if list=$(iw phy %s channels 2>/dev/null); then
  echo UOW-ACS %s 5g
  printf '%%s\n' "$list"
fi
`, shQuote(r.Phy), shQuote(r.Section))
		}
	}
	if script.Len() == 0 {
		return nil
	}
	out, err := cl.Run(script.String())
	if err != nil {
		return nil
	}
	return mx5300ChannelCheck(string(out))
}

var decimalMHz = regexp.MustCompile(`\.0+ MHz`)

func mx5300ChannelCheck(out string) func(string, string, int, bool) bool {
	out = decimalMHz.ReplaceAllString(out, " MHz")
	out = strings.ReplaceAll(out, "DFS state: unavailable", "No IR")
	// hostapd can perform CAC on a requested DFS channel. The daemon's
	// cached fallback must still be usable immediately, without DFS.
	fixed, fallback := parseChannelProbe(out, true), parseACSProbe(out)
	return func(sec, mode string, ch int, cached bool) bool {
		sets := fixed
		if cached {
			sets = fallback
		}
		for _, set := range sets {
			if set.Section != sec {
				continue
			}
			for _, member := range block5(ch, htWidth(mode)) {
				if !slices.Contains(set.Channels, member) {
					return false
				}
			}
			return slices.Contains(set.Channels, ch)
		}
		return !cached // no probe for this device: retain manual settings only
	}
}
