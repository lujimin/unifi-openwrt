// SPDX-License-Identifier: GPL-2.0-or-later

package openwrt

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWiFi6EProbe(t *testing.T) {
	const five = "Wiphy phy7\nBand 2:\n HE Iftypes: AP\n HE160/5GHz\n * 5180 MHz [36]\n"
	const six = "Band 4:\n HE Iftypes: managed\n * 5955.0 MHz [1] (disabled)\n"
	for _, tc := range []struct {
		name, phy string
		want      bool
	}{
		{"disabled channels", "Wiphy phy0\nBand 4:\n HE Iftypes: AP\n * 5955.0 MHz [1] (disabled)", true},
		{"shared phy", five + "Band 4:\n EHT Iftypes: managed, AP, P2P-GO\n * 6115 MHz [33]", true},
		{"dual band", five + "Band 1:\n HE Iftypes: AP\n * 2412 MHz [1]", false},
		{"client only", five + six, false},
		{"different phys", five + "Wiphy phy0\n" + six, false},
		{"malformed", five + " * 6135x MHz [37]", false},
		{"60 GHz", five + " * 60480 MHz [2]", false},
		{"no data", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := localRun("iw() { cat; }\n"+wifi6eProbe, []byte(tc.phy))
			if err != nil {
				t.Fatal(err)
			}
			s, err := Parse(Scrub(append([]byte("=== board\n{}\n"), out...)), time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if s.WiFi6E != tc.want {
				t.Errorf("WiFi6E = %t, probe output %q", s.WiFi6E, out)
			}
		})
	}
}

