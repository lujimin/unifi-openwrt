// SPDX-License-Identifier: GPL-2.0-or-later

package translate

import (
	"maps"
	"strconv"
	"testing"
)

func TestMX5300ThreeRadios(t *testing.T) {
	f := Features{
		BoardName:   "linksys,mx5300",
		Phys:        map[string]string{"wifi0": "2g", "wifi1": "5g", "wifi2": "5g"},
		Sections:    map[string]string{"wifi0": "radio2", "wifi1": "radio0", "wifi2": "radio1"},
		RadioFamily: map[string]string{"radio0": "VHT", "radio1": "HE", "radio2": "HE"},
	}
	c := Cfg{"radio.1.phyname": "wifi0", "radio.2.phyname": "wifi1", "radio.3.phyname": "wifi2"}
	n := 0
	add := func(phy, name, vlan string) {
		n++
		id := strconv.Itoa(n)
		w := "wireless." + id + "."
		c[w+"parent"], c[w+"ssid"], c[w+"devname"] = phy, name, "vap"+id
		if vlan != "" {
			c["bridge."+vlan+".devname"] = "br0." + vlan
			c["bridge."+vlan+".port."+id+".devname"] = "vap" + id
		}
		if name == "adopt" {
			c[w+"element_adopt"], c[w+"hide_ssid"] = "enabled", "true"
		}
	}
	add("wifi0", "example-1", "20")
	add("wifi0", "example-2", "10")
	add("wifi0", "adopt", "")
	for _, phy := range []string{"wifi1", "wifi2"} {
		add(phy, "example-3", "30")
		add(phy, "example-4", "20")
		add(phy, "example-5", "10")
		add(phy, "example-6", "")
		add(phy, "adopt", "")
	}
	got := map[string]int{}
	for _, op := range Plan(c, UCI{}, f).Ops {
		if op.Value == "wifi-iface" {
			got[op.Key]++
		}
	}
	want := map[string]int{
		"wireless.unifi_radio2_1": 1, "wireless.unifi_radio2_2": 1, "wireless.unifi_radio2_3": 1,
		"wireless.unifi_radio0_5": 1,
		"wireless.unifi_radio1_9": 1, "wireless.unifi_radio1_11": 1, "wireless.unifi_radio1_12": 1, "wireless.unifi_radio1_13": 1,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("unexpected radio assignments: %v", got)
	}
}

