// Copyright (C) 2026 Intel Corporation
// SPDX-License-Identifier: Apache-2.0

package provision

import (
	"encoding/json"
	"testing"

	"github.com/omec-project/simapp/internal/factory"
)

func TestDispatchGroupExpandsImsiRange(t *testing.T) {
	factory.SimappConfig = factory.Config{Configuration: &factory.Configuration{}}
	group := &factory.DevGroup{
		Name:      "imsi-range-group",
		ImsiStart: "123456789123456",
		ImsiEnd:   "123456789123460",
	}
	configMessages := make(chan configMessage, 1)

	dispatchGroup(configMessages, group, add_op, nil)

	select {
	case message := <-configMessages:
		var dispatchedGroup factory.DevGroup
		if err := json.Unmarshal(message.msgPtr.Bytes(), &dispatchedGroup); err != nil {
			t.Fatalf("unmarshal dispatched group: %v", err)
		}

		expectedImsis := []string{"123456789123456", "123456789123457", "123456789123458", "123456789123459", "123456789123460"}
		if len(dispatchedGroup.Imsis) != len(expectedImsis) {
			t.Fatalf("dispatched %d IMSIs, want %d", len(dispatchedGroup.Imsis), len(expectedImsis))
		}
		for index, expected := range expectedImsis {
			if dispatchedGroup.Imsis[index] != expected {
				t.Errorf("dispatched IMSI %d = %q, want %q", index, dispatchedGroup.Imsis[index], expected)
			}
		}
		if dispatchedGroup.ImsiStart != group.ImsiStart || dispatchedGroup.ImsiEnd != group.ImsiEnd {
			t.Errorf("dispatched IMSI range = %q-%q, want %q-%q", dispatchedGroup.ImsiStart, dispatchedGroup.ImsiEnd, group.ImsiStart, group.ImsiEnd)
		}
	default:
		t.Fatal("dispatchGroup did not enqueue a message")
	}
}

func TestDispatchGroupImsiRangeOverridesImsiList(t *testing.T) {
	factory.SimappConfig = factory.Config{Configuration: &factory.Configuration{}}
	group := &factory.DevGroup{
		Name:      "range-group",
		Imsis:     []string{"999999999999999"},
		ImsiStart: "123456789123456",
		ImsiEnd:   "123456789123458",
	}
	configMessages := make(chan configMessage, 1)

	dispatchGroup(configMessages, group, add_op, nil)

	select {
	case message := <-configMessages:
		var dispatchedGroup factory.DevGroup
		if err := json.Unmarshal(message.msgPtr.Bytes(), &dispatchedGroup); err != nil {
			t.Fatalf("unmarshal dispatched group: %v", err)
		}

		expectedImsis := []string{"123456789123456", "123456789123457", "123456789123458"}
		if len(dispatchedGroup.Imsis) != len(expectedImsis) {
			t.Fatalf("dispatched %d IMSIs, want %d: %v", len(dispatchedGroup.Imsis), len(expectedImsis), dispatchedGroup.Imsis)
		}
		for index, expected := range expectedImsis {
			if dispatchedGroup.Imsis[index] != expected {
				t.Errorf("dispatched IMSI %d = %q, want %q", index, dispatchedGroup.Imsis[index], expected)
			}
		}

		if len(group.Imsis) != 1 || group.Imsis[0] != "999999999999999" {
			t.Errorf("configured IMSI list was mutated: %v", group.Imsis)
		}
	default:
		t.Fatal("dispatchGroup did not enqueue a message")
	}
}

func TestDispatchGroupExpandsMsisdnRange(t *testing.T) {
	factory.SimappConfig = factory.Config{Configuration: &factory.Configuration{}}
	group := &factory.DevGroup{
		Name:        "msisdn-range-group",
		MsisdnStart: "msisdn-9000000001",
		MsisdnEnd:   "msisdn-9000000005",
	}
	configMessages := make(chan configMessage, 1)

	dispatchGroup(configMessages, group, add_op, nil)

	select {
	case message := <-configMessages:
		var dispatchedGroup factory.DevGroup
		if err := json.Unmarshal(message.msgPtr.Bytes(), &dispatchedGroup); err != nil {
			t.Fatalf("unmarshal dispatched group: %v", err)
		}

		expectedMsisdns := []string{"msisdn-9000000001", "msisdn-9000000002", "msisdn-9000000003", "msisdn-9000000004", "msisdn-9000000005"}
		if len(dispatchedGroup.Msisdns) != len(expectedMsisdns) {
			t.Fatalf("dispatched %d MSISDNs, want %d", len(dispatchedGroup.Msisdns), len(expectedMsisdns))
		}
		for index, expected := range expectedMsisdns {
			if dispatchedGroup.Msisdns[index] != expected {
				t.Errorf("dispatched MSISDN %d = %q, want %q", index, dispatchedGroup.Msisdns[index], expected)
			}
		}
		if dispatchedGroup.MsisdnStart != group.MsisdnStart || dispatchedGroup.MsisdnEnd != group.MsisdnEnd {
			t.Errorf("dispatched MSISDN range = %q-%q, want %q-%q", dispatchedGroup.MsisdnStart, dispatchedGroup.MsisdnEnd, group.MsisdnStart, group.MsisdnEnd)
		}
	default:
		t.Fatal("dispatchGroup did not enqueue a message")
	}
}