func TestMX5300RadioFamilies(t *testing.T) {
	out := `=== board
{"board_name":"linksys,mx5300"}
=== iface phy1-ap0 phy1
{"frequency":5180,"hwmodes":["ac","ax"]}
=== assoc phy1-ap0
{"results":[]}
=== iface phy0-ap0 phy0
{"frequency":5745,"hwmodes":["ac"]}
=== assoc phy0-ap0
{"results":[]}
=== wstatus
{"left":{"config":{"band":"5g"},"interfaces":[{"ifname":"phy1-ap0"}]},
 "right":{"config":{"band":"5g"},"interfaces":[{"ifname":"phy0-ap0"}]}}
`
	s, err := Parse([]byte(out), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if s.BoardName != "linksys,mx5300" {
		t.Fatalf("board_name = %q", s.BoardName)
	}
	if got := s.radioFamilies(); !reflect.DeepEqual(got, map[string]string{"left": "HE", "right": "VHT"}) {
		t.Fatalf("radio families = %v", got)
	}
}

// network.wireless status gives every radio its band and wifi-device: a
// 5 GHz interface waiting on DFS (frequency 0) stays 5 GHz, and a radio with
// no interface up is still reported.
func TestRadiosFromWirelessStatus(t *testing.T) {
	out := `=== board
{"hostname":"ap","model":"m","release":{"description":"OpenWrt"}}
=== iface phy1-ap0 phy1
{"ssid":"x","bssid":"02:00:00:00:00:01","mode":"Master","channel":11,"frequency":2462}
=== assoc phy1-ap0
{"results":[]}
=== iface phy2-ap0 phy2
{"ssid":"x","bssid":"02:00:00:00:00:02","mode":"Master","channel":0,"frequency":0}
=== assoc phy2-ap0
{"results":[]}
=== wstatus
{"radio0":{"up":false,"disabled":false,"config":{"band":"5g","channel":"auto","htmode":"HE80"},"interfaces":[{"section":"default_radio0"}]},
 "radio1":{"up":true,"disabled":false,"config":{"band":"2g","channel":"11","htmode":"HE20"},"interfaces":[{"ifname":"phy1-ap0"}]},
 "radio2":{"up":true,"disabled":false,"config":{"band":"5g","channel":"100","htmode":"HE80"},"interfaces":[{"ifname":"phy2-ap0"}]},
 "radio3":{"up":false,"disabled":true,"config":{"band":"5g"},"interfaces":[]}}
`
	s, err := Parse([]byte(out), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.RadioNames(); !reflect.DeepEqual(got, map[string]string{"wifi0": "2g", "wifi1": "5g", "wifi2": "5g"}) {
		t.Errorf("radios = %v, want one 2.4 GHz and two 5 GHz (radio3 is disabled)", got)
	}
	want := map[string]string{"wifi0": "radio1", "wifi1": "radio0", "wifi2": "radio2"}
	if got := s.RadioSections(); !reflect.DeepEqual(got, want) {
		t.Errorf("sections = %v, want %v", got, want)
	}
	if r := s.Radios[1]; r.Phy != "" || len(r.VAPs) != 0 || r.Width != 80 || r.Channel != 0 {
		t.Errorf("idle radio = %+v", r)
	}

	// radio0 comes up (phy0, first in iwinfo order): the names must not move
	up := strings.Replace(out, `"interfaces":[{"section":"default_radio0"}]`, `"interfaces":[{"ifname":"phy0-ap0"}]`, 1)
	up = strings.Replace(up, "=== iface phy1-ap0 phy1", `=== iface phy0-ap0 phy0
{"ssid":"x","bssid":"02:00:00:00:00:00","mode":"Master","channel":36,"frequency":5180}
=== assoc phy0-ap0
{"results":[]}
=== iface phy1-ap0 phy1`, 1)
	s2, err := Parse([]byte(up), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.RadioSections(); !reflect.DeepEqual(got, want) {
		t.Errorf("after radio0 came up: sections = %v, want %v (wifi1/wifi2 swapped)", got, want)
	}
	rt := s.Fields(nil, CfgInfo{}, nil)["radio_table"].([]map[string]any)
	if len(rt) != 3 || rt[2]["radio"] != "na" {
		t.Errorf("radio_table = %v", rt)
	}
}

// One wiphy for three bands (ath12k multi-radio, e.g. TP-Link Archer BE800 on
// ipq95xx): every interface is on phy "wl0", but each wifi-device is its own
// radio. Grouping by phy alone reported one radio once WLANs were up.
func TestRadiosMultiRadioWiphy(t *testing.T) {
	out := `=== board
{"hostname":"ap","model":"m","release":{"description":"OpenWrt"}}
=== iface wl0.0-ap0 wl0
{"ssid":"x","bssid":"02:00:00:00:00:00","mode":"Master","channel":33,"frequency":6115}
=== assoc wl0.0-ap0
{"results":[]}
=== iface wl0.0-ap1 wl0
{"ssid":"e","bssid":"02:00:00:00:00:10","mode":"Master","channel":33,"frequency":6115}
=== assoc wl0.0-ap1
{"results":[]}
=== iface wl0.1-ap0 wl0
{"ssid":"x","bssid":"02:00:00:00:00:01","mode":"Master","channel":36,"frequency":5180}
=== assoc wl0.1-ap0
{"results":[]}
=== iface wl0.2-ap0 wl0
{"ssid":"x","bssid":"02:00:00:00:00:02","mode":"Master","channel":3,"frequency":2422}
=== assoc wl0.2-ap0
{"results":[]}
=== wstatus
{"radio0":{"up":true,"disabled":false,"config":{"band":"6g","channel":"auto","htmode":"EHT40"},"interfaces":[{"ifname":"wl0.0-ap0"},{"ifname":"wl0.0-ap1"}]},
 "radio1":{"up":true,"disabled":false,"config":{"band":"5g","channel":"36","htmode":"EHT40"},"interfaces":[{"ifname":"wl0.1-ap0"}]},
 "radio2":{"up":true,"disabled":false,"config":{"band":"2g","channel":"auto","htmode":"EHT20"},"interfaces":[{"ifname":"wl0.2-ap0"}]}}
`
	s, err := Parse([]byte(out), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Radios) != 3 {
		t.Fatalf("got %d radios, want 3: %+v", len(s.Radios), s.Radios)
	}
	want := map[string]string{"wifi0": "radio2", "wifi1": "radio1", "wifi2": "radio0"}
	if got := s.RadioSections(); !reflect.DeepEqual(got, want) {
		t.Errorf("sections = %v, want %v", got, want)
	}
	for _, r := range s.Radios {
		if r.Section == "radio0" && len(r.VAPs) != 2 {
			t.Errorf("6 GHz radio has %d VAPs, want 2", len(r.VAPs))
		}
	}
}

// Without the status (older OpenWrt, ubus error) radios stay as iwinfo has them.
func TestRadiosWithoutWirelessStatus(t *testing.T) {
	r := withDevices([]Radio{{Phy: "phy0", Band: "na"}, {Phy: "phy1"}}, nil)
	if r[0].Band != "na" || r[1].Band != "ng" || len(r) != 2 {
		t.Errorf("radios = %+v", r)
	}
}

// A radio whose iwinfo htmodes include a 160 MHz mode gets has_ht160, the
// flag the controller needs before it offers 160 MHz.
func TestHT160(t *testing.T) {
	out := `=== board
{"hostname":"ap","model":"m","release":{"description":"OpenWrt"}}
=== iface phy0-ap0 phy0
{"ssid":"x","bssid":"02:00:00:00:00:01","mode":"Master","channel":36,"frequency":5180,"hwmodes":["a","n","ac","ax"],"htmodes":["HT20","VHT80","VHT160","HE80","HE160"]}
=== assoc phy0-ap0
{"results":[]}
=== iface phy1-ap0 phy1
{"ssid":"x","bssid":"02:00:00:00:00:02","mode":"Master","channel":6,"frequency":2437,"hwmodes":["b","g","n","ax"],"htmodes":["HT20","HT40","HE20","HE40"]}
=== assoc phy1-ap0
{"results":[]}
`
	s, err := Parse([]byte(out), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[any]any{}
	for _, r := range s.Fields(nil, CfgInfo{}, nil)["radio_table"].([]map[string]any) {
		got[r["radio"]] = r["has_ht160"]
	}
	if got["na"] != true || got["ng"] != nil {
		t.Errorf("has_ht160 by band = %v, want na only", got)
	}
}

// Channel use is the change of a radio's own survey counters. On a
// multi-radio wiphy the radios share one phy, so the earlier snapshot's radio
// is found by wifi-device, not by phy.
func TestChannelUseMultiRadioWiphy(t *testing.T) {
	snap := func(a2, b2, a5, b5 int64) *Snapshot {
		return &Snapshot{Radios: []Radio{
			{Phy: "wl0", Section: "radio2", Band: "ng", Channel: 3, Survey: Survey{Active: a2, Busy: b2}},
			{Phy: "wl0", Section: "radio1", Band: "na", Channel: 36, Survey: Survey{Active: a5, Busy: b5}},
		}}
	}
	prev, cur := snap(1000, 100, 50000, 40000), snap(2000, 200, 51000, 40500)
	rt := cur.Fields(prev, CfgInfo{}, nil)["radio_table"].([]map[string]any)
	if len(rt) != 2 {
		t.Fatalf("radio_table = %v", rt)
	}
	for i, want := range []int{10, 50} {
		if got := rt[i]["athstats"].(map[string]any)["cu_total"]; got != want {
			t.Errorf("radio %d (%v): cu_total = %v, want %d", i, rt[i]["radio"], got, want)
		}
	}
}

// A wifi-device that is switched off and has no interface is not a radio;
// it is listed in OffRadios so the daemon can say so.
func TestOffRadios(t *testing.T) {
	b, _ := os.ReadFile("testdata/onhub-collect.txt")
	raw := string(b)
	if i := strings.Index(raw, "=== wstatus"); i >= 0 {
		j := strings.Index(raw[i+1:], "\n=== ")
		raw = raw[:i] + raw[i+1+j+1:]
	}
	on := `"radio0": {"up": true, "disabled": false, "config": {"band": "2g", "channel": "6"}, "interfaces": [{"ifname": "phy1-ap0"}]},
		"radio1": {"up": true, "disabled": false, "config": {"band": "5g", "channel": "36"}, "interfaces": [{"ifname": "phy2-ap0"}]}`
	s, err := Parse([]byte(raw+"=== wstatus\n{"+on+`, "radio2": {"up": false, "disabled": true, "config": {"band": "5g", "channel": "149"}, "interfaces": []}}`+"\n"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Radios) != 2 || len(s.OffRadios) != 1 || s.OffRadios[0] != "radio2" {
		t.Fatalf("radios %d, off %v", len(s.Radios), s.OffRadios)
	}
	s, _ = Parse([]byte(raw+"=== wstatus\n{"+on+"}\n"), time.Now())
	if len(s.Radios) != 2 || len(s.OffRadios) != 0 {
		t.Fatalf("all on: radios %d, off %v", len(s.Radios), s.OffRadios)
	}
}

// AP interfaces come before the uplink interface whatever their names: the
// controller reads a radio's width from its first row.
func TestSortVAPs(t *testing.T) {
	v := []Radio{{Iface: "phy1-sta0", Mode: "Client"}, {Iface: "wlan-main", Mode: "Master"}, {Iface: "phy1-ap0", Mode: "Master"}}
	sortVAPs(v)
	if got := v[0].Iface + " " + v[1].Iface + " " + v[2].Iface; got != "phy1-ap0 wlan-main phy1-sta0" {
		t.Errorf("order: %s", got)
	}
}

// While a radio is being set up the wireless status lists its interfaces
// without their names. An interface that exists already (here the 5 GHz AP
// and a leaving uplink, as sampled on a Linksys E4200 v2 a few seconds after
// boot) belongs to the wifi-device of its wiphy, not to a radio of its own.
func TestRadiosUnnamedInterfaces(t *testing.T) {
	out := `=== board
{"hostname":"ap","model":"m","release":{"description":"OpenWrt"}}
=== iface phy1-sta0 phy1
{"bssid":"02:00:00:00:00:05","mode":"Client"}
=== assoc phy1-sta0
{"results":[]}
=== iface phy1-ap0 phy1
{"ssid":"x","bssid":"02:00:00:00:00:05","mode":"Master","channel":36,"frequency":5180}
=== assoc phy1-ap0
{"results":[]}
=== wstatus
{"radio0":{"up":false,"pending":true,"disabled":false,"config":{"band":"2g","channel":"auto","htmode":"HT20"},"interfaces":[{"section":"a","ifname":"phy0-ap0"},{"section":"b","ifname":"phy0-ap1"}]},
 "radio1":{"up":false,"pending":true,"disabled":false,"config":{"band":"5g","channel":"36","htmode":"HT40"},"interfaces":[{"section":"c"}]}}
=== devphy
radio0 phy0
radio1 phy1
`
	s, err := Parse([]byte(out), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.RadioNames(), map[string]string{"wifi0": "2g", "wifi1": "5g"}; !reflect.DeepEqual(got, want) {
		t.Errorf("radios = %v, want %v", got, want)
	}
	if got, want := s.RadioSections(), map[string]string{"wifi0": "radio0", "wifi1": "radio1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("sections = %v, want %v", got, want)
	}

	// two wifi-devices on one wiphy: the wiphy does not say which, so the
	// interface stays on its own (as before)
	multi := strings.Replace(out, "radio0 phy0", "radio0 phy1", 1)
	s, err = Parse([]byte(multi), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Radios) != 3 {
		t.Errorf("two wifi-devices on phy1: %d radios, want 3", len(s.Radios))
	}
}

func TestMX5300Channels(t *testing.T) {
	check := mx5300ChannelCheck(`UOW-ACS low 5g
* 5180.0 MHz [36]
* 5200 MHz [40]
* 5220 MHz [44]
* 5240 MHz [48]
* 5260 MHz [52]
  Radar detection
* 5280 MHz [56]
* 5300 MHz [60]
* 5320 MHz [64]
* 5500 MHz [100] (disabled)
* 5520 MHz [104]
  Radar detection
  DFS state: unavailable (for 3 sec)
UOW-ACS high 5g
* 5745 MHz [149]
* 5765 MHz [153]
* 5785 MHz [157]
* 5805 MHz [161]
* 5825 MHz [165]
* 5845 MHz [169]
  No IR
`)
	for _, tc := range []struct {
		sec, mode    string
		ch           int
		cached, want bool
	}{
		{"low", "HE80", 36, true, true},
		{"low", "HE160", 48, false, true},
		{"low", "HE160", 48, true, false},
		{"low", "HE20", 100, false, false},
		{"low", "HE20", 104, false, false},
		{"missing", "HE80", 36, false, true},
		{"missing", "HE80", 36, true, false},
		{"low", "HE80", 149, false, false},
		{"high", "VHT80", 161, true, true},
		{"high", "VHT80", 165, false, false},
		{"high", "VHT20", 169, false, false},
		{"high", "VHT80", 36, true, false},
	} {
		if got := check(tc.sec, tc.mode, tc.ch, tc.cached); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}

func TestMX5300IdleRadio(t *testing.T) {
	for _, board := range []string{"linksys,mx5300", "linksys,whw01"} {
		out := `=== board
{"board_name":"` + board + `"}
=== wstatus
{"radio0":{"config":{"band":"5g"},"interfaces":[]}}
=== devphy
radio0 phy2
`
		s, err := Parse([]byte(out), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Radios) != 1 || (s.Radios[0].Phy == "phy2") != (board == "linksys,mx5300") {
			t.Fatalf("%s: unexpected idle radio mapping", board)
		}
	}
}