func TestMX5300WLANs(t *testing.T) {
	// The HE radio is first. Both radios currently use VHT, but iwinfo
	// identifies the ax radio. The controller duplicates some WLANs.
	f := Features{
		BoardName:   "linksys,mx5300",
		Phys:        map[string]string{"wifi0": "2g", "wifi1": "5g", "wifi2": "5g"},
		Sections:    map[string]string{"wifi0": "low", "wifi1": "first", "wifi2": "second"},
		RadioFamily: map[string]string{"first": "HE", "second": "VHT"},
	}
	cur := ParseUCI(`wireless.low=wifi-device
wireless.low.band='2g'
wireless.first=wifi-device
wireless.first.band='5g'
wireless.first.htmode='VHT80'
wireless.second=wifi-device
wireless.second.band='5g'
wireless.second.htmode='VHT80'
wireless.old=wifi-iface
wireless.old.mode='ap'
wireless.old.ssid='example-a'
wireless.old.device='first'
`)
	c := ParseCfg(`radio.1.phyname=wifi0
radio.2.phyname=wifi1
radio.3.phyname=wifi2
wireless.1.ssid=example-a
wireless.1.devname=vap1
wireless.1.parent=wifi0
wireless.2.ssid=example-a
wireless.2.devname=vap2
wireless.2.parent=wifi1
wireless.3.ssid=example-a
wireless.3.devname=vap3
wireless.3.parent=wifi2
wireless.4.ssid=example-b
wireless.4.parent=wifi1
wireless.5.ssid=example-b
wireless.5.parent=wifi2
aaa.6.ssid=example-c
wireless.6.devname=vap6
wireless.6.parent=wifi2
wireless.7.ssid=example-d
wireless.7.devname=vap7
wireless.7.parent=wifi1
wireless.8.ssid=example-hidden
wireless.8.element_adopt=enabled
wireless.8.hide_ssid=true
wireless.8.parent=wifi2
wireless.9.parent=wifi1
wireless.9.vwire=enabled
bridge.1.devname=br0.20
bridge.1.port.1.devname=vap1
bridge.1.port.2.devname=vap2
bridge.1.port.3.devname=vap3
bridge.1.port.4.devname=vap7
bridge.2.devname=br0.30
bridge.2.port.1.devname=vap6
`)
	result := Plan(c, cur, f)
	got := map[string]string{}
	next := maps.Clone(cur)
	for _, op := range result.Ops {
		if op.Del {
			delete(next, op.Key)
		} else {
			next[op.Key] = op.Value
		}
	}
	for k, v := range next {
		if v == "wifi-iface" && next[k+".disabled"] != "1" {
			got[k] = next[k+".device"] + "/" + next[k+".network"] + "/" + next[k+".ssid"]
		}
	}
	want := map[string]string{
		"wireless.unifi_low_1":    "low/uow20/example-a",
		"wireless.unifi_second_3": "second/uow20/example-a",
		"wireless.unifi_first_4":  "first/lan/example-b",
		"wireless.unifi_first_6":  "first/uow30/example-c",
		"wireless.unifi_second_7": "second/uow20/example-d",
		"wireless.unifi_first_8":  "first/lan/example-hidden",
	}
	if !maps.Equal(got, want) || next["wireless.old.disabled"] != "1" || next["wireless.unifi_first_8.hidden"] != "1" {
		t.Fatalf("unexpected WLANs: %v", got)
	}
	if len(result.ACLs) != len(want) {
		t.Fatalf("planned %d interfaces, want %d", len(result.ACLs), len(want))
	}
	for _, op := range Plan(c, next, f).Ops {
		if op.Value == "wifi-iface" || op.Key == "wireless.old.disabled" {
			t.Errorf("repeated change: %v", op)
		}
	}

	f.BoardName = "linksys,mx4300"
	if got := len(Plan(c, cur, f).ACLs); got != 8 {
		t.Errorf("other board: got %d WLANs, want 8", got)
	}
}

func TestMX5300RadioDetection(t *testing.T) {
	f := Features{BoardName: "linksys,mx5300", Phys: map[string]string{"a": "5g", "b": "5g"}, Sections: map[string]string{"a": "one", "b": "two"}}
	c := Cfg{"radio.1.phyname": "a", "radio.2.phyname": "b", "wireless.1.parent": "a", "wireless.1.ssid": "example"}
	cur := UCI{"wireless.one.htmode": "VHT80", "wireless.two.htmode": "HE80"}
	check := func(want string) {
		t.Helper()
		r := Plan(c, cur, f)
		if len(r.ACLs) != 1 || r.ACLs[0].Section != "unifi_"+want+"_1" {
			t.Fatalf("wanted %s: %v", want, r.ACLs)
		}
	}
	check("two") // no live interface, use the configured families
	c["radio.2.status"] = "disabled"
	check("one")
	delete(c, "radio.2.status")
	cur["wireless.two.htmode"] = "VHT80"
	check("one")
	delete(f.Phys, "b")
	check("one")
}

