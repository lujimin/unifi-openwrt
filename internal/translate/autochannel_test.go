// SPDX-License-Identifier: GPL-2.0-or-later

package translate

import (
	"strings"
	"testing"
)

// A channel the daemon chose replaces "auto" while the htmode is the one it
// was chosen for; a channel set in the controller always wins.
func TestPlanAutoChannel(t *testing.T) {
	cur := UCI{
		"wireless.radio1": "wifi-device", "wireless.radio1.band": "5g",
		"wireless.radio1.channel": "auto", "wireless.radio1.htmode": "HT40", "wireless.radio1.disabled": "0",
	}
	cfg := Cfg{"radio.1.phyname": "wifi1", "radio.1.ieee_mode": "11naht40", "radio.1.channel": "auto", "radio.1.status": "enabled"}
	channel := func(r Result) string {
		for _, o := range r.Ops {
			if o.Key == "wireless.radio1.channel" {
				return o.Value
			}
		}
		return ""
	}
	note := func(r Result) bool {
		return strings.Contains(strings.Join(r.Notes, "\n"), "chosen by the daemon")
	}

	if r := Plan(cfg, cur, Features{}); channel(r) != "" || note(r) {
		t.Errorf("no choice: channel op %q, notes %q", channel(r), r.Notes)
	}
	f := Features{AutoChannel: map[string]AutoChannel{"radio1": {Channel: 36, HTMode: "HT40"}}}
	if r := Plan(cfg, cur, f); channel(r) != "36" || !note(r) {
		t.Errorf("chosen 36: channel op %q, notes %q", channel(r), r.Notes)
	}
	// already on it: nothing to change, the note stays
	cur["wireless.radio1.channel"] = "36"
	if r := Plan(cfg, cur, f); channel(r) != "" || !note(r) {
		t.Errorf("on 36 already: channel op %q, notes %q", channel(r), r.Notes)
	}
	// chosen for another width: back to auto
	f.AutoChannel["radio1"] = AutoChannel{Channel: 165, HTMode: "HT20"}
	if r := Plan(cfg, cur, f); channel(r) != "auto" || note(r) {
		t.Errorf("chosen for HT20: channel op %q, notes %q", channel(r), r.Notes)
	}
	// the controller names a channel
	f.AutoChannel["radio1"] = AutoChannel{Channel: 36, HTMode: "HT40"}
	cfg["radio.1.channel"] = "149"
	if r := Plan(cfg, cur, f); channel(r) != "149" || note(r) {
		t.Errorf("controller says 149: channel op %q, notes %q", channel(r), r.Notes)
	}
}

func TestLinksysChannels(t *testing.T) {
	low := []int{36, 40, 44, 48, 52, 56, 60, 64}
	high := []int{149, 153, 157, 161}
	full := []int{36, 40, 44, 48, 52, 56, 60, 64, 100, 149, 153, 157, 161, 165}
	const lowList = "'36' '40' '44' '48' '52' '56' '60' '64'"
	const highList = "'149' '153' '157' '161'"
	const all = lowList + " " + highList
	for _, tc := range []struct {
		name, board, requested              string
		channels                            []int
		cached                              int
		mode, country, channel, width, list string
	}{
		{"MX auto", "linksys,mx5300", "auto", high, 161, "VHT160", "US", "149", "VHT80", ""},
		{"MX fixed", "linksys,mx5300", "157", high, 0, "VHT40", "US", "149", "VHT40", ""},
		{"MX low", "linksys,mx5300", "44", low, 0, "HE160", "US", "44", "HE160", ""},
		{"MX unsupported", "linksys,mx5300", "149", low, 0, "HE160", "US", "auto", "HE160", ""},
		{"MX stale cache", "linksys,mx5300", "auto", low, 149, "HE80", "US", "auto", "HE80", ""},
		{"MX valid cache", "linksys,mx5300", "auto", low, 36, "HE80", "US", "36", "HE80", ""},
		{"auto", "linksys,other", "auto", full, 0, "HE80", "US", "auto", "HE80", all},
		{"fixed high", "linksys,other", "157", full, 0, "HE80", "US", "157", "HE80", all},
		{"fixed low", "linksys,other", "36", full, 0, "HE80", "US", "36", "HE80", all},
		{"outside", "linksys,other", "100", full, 0, "HE80", "US", "auto", "HE80", all},
		{"cached DFS outside", "linksys,other", "auto", full, 100, "HE80", "US", "auto", "HE80", all},
		{"cached low", "linksys,other", "auto", full, 36, "HE80", "US", "36", "HE80", all},
		{"high only", "linksys,other", "auto", high, 161, "HE80", "US", "161", "HE80", highList},
		{"wide", "linksys,other", "149", full, 0, "HE160", "US", "auto", "HE160", lowList},
		{"DFS", "linksys,other", "52", low, 0, "HE160", "US", "52", "HE160", lowList},
		{"other vendor", "other,mx5300", "44", full, 0, "HE160", "CN", "44", "HE160", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Cfg{"radio.1.phyname": "wifi1", "radio.1.ieee_mode": "11naht" + strings.TrimLeft(tc.mode, "VHET"), "radio.1.countrycode": "156", "radio.1.channel": tc.requested}
			f := Features{BoardName: tc.board, Channels5GHz: map[string][]int{"wifi1": tc.channels},
				AutoChannel: map[string]AutoChannel{"radio1": {Channel: tc.cached, HTMode: tc.width}}}
			u := ParseUCI(cur)
			const k = "wireless.radio1."
			u[k+"htmode"] = tc.mode
			if tc.board == "linksys,mx5300" && tc.channel == "149" {
				u[k+"channels"] = highList
			}
			r := Plan(c, u, f)
			if r.Err != nil {
				t.Fatal(r.Err)
			}
			for _, op := range r.Ops {
				if op.List != nil {
					u[op.Key] = strings.Join(quoteEach(op.List), " ")
				} else if op.Del {
					delete(u, op.Key)
				} else {
					u[op.Key] = op.Value
				}
			}
			if u[k+"country"] != tc.country || u[k+"channel"] != tc.channel || u[k+"htmode"] != tc.width {
				t.Fatalf("got %s %s %s", u[k+"country"], u[k+"channel"], u[k+"htmode"])
			}
			if u[k+"channels"] != tc.list {
				t.Fatalf("channels %q, want %q", u[k+"channels"], tc.list)
			}
			if again := Plan(c, u, f); again.Err != nil || len(again.Ops) != 0 {
				t.Fatal("second plan changed")
			}
		})
	}
}

func TestLinksysMissingChannelProbe(t *testing.T) {
	f := Features{BoardName: "linksys,other", Channels5GHz: map[string][]int{}}
	r := Plan(ParseCfg(cfg), ParseUCI(cur), f)
	if r.Err == nil || len(r.Ops) != 0 {
		t.Fatal("expected missing probe to block the whole plan")
	}
}

func TestLinksysNo160MHzBlock(t *testing.T) {
	c := Cfg{"radio.1.phyname": "wifi1", "radio.1.ieee_mode": "11naht160"}
	f := Features{BoardName: "linksys,other", Channels5GHz: map[string][]int{"wifi1": {149, 153, 157, 161}}}
	if r := Plan(c, ParseUCI(cur), f); r.Err == nil || len(r.Ops) != 0 {
		t.Fatal("expected rejection without changing the requested width")
	}
}