func TestDispatchGroupMsisdnRangeOverridesMsisdnList(t *testing.T) {
	factory.SimappConfig = factory.Config{Configuration: &factory.Configuration{}}
	group := &factory.DevGroup{
		Name:        "range-group",
		Msisdns:     []string{"msisdn-9999999999"},
		MsisdnStart: "msisdn-8000000001",
		MsisdnEnd:   "msisdn-8000000003",
	}
	configMessages := make(chan configMessage, 1)

	dispatchGroup(configMessages, group, add_op, nil)

	select {
	case message := <-configMessages:
		var dispatchedGroup factory.DevGroup
		if err := json.Unmarshal(message.msgPtr.Bytes(), &dispatchedGroup); err != nil {
			t.Fatalf("unmarshal dispatched group: %v", err)
		}

		expectedMsisdns := []string{"msisdn-8000000001", "msisdn-8000000002", "msisdn-8000000003"}
		if len(dispatchedGroup.Msisdns) != len(expectedMsisdns) {
			t.Fatalf("dispatched %d MSISDNs, want %d: %v", len(dispatchedGroup.Msisdns), len(expectedMsisdns), dispatchedGroup.Msisdns)
		}
		for index, expected := range expectedMsisdns {
			if dispatchedGroup.Msisdns[index] != expected {
				t.Errorf("dispatched MSISDN %d = %q, want %q", index, dispatchedGroup.Msisdns[index], expected)
			}
		}

		if len(group.Msisdns) != 1 || group.Msisdns[0] != "msisdn-9999999999" {
			t.Errorf("configured MSISDN list was mutated: %v", group.Msisdns)
		}
	default:
		t.Fatal("dispatchGroup did not enqueue a message")
	}
}

func TestCompareGroupDetectsRangeChanges(t *testing.T) {
	tests := []struct {
		mutate func(*factory.DevGroup)
		name   string
	}{
		{
			name: "imsi range",
			mutate: func(group *factory.DevGroup) {
				group.ImsiEnd = "123456789123459"
			},
		},
		{
			name: "imsi list",
			mutate: func(group *factory.DevGroup) {
				group.Imsis = []string{"123456789123452"}
			},
		},
		{
			name: "msisdn range",
			mutate: func(group *factory.DevGroup) {
				group.MsisdnEnd = "msisdn-7000000004"
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			groupOld := &factory.DevGroup{
				Imsis:       []string{"123456789123451"},
				ImsiStart:   "123456789123451",
				ImsiEnd:     "123456789123453",
				Msisdns:     []string{"msisdn-7000000001"},
				MsisdnStart: "msisdn-7000000001",
				MsisdnEnd:   "msisdn-7000000003",
			}
			groupNew := *groupOld
			test.mutate(&groupNew)

			if !compareGroup(&groupNew, groupOld) {
				t.Fatalf("compareGroup returned false for %s change", test.name)
			}
		})
	}
}

func TestCompareGroupDetectsIpDomainChanges(t *testing.T) {
	tests := []struct {
		mutate func(*factory.IpDomain)
		name   string
	}{
		{name: "dns primary", mutate: func(d *factory.IpDomain) { d.DnsPrimary = "1.1.1.1" }},
		{name: "dns secondary", mutate: func(d *factory.IpDomain) { d.DnsSecondary = "1.0.0.1" }},
		{name: "pcscf primary", mutate: func(d *factory.IpDomain) { d.PcscfPrimary = "10.0.0.2" }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ipDomain := factory.IpDomain{
				Dnn:          "ims",
				DnsPrimary:   "8.8.8.8",
				DnsSecondary: "8.8.4.4",
				PcscfPrimary: "10.0.0.1",
				UePool:       "172.250.0.0/16",
				Mtu:          1460,
			}
			groupOld := &factory.DevGroup{IpDomains: []factory.IpDomain{ipDomain}}
			groupNew := &factory.DevGroup{IpDomains: []factory.IpDomain{ipDomain}}
			test.mutate(&groupNew.IpDomains[0])

			if !compareGroup(groupNew, groupOld) {
				t.Fatalf("compareGroup returned false for %s change", test.name)
			}
			if compareGroup(groupOld, groupOld) {
				t.Fatal("compareGroup returned true for an unchanged group")
			}
		})
	}
}