func TestMX5300RadioPlan(t *testing.T) {
	for _, tc := range []struct {
		name, band, current, request, channel string
		cache                                 AutoChannel
		mode, wantChannel                     string
	}{
		{"2g stays ax", "2g", "HE20", "11nght20", "auto", AutoChannel{}, "HE20", "auto"},
		{"2g width", "2g", "HE20", "11nght40", "6", AutoChannel{}, "HE40", "6"},
		{"ac cap", "5g", "VHT40", "11naht160", "157", AutoChannel{}, "VHT80", "157"},
		{"ac narrower", "5g", "VHT80", "11naht40", "auto", AutoChannel{}, "VHT40", "auto"},
		{"na keeps ax", "5g", "HE80", "11naht80", "48", AutoChannel{}, "HE80", "48"},
		{"explicit vht", "5g", "HE80", "11acvht160", "auto", AutoChannel{}, "VHT160", "auto"},
		{"explicit he", "5g", "VHT80", "11axhe80", "auto", AutoChannel{}, "HE80", "auto"},
		{"invalid fixed", "5g", "HE80", "11naht80", "149", AutoChannel{}, "HE80", "auto"},
		{"stale cache", "5g", "VHT80", "11naht80", "auto", AutoChannel{Channel: 48, HTMode: "VHT80"}, "VHT80", "auto"},
		{"valid cache", "5g", "VHT80", "11naht160", "auto", AutoChannel{Channel: 157, HTMode: "VHT80"}, "VHT80", "157"},
		{"width changed", "5g", "HE80", "11naht160", "auto", AutoChannel{Channel: 48, HTMode: "HE80"}, "HE160", "auto"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Cfg{"radio.1.phyname": "wifi1", "radio.1.ieee_mode": tc.request, "radio.1.channel": tc.channel, "radio.1.countrycode": "156"}
			u := UCI{"wireless.r": "wifi-device", "wireless.r.band": tc.band, "wireless.r.htmode": tc.current}
			f := Features{BoardName: "linksys,mx5300", Phys: map[string]string{"wifi1": tc.band}, Sections: map[string]string{"wifi1": "r"},
				AutoChannel: map[string]AutoChannel{"r": tc.cache},
				Valid5GHz: func(sec, mode string, ch int, cached bool) bool {
					if tc.band != "5g" || sec != "r" || mode != tc.mode {
						t.Fatalf("unexpected probe %s %s", sec, mode)
					}
					return ch == 48 && mode[0] == 'H' || ch == 157 && mode[0] == 'V'
				},
			}
			for _, op := range Plan(c, u, f).Ops {
				u[op.Key] = op.Value
			}
			if u["wireless.r.htmode"] != tc.mode || u["wireless.r.channel"] != tc.wantChannel || u["wireless.r.country"] != "US" {
				t.Errorf("unexpected radio settings %v", u)
			}
		})
	}
}

func TestMX5300Only(t *testing.T) {
	c := Cfg{"radio.1.phyname": "wifi1", "radio.1.ieee_mode": "11naht160", "radio.1.channel": "auto"}
	u := UCI{"wireless.r": "wifi-device", "wireless.r.band": "5g", "wireless.r.htmode": "VHT80"}
	f := Features{AutoChannel: map[string]AutoChannel{"r": {Channel: 36, HTMode: "VHT160"}}, Valid5GHz: func(string, string, int, bool) bool { t.Fatal("unexpected MX5300 channel check"); return false }}
	for _, board := range []string{"linksys,whw01", "linksys,mx4300", "other,mx5300", ""} {
		f.BoardName = board
		got := maps.Clone(u)
		for _, op := range Plan(c, u, f).Ops {
			got[op.Key] = op.Value
		}
		if got["wireless.r.htmode"] != "VHT160" || got["wireless.r.channel"] != "36" {
			t.Fatalf("%s: %v", board, got)
		}
	}
}

func TestMX5300ChecksPPSKOnDestination(t *testing.T) {
	cfg := ParseCfg(privateCfg)
	cfg["radio.2.phyname"] = "wifi1"
	delete(cfg, "radio.1.ieee_mode")
	for _, tc := range []struct {
		name      string
		supported string
		want      bool
	}{
		{"destination supports AP VLAN", "wifi1", true},
		{"only source supports AP VLAN", "wifi0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			features := Features{
				BoardName:   MX5300Board,
				Phys:        map[string]string{"wifi0": "5g", "wifi1": "5g"},
				Sections:    map[string]string{"wifi0": "radio0", "wifi1": "radio1"},
				RadioFamily: map[string]string{"radio0": "VHT", "radio1": "HE"},
				APVLAN:      map[string]bool{tc.supported: true},
				UplinkPort:  "eth0",
			}
			var station, bridge bool
			for _, op := range Plan(cfg, UCI{}, features).Ops {
				station = station || op.Key == "wireless.uowppsk_unifi_radio1_1_s1" && op.Value == "wifi-station"
				bridge = bridge || op.Key == "network.uowvlan77" && op.Value == "device"
			}
			if station != tc.want || bridge != tc.want {
				t.Errorf("planned destination PPSK station = %t, VLAN bridge = %t, want both %t", station, bridge, tc.want)
			}
		})
	}
}
