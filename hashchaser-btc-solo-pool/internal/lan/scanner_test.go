package lan

import (
	"net"
	"testing"
)

func TestIsRFC1918IPv4(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"192.168.50.154", true},
		{"10.0.0.1", true},
		{"172.16.0.5", true},
		{"172.31.255.254", true},
		{"172.32.0.1", false},
		{"8.8.8.8", false},
		{"127.0.0.1", false},
		{"100.64.0.1", false},
	}
	for _, tc := range cases {
		got := IsRFC1918IPv4(net.ParseIP(tc.ip))
		if got != tc.want {
			t.Errorf("IsRFC1918IPv4(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestDetectSubnetAutoAndGuard(t *testing.T) {
	sub, ips, err := DetectSubnet("", []string{"192.168.50.154:51234"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sub != "192.168.50.0/24" {
		t.Fatalf("got subnet %q, want 192.168.50.0/24", sub)
	}
	if len(ips) != 254 {
		t.Fatalf("got %d host IPs, want 254", len(ips))
	}

	// Reject public subnet override
	if _, _, err := DetectSubnet("8.8.8.0/24", nil); err == nil {
		t.Fatalf("expected error for public CIDR")
	}

	// Reject overly wide subnet (> /24)
	if _, _, err := DetectSubnet("10.0.0.0/16", nil); err == nil {
		t.Fatalf("expected error for /16 CIDR")
	}

	// Valid manual /24 override
	sub2, ips2, err := DetectSubnet("10.42.7.0/24", nil)
	if err != nil || sub2 != "10.42.7.0/24" || len(ips2) != 254 {
		t.Fatalf("unexpected manual override result: sub=%q len=%d err=%v", sub2, len(ips2), err)
	}
}

func TestParseAxeOSInfoSingleAndMultiPool(t *testing.T) {
	localHosts := map[string]bool{"192.168.50.124": true, "umbrel.local": true}
	localPorts := map[int]bool{4331: true, 4333: true, 4335: true, 4336: true, 4337: true}

	// Miner pointing at our own pool should be skipped
	ownJSON := []byte(`{"hostname":"Alnitak","ASICModel":"BM1370","stratumURL":"192.168.50.124","stratumPort":4333,"stratumUser":"bc1qtest.Alnitak"}`)
	if peers := ParseAxeOSInfo("192.168.50.104", ownJSON, localHosts, localPorts); len(peers) != 0 {
		t.Fatalf("expected 0 peers for miner on our pool, got %+v", peers)
	}

	// Multi-pool miner (e.g. NerdQX) with one slot on our pool and one slot on an external BCH pool
	multiJSON := []byte(`{
		"hostname":"Tabit",
		"deviceModel":"NerdQX",
		"stratum":{
			"pools":[
				{"url":"192.168.50.124","port":4333,"user":"bc1qtest.Tabit"},
				{"url":"bch.solopool.org","port":8002,"user":"bitcoincash:qq123.Tabit"}
			]
		}
	}`)
	peers := ParseAxeOSInfo("192.168.50.154", multiJSON, localHosts, localPorts)
	if len(peers) != 1 {
		t.Fatalf("expected 1 external peer, got %+v", peers)
	}
	if peers[0].PoolLabel != "bch.solopool.org" || peers[0].Ticker != "BCH" || peers[0].Name != "Tabit" {
		t.Fatalf("unexpected peer: %+v", peers[0])
	}
}

func TestParseCGMinerPoolsAndTickerClassify(t *testing.T) {
	localHosts := map[string]bool{"192.168.50.124": true}
	localPorts := map[int]bool{4333: true}

	// External Scrypt / LTC+DOGE miner (VolcMiner)
	cgJSON := []byte(`{"POOLS":[{"URL":"stratum+tcp://ltc.f2pool.com:8888","User":"hashchaser.Polaris","Status":"Alive","Stratum Active":true}]}`)
	peers := ParseCGMinerPools("192.168.50.43", cgJSON, localHosts, localPorts)
	if len(peers) != 1 {
		t.Fatalf("expected 1 cgminer peer, got %+v", peers)
	}
	if peers[0].Name != "Polaris" || peers[0].Ticker != "LTC/DOGE" || peers[0].PoolLabel != "ltc.f2pool.com" {
		t.Fatalf("unexpected cgminer peer: %+v", peers[0])
	}

	// Ticker classification checks
	if got := ClassifyTicker("stratum+tcp://solo.ckpool.org:3333", "bc1qfoo.Rig", ""); got != "BTC" {
		t.Errorf("got %q want BTC", got)
	}
	if got := ClassifyTicker("stratum+tcp://dgb-sha.solopool.org:8004", "dgb1.Rig", ""); got != "DGB" {
		t.Errorf("got %q want DGB", got)
	}
	if got := ClassifyTicker("stratum+tcp://xec.pool.io:3333", "ecash:q.Rig", ""); got != "XEC" {
		t.Errorf("got %q want XEC", got)
	}
	if got := ClassifyTicker("stratum+tcp://192.168.50.86:3333", "xbt.Kochab", "Blake2b"); got != "XBT" {
		t.Errorf("got %q want XBT", got)
	}
}