func TestNetworkSliceGbrIsSentAndCompared(t *testing.T) {
	sliceOld := &factory.NetworkSlice{
		ApplicationFilteringRules: []*factory.ApplicationFilteringRules{
			{
				RuleName:       "voice",
				BitRateUnit:    "Kbps",
				AppMbrUplink:   200,
				AppMbrDownlink: 200,
				AppGbrUplink:   100,
				AppGbrDownlink: 100,
			},
		},
	}

	b, err := json.Marshal(sliceOld)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var sent struct {
		Rules []map[string]any `json:"application-filtering-rules"`
	}
	if err = json.Unmarshal(b, &sent); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	for _, key := range []string{"app-gbr-uplink", "app-gbr-downlink"} {
		if got := sent.Rules[0][key]; got != float64(100) {
			t.Fatalf("%s sent to the WebUI is %v, want 100", key, got)
		}
	}

	ruleNew := *sliceOld.ApplicationFilteringRules[0]
	ruleNew.AppGbrDownlink = 150
	sliceNew := *sliceOld
	sliceNew.ApplicationFilteringRules = []*factory.ApplicationFilteringRules{&ruleNew}
	if !compareNetworkSlice(&sliceNew, sliceOld) {
		t.Fatal("compareNetworkSlice returned false for a GBR change")
	}
}

func TestNetworkSliceChargingDataIsSentAndCompared(t *testing.T) {
	online := true
	sliceOld := &factory.NetworkSlice{
		ApplicationFilteringRules: []*factory.ApplicationFilteringRules{
			{
				RuleName: "video",
				ChargingData: &factory.ChargingDataInfo{
					RatingGroup:    10,
					ServiceId:      2,
					Online:         &online,
					MeteringMethod: "VOLUME",
				},
			},
		},
	}

	b, err := json.Marshal(sliceOld)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var sent struct {
		Rules []struct {
			ChargingData map[string]any `json:"charging-data"`
		} `json:"application-filtering-rules"`
	}
	if err = json.Unmarshal(b, &sent); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	want := map[string]any{
		"rating-group":    float64(10),
		"service-id":      float64(2),
		"online":          true,
		"metering-method": "VOLUME",
	}
	got := sent.Rules[0].ChargingData
	if len(got) != len(want) {
		t.Fatalf("charging-data sent to the WebUI is %v, want %v", got, want)
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("charging-data %s sent to the WebUI is %v, want %v", key, got[key], value)
		}
	}

	chargingNew := *sliceOld.ApplicationFilteringRules[0].ChargingData
	chargingNew.RatingGroup = 11
	ruleNew := *sliceOld.ApplicationFilteringRules[0]
	ruleNew.ChargingData = &chargingNew
	sliceNew := *sliceOld
	sliceNew.ApplicationFilteringRules = []*factory.ApplicationFilteringRules{&ruleNew}
	if !compareNetworkSlice(&sliceNew, sliceOld) {
		t.Fatal("compareNetworkSlice returned false for a charging-data change")
	}
}

func TestCompareNetworkSliceSiteInfo(t *testing.T) {
	siteInfo := func() *factory.SiteInfo {
		return &factory.SiteInfo{
			SiteName: "site1",
			Plmn:     &factory.Plmn{Mcc: "001", Mnc: "01"},
			Upf:      &factory.Upf{UpfName: "upf", UpfPort: 8805},
			Gnb:      []*factory.Gnb{{Name: "gnb1", Tac: 1}, {Name: "gnb2", Tac: 2}},
		}
	}
	withoutUpf := siteInfo()
	withoutUpf.Upf = nil
	renamedUpf := siteInfo()
	renamedUpf.Upf.UpfName = "upf2"
	movedUpf := siteInfo()
	movedUpf.Upf.UpfPort = 8806
	changedPlmn := siteInfo()
	changedPlmn.Plmn.Mnc = "02"
	removedGnb := siteInfo()
	removedGnb.Gnb = removedGnb.Gnb[:1]

	tests := []struct {
		siteOld *factory.SiteInfo
		siteNew *factory.SiteInfo
		name    string
		changed bool
	}{
		{name: "unchanged", siteOld: siteInfo(), siteNew: siteInfo()},
		{name: "unchanged without upf", siteOld: withoutUpf, siteNew: withoutUpf},
		{name: "unchanged without site-info"},
		{name: "upf added", siteOld: withoutUpf, siteNew: siteInfo(), changed: true},
		{name: "upf removed", siteOld: siteInfo(), siteNew: withoutUpf, changed: true},
		{name: "site-info removed", siteOld: siteInfo(), changed: true},
		{name: "upf name", siteOld: siteInfo(), siteNew: renamedUpf, changed: true},
		{name: "upf port", siteOld: siteInfo(), siteNew: movedUpf, changed: true},
		{name: "plmn", siteOld: siteInfo(), siteNew: changedPlmn, changed: true},
		{name: "gnb removed", siteOld: siteInfo(), siteNew: removedGnb, changed: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sliceOld := &factory.NetworkSlice{SiteInfo: test.siteOld}
			sliceNew := &factory.NetworkSlice{SiteInfo: test.siteNew}
			if changed := compareNetworkSlice(sliceNew, sliceOld); changed != test.changed {
				t.Errorf("compareNetworkSlice returned %v, want %v", changed, test.changed)
			}
		})
	}
}

func TestDispatchNetworkSliceWithoutSiteInfo(t *testing.T) {
	configMsgChan := make(chan configMessage, 1)
	dispatchNetworkSlice(configMsgChan, &factory.NetworkSlice{Name: "slice1"}, modify_op, nil)
	if len(configMsgChan) != 1 {
		t.Fatal("dispatchNetworkSlice did not enqueue a message")
	}
}
